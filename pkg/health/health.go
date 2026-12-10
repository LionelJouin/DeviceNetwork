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

// Package health reports over HTTP whether the driver can serve.
package health

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Path is the path the health is served at.
const Path = "/healthz"

// Check returns an error when a part of the driver cannot serve.
type Check func(ctx context.Context) error

// Server answers the probes of the kubelet.
type Server struct {
	address string
	checks  map[string]Check
}

// NewServer creates a server listening on the address. The driver is healthy
// when no check, given by name, returns an error.
func NewServer(address string, checks map[string]Check) *Server {
	return &Server{
		address: address,
		checks:  checks,
	}
}

// Run serves the health until the context is done.
func (s *Server) Run(ctx context.Context) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", s.address)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", s.address, err)
	}

	mux := http.NewServeMux()
	mux.Handle(Path, s)

	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		<-ctx.Done()

		_ = server.Close()
	}()

	err = server.Serve(listener)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("failed to serve the health: %w", err)
	}

	return nil
}

// ServeHTTP answers 200 when every check passes, and 503 with the error of
// each failing check otherwise.
func (s *Server) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	var failures []string

	for name, check := range s.checks {
		err := check(request.Context())
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", name, err))
		}
	}

	if len(failures) == 0 {
		_, _ = fmt.Fprintln(writer, "ok")

		return
	}

	slices.Sort(failures)

	http.Error(writer, strings.Join(failures, "\n"), http.StatusServiceUnavailable)
}
