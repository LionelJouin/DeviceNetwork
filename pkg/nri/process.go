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
	"fmt"
	"sync"

	"github.com/containerd/nri/pkg/api"
	"github.com/lioneljouin/devicenetwork/apis/v1alpha1"
	"github.com/lioneljouin/devicenetwork/pkg/configurators"
	"github.com/lioneljouin/devicenetwork/pkg/status"
	resourcev1 "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/dynamic-resource-allocation/structured"
	"k8s.io/klog/v2"
)

type configurationProcess struct {
	pod                 *api.PodSandbox
	podNetworkNamespace string
	claims              []*resourcev1.ResourceClaim
	driverName          string
	deviceConfigurators map[v1alpha1.DeviceType]configurators.Configurator

	// mu guards done, cancel and err, which are written by run() and read by
	// isDone(), failure() and terminate(). run() executes in its own goroutine
	// (started from RunPodSandbox), while the others are called from the NRI
	// stub's dispatch goroutine (StartContainer, RemovePodSandbox), so these
	// fields are accessed concurrently.
	mu sync.Mutex
	// done is closed once the background goroutine started in RunPodSandbox
	// has finished configuring all claims.
	done   chan struct{}
	cancel context.CancelFunc
	// err is the reason the configuration failed, nil if it did not.
	err error
}

func newConfigurationProcess(
	pod *api.PodSandbox,
	podNetworkNamespace string,
	claims []*resourcev1.ResourceClaim,
	driverName string,
	deviceConfigurators map[v1alpha1.DeviceType]configurators.Configurator,
) *configurationProcess {
	return &configurationProcess{
		pod:                 pod,
		podNetworkNamespace: podNetworkNamespace,
		claims:              claims,
		driverName:          driverName,
		deviceConfigurators: deviceConfigurators,
	}
}

// isDone checks if the configuration process has finished.
func (cp *configurationProcess) isDone() bool {
	cp.mu.Lock()
	done := cp.done
	cp.mu.Unlock()

	if done == nil {
		return true
	}

	select {
	case <-done:
		return true
	default:
		return false
	}
}

// failure returns the reason the configuration failed, nil if it did not or
// is not done.
func (cp *configurationProcess) failure() error {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	return cp.err
}

// terminate stops the configuration process if it is running and waits for it to finish.
func (cp *configurationProcess) terminate() {
	cp.mu.Lock()
	cancel := cp.cancel
	done := cp.done
	cp.cancel = nil
	cp.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// run starts the configuration process. It configures each resource claim
// associated with the pod, and stops at the first one that fails: the pod is
// not started with a part of its devices.
// It should be called in a separate goroutine.
func (cp *configurationProcess) run(ctx context.Context) {
	// Stop and wait for any previous run before starting a new one.
	cp.terminate()

	configCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	cp.mu.Lock()
	cp.cancel = cancel
	cp.done = done
	cp.err = nil
	cp.mu.Unlock()

	var err error

	defer func() {
		cp.mu.Lock()
		cp.err = err
		cp.mu.Unlock()

		close(done)
		cp.terminate()
	}()

	for _, claim := range cp.claims {
		err = cp.configureResourceClaim(configCtx, claim)
		if err != nil {
			err = fmt.Errorf("failed to configure resource claim %s: %w", claim.Name, err)
			klog.FromContext(ctx).Error(err, "failed to configure the devices of the pod")

			return
		}
	}
}

// configureResourceClaim configures the resources for a given resource claim.
// It iterates over the devices in the claim and uses the appropriate configurator based on the device type.
func (cp *configurationProcess) configureResourceClaim(ctx context.Context, claim *resourcev1.ResourceClaim) error {
	for _, deviceStatus := range claim.Status.Devices {
		if deviceStatus.Driver != cp.driverName {
			continue
		}

		var shareID *types.UID
		if deviceStatus.ShareID != nil {
			shareID = (*types.UID)(deviceStatus.ShareID)
		}
		deviceID := structured.MakeSharedDeviceID(
			structured.MakeDeviceID(deviceStatus.Driver, deviceStatus.Pool, deviceStatus.Device), shareID)

		resourceClaimDeviceStatusData := &status.ResourceClaimDeviceStatusData{}
		if deviceStatus.Data == nil || deviceStatus.Data.Raw == nil {
			return fmt.Errorf("device status data is nil for device %s in claim %s", deviceID, claim.Name)
		}

		err := json.Unmarshal(deviceStatus.Data.Raw, resourceClaimDeviceStatusData)
		if err != nil {
			return fmt.Errorf("failed to unmarshal allocated device status data: %w", err)
		}

		if resourceClaimDeviceStatusData.DeviceConfiguration == nil {
			return fmt.Errorf("device configuration is nil in resource claim device status data")
		}

		deviceType := v1alpha1.GetDeviceType(*resourceClaimDeviceStatusData.DeviceConfiguration)

		configuration, exists := cp.deviceConfigurators[deviceType]
		if !exists {
			return fmt.Errorf("no configurator found for device type: %v", deviceType)
		}

		_, err = configuration.Configure(ctx, cp.podNetworkNamespace, &deviceStatus)
		if err != nil {
			return fmt.Errorf("failed to configure device: %w", err)
		}
	}
	return nil
}
