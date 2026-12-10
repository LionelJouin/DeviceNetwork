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

// Package store implements an in-memory store of ResourceClaims of pods.
package store

import (
	"context"
	"fmt"
	"slices"
	"sync"

	resourcev1 "k8s.io/api/resource/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
)

// Memory implements an in-memory store of the ResourceClaims prepared for the
// pods of the node.
//
// What it holds is also in the status of the ResourceClaims: it is filled
// from there when the driver starts.
type Memory struct {
	mu           sync.RWMutex
	podResources map[types.UID][]*resourcev1.ResourceClaim
}

// NewMemory returns a new in-memory store of ResourceClaims of pods.
func NewMemory() *Memory {
	return &Memory{
		podResources: map[types.UID][]*resourcev1.ResourceClaim{},
	}
}

// Restore stores the ResourceClaims the driver prepared on the node before it
// started: the ones reserved for a pod that have the status of a device of
// the driver in the pool of the node.
func (m *Memory) Restore(ctx context.Context, kubeClient kubernetes.Interface, driverName string, nodeName string) error {
	claims, err := kubeClient.ResourceV1().ResourceClaims(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("failed to list the resource claims: %w", err)
	}

	for _, claim := range claims.Items {
		prepared := slices.ContainsFunc(claim.Status.Devices, func(device resourcev1.AllocatedDeviceStatus) bool {
			return device.Driver == driverName && device.Pool == nodeName
		})

		if !prepared || len(claim.Status.ReservedFor) != 1 {
			continue
		}

		m.Add(claim.Status.ReservedFor[0].UID, &claim)
	}

	return nil
}

// Add stores the given ResourceClaim for the given pod UID, in place of the
// one it holds if it was already stored.
func (m *Memory) Add(podUID types.UID, claim *resourcev1.ResourceClaim) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for i, storedClaim := range m.podResources[podUID] {
		if claim.UID == storedClaim.UID {
			m.podResources[podUID][i] = claim

			return
		}
	}

	m.podResources[podUID] = append(m.podResources[podUID], claim)
}

// Get returns the ResourceClaims stored for the given pod UID.
func (m *Memory) Get(podUID types.UID) []*resourcev1.ResourceClaim {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return slices.Clone(m.podResources[podUID])
}

// Delete removes the ResourceClaim with the given UID.
func (m *Memory) Delete(claimUID types.UID) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for podUID, claims := range m.podResources {
		claims = slices.DeleteFunc(claims, func(claim *resourcev1.ResourceClaim) bool {
			return claim.UID == claimUID
		})

		if len(claims) == 0 {
			delete(m.podResources, podUID)

			continue
		}

		m.podResources[podUID] = claims
	}
}
