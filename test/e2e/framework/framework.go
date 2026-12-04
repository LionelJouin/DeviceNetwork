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

// Package framework holds what every e2e spec needs: a namespace of its own,
// builders for the objects a spec creates, and verbs to act on and observe the
// cluster.
package framework

import (
	"context"
	"fmt"

	devicenetworkclientset "github.com/lioneljouin/devicenetwork/pkg/client/clientset/versioned"
	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
	v1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// Framework gives a spec its namespace and its access to the cluster. Create
// it with New, in the body of a Describe.
type Framework struct {
	// Namespace is created for the running spec and deleted after it.
	Namespace string

	KubeClient          kubernetes.Interface
	DeviceNetworkClient devicenetworkclientset.Interface

	baseName   string
	restConfig *rest.Config
	// deviceNetworks are the names of the DeviceNetworks created by the spec:
	// they are cluster-scoped, so deleting the namespace does not remove them.
	deviceNetworks []string
	// pods is the number of pods the spec created.
	pods int
	// hostPods are the pods used to look at the nodes, by node name.
	hostPods map[string]*v1.Pod
	// agentStopped is set between StopAgent and StartAgent.
	agentStopped bool
}

// New returns a Framework set up before each spec of the enclosing container
// and cleaned up after it. baseName is the prefix of the namespace name.
func New(baseName string) *Framework {
	f := &Framework{baseName: baseName}

	ginkgo.BeforeEach(f.beforeEach)
	ginkgo.AfterEach(f.afterEach)

	return f
}

func (f *Framework) beforeEach(ctx context.Context) {
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{},
	).ClientConfig()
	gomega.Expect(err).NotTo(gomega.HaveOccurred(), "failed to load kubeconfig")

	f.restConfig = cfg

	f.KubeClient, err = kubernetes.NewForConfig(cfg)
	gomega.Expect(err).NotTo(gomega.HaveOccurred())

	f.DeviceNetworkClient, err = devicenetworkclientset.NewForConfig(cfg)
	gomega.Expect(err).NotTo(gomega.HaveOccurred())

	namespace, err := f.KubeClient.CoreV1().Namespaces().Create(ctx, &v1.Namespace{
		ObjectMeta: metav1.ObjectMeta{GenerateName: fmt.Sprintf("e2e-%s-", f.baseName)},
	}, metav1.CreateOptions{})
	gomega.Expect(err).NotTo(gomega.HaveOccurred())

	f.Namespace = namespace.Name
	f.deviceNetworks = nil
	f.pods = 0
	f.hostPods = map[string]*v1.Pod{}
}

func (f *Framework) afterEach(ctx context.Context) {
	if ginkgo.CurrentSpecReport().Failed() {
		f.dump(ctx)
	}

	// The pods of the spec cannot be deleted without the driver.
	if f.agentStopped {
		f.StartAgent(ctx)
	}

	err := f.KubeClient.CoreV1().Namespaces().Delete(ctx, f.Namespace, metav1.DeleteOptions{})
	gomega.Expect(err).NotTo(gomega.HaveOccurred())

	// The devices of the pods are free for the next spec once the pods are gone.
	gomega.Eventually(ctx, func(g gomega.Gomega) {
		pods, err := f.KubeClient.CoreV1().Pods(f.Namespace).List(ctx, metav1.ListOptions{})
		g.Expect(err).NotTo(gomega.HaveOccurred())
		g.Expect(pods.Items).To(gomega.BeEmpty(), "pods still exist in namespace %s", f.Namespace)
	}).Should(gomega.Succeed())

	for _, name := range f.deviceNetworks {
		err := f.DeviceNetworkClient.DevicenetworkV1alpha1().DeviceNetworks().Delete(ctx, name, metav1.DeleteOptions{})
		if !apierrors.IsNotFound(err) {
			gomega.Expect(err).NotTo(gomega.HaveOccurred())
		}
	}
}
