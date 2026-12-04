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
	"net"
	"slices"
	"testing"

	"github.com/vishvananda/netlink"
	resourcev1 "k8s.io/api/resource/v1"
)

// expectConfigured checks the interface of the network data is up in the
// namespace of the handle, with the addresses and the hardware address of the
// network data.
func expectConfigured(t *testing.T, handle *netlink.Handle, networkData *resourcev1.NetworkDeviceData) {
	t.Helper()

	link, err := handle.LinkByName(networkData.InterfaceName)
	if err != nil {
		t.Fatalf("failed to get link %q: %v", networkData.InterfaceName, err)
	}

	if link.Attrs().Flags&net.FlagUp == 0 {
		t.Errorf("link %q is not up", networkData.InterfaceName)
	}

	if networkData.HardwareAddress != "" && link.Attrs().HardwareAddr.String() != networkData.HardwareAddress {
		t.Errorf("link %q has hardware address %s, want %s", networkData.InterfaceName, link.Attrs().HardwareAddr, networkData.HardwareAddress)
	}

	addresses, err := handle.AddrList(link, netlink.FAMILY_ALL)
	if err != nil {
		t.Fatalf("failed to list the addresses of link %q: %v", networkData.InterfaceName, err)
	}

	got := make([]string, 0, len(addresses))
	for _, address := range addresses {
		got = append(got, address.IPNet.String())
	}

	for _, ip := range networkData.IPs {
		if !slices.Contains(got, ip) {
			t.Errorf("link %q has addresses %v, want %s among them", networkData.InterfaceName, got, ip)
		}
	}
}

func TestRandomHardwareAddress(t *testing.T) {
	for range 100 {
		address := randomHardwareAddress()

		if len(address) != 6 {
			t.Fatalf("hardware address %s has %d bytes, want 6", address, len(address))
		}

		if address[0]&0x01 != 0 {
			t.Errorf("hardware address %s is multicast", address)
		}

		if address[0]&0x02 == 0 {
			t.Errorf("hardware address %s is not locally administered", address)
		}
	}
}
