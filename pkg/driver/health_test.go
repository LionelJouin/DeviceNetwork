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
	"testing"

	"google.golang.org/grpc"
	drapb "k8s.io/kubelet/pkg/apis/dra/v1"
	registerapi "k8s.io/kubelet/pkg/apis/pluginregistration/v1"
)

type fakeRegistrationClient struct {
	registerapi.RegistrationClient

	err error
}

func (f *fakeRegistrationClient) GetInfo(context.Context, *registerapi.InfoRequest, ...grpc.CallOption) (*registerapi.PluginInfo, error) {
	return &registerapi.PluginInfo{}, f.err
}

type fakeDRAClient struct {
	drapb.DRAPluginClient

	err error
}

func (f *fakeDRAClient) NodePrepareResources(context.Context, *drapb.NodePrepareResourcesRequest, ...grpc.CallOption) (*drapb.NodePrepareResourcesResponse, error) {
	return &drapb.NodePrepareResourcesResponse{}, f.err
}

func TestHealthChecker_check(t *testing.T) {
	t.Parallel()

	errDown := errors.New("down")
	registered := &registerapi.RegistrationStatus{PluginRegistered: true}

	tests := []struct {
		name               string
		registrationStatus *registerapi.RegistrationStatus
		registrationErr    error
		draErr             error
		wantErr            string
	}{
		{
			name:               "registered and both servers answer",
			registrationStatus: registered,
		},
		{
			name:    "the kubelet has not registered the plugin yet",
			wantErr: "not registered by the kubelet",
		},
		{
			name:               "the kubelet refused to register the plugin",
			registrationStatus: &registerapi.RegistrationStatus{Error: "unsupported version"},
			wantErr:            "not registered by the kubelet: unsupported version",
		},
		{
			name:               "the registration server does not answer",
			registrationStatus: registered,
			registrationErr:    errDown,
			wantErr:            "the registration server does not answer: down",
		},
		{
			name:               "the DRA server does not answer",
			registrationStatus: registered,
			draErr:             errDown,
			wantErr:            "the DRA server does not answer: down",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			checker := &healthChecker{
				registrationStatus: func() *registerapi.RegistrationStatus { return tt.registrationStatus },
				registration:       &fakeRegistrationClient{err: tt.registrationErr},
				dra:                &fakeDRAClient{err: tt.draErr},
			}

			var got string

			err := checker.check(t.Context())
			if err != nil {
				got = err.Error()
			}

			if got != tt.wantErr {
				t.Errorf("check() error = %q, want %q", got, tt.wantErr)
			}
		})
	}
}
