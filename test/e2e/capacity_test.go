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

// One interface cannot be both moved into a Pod and the parent of macvlans.
var _ = Describe("Shared parent", Label("capacity"), func() {
	const cidr = "10.102.0.0/24"

	f := framework.New("capacity")

	It("keeps a host device claim pending while the interface carries a macvlan", Label("capacity-macvlan-first"), func(ctx context.Context) {
		macvlan := f.CreateDeviceNetwork(ctx, framework.WithAddresses(
			framework.MacvlanNetwork(macvlanNodeName, framework.InterfaceNamed(macvlanInterfaceName)), cidr))

		hostDevice := framework.HostDeviceNetwork(macvlanNodeName, framework.InterfaceNamed(macvlanInterfaceName))
		hostDevice.Name = f.Namespace + "-host-device"
		hostDevice = f.CreateDeviceNetwork(ctx, hostDevice)

		f.RunPod(ctx, framework.Pod(macvlanNodeName), framework.ClaimTemplate(macvlan))

		second := framework.Pod(macvlanNodeName)
		second.Name = "second"
		second = f.CreatePod(ctx, second, framework.ClaimTemplate(hostDevice))

		By("checking the Pod claiming the host device stays pending")
		Consistently(f.PodPhase).WithContext(ctx).WithArguments(second).Should(Equal(v1.PodPending))
	})

	It("keeps a macvlan claim pending while the interface is claimed as a host device", Label("capacity-hostdevice-first"), func(ctx context.Context) {
		hostDevice := f.CreateDeviceNetwork(ctx, framework.HostDeviceNetwork(
			macvlanNodeName, framework.InterfaceNamed(macvlanInterfaceName)))

		macvlan := framework.WithAddresses(
			framework.MacvlanNetwork(macvlanNodeName, framework.InterfaceNamed(macvlanInterfaceName)), cidr)
		macvlan.Name = f.Namespace + "-macvlan"
		macvlan = f.CreateDeviceNetwork(ctx, macvlan)

		f.RunPod(ctx, framework.Pod(macvlanNodeName), framework.ClaimTemplate(hostDevice))

		second := framework.Pod(macvlanNodeName)
		second.Name = "second"
		second = f.CreatePod(ctx, second, framework.ClaimTemplate(macvlan))

		By("checking the Pod claiming the macvlan stays pending")
		Consistently(f.PodPhase).WithContext(ctx).WithArguments(second).Should(Equal(v1.PodPending))
	})
})
