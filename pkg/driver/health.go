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

package driver

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"k8s.io/dynamic-resource-allocation/kubeletplugin"
	drapb "k8s.io/kubelet/pkg/apis/dra/v1"
	registerapi "k8s.io/kubelet/pkg/apis/pluginregistration/v1"
)

var errNotRegistered = errors.New("not registered by the kubelet")

// healthChecker tells whether the DRA Kubelet plugin can serve the kubelet.
type healthChecker struct {
	// registrationStatus returns the result of the last registration of the
	// plugin by the kubelet, nil before the first one. The kubelet registers
	// the plugin again each time it starts.
	registrationStatus func() *registerapi.RegistrationStatus
	// The two servers of the plugin, called the way the kubelet does: the
	// one it registers the plugin with, and the one it sends the claims to
	// prepare to. The kubeletplugin package creates them and has no other
	// way to tell they still answer.
	registration registerapi.RegistrationClient
	dra          drapb.DRAPluginClient
	connections  []*grpc.ClientConn
}

// newHealthChecker connects to the sockets of the DRA Kubelet plugin of the
// driver. The connections are only established on the first call.
func newHealthChecker(driverName string, plugin *kubeletplugin.Helper) (*healthChecker, error) {
	registration, err := connect(filepath.Join(kubeletplugin.KubeletRegistryDir, driverName+"-reg.sock"))
	if err != nil {
		return nil, err
	}

	dra, err := connect(filepath.Join(kubeletplugin.KubeletPluginsDir, driverName, "dra.sock"))
	if err != nil {
		_ = registration.Close()

		return nil, err
	}

	return &healthChecker{
		registrationStatus: plugin.RegistrationStatus,
		registration:       registerapi.NewRegistrationClient(registration),
		dra:                drapb.NewDRAPluginClient(dra),
		connections:        []*grpc.ClientConn{registration, dra},
	}, nil
}

func connect(socket string) (*grpc.ClientConn, error) {
	target := (&url.URL{Scheme: "unix", Path: socket}).String()

	connection, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("failed to connect to %s: %w", socket, err)
	}

	return connection, nil
}

// check returns an error when the kubelet did not register the plugin the
// last time it tried, and when one of the two servers does not answer.
func (h *healthChecker) check(ctx context.Context) error {
	status := h.registrationStatus()

	switch {
	case status == nil:
		return errNotRegistered
	case !status.PluginRegistered:
		return fmt.Errorf("%w: %s", errNotRegistered, status.Error)
	}

	_, err := h.registration.GetInfo(ctx, &registerapi.InfoRequest{})
	if err != nil {
		return fmt.Errorf("the registration server does not answer: %w", err)
	}

	// Without a claim, nothing is prepared.
	_, err = h.dra.NodePrepareResources(ctx, &drapb.NodePrepareResourcesRequest{})
	if err != nil {
		return fmt.Errorf("the DRA server does not answer: %w", err)
	}

	return nil
}

func (h *healthChecker) close() {
	for _, connection := range h.connections {
		_ = connection.Close()
	}
}
