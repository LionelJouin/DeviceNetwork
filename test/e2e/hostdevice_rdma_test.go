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
	"context"
	"fmt"
	"strings"

	"github.com/lioneljouin/devicenetwork/test/e2e/framework"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("HostDevice RDMA", Label("hostdevice", "rdma"), func() {
	f := framework.New("rdma")

	It("moves the interface into the Pod with a working RDMA device and restores it on deletion", Label("hostdevice-rdma-attach"), func(ctx context.Context) {
		network := f.CreateDeviceNetwork(ctx, framework.HostDeviceNetwork(hostDeviceNodeName, "rdmaCapable"))

		By("checking exactly one RDMA-capable interface is published")
		Eventually(f.PublishedDevices).WithContext(ctx).WithArguments(network).Should(HaveLen(1))

		pod := framework.Pod(hostDeviceNodeName)
		pod = f.RunPod(ctx, pod, framework.ClaimTemplate(network))

		// The link state is not checked: the emulated NIC of the test cluster
		// has no interrupt to give its queues and cannot be set up.
		By("checking the interface is inside the Pod with what the claim reports")
		status := f.ClaimStatus(ctx, pod)
		interfaceName := status.InterfaceName
		Eventually(f.Interfaces).WithContext(ctx).WithArguments(pod).Should(
			HaveKeyWithValue(interfaceName, framework.HaveAddresses(status)))

		By("checking an RDMA device is bound to the interface inside the Pod")
		// An RDMA device is bound to the interface when one of its port GID
		// backlinks (gid_attrs/ndevs/*) names it. The interface only exists
		// inside the Pod, so a match proves the Pod can use that RDMA device.
		Eventually(func(ctx context.Context) (string, error) {
			stdout, err := f.Exec(ctx, pod, "sh", "-c", fmt.Sprintf(
				`for f in /sys/class/infiniband/*/ports/*/gid_attrs/ndevs/*; do if [ "$(cat "$f" 2>/dev/null)" = %q ]; then echo "$f"; fi; done`,
				interfaceName))

			return strings.TrimSpace(stdout), err
		}).WithContext(ctx).ShouldNot(BeEmpty())

		By("checking the device stays published while claimed")
		// A device moved into a Pod stays in the ResourceSlice: it is only
		// removed when it is removed from the machine.
		Consistently(f.PublishedDevices).WithContext(ctx).WithArguments(network).Should(HaveLen(1))

		f.DeletePod(ctx, pod)

		// The device still matches the rdmaCapable selector only if it comes
		// back to the host with its RDMA device.
		By("checking the device is still published as RDMA-capable")
		Eventually(f.PublishedDevices).WithContext(ctx).WithArguments(network).Should(HaveLen(1))
	})
})
