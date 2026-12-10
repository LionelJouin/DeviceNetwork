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

package nri

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/containerd/nri/pkg/api"
	"github.com/lioneljouin/devicenetwork/apis/v1alpha1"
	"github.com/lioneljouin/devicenetwork/pkg/configurators"
	"github.com/lioneljouin/devicenetwork/pkg/host"
	"github.com/lioneljouin/devicenetwork/pkg/status"
	resourcev1 "k8s.io/api/resource/v1"
	kruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
)

// fakeConfigurator is a test double for configurators.Configurator that records
// how many times Configure was called, the arguments of the last call, and can
// be made to return a configured error.
type fakeConfigurator struct {
	configureCalls int
	configureErr   error
	gotNamespace   string
	gotStatus      *resourcev1.AllocatedDeviceStatus
}

func (f *fakeConfigurator) IsSupported(
	_ context.Context,
	_ *host.Device,
	_ *v1alpha1.DeviceConfiguration,
) (bool, error) {
	return true, nil
}

func (f *fakeConfigurator) ExposedDevice(
	_ context.Context,
	_ *host.Device,
	_ *resourcev1.Device,
) (*resourcev1.Device, error) {
	return nil, nil
}

func (f *fakeConfigurator) Allocate(
	_ context.Context,
	_ *host.Device,
	_ *v1alpha1.DeviceConfiguration,
	_ *v1alpha1.NetworkInterfaceConfiguration,
	_ *resourcev1.AllocatedDeviceStatus,
) (*resourcev1.AllocatedDeviceStatus, error) {
	return nil, nil
}

func (f *fakeConfigurator) Configure(
	_ context.Context,
	podNetworkNamespace string,
	allocatedDeviceStatus *resourcev1.AllocatedDeviceStatus,
) (*resourcev1.AllocatedDeviceStatus, error) {
	f.configureCalls++
	f.gotNamespace = podNetworkNamespace
	f.gotStatus = allocatedDeviceStatus

	if f.configureErr != nil {
		return nil, f.configureErr
	}

	return allocatedDeviceStatus, nil
}

func (f *fakeConfigurator) Release(
	_ context.Context,
	_ string,
	_ *resourcev1.AllocatedDeviceStatus,
) (*resourcev1.AllocatedDeviceStatus, error) {
	return nil, nil
}

// deviceStatusClaim returns a ResourceClaim with a single device status for the
// given driver whose data is the given raw JSON payload.
func deviceStatusClaim(driver string, raw []byte) *resourcev1.ResourceClaim {
	return &resourcev1.ResourceClaim{
		Status: resourcev1.ResourceClaimStatus{
			Devices: []resourcev1.AllocatedDeviceStatus{
				{
					Driver: driver,
					Data:   &kruntime.RawExtension{Raw: raw},
				},
			},
		},
	}
}

// claimWithDeviceType returns a ResourceClaim with a single device status for
// the given driver selecting the given device type. A nil deviceType
// simulates a status whose device type was never set.
func claimWithDeviceType(driver string, deviceType *v1alpha1.DeviceType) *resourcev1.ResourceClaim {
	raw, err := json.Marshal(&status.ResourceClaimDeviceStatusData{
		DeviceConfiguration: &v1alpha1.DeviceConfiguration{DeviceType: deviceType},
	})
	if err != nil {
		panic(err)
	}

	return deviceStatusClaim(driver, raw)
}

// macvlanClaim returns a ResourceClaim with a single device status for the given
// driver whose data selects the Macvlan device type.
func macvlanClaim(driver string) *resourcev1.ResourceClaim {
	deviceType := v1alpha1.DeviceTypeMacvlan

	return claimWithDeviceType(driver, &deviceType)
}

func Test_configurationProcess(t *testing.T) {
	const (
		driverName          = "device.network"
		podNetworkNamespace = "/proc/1/ns/net"
	)

	hostDeviceType := v1alpha1.DeviceTypeHostDevice

	tests := []struct {
		name               string
		claims             []*resourcev1.ResourceClaim
		configureErr       error
		wantConfigureCalls int
		wantErr            bool
	}{
		{
			name:               "configures a device matching the driver",
			claims:             []*resourcev1.ResourceClaim{macvlanClaim(driverName)},
			wantConfigureCalls: 1,
		},
		{
			name:               "skips a device belonging to another driver",
			claims:             []*resourcev1.ResourceClaim{macvlanClaim("other.driver")},
			wantConfigureCalls: 0,
		},
		{
			name: "configures every matching device across multiple claims",
			claims: []*resourcev1.ResourceClaim{
				macvlanClaim(driverName),
				macvlanClaim(driverName),
			},
			wantConfigureCalls: 2,
		},
		{
			name:               "fails on a device type with no registered configurator",
			claims:             []*resourcev1.ResourceClaim{claimWithDeviceType(driverName, &hostDeviceType)},
			wantConfigureCalls: 0,
			wantErr:            true,
		},
		{
			name:               "fails on a device status with no device type set",
			claims:             []*resourcev1.ResourceClaim{claimWithDeviceType(driverName, nil)},
			wantConfigureCalls: 0,
			wantErr:            true,
		},
		{
			name:               "fails on a device status with malformed data",
			claims:             []*resourcev1.ResourceClaim{deviceStatusClaim(driverName, []byte("not json"))},
			wantConfigureCalls: 0,
			wantErr:            true,
		},
		{
			name:               "fails on a device status with no data",
			claims:             []*resourcev1.ResourceClaim{deviceStatusClaim(driverName, nil)},
			wantConfigureCalls: 0,
			wantErr:            true,
		},
		{
			name:               "fails when Configure fails",
			claims:             []*resourcev1.ResourceClaim{macvlanClaim(driverName)},
			configureErr:       errors.New("boom"),
			wantConfigureCalls: 1,
			wantErr:            true,
		},
		{
			name: "stops at the first claim that fails",
			claims: []*resourcev1.ResourceClaim{
				deviceStatusClaim(driverName, []byte("not json")),
				macvlanClaim(driverName),
			},
			wantConfigureCalls: 0,
			wantErr:            true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeConfigurator{configureErr: tt.configureErr}
			cp := newConfigurationProcess(
				nil,
				podNetworkNamespace,
				tt.claims,
				driverName,
				map[v1alpha1.DeviceType]configurators.Configurator{
					v1alpha1.DeviceTypeMacvlan: fake,
				},
			)

			// A freshly built process has not started yet, so it reports done.
			if !cp.isDone() {
				t.Fatal("isDone() = false before run(), want true")
			}

			cp.run(t.Context())

			// Once run() returns, the process must report done, even if a
			// device failed to configure.
			if !cp.isDone() {
				t.Error("isDone() = false after run(), want true")
			}

			err := cp.failure()
			if (err != nil) != tt.wantErr {
				t.Errorf("failure() = %v, wantErr %v", err, tt.wantErr)
			}

			if tt.configureErr != nil && !errors.Is(err, tt.configureErr) {
				t.Errorf("failure() = %v, want it to wrap %v", err, tt.configureErr)
			}

			if fake.configureCalls != tt.wantConfigureCalls {
				t.Errorf("Configure() called %d times, want %d", fake.configureCalls, tt.wantConfigureCalls)
			}

			if tt.wantConfigureCalls > 0 && fake.gotNamespace != podNetworkNamespace {
				t.Errorf("Configure() called with namespace %q, want %q", fake.gotNamespace, podNetworkNamespace)
			}
		})
	}
}

// TestPlugin_StartContainer checks a container only starts once the devices
// of its pod are configured.
func TestPlugin_StartContainer(t *testing.T) {
	const driverName = "device.network"

	pod := &api.PodSandbox{Uid: "pod-uid", Name: "pod", Namespace: "default"}
	container := &api.Container{Name: "container"}

	tests := []struct {
		name         string
		claims       []*resourcev1.ResourceClaim
		configureErr error
		wantErr      bool
	}{
		{
			name: "starts a container of a pod with no claim",
		},
		{
			name:   "starts a container of a pod with configured devices",
			claims: []*resourcev1.ResourceClaim{macvlanClaim(driverName)},
		},
		{
			name:         "refuses a container of a pod with a device that failed to configure",
			claims:       []*resourcev1.ResourceClaim{macvlanClaim(driverName)},
			configureErr: errors.New("boom"),
			wantErr:      true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plugin := NewPlugin("plugin", "00", driverName, nil, nil)

			if tt.claims != nil {
				process := newConfigurationProcess(
					pod,
					"/proc/1/ns/net",
					tt.claims,
					driverName,
					map[v1alpha1.DeviceType]configurators.Configurator{
						v1alpha1.DeviceTypeMacvlan: &fakeConfigurator{configureErr: tt.configureErr},
					},
				)
				plugin.configurationProcesses[types.UID(pod.GetUid())] = process

				process.run(t.Context())
			}

			// Every container of the pod gets the same answer.
			for range 2 {
				err := plugin.StartContainer(t.Context(), pod, container)
				if (err != nil) != tt.wantErr {
					t.Errorf("StartContainer() error = %v, wantErr %v", err, tt.wantErr)
				}
			}
		})
	}
}

// Test_configurationProcess_concurrentAccess mirrors how Plugin uses a
// configurationProcess: run() is started in its own goroutine from
// RunPodSandbox, while isDone() and terminate() are called concurrently from
// the NRI stub's dispatch goroutine (StartContainer, RemovePodSandbox). Run
// with -race to catch unsynchronized access to the done/cancel fields.
func Test_configurationProcess_concurrentAccess(t *testing.T) {
	fake := &fakeConfigurator{}
	cp := newConfigurationProcess(
		nil,
		"/proc/1/ns/net",
		[]*resourcev1.ResourceClaim{
			macvlanClaim("device.network"),
			macvlanClaim("device.network"),
			macvlanClaim("device.network"),
		},
		"device.network",
		map[v1alpha1.DeviceType]configurators.Configurator{
			v1alpha1.DeviceTypeMacvlan: fake,
		},
	)

	done := make(chan struct{})
	go func() {
		defer close(done)
		cp.run(t.Context())
	}()

	for !cp.isDone() {
		time.Sleep(time.Millisecond)
	}

	<-done
	cp.terminate()
}

// TestPlugin_Healthy checks the plugin is healthy once the container runtime
// has synchronized with it.
func TestPlugin_Healthy(t *testing.T) {
	tests := []struct {
		name         string
		synchronized bool
		wantErr      error
	}{
		{
			name:    "before the container runtime synchronizes",
			wantErr: errNotRegistered,
		},
		{
			name:         "after the container runtime synchronized",
			synchronized: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plugin := NewPlugin("plugin", "00", "device.network", nil, nil)

			if tt.synchronized {
				_, err := plugin.Synchronize(t.Context(), nil, nil)
				if err != nil {
					t.Fatalf("Synchronize() error = %v, want nil", err)
				}
			}

			err := plugin.Healthy(t.Context())
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("Healthy() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}
