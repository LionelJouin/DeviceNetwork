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

	"github.com/lioneljouin/devicenetwork/apis/v1alpha1"
	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
	v1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// CreateDeviceNetwork creates the DeviceNetwork and returns it as created. A
// network without a name is named after the namespace of the spec, followed
// from the second one of the spec by its number. The framework deletes it
// after the spec.
func (f *Framework) CreateDeviceNetwork(ctx context.Context, network *v1alpha1.DeviceNetwork) *v1alpha1.DeviceNetwork {
	if network.Name == "" {
		network.Name = numbered(f.Namespace, len(f.deviceNetworks)+1)
	}

	ginkgo.By(fmt.Sprintf("creating DeviceNetwork %s", network.Name))

	created, err := f.DeviceNetworkClient.DevicenetworkV1alpha1().DeviceNetworks().Create(ctx, network, metav1.CreateOptions{})
	gomega.Expect(err).NotTo(gomega.HaveOccurred())

	f.deviceNetworks = append(f.deviceNetworks, created.Name)

	return created
}

// DeleteDeviceNetwork deletes the DeviceNetwork.
func (f *Framework) DeleteDeviceNetwork(ctx context.Context, network *v1alpha1.DeviceNetwork) {
	ginkgo.By(fmt.Sprintf("deleting DeviceNetwork %s", network.Name))

	err := f.DeviceNetworkClient.DevicenetworkV1alpha1().DeviceNetworks().Delete(ctx, network.Name, metav1.DeleteOptions{})
	gomega.Expect(err).NotTo(gomega.HaveOccurred())
}

// PublishedDevices returns the devices the driver publishes for the
// DeviceNetwork, over all nodes.
func (f *Framework) PublishedDevices(ctx context.Context, network *v1alpha1.DeviceNetwork) ([]resourcev1.Device, error) {
	slices, err := f.KubeClient.ResourceV1().ResourceSlices().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to list ResourceSlices: %w", err)
	}

	devices := []resourcev1.Device{}

	for _, slice := range slices.Items {
		if slice.Spec.Driver != DriverName {
			continue
		}

		for _, device := range slice.Spec.Devices {
			attribute, ok := device.Attributes[resourcev1.QualifiedName(v1alpha1.NetworkInterfaceAttributePodNetwork)]
			if ok && attribute.StringValue != nil && *attribute.StringValue == network.Name {
				devices = append(devices, device)
			}
		}
	}

	return devices, nil
}

// ResourceClaims returns the ResourceClaims of the namespace of the spec.
func (f *Framework) ResourceClaims(ctx context.Context) ([]resourcev1.ResourceClaim, error) {
	claims, err := f.KubeClient.ResourceV1().ResourceClaims(f.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to list ResourceClaims: %w", err)
	}

	return claims.Items, nil
}

// ClaimStatus waits for the driver to report the network data of the device
// allocated to the first claim of the pod, and returns it.
func (f *Framework) ClaimStatus(ctx context.Context, pod *v1.Pod) *resourcev1.NetworkDeviceData {
	var data *resourcev1.NetworkDeviceData

	gomega.Eventually(ctx, func(g gomega.Gomega) {
		current, err := f.KubeClient.CoreV1().Pods(pod.Namespace).Get(ctx, pod.Name, metav1.GetOptions{})
		g.Expect(err).NotTo(gomega.HaveOccurred())
		g.Expect(current.Status.ResourceClaimStatuses).NotTo(gomega.BeEmpty(), "pod has no claim")

		name := current.Status.ResourceClaimStatuses[0].ResourceClaimName
		g.Expect(name).NotTo(gomega.BeNil(), "pod has no generated ResourceClaim")

		claim, err := f.KubeClient.ResourceV1().ResourceClaims(pod.Namespace).Get(ctx, *name, metav1.GetOptions{})
		g.Expect(err).NotTo(gomega.HaveOccurred())

		data = nil

		for _, device := range claim.Status.Devices {
			if device.Driver == DriverName {
				data = device.NetworkData
			}
		}

		g.Expect(data).NotTo(gomega.BeNil(), "ResourceClaim %s has no network data from driver %s", *name, DriverName)
	}).Should(gomega.Succeed())

	return data
}

// numbered returns the name of the first object of a spec, followed from the
// second one by its number.
func numbered(name string, number int) string {
	if number == 1 {
		return name
	}

	return fmt.Sprintf("%s-%d", name, number)
}
