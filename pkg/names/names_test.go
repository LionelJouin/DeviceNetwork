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

package names_test

import (
	"strings"
	"testing"

	"github.com/lioneljouin/devicenetwork/pkg/names"
	"k8s.io/apimachinery/pkg/util/validation"
)

// TestDNSLabel checks the name of each case, and that no two cases have the
// same one. The interface names are ones Linux accepts: anything of at most
// 15 bytes without a slash, a colon, a percent sign or a space.
func TestDNSLabel(t *testing.T) {
	tests := []struct {
		name  string
		parts []string
		// want is the whole name, hash included: a name that changes from
		// one version of the driver to the next is not stable.
		want string
	}{
		{
			name:  "joins the parts",
			parts: []string{"net1", "macvlan", "eth0"},
			want:  "net1-macvlan-eth0-1876dcf320",
		},
		{
			name:  "hashes where a part ends, first",
			parts: []string{"a-b", "c", "eth0"},
			want:  "a-b-c-eth0-095ffec7fd",
		},
		{
			name:  "hashes where a part ends, second",
			parts: []string{"a", "b-c", "eth0"},
			want:  "a-b-c-eth0-d90a64e377",
		},
		{
			name:  "hashes an empty part, first",
			parts: []string{"a", "", "b"},
			want:  "a--b-9f681f2597",
		},
		{
			name:  "hashes an empty part, second",
			parts: []string{"a", "b", ""},
			want:  "a-b-64778c1b58",
		},
		{
			name:  "lowers the case",
			parts: []string{"net1", "macvlan", "ETH0"},
			want:  "net1-macvlan-eth0-b75c435da9",
		},
		{
			name:  "replaces a dot",
			parts: []string{"net1", "macvlan", "eth0.1"},
			want:  "net1-macvlan-eth0-1-4330f873cf",
		},
		{
			name:  "replaces an underscore",
			parts: []string{"net1", "macvlan", "eth0_1"},
			want:  "net1-macvlan-eth0-1-beb7c9b11f",
		},
		{
			name:  "replaces an at sign",
			parts: []string{"net1", "macvlan", "eth@0"},
			want:  "net1-macvlan-eth-0-a9d751b1c3",
		},
		{
			name:  "replaces symbols",
			parts: []string{"net1", "macvlan", "a!$*&=+~#"},
			want:  "net1-macvlan-a-d31e2acb89",
		},
		{
			name:  "replaces other symbols",
			parts: []string{"net1", "macvlan", "a!$*&=+~_"},
			want:  "net1-macvlan-a-9196b622c0",
		},
		{
			name:  "replaces characters that are not ASCII",
			parts: []string{"net1", "macvlan", "ét€"},
			want:  "net1-macvlan--t-aa63611713",
		},
		{
			name:  "replaces an emoji",
			parts: []string{"net1", "macvlan", "🙂"},
			want:  "net1-macvlan-6bf7b869e3",
		},
		{
			name:  "replaces two characters inside",
			parts: []string{"net1", "macvlan", "a..b"},
			want:  "net1-macvlan-a--b-f2244c6ed4",
		},
		{
			name:  "keeps a dash inside",
			parts: []string{"net1", "macvlan", "a.-b"},
			want:  "net1-macvlan-a--b-1eceefdb4b",
		},
		{
			name:  "drops a trailing dot",
			parts: []string{"net1", "macvlan", "a."},
			want:  "net1-macvlan-a-d9f3bc7363",
		},
		{
			name:  "drops two trailing dots",
			parts: []string{"net1", "macvlan", "a.."},
			want:  "net1-macvlan-a-a4c2875eb0",
		},
		{
			name:  "drops a trailing dash",
			parts: []string{"net1", "macvlan", "trail-"},
			want:  "net1-macvlan-trail-7ef76ea7a7",
		},
		{
			name:  "drops a leading dot",
			parts: []string{".a"},
			want:  "a-41ee521b4e",
		},
		{
			name:  "drops two leading dots",
			parts: []string{"..a"},
			want:  "a-13fa42d416",
		},
		{
			name:  "drops a leading dash",
			parts: []string{"-lead"},
			want:  "lead-6299330189",
		},
		{
			name:  "keeps only the hash of dots",
			parts: []string{"..."},
			want:  "88f13a6b87",
		},
		{
			name:  "keeps only the hash of underscores",
			parts: []string{"___"},
			want:  "00e3de9dce",
		},
		{
			name:  "keeps only the hash of no part",
			parts: nil,
			want:  "e3b0c44298",
		},
		{
			name:  "cuts what is too long",
			parts: []string{strings.Repeat("a", 63), "macvlan", "eth0"},
			want:  strings.Repeat("a", 52) + "-c1e2ba7593",
		},
		{
			name:  "hashes what is cut",
			parts: []string{strings.Repeat("a", 63), "macvlan", "eth1"},
			want:  strings.Repeat("a", 52) + "-0093b788f6",
		},
	}

	// Keep track of seen DNS labels to ensure uniqueness
	seen := map[string]string{}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := names.DNSLabel(tt.parts...)

			if got != tt.want {
				t.Errorf("DNSLabel() = %q, want %q", got, tt.want)
			}

			if errs := validation.IsDNS1123Label(got); len(errs) != 0 {
				t.Errorf("DNSLabel() = %q is not a DNS label: %v", got, errs)
			}

			if other, ok := seen[got]; ok {
				t.Errorf("DNSLabel() = %q, the name of case %q", got, other)
			}

			seen[got] = tt.name
		})
	}
}
