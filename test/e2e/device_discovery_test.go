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
	resourcev1 "k8s.io/api/resource/v1"
)

var _ = Describe("DeviceNetwork", Label("devicenetwork"), func() {
	f := framework.New("devicenetwork")

	// publishesOnly checks the network publishes the interface and no other,
	// then nothing once the network is deleted.
	publishesOnly := func(ctx context.Context, network *v1alpha1.DeviceNetwork, interfaceName string) {
		network = f.CreateDeviceNetwork(ctx, network)

		By("checking only the selected interface is published, with its attributes")
		Eventually(f.PublishedDevices).WithContext(ctx).WithArguments(network).Should(ConsistOf(
			HaveField("Attributes", SatisfyAll(
				HaveKeyWithValue(
					resourcev1.QualifiedName(v1alpha1.NetworkInterfaceAttributeHostDeviceName),
					HaveField("StringValue", HaveValue(Equal(interfaceName))),
				),
				HaveKey(resourcev1.QualifiedName(v1alpha1.NetworkInterfaceAttributePodNetworkKind)),
				HaveKey(resourcev1.QualifiedName(v1alpha1.NetworkInterfaceAttributeDeviceConfiguration)),
			)),
		))

		f.DeleteDeviceNetwork(ctx, network)

		By("checking the device is no longer published")
		Eventually(f.PublishedDevices).WithContext(ctx).WithArguments(network).Should(BeEmpty())
	}

	It("publishes only the selected interface for macvlans", Label("devicenetwork-publish-macvlan"), func(ctx context.Context) {
		publishesOnly(ctx, framework.MacvlanNetwork(
			macvlanNodeName, framework.InterfaceNamed(macvlanInterfaceName)), macvlanInterfaceName)
	})

	It("publishes an interface whose name is not a valid device name", Label("devicenetwork-publish-unusual-name"), func(ctx context.Context) {
		publishesOnly(ctx, framework.MacvlanNetwork(
			macvlanNodeName, framework.InterfaceNamed(unusualInterfaceName)), unusualInterfaceName)
	})

	It("publishes only the selected interface as a host device", Label("devicenetwork-publish-hostdevice"), func(ctx context.Context) {
		publishesOnly(ctx, framework.HostDeviceNetwork(
			hostDeviceNodeName, framework.InterfaceNamed(hostDeviceInterfaceName)), hostDeviceInterfaceName)
	})
})
