// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types contains dependency-free StratumSIM task results.
package types

// Port maps one observed simulator listener to a conventional management port.
type Port struct {
	Protocol   string `json:"protocol" yaml:"protocol"`
	Port       int    `json:"port" yaml:"port"`
	TargetPort int    `json:"target_port" yaml:"target_port"`
}

type Endpoint struct {
	Service string `json:"service" yaml:"service"`
	Address string `json:"address" yaml:"address"`
	DNSName string `json:"dns_name" yaml:"dns_name"`
	Ports   []Port `json:"ports" yaml:"ports"`
}

// Device contains observed endpoint routing, without credentials or invented
// identities. NICo enrollment remains a separate workflow.
type Device struct {
	Label                string    `json:"label" yaml:"label"`
	Type                 string    `json:"type" yaml:"type"`
	Rack                 string    `json:"rack,omitempty" yaml:"rack,omitempty"`
	BMC                  *Endpoint `json:"bmc,omitempty" yaml:"bmc,omitempty"`
	NVOS                 *Endpoint `json:"nvos,omitempty" yaml:"nvos,omitempty"`
	UnsupportedProtocols []string  `json:"unsupported_protocols,omitempty" yaml:"unsupported_protocols,omitempty"`
}

type BuilderExport struct {
	DatasetFile   string `json:"dataset_file" yaml:"dataset_file"`
	DraftID       string `json:"draft_id,omitempty" yaml:"draft_id,omitempty"`
	Revision      int    `json:"revision,omitempty" yaml:"revision,omitempty"`
	ContentSHA256 string `json:"content_sha256,omitempty" yaml:"content_sha256,omitempty"`
}

type Result struct {
	BuilderExport     *BuilderExport `json:"builder_export,omitempty" yaml:"builder_export,omitempty"`
	InitialUEFISecret string         `json:"initial_uefi_secret,omitempty" yaml:"initial_uefi_secret,omitempty"`
	EndpointMode      string         `json:"endpoint_mode" yaml:"endpoint_mode"`
	Namespace         string         `json:"namespace" yaml:"namespace"`
	Name              string         `json:"name" yaml:"name"`
	DatasetSHA256     string         `json:"dataset_sha256" yaml:"dataset_sha256"`
	APIURL            string         `json:"api_url,omitempty" yaml:"api_url,omitempty"`
	Devices           []Device       `json:"devices" yaml:"devices"`
	Planned           bool           `json:"planned" yaml:"planned"`
}

type DestroyResult struct {
	SkipReason string   `yaml:"skip_reason,omitempty"`
	Removed    []string `yaml:"removed"`
	Planned    bool     `yaml:"planned"`
}
