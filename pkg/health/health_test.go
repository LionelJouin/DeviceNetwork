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

package health_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lioneljouin/devicenetwork/pkg/health"
)

func TestServer_ServeHTTP(t *testing.T) {
	t.Parallel()

	passes := func(context.Context) error { return nil }
	fails := func(context.Context) error { return errors.New("down") }

	tests := []struct {
		name       string
		checks     map[string]health.Check
		wantStatus int
		wantBody   string
	}{
		{
			name:       "no check",
			wantStatus: http.StatusOK,
			wantBody:   "ok\n",
		},
		{
			name:       "every check passes",
			checks:     map[string]health.Check{"DRA plugin": passes, "NRI plugin": passes},
			wantStatus: http.StatusOK,
			wantBody:   "ok\n",
		},
		{
			name:       "one check fails",
			checks:     map[string]health.Check{"DRA plugin": passes, "NRI plugin": fails},
			wantStatus: http.StatusServiceUnavailable,
			wantBody:   "NRI plugin: down\n",
		},
		{
			name:       "every check fails",
			checks:     map[string]health.Check{"NRI plugin": fails, "DRA plugin": fails},
			wantStatus: http.StatusServiceUnavailable,
			wantBody:   "DRA plugin: down\nNRI plugin: down\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			recorder := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, health.Path, nil)

			health.NewServer("", tt.checks).ServeHTTP(recorder, request)

			if recorder.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", recorder.Code, tt.wantStatus)
			}

			if recorder.Body.String() != tt.wantBody {
				t.Errorf("body = %q, want %q", recorder.Body.String(), tt.wantBody)
			}
		})
	}
}
