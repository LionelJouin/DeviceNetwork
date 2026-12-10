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

	"github.com/lioneljouin/devicenetwork/apis/v1alpha1"
	"github.com/lioneljouin/devicenetwork/test/e2e/framework"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	v1 "k8s.io/api/core/v1"
)

// The driver can restart at any time: Pods keep their interfaces, and what
// was asked while it was away is done when it is back. These specs stop the
// driver of the whole cluster.
var _ = Describe("Driver restart", Label("resilience"), Serial, func() {
	f := framework.New("resilience")

	hostDeviceNetwork := func() *v1alpha1.DeviceNetwork {
		return framework.HostDeviceNetwork(hostDeviceNodeName, framework.InterfaceNamed(hostDeviceInterfaceName))
	}
	macvlanNetwork := func() *v1alpha1.DeviceNetwork {
		return framework.MacvlanNetwork(macvlanNodeName, framework.InterfaceNamed(macvlanInterfaceName))
	}

	// keepsInterface checks a running Pod keeps its interface over a restart
	// of the driver, and that its deletion afterwards releases the claim.
	keepsInterface := func(ctx context.Context, network *v1alpha1.DeviceNetwork, node string) {
		network = f.CreateDeviceNetwork(ctx, network)
		pod := f.RunPod(ctx, framework.Pod(node), framework.ClaimTemplate(network))
		interfaceName := f.ClaimStatus(ctx, pod).InterfaceName

		f.RestartAgent(ctx)

		By("checking the interface is still inside the Pod")
		Expect(f.Interfaces(ctx, pod)).To(HaveKey(interfaceName))

		By("checking the device is still published")
		Eventually(f.PublishedDevices).WithContext(ctx).WithArguments(network).Should(HaveLen(1))

		f.DeletePod(ctx, pod)

		By("checking the claim is deleted")
		Eventually(f.ResourceClaims).WithContext(ctx).Should(BeEmpty())
	}

	// attachesAfterStart checks a Pod created while the driver is stopped
	// starts with its interface once the driver is back.
	attachesAfterStart := func(ctx context.Context, network *v1alpha1.DeviceNetwork, node string) {
		network = f.CreateDeviceNetwork(ctx, network)

		By("checking the device is published")
		Eventually(f.PublishedDevices).WithContext(ctx).WithArguments(network).Should(HaveLen(1))

		f.StopAgent(ctx)

		pod := f.CreatePod(ctx, framework.Pod(node), framework.ClaimTemplate(network))

		By("checking the Pod does not start without the driver")
		Consistently(f.PodPhase).WithContext(ctx).WithArguments(pod).Should(Equal(v1.PodPending))

		f.StartAgent(ctx)
		pod = f.WaitRunning(ctx, pod)

		By("checking the interface is inside the Pod")
		Eventually(f.Interfaces).WithContext(ctx).WithArguments(pod).Should(HaveKey(f.ClaimStatus(ctx, pod).InterfaceName))
	}

	// recoversInterface checks a Pod whose sandbox is created again after a
	// restart of the driver gets its interface again: the kubelet does not
	// ask the driver to prepare the claim a second time.
	recoversInterface := func(ctx context.Context, network *v1alpha1.DeviceNetwork, node string) {
		network = f.CreateDeviceNetwork(ctx, network)
		pod := f.RunPod(ctx, framework.Pod(node), framework.ClaimTemplate(network))
		status := f.ClaimStatus(ctx, pod)

		f.RestartAgent(ctx)
		f.RecreateSandbox(ctx, pod)

		By("checking the interface is inside the Pod again, up, with what the claim reports")
		Eventually(f.Interfaces).WithContext(ctx).WithArguments(pod).Should(framework.HaveInterface(status))
	}

	It("keeps the host device of a running Pod and releases it afterwards", Label("resilience-restart-hostdevice"), func(ctx context.Context) {
		keepsInterface(ctx, hostDeviceNetwork(), hostDeviceNodeName)

		By("checking the interface is back on the node")
		Eventually(f.HostInterfaces).WithContext(ctx).WithArguments(hostDeviceNodeName).Should(HaveKey(hostDeviceInterfaceName))
	})

	It("keeps the macvlan of a running Pod and releases it afterwards", Label("resilience-restart-macvlan"), func(ctx context.Context) {
		keepsInterface(ctx, macvlanNetwork(), macvlanNodeName)
	})

	It("gives back its host device to a Pod whose sandbox is created again", Label("resilience-sandbox-hostdevice"), func(ctx context.Context) {
		recoversInterface(ctx, hostDeviceNetwork(), hostDeviceNodeName)
	})

	It("gives back its macvlan to a Pod whose sandbox is created again", Label("resilience-sandbox-macvlan"), func(ctx context.Context) {
		recoversInterface(ctx, macvlanNetwork(), macvlanNodeName)
	})

	It("attaches a host device to a Pod created while the driver was stopped", Label("resilience-stopped-hostdevice"), func(ctx context.Context) {
		attachesAfterStart(ctx, hostDeviceNetwork(), hostDeviceNodeName)
	})

	It("attaches a macvlan to a Pod created while the driver was stopped", Label("resilience-stopped-macvlan"), func(ctx context.Context) {
		attachesAfterStart(ctx, macvlanNetwork(), macvlanNodeName)
	})
})
