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

package devicenetwork

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/lioneljouin/devicenetwork/apis/v1alpha1"
	deviceNetworkListers "github.com/lioneljouin/devicenetwork/pkg/client/listers/apis/v1alpha1"
	"github.com/lioneljouin/devicenetwork/pkg/configurators"
	"github.com/lioneljouin/devicenetwork/pkg/host"
	"github.com/lioneljouin/devicenetwork/pkg/names"
	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/labels"
	corev1listers "k8s.io/client-go/listers/core/v1"
	schedulingcorev1 "k8s.io/component-helpers/scheduling/corev1"
	"k8s.io/dynamic-resource-allocation/resourceslice"
	"k8s.io/klog/v2"
	"k8s.io/utils/set"
)

// PublishResources is a function type to advertise resources.
type PublishResources func(context.Context, resourceslice.DriverResources) error

// Reconciler publishes the devices of the node selected by the
// DeviceNetworks.
type Reconciler struct {
	nodeName string

	podNetworkKind string

	deviceCache *host.DeviceCache

	nodeLister corev1listers.NodeLister

	deviceNetworkLister deviceNetworkListers.DeviceNetworkLister

	publishResourcesFunc PublishResources

	deviceConfigurators map[v1alpha1.DeviceType]configurators.Configurator
}

// NewReconciler creates a Reconciler for the node.
func NewReconciler(
	nodeName string,
	podNetworkKind string,
	nodeLister corev1listers.NodeLister,
	deviceNetworkLister deviceNetworkListers.DeviceNetworkLister,
	publishResourcesFunc PublishResources,
	deviceCache *host.DeviceCache,
	deviceConfigurators map[v1alpha1.DeviceType]configurators.Configurator,
) (*Reconciler, error) {
	dnr := &Reconciler{
		nodeName:             nodeName,
		podNetworkKind:       podNetworkKind,
		nodeLister:           nodeLister,
		deviceNetworkLister:  deviceNetworkLister,
		publishResourcesFunc: publishResourcesFunc,
		deviceCache:          deviceCache,
		deviceConfigurators:  deviceConfigurators,
	}

	return dnr, nil
}

// Reconcile computes the devices to expose from all DeviceNetworks and the
// host devices of the node, and publishes them.
func (dnr *Reconciler) Reconcile(ctx context.Context) error {
	node, err := dnr.nodeLister.Get(dnr.nodeName)
	if err != nil {
		return fmt.Errorf("failed to get node %s: %w", dnr.nodeName, err)
	}

	deviceNetworks, err := dnr.deviceNetworkLister.List(labels.ValidatedSetSelector{})
	if err != nil {
		return fmt.Errorf("failed to list DeviceNetworks: %w", err)
	}

	driverResources := dnr.getResources(ctx, deviceNetworks, node, dnr.deviceConfigurators)

	if dnr.publishResourcesFunc != nil {
		err = dnr.publishResourcesFunc(ctx, driverResources)
		if err != nil {
			return fmt.Errorf("failed to publish resources: %w", err)
		}
	}

	klog.FromContext(ctx).Info("Reconciled DeviceNetworks", "node", dnr.nodeName, "deviceNetworks", deviceNetworks, "resources", driverResources)

	return nil
}

func (dnr *Reconciler) getResources(
	ctx context.Context,
	deviceNetworks []*v1alpha1.DeviceNetwork,
	currentNode *corev1.Node,
	deviceConfigurators map[v1alpha1.DeviceType]configurators.Configurator,
) resourceslice.DriverResources {
	resourceDevices := []resourcev1.Device{}
	counterSetNames := set.New[string]()

	// The devices are published in the same order every time: the
	// DeviceNetworks by name, their device configurations in the order of
	// the spec and the host devices by name.
	deviceNetworks = slices.SortedFunc(slices.Values(deviceNetworks), func(a, b *v1alpha1.DeviceNetwork) int {
		return strings.Compare(a.Name, b.Name)
	})

	for _, deviceNetwork := range deviceNetworks {
		deviceForSelector := map[string][]*host.Device{}

		for _, deviceSelector := range deviceNetwork.Spec.DeviceSelectors {
			if deviceSelector.NodeSelector != nil {
				applyToNode, err := schedulingcorev1.MatchNodeSelectorTerms(currentNode, deviceSelector.NodeSelector)
				if err != nil || !applyToNode {
					continue
				}
			}

			devices := dnr.deviceCache.List(ctx, host.WithSelectors(deviceSelector.Selectors))

			deviceForSelector[deviceSelector.Name] = devices
		}

		for _, deviceConfiguration := range deviceNetwork.Spec.DeviceConfigurations {
			deviceType := v1alpha1.GetDeviceType(deviceConfiguration)

			configurator, ok := deviceConfigurators[deviceType]
			if !ok {
				continue
			}

			deviceForDeviceConfiguration := map[string]*host.Device{} // key: device name, value: device

			for _, selector := range deviceConfiguration.DeviceSelectors {
				devices, ok := deviceForSelector[selector]
				if !ok {
					continue
				}

				for _, dvc := range devices {
					deviceForDeviceConfiguration[dvc.Name] = dvc
				}
			}

			for _, hostDeviceName := range slices.Sorted(maps.Keys(deviceForDeviceConfiguration)) {
				dvc := deviceForDeviceConfiguration[hostDeviceName]

				isSupported, err := configurator.IsSupported(ctx, dvc, &deviceConfiguration)
				if err != nil {
					continue // todo
				}

				if !isSupported {
					continue
				}

				resourceDevice, err := configurator.ExposedDevice(ctx, dvc, nil)
				if err != nil || resourceDevice == nil {
					continue // todo
				}

				resourceDevice.Name = DeviceName(deviceNetwork.Name, deviceConfiguration.Name, dvc.Name)

				if resourceDevice.Attributes == nil {
					resourceDevice.Attributes = map[resourcev1.QualifiedName]resourcev1.DeviceAttribute{}
				}

				resourceDevice.Attributes[resourcev1.QualifiedName(v1alpha1.NetworkInterfaceAttributeDeviceType)] = resourcev1.DeviceAttribute{StringValue: (*string)(&deviceType)}
				resourceDevice.Attributes[resourcev1.QualifiedName(v1alpha1.NetworkInterfaceAttributePodNetwork)] = resourcev1.DeviceAttribute{StringValue: &deviceNetwork.Name}
				resourceDevice.Attributes[resourcev1.QualifiedName(v1alpha1.NetworkInterfaceAttributePodNetworkKind)] = resourcev1.DeviceAttribute{StringValue: &dnr.podNetworkKind}
				resourceDevice.Attributes[resourcev1.QualifiedName(v1alpha1.NetworkInterfaceAttributeDeviceConfiguration)] = resourcev1.DeviceAttribute{StringValue: &deviceConfiguration.Name}
				resourceDevice.Attributes[resourcev1.QualifiedName(v1alpha1.NetworkInterfaceAttributeHostDeviceName)] = resourcev1.DeviceAttribute{StringValue: &dvc.Name}

				resourceDevices = append(resourceDevices, *resourceDevice)

				counterSetNames.Insert(configurators.CounterSetName(dvc.Name))
			}
		}
	}

	sharedCounters := make([]resourcev1.CounterSet, 0, counterSetNames.Len())
	for _, counterSetName := range counterSetNames.SortedList() {
		sharedCounters = append(sharedCounters, resourcev1.CounterSet{
			Name: counterSetName,
			Counters: map[string]resourcev1.Counter{
				"mutual-exclusion": {Value: resource.MustParse("65536")},
			},
		})
	}

	return resourceslice.DriverResources{
		Pools: map[string]resourceslice.Pool{
			currentNode.Name: {Slices: toSlices(resourceDevices, sharedCounters)},
		},
	}
}

// toSlices splits the devices and the counter sets into slices that each
// respect the limits of a ResourceSlice. A ResourceSlice holds either devices
// or counter sets.
//
// There is always a slice of devices, empty when there is none: a pool with
// no device tells the driver is running, which no pool does not.
func toSlices(devices []resourcev1.Device, sharedCounters []resourcev1.CounterSet) []resourceslice.Slice {
	result := []resourceslice.Slice{}

	// The devices consume counters, which lowers the limit of a ResourceSlice.
	for chunk := range slices.Chunk(devices, resourcev1.ResourceSliceMaxDevicesWithAdvancedFeatures) {
		result = append(result, resourceslice.Slice{Devices: chunk})
	}

	if len(result) == 0 {
		result = append(result, resourceslice.Slice{Devices: []resourcev1.Device{}})
	}

	for chunk := range slices.Chunk(sharedCounters, resourcev1.ResourceSliceMaxCounterSets) {
		result = append(result, resourceslice.Slice{SharedCounters: chunk})
	}

	return result
}

// DeviceName returns the name of the device exposed for a host device by a
// device configuration of a DeviceNetwork.
func DeviceName(deviceNetworkName string, deviceConfigurationName string, hostDeviceName string) string {
	return names.DNSLabel(deviceNetworkName, deviceConfigurationName, hostDeviceName)
}
