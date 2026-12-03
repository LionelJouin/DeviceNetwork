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

	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// stoppedLabel is a node label no node has: selecting it in the DaemonSet of
// the driver removes the driver from every node.
const stoppedLabel = "e2e.devicenetwork.io/stopped"

// HostInterfaces returns the network interfaces of the node, by name.
func (f *Framework) HostInterfaces(ctx context.Context, node string) (map[string]Interface, error) {
	return f.Interfaces(ctx, f.hostPod(ctx, node))
}

// hostPod returns a pod running in the network namespace of the node, created
// on first use and deleted with the namespace of the spec.
func (f *Framework) hostPod(ctx context.Context, node string) *v1.Pod {
	if pod, ok := f.hostPods[node]; ok {
		return pod
	}

	pod := Pod(node)
	pod.Name = "host-" + node
	pod.Spec.HostNetwork = true

	f.hostPods[node] = f.RunPod(ctx, pod)

	return f.hostPods[node]
}

// RestartAgent deletes the pods of the driver and waits for their
// replacements to be ready.
func (f *Framework) RestartAgent(ctx context.Context) {
	ginkgo.By("restarting the driver")

	daemonSet := f.agentDaemonSet(ctx)

	old, err := f.KubeClient.CoreV1().Pods(daemonSet.Namespace).List(ctx, metav1.ListOptions{LabelSelector: agentSelector})
	gomega.Expect(err).NotTo(gomega.HaveOccurred())

	err = f.KubeClient.CoreV1().Pods(daemonSet.Namespace).DeleteCollection(ctx, metav1.DeleteOptions{}, metav1.ListOptions{LabelSelector: agentSelector})
	gomega.Expect(err).NotTo(gomega.HaveOccurred())

	gomega.Eventually(ctx, func(g gomega.Gomega) {
		pods, err := f.KubeClient.CoreV1().Pods(daemonSet.Namespace).List(ctx, metav1.ListOptions{LabelSelector: agentSelector})
		g.Expect(err).NotTo(gomega.HaveOccurred())

		for _, pod := range pods.Items {
			for _, previous := range old.Items {
				g.Expect(pod.UID).NotTo(gomega.Equal(previous.UID), "pod %s of the driver still exists", pod.Name)
			}
		}
	}).Should(gomega.Succeed())

	f.waitAgentReady(ctx)
}

// StopAgent removes the driver from every node, until StartAgent. The
// framework starts it again after a spec that left it stopped.
func (f *Framework) StopAgent(ctx context.Context) {
	ginkgo.By("stopping the driver")

	daemonSet := f.agentDaemonSet(ctx)

	f.patchAgent(ctx, daemonSet, fmt.Sprintf(`{"spec":{"template":{"spec":{"nodeSelector":{%q:"true"}}}}}`, stoppedLabel))
	f.agentStopped = true

	gomega.Eventually(ctx, func(g gomega.Gomega) {
		pods, err := f.KubeClient.CoreV1().Pods(daemonSet.Namespace).List(ctx, metav1.ListOptions{LabelSelector: agentSelector})
		g.Expect(err).NotTo(gomega.HaveOccurred())
		g.Expect(pods.Items).To(gomega.BeEmpty(), "the driver is still running")
	}).Should(gomega.Succeed())
}

// StartAgent brings back the driver removed by StopAgent and waits for it to
// be ready.
func (f *Framework) StartAgent(ctx context.Context) {
	ginkgo.By("starting the driver")

	f.patchAgent(ctx, f.agentDaemonSet(ctx), fmt.Sprintf(`{"spec":{"template":{"spec":{"nodeSelector":{%q:null}}}}}`, stoppedLabel))
	f.waitAgentReady(ctx)

	f.agentStopped = false
}

func (f *Framework) agentDaemonSet(ctx context.Context) *appsv1.DaemonSet {
	daemonSets, err := f.KubeClient.AppsV1().DaemonSets(metav1.NamespaceAll).List(ctx, metav1.ListOptions{LabelSelector: agentSelector})
	gomega.Expect(err).NotTo(gomega.HaveOccurred())
	gomega.Expect(daemonSets.Items).To(gomega.HaveLen(1), "expected one DaemonSet with labels %s", agentSelector)

	return &daemonSets.Items[0]
}

func (f *Framework) patchAgent(ctx context.Context, daemonSet *appsv1.DaemonSet, patch string) {
	_, err := f.KubeClient.AppsV1().DaemonSets(daemonSet.Namespace).Patch(
		ctx, daemonSet.Name, types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	gomega.Expect(err).NotTo(gomega.HaveOccurred())
}

func (f *Framework) waitAgentReady(ctx context.Context) {
	gomega.Eventually(ctx, func(g gomega.Gomega) {
		daemonSet := f.agentDaemonSet(ctx)
		g.Expect(daemonSet.Status.ObservedGeneration).To(gomega.Equal(daemonSet.Generation))
		g.Expect(daemonSet.Status.DesiredNumberScheduled).To(gomega.BeNumerically(">", 0))
		g.Expect(daemonSet.Status.UpdatedNumberScheduled).To(gomega.Equal(daemonSet.Status.DesiredNumberScheduled))
		g.Expect(daemonSet.Status.NumberReady).To(gomega.Equal(daemonSet.Status.DesiredNumberScheduled), "the driver is not ready")
	}).WithTimeout(podStartTimeout).Should(gomega.Succeed())
}
