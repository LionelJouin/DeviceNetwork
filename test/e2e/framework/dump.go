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

package framework

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/onsi/ginkgo/v2"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"
)

// dumpDirectory is where the state of the cluster is written when a spec
// fails, relative to the directory of the suite.
var dumpDirectory = filepath.Join("..", "..", "_output", "e2e-dump")

// agentSelector selects the pods of the driver.
const agentSelector = "app=devicenetwork"

// dump writes the state a failed spec leaves behind to a directory named
// after its namespace: the objects of the namespace, the DeviceNetworks, the
// ResourceSlices and the logs of the driver.
func (f *Framework) dump(ctx context.Context) {
	directory := filepath.Join(dumpDirectory, f.Namespace)

	err := os.MkdirAll(directory, 0o750)
	if err != nil {
		ginkgo.GinkgoWriter.Printf("dump: %v\n", err)
		return
	}

	ginkgo.GinkgoWriter.Printf("dumping the state of the cluster to %s\n", directory)

	write := func(name string, object any, err error) {
		if err == nil {
			var content []byte

			content, err = yaml.Marshal(object)
			if err == nil {
				err = os.WriteFile(filepath.Join(directory, name), content, 0o600)
			}
		}

		if err != nil {
			ginkgo.GinkgoWriter.Printf("dump: %s: %v\n", name, err)
		}
	}

	pods, err := f.KubeClient.CoreV1().Pods(f.Namespace).List(ctx, metav1.ListOptions{})
	write("pods.yaml", pods, err)

	events, err := f.KubeClient.CoreV1().Events(f.Namespace).List(ctx, metav1.ListOptions{})
	write("events.yaml", events, err)

	claims, err := f.KubeClient.ResourceV1().ResourceClaims(f.Namespace).List(ctx, metav1.ListOptions{})
	write("resourceclaims.yaml", claims, err)

	slices, err := f.KubeClient.ResourceV1().ResourceSlices().List(ctx, metav1.ListOptions{})
	write("resourceslices.yaml", slices, err)

	networks, err := f.DeviceNetworkClient.DevicenetworkV1alpha1().DeviceNetworks().List(ctx, metav1.ListOptions{})
	write("devicenetworks.yaml", networks, err)

	agents, err := f.KubeClient.CoreV1().Pods(metav1.NamespaceAll).List(ctx, metav1.ListOptions{LabelSelector: agentSelector})
	if err != nil {
		ginkgo.GinkgoWriter.Printf("dump: agents: %v\n", err)
		return
	}

	for _, agent := range agents.Items {
		name := fmt.Sprintf("agent-%s.log", agent.Spec.NodeName)

		err := f.dumpLogs(ctx, &agent, filepath.Join(directory, name))
		if err != nil {
			ginkgo.GinkgoWriter.Printf("dump: %s: %v\n", name, err)
		}
	}
}

func (f *Framework) dumpLogs(ctx context.Context, pod *v1.Pod, path string) error {
	logs, err := f.KubeClient.CoreV1().Pods(pod.Namespace).GetLogs(pod.Name, &v1.PodLogOptions{}).Stream(ctx)
	if err != nil {
		return fmt.Errorf("failed to read the logs of pod %s: %w", pod.Name, err)
	}

	defer func() { _ = logs.Close() }()

	file, err := os.OpenFile(filepath.Clean(path), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("failed to create %s: %w", path, err)
	}

	defer func() { _ = file.Close() }()

	_, err = io.Copy(file, logs)
	if err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}

	return nil
}
