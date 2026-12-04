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

// Package names builds the names of the objects the driver publishes.
package names

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strings"
)

const (
	// dnsLabelMaxLength is the maximum length of a DNS label (RFC 1123).
	dnsLabelMaxLength = 63
	// hashLength is the number of characters of the hash ending a name.
	hashLength = 10
)

// DNSLabel returns a DNS label (RFC 1123) that identifies the parts.
//
// The same parts always give the same name, and different parts give
// different names: the name ends with a hash of the parts. What precedes the
// hash is there for a person to read, it is the parts joined by a dash, with
// every character a DNS label does not allow replaced by a dash, cut to fit.
func DNSLabel(parts ...string) string {
	hash := sha256.New()

	// The length of each part is hashed with it: ("a-b", "c") and
	// ("a", "b-c") are different.
	for _, part := range parts {
		_ = binary.Write(hash, binary.BigEndian, uint64(len(part)))
		_, _ = hash.Write([]byte(part))
	}

	suffix := hex.EncodeToString(hash.Sum(nil))[:hashLength]

	readable := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		default:
			return '-'
		}
	}, strings.Join(parts, "-"))

	readable = strings.TrimLeft(readable, "-")
	if len(readable) > dnsLabelMaxLength-hashLength-1 {
		readable = readable[:dnsLabelMaxLength-hashLength-1]
	}

	readable = strings.TrimRight(readable, "-")
	if readable == "" {
		return suffix
	}

	return readable + "-" + suffix
}
