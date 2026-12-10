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

package store_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/lioneljouin/devicenetwork/pkg/store"
	resourcev1 "k8s.io/api/resource/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
)

const (
	driverName = "devicenetwork.io"
	nodeName   = "node-a"
)

// claim returns a ResourceClaim reserved for the pods, with the status of one
// device of the driver in the pool.
func claim(name string, driver string, pool string, pods ...types.UID) *resourcev1.ResourceClaim {
	result := &resourcev1.ResourceClaim{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID(name)},
		Status: resourcev1.ResourceClaimStatus{
			Devices: []resourcev1.AllocatedDeviceStatus{
				{Driver: driver, Pool: pool, Device: "device"},
			},
		},
	}

	for _, pod := range pods {
		result.Status.ReservedFor = append(result.Status.ReservedFor, resourcev1.ResourceClaimConsumerReference{
			Resource: "pods", Name: string(pod), UID: pod,
		})
	}

	return result
}

// added is a claim added to the store for a pod.
type added struct {
	pod   types.UID
	claim *resourcev1.ResourceClaim
}

// pods are the pods of the tests.
var pods = []types.UID{"pod-a", "pod-b"}

// stored returns the claims the store holds for each pod of the tests that
// has some.
func stored(memory *store.Memory) map[types.UID][]*resourcev1.ResourceClaim {
	result := map[types.UID][]*resourcev1.ResourceClaim{}

	for _, pod := range pods {
		claims := memory.Get(pod)
		if len(claims) != 0 {
			result[pod] = claims
		}
	}

	return result
}

func TestMemory_Add(t *testing.T) {
	claim1 := claim("claim-1", driverName, nodeName, "pod-a")
	claim2 := claim("claim-2", driverName, nodeName, "pod-a")
	claim3 := claim("claim-3", driverName, nodeName, "pod-b")

	claim1Updated := claim("claim-1", driverName, nodeName, "pod-a")
	claim1Updated.Status.Devices[0].Device = "updated"

	tests := []struct {
		name string
		add  []added
		want map[types.UID][]*resourcev1.ResourceClaim
	}{
		{
			name: "nothing",
			want: map[types.UID][]*resourcev1.ResourceClaim{},
		},
		{
			name: "one claim",
			add:  []added{{"pod-a", claim1}},
			want: map[types.UID][]*resourcev1.ResourceClaim{"pod-a": {claim1}},
		},
		{
			name: "two claims of one pod",
			add:  []added{{"pod-a", claim1}, {"pod-a", claim2}},
			want: map[types.UID][]*resourcev1.ResourceClaim{"pod-a": {claim1, claim2}},
		},
		{
			name: "claims of two pods",
			add:  []added{{"pod-a", claim1}, {"pod-b", claim3}},
			want: map[types.UID][]*resourcev1.ResourceClaim{"pod-a": {claim1}, "pod-b": {claim3}},
		},
		{
			name: "a claim added again takes the place of the one stored",
			add:  []added{{"pod-a", claim1}, {"pod-a", claim2}, {"pod-a", claim1Updated}},
			want: map[types.UID][]*resourcev1.ResourceClaim{"pod-a": {claim1Updated, claim2}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			memory := store.NewMemory()

			for _, add := range tt.add {
				memory.Add(add.pod, add.claim)
			}

			if diff := cmp.Diff(tt.want, stored(memory)); diff != "" {
				t.Errorf("claims stored mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestMemory_Delete(t *testing.T) {
	claim1 := claim("claim-1", driverName, nodeName, "pod-a")
	claim2 := claim("claim-2", driverName, nodeName, "pod-a")
	claim3 := claim("claim-3", driverName, nodeName, "pod-b")

	all := []added{{"pod-a", claim1}, {"pod-a", claim2}, {"pod-b", claim3}}

	tests := []struct {
		name   string
		add    []added
		delete []types.UID
		want   map[types.UID][]*resourcev1.ResourceClaim
	}{
		{
			name: "nothing",
			add:  all,
			want: map[types.UID][]*resourcev1.ResourceClaim{"pod-a": {claim1, claim2}, "pod-b": {claim3}},
		},
		{
			name:   "one of the two claims of a pod",
			add:    all,
			delete: []types.UID{"claim-1"},
			want:   map[types.UID][]*resourcev1.ResourceClaim{"pod-a": {claim2}, "pod-b": {claim3}},
		},
		{
			name:   "the two claims of a pod",
			add:    all,
			delete: []types.UID{"claim-1", "claim-2"},
			want:   map[types.UID][]*resourcev1.ResourceClaim{"pod-b": {claim3}},
		},
		{
			name:   "every claim",
			add:    all,
			delete: []types.UID{"claim-1", "claim-2", "claim-3"},
			want:   map[types.UID][]*resourcev1.ResourceClaim{},
		},
		{
			name:   "a claim that is not stored",
			add:    all,
			delete: []types.UID{"unknown"},
			want:   map[types.UID][]*resourcev1.ResourceClaim{"pod-a": {claim1, claim2}, "pod-b": {claim3}},
		},
		{
			name:   "a claim from an empty store",
			delete: []types.UID{"claim-1"},
			want:   map[types.UID][]*resourcev1.ResourceClaim{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			memory := store.NewMemory()

			for _, add := range tt.add {
				memory.Add(add.pod, add.claim)
			}

			for _, claimUID := range tt.delete {
				memory.Delete(claimUID)
			}

			if diff := cmp.Diff(tt.want, stored(memory)); diff != "" {
				t.Errorf("claims stored mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestMemory_Restore(t *testing.T) {
	prepared := claim("prepared", driverName, nodeName, "pod-a")
	prepared2 := claim("prepared-2", driverName, nodeName, "pod-a")
	preparedOther := claim("prepared-other", driverName, nodeName, "pod-b")

	notPrepared := claim("not-prepared", driverName, nodeName, "pod-a")
	notPrepared.Status.Devices = nil

	tests := []struct {
		name   string
		claims []*resourcev1.ResourceClaim
		want   map[types.UID][]*resourcev1.ResourceClaim
	}{
		{
			name: "no claim",
			want: map[types.UID][]*resourcev1.ResourceClaim{},
		},
		{
			name:   "a claim prepared by the driver on the node",
			claims: []*resourcev1.ResourceClaim{prepared},
			want:   map[types.UID][]*resourcev1.ResourceClaim{"pod-a": {prepared}},
		},
		{
			name:   "claims prepared for two pods",
			claims: []*resourcev1.ResourceClaim{prepared, prepared2, preparedOther},
			want:   map[types.UID][]*resourcev1.ResourceClaim{"pod-a": {prepared, prepared2}, "pod-b": {preparedOther}},
		},
		{
			name:   "a claim prepared on another node",
			claims: []*resourcev1.ResourceClaim{claim("other-node", driverName, "node-b", "pod-a")},
			want:   map[types.UID][]*resourcev1.ResourceClaim{},
		},
		{
			name:   "a claim prepared by another driver",
			claims: []*resourcev1.ResourceClaim{claim("other-driver", "other.driver", nodeName, "pod-a")},
			want:   map[types.UID][]*resourcev1.ResourceClaim{},
		},
		{
			name:   "a claim that is not reserved",
			claims: []*resourcev1.ResourceClaim{claim("not-reserved", driverName, nodeName)},
			want:   map[types.UID][]*resourcev1.ResourceClaim{},
		},
		{
			name:   "a claim reserved for two pods",
			claims: []*resourcev1.ResourceClaim{claim("shared", driverName, nodeName, "pod-a", "pod-b")},
			want:   map[types.UID][]*resourcev1.ResourceClaim{},
		},
		{
			name:   "a claim that is not prepared",
			claims: []*resourcev1.ResourceClaim{notPrepared},
			want:   map[types.UID][]*resourcev1.ResourceClaim{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			objects := make([]runtime.Object, 0, len(tt.claims))
			for _, claim := range tt.claims {
				objects = append(objects, claim)
			}

			memory := store.NewMemory()

			err := memory.Restore(t.Context(), fake.NewClientset(objects...), driverName, nodeName)
			if err != nil {
				t.Fatalf("Restore() failed: %v", err)
			}

			if diff := cmp.Diff(tt.want, stored(memory)); diff != "" {
				t.Errorf("claims stored mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
