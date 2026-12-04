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

package devicenetwork_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/lioneljouin/devicenetwork/apis/v1alpha1"
	deviceNetworkListers "github.com/lioneljouin/devicenetwork/pkg/client/listers/apis/v1alpha1"
	"github.com/lioneljouin/devicenetwork/pkg/configurators"
	"github.com/lioneljouin/devicenetwork/pkg/controllers/devicenetwork"
	"github.com/lioneljouin/devicenetwork/pkg/host"
	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	corev1listers "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"
	"k8s.io/dynamic-resource-allocation/resourceslice"
)

// macvlanNetwork returns a DeviceNetwork that offers macvlans, by its device
// configuration "cfg", on every host device.
func macvlanNetwork(name string) *v1alpha1.DeviceNetwork {
	return &v1alpha1.DeviceNetwork{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: v1alpha1.DeviceNetworkSpec{
			DeviceSelectors: []v1alpha1.DeviceSelector{{Name: "sel"}},
			DeviceConfigurations: []v1alpha1.DeviceConfiguration{
				{Name: "cfg", DeviceSelectors: []string{"sel"}, DeviceType: new(v1alpha1.DeviceTypeMacvlan)},
			},
		},
	}
}

func hostDevice(name string) *host.Device {
	return &host.Device{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec:       host.DeviceSpec{InterfaceName: name},
	}
}

// wantDevice returns the device published for a host device by a macvlan
// device configuration of a DeviceNetwork.
func wantDevice(deviceNetwork, deviceConfiguration, hostDevice string) resourcev1.Device {
	return resourcev1.Device{
		Name: devicenetwork.DeviceName(deviceNetwork, deviceConfiguration, hostDevice),
		Attributes: map[resourcev1.QualifiedName]resourcev1.DeviceAttribute{
			resourcev1.QualifiedName(v1alpha1.NetworkInterfaceAttributeDeviceType):          {StringValue: new(string(v1alpha1.DeviceTypeMacvlan))},
			resourcev1.QualifiedName(v1alpha1.NetworkInterfaceAttributePodNetwork):          {StringValue: &deviceNetwork},
			resourcev1.QualifiedName(v1alpha1.NetworkInterfaceAttributePodNetworkKind):      {StringValue: new("DeviceNetwork")},
			resourcev1.QualifiedName(v1alpha1.NetworkInterfaceAttributeDeviceConfiguration): {StringValue: &deviceConfiguration},
			resourcev1.QualifiedName(v1alpha1.NetworkInterfaceAttributeHostDeviceName):      {StringValue: &hostDevice},
		},
	}
}

// wantCounterSet returns the counter set published for a host device.
func wantCounterSet(hostDevice string) resourcev1.CounterSet {
	return resourcev1.CounterSet{
		Name:     configurators.CounterSetName(hostDevice),
		Counters: map[string]resourcev1.Counter{"mutual-exclusion": {Value: resource.MustParse("65536")}},
	}
}

func newNodeLister(nodes ...*corev1.Node) corev1listers.NodeLister {
	indexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	for _, n := range nodes {
		_ = indexer.Add(n)
	}
	return corev1listers.NewNodeLister(indexer)
}

func newDeviceNetworkLister(networks ...*v1alpha1.DeviceNetwork) deviceNetworkListers.DeviceNetworkLister {
	indexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	for _, n := range networks {
		_ = indexer.Add(n)
	}
	return deviceNetworkListers.NewDeviceNetworkLister(indexer)
}

func newDeviceCache(t *testing.T, devices ...*host.Device) *host.DeviceCache {
	t.Helper()
	dc, err := host.NewDeviceCache(time.Hour)
	if err != nil {
		t.Fatalf("failed to create device cache: %v", err)
	}
	for _, d := range devices {
		if err := dc.Informer().GetStore().Add(d); err != nil {
			t.Fatalf("failed to add device to cache: %v", err)
		}
	}
	return dc
}

type fakeConfigurator struct {
	device *resourcev1.Device
	err    error
}

func (f *fakeConfigurator) ExposedDevice(_ context.Context, _ *host.Device, _ *resourcev1.Device) (*resourcev1.Device, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.device != nil {
		return f.device.DeepCopy(), nil
	}
	return &resourcev1.Device{
		Attributes: map[resourcev1.QualifiedName]resourcev1.DeviceAttribute{},
	}, nil
}

func (f *fakeConfigurator) Allocate(_ context.Context, _ *host.Device, _ *v1alpha1.DeviceConfiguration, _ *v1alpha1.NetworkInterfaceConfiguration, ads *resourcev1.AllocatedDeviceStatus) (*resourcev1.AllocatedDeviceStatus, error) {
	return ads, nil
}

func (f *fakeConfigurator) Configure(_ context.Context, _ string, ads *resourcev1.AllocatedDeviceStatus) (*resourcev1.AllocatedDeviceStatus, error) {
	return ads, nil
}

func (f *fakeConfigurator) Release(_ context.Context, _ string, _ *resourcev1.AllocatedDeviceStatus) (*resourcev1.AllocatedDeviceStatus, error) {
	return nil, nil
}

func (f *fakeConfigurator) IsSupported(_ context.Context, _ *host.Device, _ *v1alpha1.DeviceConfiguration) (bool, error) {
	return true, nil
}

var _ configurators.Configurator = (*fakeConfigurator)(nil)

func TestDeviceNetworkReconciler_Reconcile(t *testing.T) {
	macvlanType := v1alpha1.DeviceTypeMacvlan
	podNetworkKind := "DeviceNetwork"

	tests := []struct {
		name                 string
		nodeName             string
		podNetworkKind       string
		nodeLister           corev1listers.NodeLister
		deviceNetworkLister  deviceNetworkListers.DeviceNetworkLister
		publishResourcesFunc devicenetwork.PublishResources
		deviceCache          *host.DeviceCache
		deviceConfigurators  map[v1alpha1.DeviceType]configurators.Configurator
		wantErr              bool
		wantSlices           []resourceslice.Slice
	}{
		{
			name:                "node not found",
			nodeName:            "missing-node",
			podNetworkKind:      podNetworkKind,
			nodeLister:          newNodeLister(),
			deviceNetworkLister: newDeviceNetworkLister(),
			deviceCache:         newDeviceCache(t),
			deviceConfigurators: map[v1alpha1.DeviceType]configurators.Configurator{},
			wantErr:             true,
		},
		{
			name:           "no device networks",
			nodeName:       "node-a",
			podNetworkKind: podNetworkKind,
			nodeLister: newNodeLister(&corev1.Node{
				ObjectMeta: metav1.ObjectMeta{Name: "node-a"},
			}),
			deviceNetworkLister: newDeviceNetworkLister(),
			publishResourcesFunc: func(_ context.Context, _ resourceslice.DriverResources) error {
				return nil
			},
			deviceCache:         newDeviceCache(t),
			deviceConfigurators: map[v1alpha1.DeviceType]configurators.Configurator{},
			wantErr:             false,
		},
		{
			name:           "nil publishResourcesFunc succeeds",
			nodeName:       "node-a",
			podNetworkKind: podNetworkKind,
			nodeLister: newNodeLister(&corev1.Node{
				ObjectMeta: metav1.ObjectMeta{Name: "node-a"},
			}),
			deviceNetworkLister:  newDeviceNetworkLister(),
			publishResourcesFunc: nil,
			deviceCache:          newDeviceCache(t),
			deviceConfigurators:  map[v1alpha1.DeviceType]configurators.Configurator{},
			wantErr:              false,
		},
		{
			name:           "publishResourcesFunc error",
			nodeName:       "node-a",
			podNetworkKind: podNetworkKind,
			nodeLister: newNodeLister(&corev1.Node{
				ObjectMeta: metav1.ObjectMeta{Name: "node-a"},
			}),
			deviceNetworkLister: newDeviceNetworkLister(),
			publishResourcesFunc: func(_ context.Context, _ resourceslice.DriverResources) error {
				return fmt.Errorf("publish failed")
			},
			deviceCache:         newDeviceCache(t),
			deviceConfigurators: map[v1alpha1.DeviceType]configurators.Configurator{},
			wantErr:             true,
		},
		{
			name:           "device network with matching device",
			nodeName:       "node-a",
			podNetworkKind: podNetworkKind,
			nodeLister: newNodeLister(&corev1.Node{
				ObjectMeta: metav1.ObjectMeta{Name: "node-a"},
			}),
			deviceNetworkLister: newDeviceNetworkLister(&v1alpha1.DeviceNetwork{
				ObjectMeta: metav1.ObjectMeta{Name: "net1"},
				Spec: v1alpha1.DeviceNetworkSpec{
					DeviceSelectors: []v1alpha1.DeviceSelector{
						{
							Name: "all-devices",
						},
					},
					DeviceConfigurations: []v1alpha1.DeviceConfiguration{
						{
							Name:            "macvlan-cfg",
							DeviceSelectors: []string{"all-devices"},
							DeviceType:      &macvlanType,
						},
					},
				},
			}),
			publishResourcesFunc: func(_ context.Context, _ resourceslice.DriverResources) error {
				return nil
			},
			deviceCache: newDeviceCache(t, &host.Device{
				ObjectMeta: metav1.ObjectMeta{Name: "eth0"},
				Spec:       host.DeviceSpec{InterfaceName: "eth0", InterfaceIndex: 2},
			}),
			deviceConfigurators: map[v1alpha1.DeviceType]configurators.Configurator{
				v1alpha1.DeviceTypeMacvlan: &fakeConfigurator{},
			},
			wantErr: false,
			wantSlices: []resourceslice.Slice{
				{Devices: []resourcev1.Device{wantDevice("net1", "macvlan-cfg", "eth0")}},
				{SharedCounters: []resourcev1.CounterSet{wantCounterSet("eth0")}},
			},
		},
		{
			name:           "no configurator for device type",
			nodeName:       "node-a",
			podNetworkKind: podNetworkKind,
			nodeLister: newNodeLister(&corev1.Node{
				ObjectMeta: metav1.ObjectMeta{Name: "node-a"},
			}),
			deviceNetworkLister: newDeviceNetworkLister(&v1alpha1.DeviceNetwork{
				ObjectMeta: metav1.ObjectMeta{Name: "net1"},
				Spec: v1alpha1.DeviceNetworkSpec{
					DeviceSelectors: []v1alpha1.DeviceSelector{
						{Name: "sel"},
					},
					DeviceConfigurations: []v1alpha1.DeviceConfiguration{
						{
							Name:            "cfg",
							DeviceSelectors: []string{"sel"},
							DeviceType:      &macvlanType,
						},
					},
				},
			}),
			publishResourcesFunc: func(_ context.Context, _ resourceslice.DriverResources) error {
				return nil
			},
			deviceCache: newDeviceCache(t, &host.Device{
				ObjectMeta: metav1.ObjectMeta{Name: "eth0"},
				Spec:       host.DeviceSpec{InterfaceName: "eth0"},
			}),
			deviceConfigurators: map[v1alpha1.DeviceType]configurators.Configurator{},
			wantErr:             false,
			wantSlices: []resourceslice.Slice{
				{Devices: []resourcev1.Device{}},
			},
		},
		{
			name:           "node selector does not match",
			nodeName:       "node-a",
			podNetworkKind: podNetworkKind,
			nodeLister: newNodeLister(&corev1.Node{
				ObjectMeta: metav1.ObjectMeta{
					Name:   "node-a",
					Labels: map[string]string{"zone": "us-east"},
				},
			}),
			deviceNetworkLister: newDeviceNetworkLister(&v1alpha1.DeviceNetwork{
				ObjectMeta: metav1.ObjectMeta{Name: "net1"},
				Spec: v1alpha1.DeviceNetworkSpec{
					DeviceSelectors: []v1alpha1.DeviceSelector{
						{
							Name: "sel",
							NodeSelector: &corev1.NodeSelector{
								NodeSelectorTerms: []corev1.NodeSelectorTerm{{
									MatchExpressions: []corev1.NodeSelectorRequirement{{
										Key:      "zone",
										Operator: corev1.NodeSelectorOpIn,
										Values:   []string{"eu-west"},
									}},
								}},
							},
						},
					},
					DeviceConfigurations: []v1alpha1.DeviceConfiguration{
						{
							Name:            "cfg",
							DeviceSelectors: []string{"sel"},
							DeviceType:      &macvlanType,
						},
					},
				},
			}),
			publishResourcesFunc: func(_ context.Context, _ resourceslice.DriverResources) error {
				return nil
			},
			deviceCache: newDeviceCache(t, &host.Device{
				ObjectMeta: metav1.ObjectMeta{Name: "eth0"},
				Spec:       host.DeviceSpec{InterfaceName: "eth0"},
			}),
			deviceConfigurators: map[v1alpha1.DeviceType]configurators.Configurator{
				v1alpha1.DeviceTypeMacvlan: &fakeConfigurator{},
			},
			wantErr: false,
			wantSlices: []resourceslice.Slice{
				{Devices: []resourcev1.Device{}},
			},
		},
		{
			// A single device matched by two DeviceSelectors, each referenced by a
			// different DeviceConfiguration, is currently exposed once per
			// DeviceConfiguration.
			name:           "device matched by multiple selectors is configured multiple times",
			nodeName:       "node-a",
			podNetworkKind: podNetworkKind,
			nodeLister: newNodeLister(&corev1.Node{
				ObjectMeta: metav1.ObjectMeta{Name: "node-a"},
			}),
			deviceNetworkLister: newDeviceNetworkLister(&v1alpha1.DeviceNetwork{
				ObjectMeta: metav1.ObjectMeta{Name: "net1"},
				Spec: v1alpha1.DeviceNetworkSpec{
					DeviceSelectors: []v1alpha1.DeviceSelector{
						{Name: "sel-a"},
						{Name: "sel-b"},
					},
					DeviceConfigurations: []v1alpha1.DeviceConfiguration{
						{
							Name:            "cfg-a",
							DeviceSelectors: []string{"sel-a"},
							DeviceType:      &macvlanType,
						},
						{
							Name:            "cfg-b",
							DeviceSelectors: []string{"sel-b"},
							DeviceType:      &macvlanType,
						},
					},
				},
			}),
			publishResourcesFunc: func(_ context.Context, _ resourceslice.DriverResources) error {
				return nil
			},
			deviceCache: newDeviceCache(t, &host.Device{
				ObjectMeta: metav1.ObjectMeta{Name: "eth0"},
				Spec:       host.DeviceSpec{InterfaceName: "eth0", InterfaceIndex: 2},
			}),
			deviceConfigurators: map[v1alpha1.DeviceType]configurators.Configurator{
				v1alpha1.DeviceTypeMacvlan: &fakeConfigurator{},
			},
			wantErr: false,
			wantSlices: []resourceslice.Slice{
				{Devices: []resourcev1.Device{
					wantDevice("net1", "cfg-a", "eth0"),
					wantDevice("net1", "cfg-b", "eth0"),
				}},
				{SharedCounters: []resourcev1.CounterSet{wantCounterSet("eth0")}},
			},
		},
		{
			// A single device matched by two DeviceSelectors that are both
			// referenced by the same DeviceConfiguration is currently exposed
			// once.
			name:           "device matched by multiple selectors in the same DeviceConfiguration",
			nodeName:       "node-a",
			podNetworkKind: podNetworkKind,
			nodeLister: newNodeLister(&corev1.Node{
				ObjectMeta: metav1.ObjectMeta{Name: "node-a"},
			}),
			deviceNetworkLister: newDeviceNetworkLister(&v1alpha1.DeviceNetwork{
				ObjectMeta: metav1.ObjectMeta{Name: "net1"},
				Spec: v1alpha1.DeviceNetworkSpec{
					DeviceSelectors: []v1alpha1.DeviceSelector{
						{Name: "sel-a"},
						{Name: "sel-b"},
					},
					DeviceConfigurations: []v1alpha1.DeviceConfiguration{
						{
							Name:            "cfg",
							DeviceSelectors: []string{"sel-a", "sel-b"},
							DeviceType:      &macvlanType,
						},
					},
				},
			}),
			publishResourcesFunc: func(_ context.Context, _ resourceslice.DriverResources) error {
				return nil
			},
			deviceCache: newDeviceCache(t, &host.Device{
				ObjectMeta: metav1.ObjectMeta{Name: "eth0"},
				Spec:       host.DeviceSpec{InterfaceName: "eth0", InterfaceIndex: 2},
			}),
			deviceConfigurators: map[v1alpha1.DeviceType]configurators.Configurator{
				v1alpha1.DeviceTypeMacvlan: &fakeConfigurator{},
			},
			wantErr: false,
			wantSlices: []resourceslice.Slice{
				{Devices: []resourcev1.Device{wantDevice("net1", "cfg", "eth0")}},
				{SharedCounters: []resourcev1.CounterSet{wantCounterSet("eth0")}},
			},
		},
		{
			// Whatever the order they are listed in: the DeviceNetworks by
			// name, then the host devices by name.
			name:           "devices are published in the same order every time",
			nodeName:       "node-a",
			podNetworkKind: podNetworkKind,
			nodeLister: newNodeLister(&corev1.Node{
				ObjectMeta: metav1.ObjectMeta{Name: "node-a"},
			}),
			deviceNetworkLister: newDeviceNetworkLister(macvlanNetwork("net-b"), macvlanNetwork("net-a")),
			publishResourcesFunc: func(_ context.Context, _ resourceslice.DriverResources) error {
				return nil
			},
			deviceCache: newDeviceCache(t, hostDevice("eth1"), hostDevice("eth0")),
			deviceConfigurators: map[v1alpha1.DeviceType]configurators.Configurator{
				v1alpha1.DeviceTypeMacvlan: &fakeConfigurator{},
			},
			wantSlices: []resourceslice.Slice{
				{Devices: []resourcev1.Device{
					wantDevice("net-a", "cfg", "eth0"),
					wantDevice("net-a", "cfg", "eth1"),
					wantDevice("net-b", "cfg", "eth0"),
					wantDevice("net-b", "cfg", "eth1"),
				}},
				{SharedCounters: []resourcev1.CounterSet{wantCounterSet("eth0"), wantCounterSet("eth1")}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var published *resourceslice.DriverResources

			publish := tt.publishResourcesFunc
			if publish != nil {
				publish = func(ctx context.Context, resources resourceslice.DriverResources) error {
					published = &resources

					return tt.publishResourcesFunc(ctx, resources)
				}
			}

			dnr, err := devicenetwork.NewReconciler(tt.nodeName, tt.podNetworkKind, tt.nodeLister, tt.deviceNetworkLister, publish, tt.deviceCache, tt.deviceConfigurators)
			if err != nil {
				t.Fatalf("could not construct receiver type: %v", err)
			}

			err = dnr.Reconcile(t.Context())
			if (err != nil) != tt.wantErr {
				t.Fatalf("Reconcile() error = %v, wantErr %v", err, tt.wantErr)
			}

			if tt.wantSlices == nil {
				return
			}

			if published == nil {
				t.Fatal("Reconcile() published nothing")
			}

			want := resourceslice.DriverResources{
				Pools: map[string]resourceslice.Pool{tt.nodeName: {Slices: tt.wantSlices}},
			}

			if diff := cmp.Diff(want, *published, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("published resources mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestDeviceNetworkReconciler_Reconcile_sliceLimits checks more devices than
// a ResourceSlice holds are published in several slices.
func TestDeviceNetworkReconciler_Reconcile_sliceLimits(t *testing.T) {
	const hostDeviceCount = 70

	hostDevices := make([]*host.Device, 0, hostDeviceCount)
	for i := range hostDeviceCount {
		hostDevices = append(hostDevices, hostDevice(fmt.Sprintf("eth%d", i)))
	}

	var deviceCounts, counterSetCounts []int

	dnr, err := devicenetwork.NewReconciler(
		"node-a",
		"DeviceNetwork",
		newNodeLister(&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-a"}}),
		newDeviceNetworkLister(macvlanNetwork("net1")),
		func(_ context.Context, resources resourceslice.DriverResources) error {
			for _, slice := range resources.Pools["node-a"].Slices {
				if len(slice.Devices) != 0 {
					deviceCounts = append(deviceCounts, len(slice.Devices))
				}

				if len(slice.SharedCounters) != 0 {
					counterSetCounts = append(counterSetCounts, len(slice.SharedCounters))
				}
			}

			return nil
		},
		newDeviceCache(t, hostDevices...),
		map[v1alpha1.DeviceType]configurators.Configurator{v1alpha1.DeviceTypeMacvlan: &fakeConfigurator{}},
	)
	if err != nil {
		t.Fatalf("could not construct receiver type: %v", err)
	}

	err = dnr.Reconcile(t.Context())
	if err != nil {
		t.Fatalf("Reconcile() failed: %v", err)
	}

	// 70 devices: at most 64 in a slice.
	if diff := cmp.Diff([]int{64, 6}, deviceCounts); diff != "" {
		t.Errorf("devices in each slice mismatch (-want +got):\n%s", diff)
	}

	// 70 counter sets: at most 8 in a slice.
	if diff := cmp.Diff([]int{8, 8, 8, 8, 8, 8, 8, 8, 6}, counterSetCounts); diff != "" {
		t.Errorf("counter sets in each slice mismatch (-want +got):\n%s", diff)
	}
}
