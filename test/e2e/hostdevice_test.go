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

	"github.com/lioneljouin/devicenetwork/test/e2e/framework"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	v1 "k8s.io/api/core/v1"
)

var _ = Describe("HostDevice", Label("hostdevice"), func() {
	f := framework.New("hostdevice")

	It("moves a host interface into a Pod that claims the device", Label("hostdevice-attach"), func(ctx context.Context) {
		network := f.CreateDeviceNetwork(ctx, framework.WithAddresses(
			framework.HostDeviceNetwork(hostDeviceNodeName, framework.InterfaceNamed(hostDeviceInterfaceName)), "10.120.0.0/24"))

		By("checking the interface is published")
		Eventually(f.PublishedDevices).WithContext(ctx).WithArguments(network).Should(HaveLen(1))

		pod := f.RunPod(ctx, framework.Pod(hostDeviceNodeName), framework.ClaimTemplate(network))

		By("checking the claim reports the interface under its host name, with an address and its hardware address")
		status := f.ClaimStatus(ctx, pod)
		Expect(status.InterfaceName).To(Equal(hostDeviceInterfaceName))
		Expect(status.IPs).To(HaveLen(1))
		Expect(status.HardwareAddress).NotTo(BeEmpty())

		By("checking the interface is inside the Pod, up, with the addresses the claim reports")
		Eventually(f.Interfaces).WithContext(ctx).WithArguments(pod).Should(framework.HaveInterface(status))

		f.DeletePod(ctx, pod)

		By("checking the claim is deleted")
		Eventually(f.ResourceClaims).WithContext(ctx).Should(BeEmpty())

		By("checking the interface is still published")
		Eventually(f.PublishedDevices).WithContext(ctx).WithArguments(network).Should(HaveLen(1))
	})

	It("keeps a second Pod pending while the device is claimed", Label("hostdevice-exclusive"), func(ctx context.Context) {
		network := f.CreateDeviceNetwork(ctx, framework.HostDeviceNetwork(
			hostDeviceNodeName, framework.InterfaceNamed(hostDeviceInterfaceName)))
		claim := framework.ClaimTemplate(network)

		f.RunPod(ctx, framework.Pod(hostDeviceNodeName), claim)

		second := framework.Pod(hostDeviceNodeName)
		second.Name = "second"
		second = f.CreatePod(ctx, second, claim)

		By("checking the second Pod stays pending")
		Consistently(f.PodPhase).WithContext(ctx).WithArguments(second).Should(Equal(v1.PodPending))
	})

	It("gives the interface back to the node, for another Pod to claim", Label("hostdevice-release"), func(ctx context.Context) {
		network := f.CreateDeviceNetwork(ctx, framework.HostDeviceNetwork(
			hostDeviceNodeName, framework.InterfaceNamed(hostDeviceInterfaceName)))
		claim := framework.ClaimTemplate(network)

		By("checking the interface is on the node")
		Expect(f.HostInterfaces(ctx, hostDeviceNodeName)).To(HaveKey(hostDeviceInterfaceName))

		pod := f.RunPod(ctx, framework.Pod(hostDeviceNodeName), claim)

		By("checking the interface left the node")
		Eventually(f.HostInterfaces).WithContext(ctx).WithArguments(hostDeviceNodeName).ShouldNot(HaveKey(hostDeviceInterfaceName))

		f.DeletePod(ctx, pod)

		By("checking the interface is back on the node under its name")
		Eventually(f.HostInterfaces).WithContext(ctx).WithArguments(hostDeviceNodeName).Should(HaveKey(hostDeviceInterfaceName))

		second := framework.Pod(hostDeviceNodeName)
		second.Name = "second"
		second = f.RunPod(ctx, second, claim)

		By("checking the interface is inside the second Pod")
		Eventually(f.Interfaces).WithContext(ctx).WithArguments(second).Should(HaveKey(hostDeviceInterfaceName))
	})
})
