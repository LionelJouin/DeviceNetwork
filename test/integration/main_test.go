/*
Copyright 2026 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Package integration_test checks the DeviceNetwork API against a real API
// server, with no node and no driver: what the API accepts and what it
// refuses.
package integration_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/lioneljouin/devicenetwork/apis/v1alpha1"
	devicenetworkclientset "github.com/lioneljouin/devicenetwork/pkg/client/clientset/versioned"
	"github.com/lioneljouin/devicenetwork/pkg/webhook"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

// kubernetesVersion is the version of the API server the tests run against.
// renovate: datasource=github-releases depName=kubernetes-sigs/controller-tools extractVersion=^envtest-(?<version>.+)$
const kubernetesVersion = "v1.37.0"

// webhookName is the name the webhook of the project is registered under.
const webhookName = "validate.devicenetwork.io"

var (
	deploymentDirectory = filepath.Join("..", "..", "deployment")
	// binaryDirectory is where the API server and etcd are downloaded.
	binaryDirectory = filepath.Join("..", "..", "_output", "envtest")
)

// client is the client of the DeviceNetwork API of the test API server.
var client devicenetworkclientset.Interface

func TestMain(m *testing.M) {
	code, err := run(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	os.Exit(code)
}

// run starts an API server with the three layers of validation of the
// project, runs the tests and stops it: the CustomResourceDefinition and the
// ValidatingAdmissionPolicy are the manifests that are deployed, and the
// webhook is the handler of the project, served by the test.
func run(m *testing.M) (int, error) {
	ctx := context.Background()

	environment := &envtest.Environment{
		CRDDirectoryPaths:           []string{filepath.Join(deploymentDirectory, "devicenetwork.io_devicenetworks.yaml")},
		ErrorIfCRDPathMissing:       true,
		DownloadBinaryAssets:        true,
		DownloadBinaryAssetsVersion: kubernetesVersion,
		BinaryAssetsDirectory:       binaryDirectory,
		WebhookInstallOptions: envtest.WebhookInstallOptions{
			ValidatingWebhooks: []*admissionregistrationv1.ValidatingWebhookConfiguration{webhookConfiguration()},
		},
	}

	config, err := environment.Start()
	if err != nil {
		return 0, fmt.Errorf("failed to start the API server: %w", err)
	}

	defer func() { _ = environment.Stop() }()

	server, err := serveWebhook(&environment.WebhookInstallOptions)
	if err != nil {
		return 0, err
	}

	defer func() { _ = server.Close() }()

	kubeClient, err := kubernetes.NewForConfig(config)
	if err != nil {
		return 0, fmt.Errorf("failed to create the client: %w", err)
	}

	client, err = devicenetworkclientset.NewForConfig(config)
	if err != nil {
		return 0, fmt.Errorf("failed to create the client: %w", err)
	}

	err = applyAdmissionPolicy(ctx, kubeClient, filepath.Join(deploymentDirectory, "validating-admission-policy.yaml"))
	if err != nil {
		return 0, err
	}

	err = waitForValidation(ctx)
	if err != nil {
		return 0, err
	}

	return m.Run(), nil
}

// webhookConfiguration registers the webhook of the project for the
// DeviceNetworks. The API server reaches it at the address of the test, which
// envtest puts in place of the Service.
func webhookConfiguration() *admissionregistrationv1.ValidatingWebhookConfiguration {
	return &admissionregistrationv1.ValidatingWebhookConfiguration{
		ObjectMeta: metav1.ObjectMeta{Name: webhookName},
		Webhooks: []admissionregistrationv1.ValidatingWebhook{
			{
				Name: webhookName,
				Rules: []admissionregistrationv1.RuleWithOperations{
					{
						Operations: []admissionregistrationv1.OperationType{
							admissionregistrationv1.Create,
							admissionregistrationv1.Update,
						},
						Rule: admissionregistrationv1.Rule{
							APIGroups:   []string{v1alpha1.GroupVersion.Group},
							APIVersions: []string{v1alpha1.GroupVersion.Version},
							Resources:   []string{"devicenetworks"},
						},
					},
				},
				ClientConfig: admissionregistrationv1.WebhookClientConfig{
					Service: &admissionregistrationv1.ServiceReference{
						Namespace: metav1.NamespaceDefault,
						Name:      "devicenetwork",
						Path:      new(webhook.ValidatePath),
					},
				},
				FailurePolicy:           new(admissionregistrationv1.Fail),
				SideEffects:             new(admissionregistrationv1.SideEffectClassNone),
				AdmissionReviewVersions: []string{"v1"},
			},
		},
	}
}

// serveWebhook serves the webhook of the project where envtest told the API
// server to find it.
func serveWebhook(options *envtest.WebhookInstallOptions) (*http.Server, error) {
	certificate, err := tls.LoadX509KeyPair(
		filepath.Join(options.LocalServingCertDir, "tls.crt"),
		filepath.Join(options.LocalServingCertDir, "tls.key"),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to load the certificate of the webhook: %w", err)
	}

	address := net.JoinHostPort(options.LocalServingHost, strconv.Itoa(options.LocalServingPort))

	listener, err := tls.Listen("tcp", address, &tls.Config{
		Certificates: []tls.Certificate{certificate},
		MinVersion:   tls.VersionTLS13,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to listen on %s: %w", address, err)
	}

	server := &http.Server{Handler: webhook.NewHandler(), ReadHeaderTimeout: 10 * time.Second}

	go func() { _ = server.Serve(listener) }()

	return server, nil
}

// applyAdmissionPolicy creates the ValidatingAdmissionPolicy and its binding
// from the manifest.
func applyAdmissionPolicy(ctx context.Context, kubeClient kubernetes.Interface, path string) error {
	documents, err := readDocuments(path)
	if err != nil {
		return err
	}

	for _, document := range documents {
		object, _, err := scheme.Codecs.UniversalDeserializer().Decode(document, nil, nil)
		if err != nil {
			return fmt.Errorf("failed to decode %s: %w", path, err)
		}

		switch object := object.(type) {
		case *admissionregistrationv1.ValidatingAdmissionPolicy:
			_, err = kubeClient.AdmissionregistrationV1().ValidatingAdmissionPolicies().Create(ctx, object, metav1.CreateOptions{})
		case *admissionregistrationv1.ValidatingAdmissionPolicyBinding:
			_, err = kubeClient.AdmissionregistrationV1().ValidatingAdmissionPolicyBindings().Create(ctx, object, metav1.CreateOptions{})
		default:
			err = fmt.Errorf("unexpected %T", object)
		}

		if err != nil {
			return fmt.Errorf("failed to apply %s: %w", path, err)
		}
	}

	return nil
}

// readDocuments returns the YAML documents of a manifest that hold an object.
func readDocuments(path string) ([][]byte, error) {
	manifest, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", path, err)
	}

	var documents [][]byte

	decoder := yaml.NewDocumentDecoder(io.NopCloser(bytes.NewReader(manifest)))

	for {
		buffer := make([]byte, len(manifest))

		size, err := decoder.Read(buffer)
		if errors.Is(err, io.EOF) {
			return documents, nil
		}

		if err != nil {
			return nil, fmt.Errorf("failed to read %s: %w", path, err)
		}

		// The license header is a document of its own, with no object.
		if !isComment(buffer[:size]) {
			documents = append(documents, buffer[:size])
		}
	}
}

// isComment tells whether a YAML document has only comments and blank lines.
func isComment(document []byte) bool {
	for line := range bytes.Lines(document) {
		line = bytes.TrimSpace(line)
		if len(line) > 0 && line[0] != '#' {
			return false
		}
	}

	return true
}

// waitForValidation waits until the API server enforces the policy and calls
// the webhook: both take effect some time after they are created.
func waitForValidation(ctx context.Context) error {
	refused := func(network *v1alpha1.DeviceNetwork) wait.ConditionWithContextFunc {
		return func(ctx context.Context) (bool, error) {
			return create(ctx, network) != nil, nil
		}
	}

	err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, time.Minute, true, refused(invalidNodeSelector()))
	if err != nil {
		return fmt.Errorf("the ValidatingAdmissionPolicy is not enforced: %w", err)
	}

	err = wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, time.Minute, true, refused(selectorNotCompiling()))
	if err != nil {
		return fmt.Errorf("the webhook is not called: %w", err)
	}

	return nil
}

// deviceNetwork returns a valid DeviceNetwork, for a test to change into its
// case.
func deviceNetwork() *v1alpha1.DeviceNetwork {
	return &v1alpha1.DeviceNetwork{
		ObjectMeta: metav1.ObjectMeta{GenerateName: "test-"},
		Spec: v1alpha1.DeviceNetworkSpec{
			DeviceSelectors: []v1alpha1.DeviceSelector{
				{Name: "selector"},
			},
			DeviceConfigurations: []v1alpha1.DeviceConfiguration{
				{Name: "configuration", DeviceSelectors: []string{"selector"}},
			},
		},
	}
}

// create asks the API server to validate the creation of the DeviceNetwork,
// without storing it.
func create(ctx context.Context, network *v1alpha1.DeviceNetwork) error {
	_, err := client.DevicenetworkV1alpha1().DeviceNetworks().Create(ctx, network, metav1.CreateOptions{
		DryRun: []string{metav1.DryRunAll},
	})

	return err //nolint:wrapcheck // the tests check the error of the API server itself
}

// update asks the API server to validate the update of the DeviceNetwork,
// without storing it.
func update(ctx context.Context, network *v1alpha1.DeviceNetwork) error {
	_, err := client.DevicenetworkV1alpha1().DeviceNetworks().Update(ctx, network, metav1.UpdateOptions{
		DryRun: []string{metav1.DryRunAll},
	})

	return err //nolint:wrapcheck // the tests check the error of the API server itself
}
