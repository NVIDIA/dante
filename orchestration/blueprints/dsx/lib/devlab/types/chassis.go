// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

import "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"

// ScoutBoot binds the booting host to its NICo interface and live hardware.
type ScoutBoot struct {
	Host        string `json:"host"`
	Serial      string `json:"serial"`
	MAC         string `json:"mac"`
	InterfaceID string `json:"interface_id"`
}

// Chassis associates one compute tray with the PCIe DPU in its equipment record.
type Chassis struct {
	RackSerial   string               `json:"rack_serial,omitempty"`
	RackPosition *uint8               `json:"rack_position,omitempty"`
	DPUEquipment string               `json:"dpu_equipment,omitempty"`
	Secondary    bool                 `json:"secondary,omitempty"`
	Slot         string               `json:"slot,omitempty"`
	Provisioning *ProvisioningNetwork `json:"provisioning,omitempty"`
	NVLink       *NVLinkPeer          `json:"nvlink,omitempty"`
	ConnectXMAC  string               `json:"connectx_mac,omitempty"`
	ConnectX     string               `json:"connectx,omitempty"`
	Name         string               `json:"name"`
	HostPFMAC    string               `json:"host_pf_mac"`
	Worker       string               `json:"worker"`
	Host         BMC                  `json:"host"`
	DPU          BMC                  `json:"dpu"`
}

// ProvisioningNetwork connects native role images to the site's stock services.
type ProvisioningNetwork struct {
	Underlay     string `json:"underlay"`
	AdminGateway string `json:"admin_gateway"`
	DHCP         string `json:"dhcp"`
	PXE          string `json:"pxe"`
	API          string `json:"api"`
}

// NVLinkPeer describes the rack backplane peer and its Ethernet management endpoints.
type NVLinkPeer struct {
	Rack   string `json:"rack"`
	Switch string `json:"switch"`
	BMC    string `json:"bmc"`
	NVOS   string `json:"nvos"`
}

// RackDevice represents one shared piece of equipment in the Incus rack.
type RackDevice struct {
	NVOSRackSerial string  `json:"nvos_rack_serial,omitempty"`
	Name           string  `json:"name"`
	Rack           string  `json:"rack"`
	Role           string  `json:"role"`
	BMC            BMC     `json:"bmc"`
	NVOS           string  `json:"nvos,omitempty"`
	NVOSMAC        string  `json:"nvos_mac,omitempty"`
	NVOSVersion    string  `json:"nvos_version,omitempty"`
	NVOSPorts      []int   `json:"nvos_ports,omitempty"`
	NVOSTrayIndex  *uint32 `json:"nvos_tray_index,omitempty"`
}

type BMC struct {
	RustRedfish  bool                `json:"rust_redfish,omitempty"`
	LocalRedfish bool                `json:"local_redfish,omitempty"`
	Hardware     *api.HardwareDevice `json:"hardware,omitempty"`
	Image        string              `json:"image,omitempty"`
	BackendIP    string              `json:"backend_ip,omitempty"`
	Serial       string              `json:"serial"`
	MAC          string              `json:"mac,omitempty"`
	Address      string              `json:"address"`
	Port         int                 `json:"port"`
}
