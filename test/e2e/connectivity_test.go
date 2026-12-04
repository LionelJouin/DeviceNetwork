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
)

// The two interfaces of the node are on the same Ethernet segment.
var _ = Describe("Connectivity", Label("connectivity"), func() {
	const cidr = "10.130.0.0/16"

	f := framework.New("connectivity")

	It("connects a Pod with a host device to a Pod with a macvlan on another interface", Label("connectivity-hostdevice-macvlan"), func(ctx context.Context) {
		hostDevice := f.CreateDeviceNetwork(ctx, framework.WithAddresses(
			framework.HostDeviceNetwork(hostDeviceNodeName, framework.InterfaceNamed(hostDeviceInterfaceName)), cidr))

		macvlan := framework.WithAddresses(
			framework.MacvlanNetwork(macvlanNodeName, framework.InterfaceNamed(macvlanInterfaceName)), cidr)
		macvlan.Name = f.Namespace + "-macvlan"
		macvlan = f.CreateDeviceNetwork(ctx, macvlan)

		first := f.RunPod(ctx, framework.Pod(hostDeviceNodeName), framework.ClaimTemplate(hostDevice))

		second := framework.Pod(macvlanNodeName)
		second.Name = "second"
		second = f.RunPod(ctx, second, framework.ClaimTemplate(macvlan))

		By("checking each Pod reaches the other")
		Eventually(f.Ping).WithContext(ctx).WithArguments(first, f.ClaimStatus(ctx, second).IPs[0]).Should(Succeed())
		Eventually(f.Ping).WithContext(ctx).WithArguments(second, f.ClaimStatus(ctx, first).IPs[0]).Should(Succeed())
	})
})
