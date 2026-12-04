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

package host

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// Device represents a network device on the host.
// +k8s:deepcopy-gen=true
type Device struct {
	metav1.TypeMeta `json:",inline"`
	// Standard object's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// Specification of the desired behavior of the Device.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#spec-and-status
	// +optional
	Spec DeviceSpec `json:"spec"`
}

// DeviceSpec represents the specification of a network device on the host.
// +k8s:deepcopy-gen=true
type DeviceSpec struct {
	// The name of the device on the host.
	InterfaceName string `json:"interfaceName"`

	// The index of the device on the host.
	InterfaceIndex int `json:"interfaceIndex"`

	// RDMACapable indicates whether the device is RDMA-capable, i.e. its backing
	// PCI device exposes at least one RDMA (InfiniBand) device under
	// /sys/class/net/<if>/device/infiniband/.
	RDMACapable bool `json:"rdmaCapable"`

	// ParentIndex is the index of the parent device on the host.
	// 0 indicates that the device has no parent.
	ParentIndex int `json:"parentIndex"`

	// MasterIndex is the index of the master device on the host.
	// 0 indicates that the device has no master.
	MasterIndex int `json:"masterIndex"`

	// LinkLayerType is the link layer type of the device.
	// e.g. "Ethernet", "InfiniBand", "loopback", etc.
	LinkLayerType string `json:"linkLayerType"`

	// HardwareAddress is the hardware (MAC) address of the device.
	// Empty if the device has none.
	HardwareAddress string `json:"hardwareAddress,omitempty"`

	// DeviceType is the type of the device.
	// e.g. "bridge", "vlan", "macvlan", etc.
	DeviceType string `json:"deviceType"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// DeviceList is a list of Device resources.
// +k8s:deepcopy-gen=true
type DeviceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata"`

	Items []Device `json:"items"`
}
