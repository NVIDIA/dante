// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package dataset defines secret-free dataset report contracts shared by tasks
// and the NICo client without importing the workflow runtime.
package dataset

import "encoding/json"

type Manifest struct {
	SHA256     string          `json:"sha256" yaml:"sha256"`
	Name       string          `json:"name" yaml:"name"`
	Equipment  []Equipment     `json:"equipment" yaml:"equipment"`
	Racks      []string        `json:"racks" yaml:"racks"`
	TypeCounts map[string]int  `json:"type_counts" yaml:"type_counts"`
	Payload    json.RawMessage `json:"-" yaml:"-"`
}

type Equipment struct {
	Label     string     `json:"label" yaml:"label"`
	Type      string     `json:"type" yaml:"type"`
	Parent    string     `json:"parent,omitempty" yaml:"parent,omitempty"`
	Container string     `json:"container,omitempty" yaml:"container,omitempty"`
	Enabled   bool       `json:"enabled" yaml:"enabled"`
	Protocols []Protocol `json:"protocols,omitempty" yaml:"protocols,omitempty"`
}

type Protocol struct {
	Type    string `json:"type" yaml:"type"`
	Address string `json:"address" yaml:"address"`
	Port    int    `json:"port" yaml:"port"`
}

type Result struct {
	SourceFile string   `json:"source_file,omitempty" yaml:"source_file,omitempty"`
	Manifest   Manifest `json:"manifest" yaml:"manifest"`
	Loaded     bool     `json:"loaded" yaml:"loaded"`
	Reused     bool     `json:"reused" yaml:"reused"`
	Running    int      `json:"running" yaml:"running"`
}

type Hardware struct {
	Label          string   `json:"label" yaml:"label"`
	Type           string   `json:"type" yaml:"type"`
	Systems        []System `json:"systems" yaml:"systems"`
	BMCMACs        []string `json:"bmc_macs" yaml:"bmc_macs"`
	Error          string   `json:"error,omitempty" yaml:"error,omitempty"`
	RedfishAddress string   `json:"redfish_address" yaml:"redfish_address"`
	RedfishPort    int      `json:"redfish_port" yaml:"redfish_port"`
	// Run-local identity leaf paths, never restored from a saved report.
	IdentityResources map[string]map[string]string `json:"-" yaml:"-"`
}

type System struct {
	URI      string   `json:"uri" yaml:"uri"`
	UUID     string   `json:"uuid" yaml:"uuid"`
	Serial   string   `json:"serial" yaml:"serial"`
	Model    string   `json:"model" yaml:"model"`
	HostMACs []string `json:"host_macs" yaml:"host_macs"`
}

type Compatibility struct {
	Planned       bool        `json:"planned,omitempty" yaml:"planned,omitempty"`
	SHA256        string      `json:"sha256" yaml:"sha256"`
	SelectedRacks []string    `json:"selected_racks" yaml:"selected_racks"`
	Hardware      []Hardware  `json:"hardware" yaml:"hardware"`
	Issues        []string    `json:"issues" yaml:"issues"`
	Model         *Model      `json:"model,omitempty" yaml:"model,omitempty"`
	Router        string      `json:"router,omitempty" yaml:"router,omitempty"`
	Enrollment    *Enrollment `json:"enrollment,omitempty" yaml:"enrollment,omitempty"`
}

type Enrollment struct {
	Records          []Registration            `json:"records" yaml:"records"`
	ExpectedVerified bool                      `json:"expected_verified" yaml:"expected_verified"`
	ManagedVerified  bool                      `json:"managed_verified" yaml:"managed_verified"`
	UIVerified       bool                      `json:"ui_verified" yaml:"ui_verified"`
	Endpoints        []Endpoint                `json:"endpoints,omitempty" yaml:"endpoints,omitempty"`
	Links            []DeviceLink              `json:"links,omitempty" yaml:"links,omitempty"`
	Hosts            map[string]HostEnrollment `json:"hosts,omitempty" yaml:"hosts,omitempty"`
}

type HostEnrollment struct {
	MachineID        string   `json:"machine_id" yaml:"machine_id"`
	State            string   `json:"state" yaml:"state"`
	SimulatedActions []string `json:"simulated_actions,omitempty" yaml:"simulated_actions,omitempty"`
}

type UIInventory struct {
	Resources map[string]string `json:"resources" yaml:"resources"`
	Instances map[string]string `json:"instances,omitempty" yaml:"instances,omitempty"`
	Statuses  map[string]string `json:"statuses,omitempty" yaml:"statuses,omitempty"`
}

type DeviceLink struct {
	Label       string `json:"label" yaml:"label"`
	Role        string `json:"role" yaml:"role"`
	ExpectedID  string `json:"expected_id" yaml:"expected_id"`
	DeviceID    string `json:"device_id" yaml:"device_id"`
	Provisional bool   `json:"provisional" yaml:"provisional"`
}

type Endpoint struct {
	Address string `json:"address" yaml:"address"`
	State   string `json:"preingestion_state" yaml:"preingestion_state"`
	Report  struct {
		Type      string `json:"endpoint_type" yaml:"endpoint_type"`
		MachineID string `json:"machine_id" yaml:"machine_id"`
		Error     string `json:"last_exploration_error" yaml:"last_exploration_error"`
	} `json:"report" yaml:"report"`
}

type Registration struct {
	Label      string `json:"label" yaml:"label"`
	Role       string `json:"role" yaml:"role"`
	ExpectedID string `json:"expected_id" yaml:"expected_id"`
	Reused     bool   `json:"reused" yaml:"reused"`
	Verified   bool   `json:"verified" yaml:"verified"`
}

// Model records the explicit lab identity projection, not discovered hardware.
// Source SHA identifies the input; identities use the equipment label and remain
// stable when unrelated records or formatting change in that input.
type Model struct {
	Version     string   `json:"version" yaml:"version"`
	Devices     []Device `json:"devices" yaml:"devices"`
	Assumptions []string `json:"assumptions" yaml:"assumptions"`
}

type Device struct {
	Label             string `json:"label" yaml:"label"`
	Type              string `json:"type" yaml:"type"`
	Rack              string `json:"rack" yaml:"rack"`
	Role              string `json:"role" yaml:"role"`
	SourceSystem      System `json:"source_system" yaml:"source_system"`
	SystemUUID        string `json:"system_uuid,omitempty" yaml:"system_uuid,omitempty"`
	ExpectedSerial    string `json:"expected_serial" yaml:"expected_serial"`
	BMCMAC            string `json:"bmc_mac" yaml:"bmc_mac"`
	HostMAC           string `json:"host_mac,omitempty" yaml:"host_mac,omitempty"`
	BMCAddress        string `json:"bmc_address" yaml:"bmc_address"`
	RedfishPort       int    `json:"redfish_port" yaml:"redfish_port"`
	SourceRedfishPort int    `json:"source_redfish_port" yaml:"source_redfish_port"`
}
