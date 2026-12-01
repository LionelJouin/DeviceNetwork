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

package e2e_test

import (
	"context"
	"fmt"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/lioneljouin/devicenetwork/apis/v1alpha1"
	v1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	multinetworkv1alpha1 "sigs.k8s.io/multi-network-api/apis/v1alpha1"
)

var _ = Describe("HostDevice RDMA", func() {
	const (
		networkName       = "e2e-rdma-net"
		claimTemplateName = "e2e-rdma-claim"
		podName           = "e2e-rdma-pod"
		containerName     = "alpine"
		namespace         = "default"
	)

	// The interface moves into the Pod with an RDMA device bound to it, the device
	// stays published while claimed (the original device is retained in the
	// ResourceSlice whether it is on the node or moved into a Pod), and it is
	// still published as RDMA-capable once the Pod is deleted.
	It("moves the interface into the Pod with a working RDMA device and restores it on deletion", func(ctx context.Context) {
		By("creating a host-device DeviceNetwork that selects RDMA-capable interfaces")
		deviceNetwork := &v1alpha1.DeviceNetwork{
			ObjectMeta: metav1.ObjectMeta{Name: networkName},
			Spec: v1alpha1.DeviceNetworkSpec{
				DeviceSelectors: []v1alpha1.DeviceSelector{
					{
						Name: "target",
						NodeSelector: &v1.NodeSelector{
							NodeSelectorTerms: []v1.NodeSelectorTerm{
								{
									MatchExpressions: []v1.NodeSelectorRequirement{
										{
											Key:      "kubernetes.io/hostname",
											Operator: v1.NodeSelectorOpIn,
											Values:   []string{hostDeviceNodeName},
										},
									},
								},
							},
						},
						Selectors: []v1alpha1.Selector{
							{
								CEL: &v1alpha1.CELDeviceSelector{
									Expression: `rdmaCapable`,
								},
							},
						},
					},
				},
				DeviceConfigurations: []v1alpha1.DeviceConfiguration{
					{
						Name:            "host-device",
						DeviceType:      &[]v1alpha1.DeviceType{v1alpha1.DeviceTypeHostDevice}[0],
						DeviceSelectors: []string{"target"},
					},
				},
			},
		}

		_, err := deviceNetworkClient.DevicenetworkV1alpha1().DeviceNetworks().Create(ctx, deviceNetwork, metav1.CreateOptions{})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func(ctx context.Context) {
			err := deviceNetworkClient.DevicenetworkV1alpha1().DeviceNetworks().Delete(ctx, networkName, metav1.DeleteOptions{})
			Expect(err).NotTo(HaveOccurred())
		})

		By("waiting for exactly one RDMA-capable device to be published in a ResourceSlice")
		Eventually(func(g Gomega) {
			devices := getDevicesForNetwork(ctx, g, networkName)
			g.Expect(devices).To(HaveLen(1), "expected exactly one RDMA-capable device on node %s", hostDeviceNodeName)
		}).WithTimeout(30 * time.Second).WithPolling(time.Second).Should(Succeed())

		By("creating a ResourceClaimTemplate that selects the RDMA-capable host device")
		claimTemplate := &resourcev1.ResourceClaimTemplate{
			ObjectMeta: metav1.ObjectMeta{Name: claimTemplateName, Namespace: namespace},
			Spec: resourcev1.ResourceClaimTemplateSpec{
				Spec: resourcev1.ResourceClaimSpec{
					Devices: resourcev1.DeviceClaim{
						Requests: []resourcev1.DeviceRequest{
							{
								Name: "host-device",
								Exactly: &resourcev1.ExactDeviceRequest{
									DeviceClassName: "devicenetwork",
									AllocationMode:  resourcev1.DeviceAllocationModeExactCount,
									Count:           1,
									Selectors: []resourcev1.DeviceSelector{
										{
											CEL: &resourcev1.CELDeviceSelector{
												Expression: fmt.Sprintf(
													`device.attributes[%q].podNetwork == %q && device.attributes["devicenetwork.io"].deviceConfiguration == "host-device"`,
													multinetworkv1alpha1.StandardDeviceAttributePrefix,
													networkName,
												),
											},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		_, err = kubeClient.ResourceV1().ResourceClaimTemplates(namespace).Create(ctx, claimTemplate, metav1.CreateOptions{})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func(ctx context.Context) {
			err := kubeClient.ResourceV1().ResourceClaimTemplates(namespace).Delete(ctx, claimTemplateName, metav1.DeleteOptions{})
			Expect(err).NotTo(HaveOccurred())
		})

		By("creating a Pod that claims the RDMA-capable host device")
		pod := &v1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      podName,
				Namespace: namespace,
				Annotations: map[string]string{
					"required-plugins.noderesource.dev/pod": `["devicenetwork"]`,
				},
			},
			Spec: v1.PodSpec{
				NodeSelector: map[string]string{"kubernetes.io/hostname": hostDeviceNodeName},
				Tolerations: []v1.Toleration{
					{Operator: v1.TolerationOpExists, Effect: v1.TaintEffectNoSchedule},
					{Operator: v1.TolerationOpExists, Effect: v1.TaintEffectNoExecute},
				},
				Containers: []v1.Container{
					{
						Name:            containerName,
						Image:           "alpine:latest",
						ImagePullPolicy: v1.PullIfNotPresent,
						Command:         []string{"sleep", "infinity"},
					},
				},
				ResourceClaims: []v1.PodResourceClaim{
					{
						Name:                      "host-device",
						ResourceClaimTemplateName: &[]string{claimTemplateName}[0],
					},
				},
			},
		}

		_, err = kubeClient.CoreV1().Pods(namespace).Create(ctx, pod, metav1.CreateOptions{})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func(ctx context.Context) {
			err := kubeClient.CoreV1().Pods(namespace).Delete(ctx, podName, metav1.DeleteOptions{})
			if !apierrors.IsNotFound(err) {
				Expect(err).NotTo(HaveOccurred())
			}
		})

		By("waiting for the Pod to be Running")
		Eventually(func(g Gomega) {
			p, err := kubeClient.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(p.Status.Phase).To(Equal(v1.PodRunning), "pod phase is %s", p.Status.Phase)
		}).WithTimeout(2 * time.Minute).WithPolling(2 * time.Second).Should(Succeed())

		By("reading the claimed interface name from the ResourceClaim status")
		var ifName string
		Eventually(func(g Gomega) {
			p, err := kubeClient.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(p.Status.ResourceClaimStatuses).NotTo(BeEmpty())

			rcName := p.Status.ResourceClaimStatuses[0].ResourceClaimName
			g.Expect(rcName).NotTo(BeNil(), "pod has no generated ResourceClaim name")

			claim, err := kubeClient.ResourceV1().ResourceClaims(namespace).Get(ctx, *rcName, metav1.GetOptions{})
			g.Expect(err).NotTo(HaveOccurred())

			var deviceStatus *resourcev1.AllocatedDeviceStatus
			for i := range claim.Status.Devices {
				if claim.Status.Devices[i].Driver == driverName {
					deviceStatus = &claim.Status.Devices[i]
					break
				}
			}
			g.Expect(deviceStatus).NotTo(BeNil(), "no device status for driver %s", driverName)
			g.Expect(deviceStatus.NetworkData).NotTo(BeNil())
			g.Expect(deviceStatus.NetworkData.InterfaceName).NotTo(BeEmpty())

			ifName = deviceStatus.NetworkData.InterfaceName
		}).WithTimeout(time.Minute).WithPolling(2 * time.Second).Should(Succeed())

		By(fmt.Sprintf("confirming the interface %q was moved into the Pod", ifName))
		Eventually(func(g Gomega) {
			stdout, stderr, err := execInPod(ctx, namespace, podName, containerName,
				[]string{"cat", fmt.Sprintf("/sys/class/net/%s/ifindex", ifName)})
			g.Expect(err).NotTo(HaveOccurred(), "exec failed, stderr: %s", stderr)
			g.Expect(strings.TrimSpace(stdout)).NotTo(BeEmpty(), "interface %s has no ifindex in the pod", ifName)
		}).WithTimeout(time.Minute).WithPolling(2 * time.Second).Should(Succeed())

		By(fmt.Sprintf("confirming an RDMA device is bound to the interface %q inside the Pod", ifName))
		// An RDMA device is bound to the interface when one of its port GID
		// backlinks (gid_attrs/ndevs/*) names that netdev. Because the netdev only
		// exists inside the Pod, a matching backlink proves the RDMA device is the
		// one the Pod can use over that interface.
		Eventually(func(g Gomega) {
			stdout, stderr, err := execInPod(ctx, namespace, podName, containerName,
				[]string{"sh", "-c", fmt.Sprintf(
					`for f in /sys/class/infiniband/*/ports/*/gid_attrs/ndevs/*; do if [ "$(cat "$f" 2>/dev/null)" = %q ]; then echo "$f"; fi; done`,
					ifName)})
			g.Expect(err).NotTo(HaveOccurred(), "exec failed, stderr: %s", stderr)
			g.Expect(strings.TrimSpace(stdout)).NotTo(BeEmpty(),
				"no RDMA device bound to interface %s inside the pod", ifName)
		}).WithTimeout(time.Minute).WithPolling(2 * time.Second).Should(Succeed())

		By("confirming the host device stays published while claimed")
		// A device moved into a Pod is retained in the ResourceSlice: it is only
		// removed when it is removed from the machine itself.
		Consistently(func(g Gomega) {
			devices := getDevicesForNetwork(ctx, g, networkName)
			g.Expect(devices).To(HaveLen(1), "interface %s should stay published while moved into the Pod", ifName)
		}).WithTimeout(15 * time.Second).WithPolling(2 * time.Second).Should(Succeed())

		By("deleting the Pod")
		err = kubeClient.CoreV1().Pods(namespace).Delete(ctx, podName, metav1.DeleteOptions{})
		Expect(err).NotTo(HaveOccurred())
		Eventually(func(g Gomega) {
			_, err := kubeClient.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
			g.Expect(apierrors.IsNotFound(err)).To(BeTrue(), "pod still exists")
		}).WithTimeout(time.Minute).WithPolling(2 * time.Second).Should(Succeed())

		By("verifying the device is still published as RDMA-capable after Pod deletion")
		// The device keeps matching the rdmaCapable selector only if it comes back
		// to the host with its RDMA device on release.
		Eventually(func(g Gomega) {
			devices := getDevicesForNetwork(ctx, g, networkName)
			g.Expect(devices).To(HaveLen(1), "RDMA-capable device should still be published after Pod deletion")
		}).WithTimeout(time.Minute).WithPolling(2 * time.Second).Should(Succeed())
	})
})
