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

package e2e_test

import (
	"flag"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var (
	macvlanNodeName      string
	macvlanInterfaceName string
	unusualInterfaceName string

	hostDeviceNodeName      string
	hostDeviceInterfaceName string
)

func init() {
	flag.StringVar(&macvlanNodeName, "e2e.macvlan-node-name", "", "Node with the interface to create macvlans on (required for macvlan tests)")
	flag.StringVar(&macvlanInterfaceName, "e2e.macvlan-interface-name", "", "Host interface name to create macvlans on (required for macvlan tests)")
	flag.StringVar(&unusualInterfaceName, "e2e.unusual-interface-name", "", "Host interface name, on the node of the macvlan tests, that is not a valid device name (required for DeviceNetwork tests)")
	flag.StringVar(&hostDeviceNodeName, "e2e.hostdevice-node-name", "", "Node with the interface to move into a Pod as a host device (required for host device tests)")
	flag.StringVar(&hostDeviceInterfaceName, "e2e.hostdevice-interface-name", "", "Host interface name to move into a Pod as a host device (required for host device tests)")
}

func TestE2E(t *testing.T) {
	RegisterFailHandler(Fail)

	// Without this, an Eventually given a context waits until the context is
	// done, and the context of a spec is never done.
	EnforceDefaultTimeoutsWhenUsingContexts()
	SetDefaultEventuallyTimeout(time.Minute)
	SetDefaultEventuallyPollingInterval(time.Second)
	SetDefaultConsistentlyDuration(15 * time.Second)
	SetDefaultConsistentlyPollingInterval(time.Second)

	RunSpecs(t, "E2E Suite")
}

var _ = BeforeSuite(func() {
	Expect(macvlanNodeName).NotTo(BeEmpty(), "--e2e.macvlan-node-name is required")
	Expect(macvlanInterfaceName).NotTo(BeEmpty(), "--e2e.macvlan-interface-name is required")
	Expect(unusualInterfaceName).NotTo(BeEmpty(), "--e2e.unusual-interface-name is required")
	Expect(hostDeviceNodeName).NotTo(BeEmpty(), "--e2e.hostdevice-node-name is required")
	Expect(hostDeviceInterfaceName).NotTo(BeEmpty(), "--e2e.hostdevice-interface-name is required")
})
