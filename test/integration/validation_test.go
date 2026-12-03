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

package integration_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/lioneljouin/devicenetwork/apis/v1alpha1"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func celSelector(expression string) []v1alpha1.Selector {
	return []v1alpha1.Selector{{CEL: &v1alpha1.CELDeviceSelector{Expression: expression}}}
}

func randomIPAM(cidr string) []*v1alpha1.IPAM {
	return []*v1alpha1.IPAM{{Provider: v1alpha1.IPAMProviderRandom, Random: &v1alpha1.RandomIPAM{CIDR: cidr}}}
}

func nodeSelector(requirement v1.NodeSelectorRequirement) *v1.NodeSelector {
	return &v1.NodeSelector{
		NodeSelectorTerms: []v1.NodeSelectorTerm{
			{MatchExpressions: []v1.NodeSelectorRequirement{requirement}},
		},
	}
}

func macvlan(mode v1alpha1.MacvlanMode) *v1alpha1.DeviceNetwork {
	network := deviceNetwork()
	network.Spec.DeviceConfigurations[0].DeviceType = new(v1alpha1.DeviceTypeMacvlan)
	network.Spec.DeviceConfigurations[0].Macvlan = &v1alpha1.Macvlan{Mode: &mode}

	return network
}

func nodeFieldSelector(requirement v1.NodeSelectorRequirement) *v1.NodeSelector {
	return &v1.NodeSelector{
		NodeSelectorTerms: []v1.NodeSelectorTerm{
			{MatchFields: []v1.NodeSelectorRequirement{requirement}},
		},
	}
}

func invalidNodeSelector() *v1alpha1.DeviceNetwork {
	network := deviceNetwork()
	network.Spec.DeviceSelectors[0].NodeSelector = nodeSelector(v1.NodeSelectorRequirement{
		Key: v1.LabelHostname, Operator: "Near", Values: []string{"node"},
	})

	return network
}

func unusedDeviceSelector() *v1alpha1.DeviceNetwork {
	network := deviceNetwork()
	network.Spec.DeviceSelectors = append(network.Spec.DeviceSelectors, v1alpha1.DeviceSelector{Name: "unused"})

	return network
}

func selectorNotCompiling() *v1alpha1.DeviceNetwork {
	network := deviceNetwork()
	network.Spec.DeviceSelectors[0].Selectors = celSelector(`interfaceName ==`)

	return network
}

// TestValidation checks which DeviceNetworks the API accepts and which it
// refuses. A case starts from the valid DeviceNetwork of deviceNetwork and
// changes it: it must be accepted if wantErr is empty, and refused with an
// error containing wantErr otherwise, both when it is created and when an
// existing DeviceNetwork is updated to it.
func TestValidation(t *testing.T) {
	tests := []struct {
		name          string
		deviceNetwork *v1alpha1.DeviceNetwork
		wantErr       string
	}{
		{
			name:          "minimal",
			deviceNetwork: deviceNetwork(),
		},
		{
			name: "node selector",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].NodeSelector = nodeSelector(v1.NodeSelectorRequirement{
					Key: v1.LabelHostname, Operator: v1.NodeSelectorOpIn, Values: []string{"node"},
				})

				return network
			}(),
		},
		{
			name: "selector on the interface name",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].Selectors = celSelector(`interfaceName.startsWith("eth")`)

				return network
			}(),
		},
		{
			name: "selector on the RDMA capability",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].Selectors = celSelector(`rdmaCapable`)

				return network
			}(),
		},
		{
			name: "host device",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].DeviceType = new(v1alpha1.DeviceTypeHostDevice)
				network.Spec.DeviceConfigurations[0].HostDevice = &v1alpha1.HostDevice{}

				return network
			}(),
		},
		{
			name: "host device configuration without device type",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].HostDevice = &v1alpha1.HostDevice{}

				return network
			}(),
		},
		{
			name: "macvlan",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].DeviceType = new(v1alpha1.DeviceTypeMacvlan)
				network.Spec.DeviceConfigurations[0].Macvlan = &v1alpha1.Macvlan{Mode: new(v1alpha1.MacvlanModeBridge)}

				return network
			}(),
		},
		{
			name: "one device selector for several device configurations",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations = append(network.Spec.DeviceConfigurations,
					v1alpha1.DeviceConfiguration{Name: "other", DeviceSelectors: []string{"selector"}})

				return network
			}(),
		},
		{
			name: "several device selectors for one device configuration",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors = append(network.Spec.DeviceSelectors, v1alpha1.DeviceSelector{Name: "other"})
				network.Spec.DeviceConfigurations[0].DeviceSelectors = []string{"selector", "other"}

				return network
			}(),
		},
		{
			name: "random addresses",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.NetworkInterfaceConfiguration.IPAM = randomIPAM("10.0.0.0/24")

				return network
			}(),
		},
		{
			name: "four device selectors",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()

				for _, name := range []string{"a", "b", "c"} {
					network.Spec.DeviceSelectors = append(network.Spec.DeviceSelectors, v1alpha1.DeviceSelector{Name: name})
					network.Spec.DeviceConfigurations[0].DeviceSelectors = append(network.Spec.DeviceConfigurations[0].DeviceSelectors, name)
				}

				return network
			}(),
		},
		{
			name: "four device configurations",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()

				for _, name := range []string{"a", "b", "c"} {
					network.Spec.DeviceConfigurations = append(network.Spec.DeviceConfigurations,
						v1alpha1.DeviceConfiguration{Name: name, DeviceSelectors: []string{"selector"}})
				}

				return network
			}(),
		},
		{
			name: "several node selector terms",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].NodeSelector = nodeSelector(v1.NodeSelectorRequirement{
					Key: v1.LabelHostname, Operator: v1.NodeSelectorOpIn, Values: []string{"node"},
				})
				network.Spec.DeviceSelectors[0].NodeSelector.NodeSelectorTerms = append(
					network.Spec.DeviceSelectors[0].NodeSelector.NodeSelectorTerms,
					v1.NodeSelectorTerm{MatchExpressions: []v1.NodeSelectorRequirement{
						{Key: "example.com/network", Operator: v1.NodeSelectorOpExists},
						{Key: "example.com/speed", Operator: v1.NodeSelectorOpGt, Values: []string{"10"}},
					}})

				return network
			}(),
		},
		{
			name: "node selector on the node name",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].NodeSelector = &v1.NodeSelector{
					NodeSelectorTerms: []v1.NodeSelectorTerm{
						{MatchFields: []v1.NodeSelectorRequirement{
							{Key: "metadata.name", Operator: v1.NodeSelectorOpIn, Values: []string{"node"}},
						}},
					},
				}

				return network
			}(),
		},
		{
			name: "selector expression of the maximum length",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].Selectors = celSelector(
					`interfaceName == "` + strings.Repeat("x", v1alpha1.CELSelectorExpressionMaxLength-len(`interfaceName == ""`)) + `"`)

				return network
			}(),
		},
		{
			name: "macvlan without configuration",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].DeviceType = new(v1alpha1.DeviceTypeMacvlan)

				return network
			}(),
		},
		{
			name: "macvlan without mode",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].DeviceType = new(v1alpha1.DeviceTypeMacvlan)
				network.Spec.DeviceConfigurations[0].Macvlan = &v1alpha1.Macvlan{}

				return network
			}(),
		},
		{name: "macvlan in private mode", deviceNetwork: macvlan(v1alpha1.MacvlanModePrivate)},
		{name: "macvlan in vepa mode", deviceNetwork: macvlan(v1alpha1.MacvlanModeVepa)},
		{name: "macvlan in passthru mode", deviceNetwork: macvlan(v1alpha1.MacvlanModePassthru)},
		{name: "macvlan in source mode", deviceNetwork: macvlan(v1alpha1.MacvlanModeSource)},
		{
			name: "random IPv6 addresses",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.NetworkInterfaceConfiguration.IPAM = randomIPAM("2001:db8::/64")

				return network
			}(),
		},
		{
			name: "four ranges of random addresses",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.NetworkInterfaceConfiguration.IPAM = slices.Concat(
					randomIPAM("10.0.0.0/24"), randomIPAM("10.0.1.0/24"), randomIPAM("2001:db8::/64"), randomIPAM("2001:db8:1::/64"))

				return network
			}(),
		},
		{
			name: "names of the maximum length",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].Name = strings.Repeat("x", 63)
				network.Spec.DeviceConfigurations[0].Name = strings.Repeat("x", 63)
				network.Spec.DeviceConfigurations[0].DeviceSelectors = []string{strings.Repeat("x", 63)}

				return network
			}(),
		},
		{
			name: "no device selector",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors = nil

				return network
			}(),
			wantErr: "spec.deviceSelectors: Required value",
		},
		{
			name: "too many device selectors",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				for _, name := range []string{"a", "b", "c", "d"} {
					network.Spec.DeviceSelectors = append(network.Spec.DeviceSelectors, v1alpha1.DeviceSelector{Name: name})
				}

				return network
			}(),
			wantErr: "spec.deviceSelectors: Too many: 5: must have at most 4 items",
		},
		{
			name: "two device selectors with the same name",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors = append(network.Spec.DeviceSelectors, v1alpha1.DeviceSelector{Name: "selector"})

				return network
			}(),
			wantErr: "spec.deviceSelectors[1]: Duplicate value",
		},
		{
			name: "device selector without name",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].Name = ""

				return network
			}(),
			wantErr: "spec.deviceSelectors[0].name: Required value",
		},
		{
			name: "selector of no type",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].Selectors = []v1alpha1.Selector{{}}

				return network
			}(),
			wantErr: "spec.deviceSelectors[0].selectors[0]",
		},
		{
			name: "two selectors in a device selector",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].Selectors = append(celSelector(`rdmaCapable`), celSelector(`rdmaCapable`)...)

				return network
			}(),
			wantErr: "spec.deviceSelectors[0].selectors: Too many: 2: must have at most 1 item",
		},
		{
			name: "empty selector expression",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].Selectors = celSelector("")

				return network
			}(),
			wantErr: "spec.deviceSelectors[0].selectors[0].cel.expression",
		},
		{
			name: "too long selector expression",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].Selectors = celSelector(
					`interfaceName == "` + strings.Repeat("x", v1alpha1.CELSelectorExpressionMaxLength) + `"`)

				return network
			}(),
			wantErr: "spec.deviceSelectors[0].selectors[0].cel.expression: Too long",
		},
		{
			name: "no device configuration",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations = nil

				return network
			}(),
			wantErr: "spec.deviceConfigurations: Required value",
		},
		{
			name: "two device configurations with the same name",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations = append(network.Spec.DeviceConfigurations,
					v1alpha1.DeviceConfiguration{Name: "configuration", DeviceSelectors: []string{"selector"}})

				return network
			}(),
			wantErr: "spec.deviceConfigurations[1]: Duplicate value",
		},
		{
			name: "device configuration referencing no device selector",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].DeviceSelectors = nil

				return network
			}(),
			wantErr: "spec.deviceConfigurations[0].deviceSelectors: Required value",
		},
		{
			name: "device configuration referencing a device selector twice",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].DeviceSelectors = []string{"selector", "selector"}

				return network
			}(),
			wantErr: "spec.deviceConfigurations[0].deviceSelectors[1]: Duplicate value",
		},
		{
			name: "unknown device type",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].DeviceType = new(v1alpha1.DeviceType("Vlan"))

				return network
			}(),
			wantErr: `spec.deviceConfigurations[0].deviceType: Unsupported value: "Vlan"`,
		},
		{
			name: "unknown macvlan mode",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].DeviceType = new(v1alpha1.DeviceTypeMacvlan)
				network.Spec.DeviceConfigurations[0].Macvlan = &v1alpha1.Macvlan{Mode: new(v1alpha1.MacvlanMode("fast"))}

				return network
			}(),
			wantErr: `spec.deviceConfigurations[0].macvlan.mode: Unsupported value: "fast"`,
		},
		{
			name: "unknown address provider",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.NetworkInterfaceConfiguration.IPAM = []*v1alpha1.IPAM{{Provider: "Static"}}

				return network
			}(),
			wantErr: `spec.networkInterfaceConfiguration.ipam[0].provider: Unsupported value: "Static"`,
		},
		{
			name: "random addresses without range",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.NetworkInterfaceConfiguration.IPAM = []*v1alpha1.IPAM{{Provider: v1alpha1.IPAMProviderRandom}}

				return network
			}(),
			wantErr: "random is required when provider is Random",
		},
		{
			name: "range of random addresses with another provider",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.NetworkInterfaceConfiguration.IPAM = randomIPAM("10.0.0.0/24")
				network.Spec.NetworkInterfaceConfiguration.IPAM[0].Provider = v1alpha1.IPAMProviderDHCP

				return network
			}(),
			wantErr: "random is only allowed when provider is Random",
		},
		{
			name: "range of random addresses that is not a CIDR",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.NetworkInterfaceConfiguration.IPAM = randomIPAM("10.0.0.0")

				return network
			}(),
			wantErr: "must be a valid CIDR",
		},
		{
			name:          "device selector referenced by no device configuration",
			deviceNetwork: unusedDeviceSelector(),
			wantErr:       "every device selector must be referenced by at least one device configuration",
		},
		{
			name: "device configuration referencing an unknown device selector",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].DeviceSelectors = []string{"selector", "unknown"}

				return network
			}(),
			wantErr: "a device configuration can only reference the device selectors of the DeviceNetwork",
		},
		{
			name: "macvlan configuration without device type",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].Macvlan = &v1alpha1.Macvlan{}

				return network
			}(),
			wantErr: "macvlan can only be set when deviceType is Macvlan",
		},
		{
			name: "macvlan configuration of a host device",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].DeviceType = new(v1alpha1.DeviceTypeHostDevice)
				network.Spec.DeviceConfigurations[0].Macvlan = &v1alpha1.Macvlan{}

				return network
			}(),
			wantErr: "macvlan can only be set when deviceType is Macvlan",
		},
		{
			name: "host device configuration of a macvlan",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].DeviceType = new(v1alpha1.DeviceTypeMacvlan)
				network.Spec.DeviceConfigurations[0].HostDevice = &v1alpha1.HostDevice{}

				return network
			}(),
			wantErr: "hostDevice can only be set when deviceType is HostDevice",
		},
		{
			name:          "selector that does not compile",
			deviceNetwork: selectorNotCompiling(),
			wantErr:       "spec.deviceSelectors[0].selectors[0].cel.expression: Invalid value",
		},
		{
			name: "selector on an unknown attribute",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].Selectors = celSelector(`device.numa == 0`)

				return network
			}(),
			wantErr: "undeclared reference to 'device'",
		},
		{
			name: "selector that is not a condition",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].Selectors = celSelector(`interfaceName`)

				return network
			}(),
			wantErr: "must evaluate to a boolean",
		},
		{
			name: "node selector without value",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].NodeSelector = nodeSelector(v1.NodeSelectorRequirement{
					Key: v1.LabelHostname, Operator: v1.NodeSelectorOpIn,
				})

				return network
			}(),
			wantErr: "nodeSelector.matchExpressions: values must be specified when operator is In or NotIn",
		},
		{
			name: "node selector with an unknown operator",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].NodeSelector = nodeSelector(v1.NodeSelectorRequirement{
					Key: v1.LabelHostname, Operator: "Near", Values: []string{"node"},
				})

				return network
			}(),
			wantErr: "nodeSelector.matchExpressions: operator must be In, NotIn, Exists, DoesNotExist, Gt or Lt",
		},
		{
			name: "too many device configurations",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()

				for _, name := range []string{"a", "b", "c", "d"} {
					network.Spec.DeviceConfigurations = append(network.Spec.DeviceConfigurations,
						v1alpha1.DeviceConfiguration{Name: name, DeviceSelectors: []string{"selector"}})
				}

				return network
			}(),
			wantErr: "spec.deviceConfigurations: Too many: 5: must have at most 4 items",
		},
		{
			name: "device configuration without name",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].Name = ""

				return network
			}(),
			wantErr: "spec.deviceConfigurations[0].name: Required value",
		},
		{
			name: "too many ranges of addresses",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.NetworkInterfaceConfiguration.IPAM = slices.Concat(
					randomIPAM("10.0.0.0/24"), randomIPAM("10.0.1.0/24"), randomIPAM("10.0.2.0/24"),
					randomIPAM("10.0.3.0/24"), randomIPAM("10.0.4.0/24"))

				return network
			}(),
			wantErr: "spec.networkInterfaceConfiguration.ipam: Too many: 5: must have at most 4 items",
		},
		{
			name: "no address provider",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.NetworkInterfaceConfiguration.IPAM = []*v1alpha1.IPAM{{}}

				return network
			}(),
			wantErr: "spec.networkInterfaceConfiguration.ipam[0].provider: Required value",
		},
		{
			name: "empty range of random addresses",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.NetworkInterfaceConfiguration.IPAM = randomIPAM("")

				return network
			}(),
			wantErr: "spec.networkInterfaceConfiguration.ipam[0].random.cidr: Required value",
		},
		{
			name: "too long range of random addresses",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.NetworkInterfaceConfiguration.IPAM = randomIPAM("2001:0db8:0000:0000:0000:0000:0000:0000/0064")

				return network
			}(),
			wantErr: "spec.networkInterfaceConfiguration.ipam[0].random.cidr: Too long",
		},
		{
			name: "node selector without term",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].NodeSelector = &v1.NodeSelector{}

				return network
			}(),
			wantErr: "spec.deviceSelectors[0].nodeSelector.nodeSelectorTerms",
		},
		{
			name: "node selector with a value for Exists",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].NodeSelector = nodeSelector(v1.NodeSelectorRequirement{
					Key: v1.LabelHostname, Operator: v1.NodeSelectorOpExists, Values: []string{"node"},
				})

				return network
			}(),
			wantErr: "nodeSelector.matchExpressions: values may not be specified when operator is Exists or DoesNotExist",
		},
		{
			name: "node selector with two values for Gt",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].NodeSelector = nodeSelector(v1.NodeSelectorRequirement{
					Key: "example.com/speed", Operator: v1.NodeSelectorOpGt, Values: []string{"10", "100"},
				})

				return network
			}(),
			wantErr: "nodeSelector.matchExpressions: a single value must be specified when operator is Gt or Lt",
		},
		{
			name: "node selector with an invalid label key",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].NodeSelector = nodeSelector(v1.NodeSelectorRequirement{
					Key: "not a key", Operator: v1.NodeSelectorOpExists,
				})

				return network
			}(),
			wantErr: "nodeSelector.matchExpressions: key must be a valid label key",
		},
		{
			name: "node selector with an invalid label value",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].NodeSelector = nodeSelector(v1.NodeSelectorRequirement{
					Key: v1.LabelHostname, Operator: v1.NodeSelectorOpIn, Values: []string{"not a value"},
				})

				return network
			}(),
			wantErr: "nodeSelector.matchExpressions: values must be valid label values",
		},
		{
			name: "node selector on an unknown field",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].NodeSelector = &v1.NodeSelector{
					NodeSelectorTerms: []v1.NodeSelectorTerm{
						{MatchFields: []v1.NodeSelectorRequirement{
							{Key: "metadata.uid", Operator: v1.NodeSelectorOpIn, Values: []string{"node"}},
						}},
					},
				}

				return network
			}(),
			wantErr: "nodeSelector.matchFields: key must be metadata.name",
		},
		{
			name: "node selector on two node names",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].NodeSelector = &v1.NodeSelector{
					NodeSelectorTerms: []v1.NodeSelectorTerm{
						{MatchFields: []v1.NodeSelectorRequirement{
							{Key: "metadata.name", Operator: v1.NodeSelectorOpIn, Values: []string{"a", "b"}},
						}},
					},
				}

				return network
			}(),
			wantErr: "nodeSelector.matchFields: exactly one value must be specified",
		},
		{
			name: "node selector on a node name with an unknown operator",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].NodeSelector = nodeFieldSelector(v1.NodeSelectorRequirement{
					Key: "metadata.name", Operator: v1.NodeSelectorOpExists, Values: []string{"node"},
				})

				return network
			}(),
			wantErr: "nodeSelector.matchFields: operator must be In or NotIn",
		},
		{
			name: "node selector on an invalid node name",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].NodeSelector = nodeFieldSelector(v1.NodeSelectorRequirement{
					Key: "metadata.name", Operator: v1.NodeSelectorOpIn, Values: []string{"Not A Node"},
				})

				return network
			}(),
			wantErr: "nodeSelector.matchFields: values must be valid node names",
		},
		{
			name: "too long device selector name",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceSelectors[0].Name = strings.Repeat("x", 64)
				network.Spec.DeviceConfigurations[0].DeviceSelectors = []string{strings.Repeat("x", 64)}

				return network
			}(),
			wantErr: "spec.deviceSelectors[0].name: Too long",
		},
		{
			name: "too long device configuration name",
			deviceNetwork: func() *v1alpha1.DeviceNetwork {
				network := deviceNetwork()
				network.Spec.DeviceConfigurations[0].Name = strings.Repeat("x", 64)

				return network
			}(),
			wantErr: "spec.deviceConfigurations[0].name: Too long",
		},
	}

	// stored is a DeviceNetwork of the API server that each case is also
	// applied to as an update: the rules are the same when an object changes.
	stored, err := client.DevicenetworkV1alpha1().DeviceNetworks().Create(t.Context(), deviceNetwork(), metav1.CreateOptions{})
	if err != nil {
		t.Fatalf("failed to create the DeviceNetwork to update: %v", err)
	}

	t.Cleanup(func() {
		err := client.DevicenetworkV1alpha1().DeviceNetworks().Delete(context.Background(), stored.Name, metav1.DeleteOptions{})
		if err != nil {
			t.Errorf("failed to delete the DeviceNetwork to update: %v", err)
		}
	})

	check := func(t *testing.T, operation string, err error, wantErr string) {
		t.Helper()

		switch {
		case wantErr == "" && err != nil:
			t.Errorf("%s: the DeviceNetwork is refused: %v", operation, err)
		case wantErr != "" && err == nil:
			t.Errorf("%s: the DeviceNetwork is accepted, want an error containing %q", operation, wantErr)
		case wantErr != "" && !strings.Contains(err.Error(), wantErr):
			t.Errorf("%s: got error %q, want it to contain %q", operation, err, wantErr)
		}
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			check(t, "create", create(t.Context(), test.deviceNetwork), test.wantErr)

			updated := stored.DeepCopy()
			updated.Spec = test.deviceNetwork.Spec

			check(t, "update", update(t.Context(), updated), test.wantErr)
		})
	}
}
