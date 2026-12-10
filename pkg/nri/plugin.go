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

// Package nri implements the NRI plugin that configures the claimed devices in
// the network namespace of the pods.
package nri

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/containerd/nri/pkg/api"
	"github.com/containerd/nri/pkg/stub"
	"github.com/lioneljouin/devicenetwork/apis/v1alpha1"
	"github.com/lioneljouin/devicenetwork/pkg/configurators"
	resourcev1 "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/klog/v2"
)

var errNotRegistered = errors.New("not registered to the container runtime")

// PodResourceStore is an interface to get the resource claims prepared for a
// pod.
type PodResourceStore interface {
	Get(podUID types.UID) []*resourcev1.ResourceClaim
}

// Plugin is the NRI plugin of the driver.
type Plugin struct {
	stub                   stub.Stub
	pluginName             string
	pluginIndex            string
	driverName             string
	podResourceStore       PodResourceStore
	deviceConfigurators    map[v1alpha1.DeviceType]configurators.Configurator
	configurationProcesses map[types.UID]*configurationProcess
	runContext             context.Context
	mu                     sync.Mutex
	registered             atomic.Bool
}

// NewPlugin creates the NRI plugin.
func NewPlugin(
	pluginName string,
	pluginIndex string,
	driverName string,
	podResourceStore PodResourceStore,
	deviceConfigurators map[v1alpha1.DeviceType]configurators.Configurator,
) *Plugin {
	return &Plugin{
		pluginName:             pluginName,
		pluginIndex:            pluginIndex,
		driverName:             driverName,
		podResourceStore:       podResourceStore,
		deviceConfigurators:    deviceConfigurators,
		configurationProcesses: make(map[types.UID]*configurationProcess),
	}
}

// Run registers the plugin to the container runtime and serves its requests
// until the context is done.
func (p *Plugin) Run(ctx context.Context) error {
	opts := []stub.Option{
		stub.WithPluginName(p.pluginName),
		stub.WithPluginIdx(p.pluginIndex),
		// Called when the connection to the container runtime is lost.
		stub.WithOnClose(func() { p.registered.Store(false) }),
	}

	var err error
	p.stub, err = stub.New(p, opts...)
	if err != nil {
		return fmt.Errorf("failed to create plugin stub: %w", err)
	}

	p.runContext = ctx

	defer p.registered.Store(false)

	err = p.stub.Run(ctx)
	if err != nil {
		return fmt.Errorf("plugin exited with error: %w", err)
	}

	return nil
}

// Synchronize is called once by the container runtime when the plugin
// registers, before the first request about a pod or a container.
func (p *Plugin) Synchronize(
	ctx context.Context,
	pods []*api.PodSandbox,
	containers []*api.Container,
) ([]*api.ContainerUpdate, error) {
	klog.FromContext(ctx).Info("Registered to the container runtime", "pods", len(pods), "containers", len(containers))

	p.registered.Store(true)

	return nil, nil
}

// Healthy returns an error while the container runtime does not send its
// requests to the plugin: before its registration, and after the connection
// to the container runtime is lost, which also makes Run return.
func (p *Plugin) Healthy(_ context.Context) error {
	if !p.registered.Load() {
		return errNotRegistered
	}

	return nil
}

// RunPodSandbox is called when a pod sandbox is started.
// It starts the configuration of the devices claimed by the pod.
func (p *Plugin) RunPodSandbox(
	ctx context.Context,
	pod *api.PodSandbox,
) error {
	klog.FromContext(ctx).Info("RunPodSandbox", "pod.Name", pod.Name, "pod.Namespace", pod.Namespace)

	resourceClaims := p.podResourceStore.Get(types.UID(pod.Uid))
	if len(resourceClaims) == 0 {
		return nil
	}

	podNetworkNamespace := getNetworkNamespace(pod)
	if podNetworkNamespace == "" {
		return fmt.Errorf("error getting network namespace for pod '%s' in namespace '%s'", pod.Name, pod.Namespace)
	}

	process := newConfigurationProcess(
		pod,
		podNetworkNamespace,
		resourceClaims,
		p.driverName,
		p.deviceConfigurators,
	)

	p.mu.Lock()
	p.configurationProcesses[types.UID(pod.Uid)] = process
	p.mu.Unlock()

	go process.run(p.runContext) //nolint:contextcheck // the configuration outlives the RunPodSandbox request

	return nil
}

// StartContainer is called when a container is started.
// It returns an error, and the container is not started, while the devices
// claimed by the pod are not configured and when their configuration failed.
func (p *Plugin) StartContainer(
	ctx context.Context,
	pod *api.PodSandbox,
	ctr *api.Container,
) error {
	klog.FromContext(ctx).Info("StartContainer", "pod.Name", pod.Name, "pod.Namespace", pod.Namespace, "ctr.Name", ctr.Name, "ctr.Id", ctr.Id)

	p.mu.Lock()
	defer p.mu.Unlock()

	process, exists := p.configurationProcesses[types.UID(pod.Uid)]
	if !exists {
		return nil
	}

	if !process.isDone() {
		return fmt.Errorf("the devices of pod %s/%s are not configured yet", pod.Namespace, pod.Name)
	}

	// The process is kept until the pod sandbox is removed: no container of
	// the pod starts, whenever it is created.
	err := process.failure()
	if err != nil {
		return fmt.Errorf("failed to configure the devices of pod %s/%s: %w", pod.Namespace, pod.Name, err)
	}

	return nil
}

func getNetworkNamespace(pod *api.PodSandbox) string {
	for _, namespace := range pod.Linux.GetNamespaces() {
		if namespace.Type == "network" {
			return namespace.Path
		}
	}

	return ""
}

// RemovePodSandbox is called when a pod sandbox is removed.
// It stops the configuration of the devices of the pod if it is still running.
func (p *Plugin) RemovePodSandbox(
	ctx context.Context,
	pod *api.PodSandbox,
) error {
	klog.FromContext(ctx).Info("RemovePodSandbox", "pod.Name", pod.Name, "pod.Namespace", pod.Namespace)

	p.mu.Lock()
	defer p.mu.Unlock()

	process, exists := p.configurationProcesses[types.UID(pod.Uid)]
	if !exists {
		return nil
	}

	process.terminate()
	delete(p.configurationProcesses, types.UID(pod.Uid))

	return nil
}
