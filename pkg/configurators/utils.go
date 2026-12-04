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

package configurators

import (
	"encoding/hex"
	"math/rand/v2"
	"net"

	"github.com/lioneljouin/devicenetwork/pkg/names"
)

const (
	ifNameRandomLen = 8
)

func randomName() string {
	b := make([]byte, ifNameRandomLen)
	for i := range b {
		b[i] = byte(rand.IntN(256)) //nolint:gosec // not a secret
	}

	return hex.EncodeToString(b)[:ifNameRandomLen]
}

// randomHardwareAddress returns a random unicast, locally administered
// hardware address.
func randomHardwareAddress() net.HardwareAddr {
	address := make(net.HardwareAddr, 6)
	for i := range address {
		address[i] = byte(rand.IntN(256)) //nolint:gosec // not a secret
	}

	// Clear the multicast bit and set the locally administered bit.
	address[0] = address[0]&^0x01 | 0x02

	return address
}

// CounterSetName returns the name of the counter set of a host device, which
// the devices exposed for the host device consume.
func CounterSetName(hostDeviceName string) string {
	return names.DNSLabel(hostDeviceName)
}
