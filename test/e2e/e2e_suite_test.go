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

	devicenetworkclientset "github.com/lioneljouin/devicenetwork/pkg/client/clientset/versioned"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

var (
	kubeClient          kubernetes.Interface
	deviceNetworkClient devicenetworkclientset.Interface
	// restConfig is the loaded REST config, kept so tests can open exec streams
	// into pods via remotecommand.
	restConfig *rest.Config

	macvlanNodeName      string
	macvlanInterfaceName string

	hostDeviceNodeName      string
	hostDeviceInterfaceName string
)

// testImage is the container image of the Pods created by the specs.
// renovate: datasource=docker depName=alpine
const testImage = "alpine:3.24.4"

func init() {
	flag.StringVar(&macvlanNodeName, "e2e.macvlan-node-name", "", "Node with the interface to create macvlans on (required for macvlan tests)")
	flag.StringVar(&macvlanInterfaceName, "e2e.macvlan-interface-name", "", "Host interface name to create macvlans on (required for macvlan tests)")
	flag.StringVar(&hostDeviceNodeName, "e2e.hostdevice-node-name", "", "Node with the interface to move into a Pod as a host device (required for host device tests)")
	flag.StringVar(&hostDeviceInterfaceName, "e2e.hostdevice-interface-name", "", "Host interface name to move into a Pod as a host device (required for host device tests)")
}

func TestE2E(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "E2E Suite")
}

var _ = BeforeSuite(func() {
	Expect(macvlanNodeName).NotTo(BeEmpty(), "--e2e.macvlan-node-name is required")
	Expect(macvlanInterfaceName).NotTo(BeEmpty(), "--e2e.macvlan-interface-name is required")
	Expect(hostDeviceNodeName).NotTo(BeEmpty(), "--e2e.hostdevice-node-name is required")
	Expect(hostDeviceInterfaceName).NotTo(BeEmpty(), "--e2e.hostdevice-interface-name is required")

	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	configOverrides := &clientcmd.ConfigOverrides{}
	kubeConfig := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, configOverrides)

	cfg, err := kubeConfig.ClientConfig()
	Expect(err).NotTo(HaveOccurred(), "failed to load kubeconfig")
	restConfig = cfg

	kubeClient, err = kubernetes.NewForConfig(cfg)
	Expect(err).NotTo(HaveOccurred())

	deviceNetworkClient, err = devicenetworkclientset.NewForConfig(cfg)
	Expect(err).NotTo(HaveOccurred())
})
