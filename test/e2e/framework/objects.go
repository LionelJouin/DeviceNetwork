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
	"fmt"

	"github.com/lioneljouin/devicenetwork/apis/v1alpha1"
	v1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	multinetworkv1alpha1 "sigs.k8s.io/multi-network-api/apis/v1alpha1"
)

const (
	// DriverName is the name of the DRA driver.
	DriverName = "devicenetwork.io"
	// DeviceClassName is the DeviceClass installed with the driver.
	DeviceClassName = "devicenetwork"

	// HostDeviceConfiguration is the name of the device configuration of the
	// networks built by HostDeviceNetwork.
	HostDeviceConfiguration = "host-device"
	// MacvlanConfiguration is the name of the device configuration of the
	// networks built by MacvlanNetwork.
	MacvlanConfiguration = "macvlan"

	// ContainerName is the name of the container of the pods built by Pod.
	ContainerName = "test"

	// testImage is the container image of the pods built by Pod.
	// renovate: datasource=docker depName=alpine
	testImage = "alpine:3.25.0"

	deviceSelectorName = "target"
)

// InterfaceNamed returns the device selector expression that matches the host
// interface with the given name.
func InterfaceNamed(name string) string {
	return fmt.Sprintf("interfaceName == %q", name)
}

// HostDeviceNetwork returns a DeviceNetwork that offers, as host devices, the
// interfaces of the node matched by the selector expression. A spec changes
// the returned object to build its own case.
func HostDeviceNetwork(node, selector string) *v1alpha1.DeviceNetwork {
	return deviceNetwork(node, selector, HostDeviceConfiguration, v1alpha1.DeviceTypeHostDevice)
}

// MacvlanNetwork returns a DeviceNetwork that offers macvlans on the interfaces
// of the node matched by the selector expression. A spec changes the returned
// object to build its own case.
func MacvlanNetwork(node, selector string) *v1alpha1.DeviceNetwork {
	return deviceNetwork(node, selector, MacvlanConfiguration, v1alpha1.DeviceTypeMacvlan)
}

// WithAddresses gives the interfaces of the DeviceNetwork addresses from cidr
// and returns the DeviceNetwork.
func WithAddresses(network *v1alpha1.DeviceNetwork, cidr string) *v1alpha1.DeviceNetwork {
	network.Spec.NetworkInterfaceConfiguration.IPAM = append(network.Spec.NetworkInterfaceConfiguration.IPAM, &v1alpha1.IPAM{
		Provider: v1alpha1.IPAMProviderRandom,
		Random:   &v1alpha1.RandomIPAM{CIDR: cidr},
	})

	return network
}

func deviceNetwork(node, selector, configuration string, deviceType v1alpha1.DeviceType) *v1alpha1.DeviceNetwork {
	return &v1alpha1.DeviceNetwork{
		Spec: v1alpha1.DeviceNetworkSpec{
			DeviceSelectors: []v1alpha1.DeviceSelector{
				{
					Name: deviceSelectorName,
					NodeSelector: &v1.NodeSelector{
						NodeSelectorTerms: []v1.NodeSelectorTerm{
							{
								MatchExpressions: []v1.NodeSelectorRequirement{
									{
										Key:      v1.LabelHostname,
										Operator: v1.NodeSelectorOpIn,
										Values:   []string{node},
									},
								},
							},
						},
					},
					Selectors: []v1alpha1.Selector{
						{CEL: &v1alpha1.CELDeviceSelector{Expression: selector}},
					},
				},
			},
			DeviceConfigurations: []v1alpha1.DeviceConfiguration{
				{
					Name:            configuration,
					DeviceType:      &deviceType,
					DeviceSelectors: []string{deviceSelectorName},
				},
			},
		},
	}
}

// ClaimTemplate returns a ResourceClaimTemplate that requests one device of
// the first device configuration of a created DeviceNetwork.
func ClaimTemplate(network *v1alpha1.DeviceNetwork) *resourcev1.ResourceClaimTemplate {
	configuration := network.Spec.DeviceConfigurations[0].Name

	return &resourcev1.ResourceClaimTemplate{
		ObjectMeta: metav1.ObjectMeta{Name: configuration},
		Spec: resourcev1.ResourceClaimTemplateSpec{
			Spec: resourcev1.ResourceClaimSpec{
				Devices: resourcev1.DeviceClaim{
					Requests: []resourcev1.DeviceRequest{
						{
							Name: configuration,
							Exactly: &resourcev1.ExactDeviceRequest{
								DeviceClassName: DeviceClassName,
								AllocationMode:  resourcev1.DeviceAllocationModeExactCount,
								Count:           1,
								Selectors: []resourcev1.DeviceSelector{
									{
										CEL: &resourcev1.CELDeviceSelector{
											Expression: fmt.Sprintf(
												`device.attributes[%q].podNetwork == %q && device.attributes[%q].deviceConfiguration == %q`,
												multinetworkv1alpha1.StandardDeviceAttributePrefix,
												network.Name,
												DriverName,
												configuration,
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
}

// Pod returns a pod that sleeps on the given node. CreatePod names it and
// adds its claims.
func Pod(node string) *v1.Pod {
	return &v1.Pod{
		Spec: v1.PodSpec{
			NodeSelector: map[string]string{v1.LabelHostname: node},
			Tolerations: []v1.Toleration{
				{Operator: v1.TolerationOpExists, Effect: v1.TaintEffectNoSchedule},
				{Operator: v1.TolerationOpExists, Effect: v1.TaintEffectNoExecute},
			},
			// The container ignores SIGTERM: without this, each deletion
			// waits for the default 30 seconds.
			TerminationGracePeriodSeconds: new(int64(1)),
			// The container sees the process of the sandbox, which lets
			// RecreateSandbox stop it.
			ShareProcessNamespace: new(true),
			Containers: []v1.Container{
				{
					Name:            ContainerName,
					Image:           testImage,
					ImagePullPolicy: v1.PullIfNotPresent,
					Command:         []string{"sleep", "infinity"},
				},
			},
		},
	}
}
