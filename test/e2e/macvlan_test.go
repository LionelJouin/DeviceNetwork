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
	"net"

	"github.com/lioneljouin/devicenetwork/test/e2e/framework"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Macvlan", Label("macvlan"), func() {
	const cidr = "10.100.0.0/24"

	f := framework.New("macvlan")

	It("configures a macvlan interface inside a Pod that claims the device", Label("macvlan-attach"), func(ctx context.Context) {
		network := f.CreateDeviceNetwork(ctx, framework.WithAddresses(
			framework.MacvlanNetwork(macvlanNodeName, framework.InterfaceNamed(macvlanInterfaceName)), cidr))

		By("checking the parent interface is published")
		Eventually(f.PublishedDevices).WithContext(ctx).WithArguments(network).Should(HaveLen(1))

		pod := f.RunPod(ctx, framework.Pod(macvlanNodeName), framework.ClaimTemplate(network))

		By("checking the claim reports an address of the network")
		status := f.ClaimStatus(ctx, pod)
		Expect(status.IPs).NotTo(BeEmpty())

		ip, _, err := net.ParseCIDR(status.IPs[0])
		Expect(err).NotTo(HaveOccurred())

		_, subnet, err := net.ParseCIDR(cidr)
		Expect(err).NotTo(HaveOccurred())
		Expect(subnet.Contains(ip)).To(BeTrue(), "allocated IP %s is not in %s", ip, cidr)

		By("checking the macvlan interface is inside the Pod, up, with the addresses the claim reports")
		Eventually(f.Interfaces).WithContext(ctx).WithArguments(pod).Should(framework.HaveInterface(status))

		f.DeletePod(ctx, pod)

		By("checking the claim is deleted")
		Eventually(f.ResourceClaims).WithContext(ctx).Should(BeEmpty())

		// A macvlan does not consume its parent, which stays available.
		By("checking the parent interface is still published")
		Eventually(f.PublishedDevices).WithContext(ctx).WithArguments(network).Should(HaveLen(1))
	})

	It("leaves no interface on the node, and the parent for another Pod", Label("macvlan-release"), func(ctx context.Context) {
		network := f.CreateDeviceNetwork(ctx, framework.WithAddresses(
			framework.MacvlanNetwork(macvlanNodeName, framework.InterfaceNamed(macvlanInterfaceName)), cidr))
		claim := framework.ClaimTemplate(network)

		before, err := f.HostInterfaces(ctx, macvlanNodeName)
		Expect(err).NotTo(HaveOccurred())

		pod := f.RunPod(ctx, framework.Pod(macvlanNodeName), claim)
		f.DeletePod(ctx, pod)

		By("checking the node has the interfaces it had before the Pod")
		Eventually(f.HostInterfaces).WithContext(ctx).WithArguments(macvlanNodeName).Should(HaveLen(len(before)))
		Expect(f.HostInterfaces(ctx, macvlanNodeName)).To(HaveKey(macvlanInterfaceName))

		second := framework.Pod(macvlanNodeName)
		second.Name = "second"
		second = f.RunPod(ctx, second, claim)

		By("checking the macvlan interface is inside the second Pod")
		Eventually(f.Interfaces).WithContext(ctx).WithArguments(second).Should(HaveKey(f.ClaimStatus(ctx, second).InterfaceName))
	})

	It("connects two Pods with a macvlan on the same interface", Label("macvlan-connectivity"), func(ctx context.Context) {
		// The addresses are random: the range is large for the two Pods not
		// to get the same one.
		network := f.CreateDeviceNetwork(ctx, framework.WithAddresses(
			framework.MacvlanNetwork(macvlanNodeName, framework.InterfaceNamed(macvlanInterfaceName)), "10.110.0.0/16"))
		claim := framework.ClaimTemplate(network)

		first := f.RunPod(ctx, framework.Pod(macvlanNodeName), claim)

		second := framework.Pod(macvlanNodeName)
		second.Name = "second"
		second = f.RunPod(ctx, second, claim)

		By("checking each Pod reaches the other")
		Eventually(f.Ping).WithContext(ctx).WithArguments(first, f.ClaimStatus(ctx, second).IPs[0]).Should(Succeed())
		Eventually(f.Ping).WithContext(ctx).WithArguments(second, f.ClaimStatus(ctx, first).IPs[0]).Should(Succeed())
	})
})
