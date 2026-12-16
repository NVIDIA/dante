// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

// Target identifies the fleet attachment across a standalone destroy or a checkpoint.
type Target struct {
	Name               string `yaml:"name" json:"name" helptext:"Fleet ownership label"`
	SiteID             string `yaml:"site_id" json:"site_id" helptext:"Paired NICo site UUID"`
	Namespace          string `yaml:"namespace" json:"namespace" helptext:"Core namespace"`
	CoreDeployment     string `yaml:"core_deployment" json:"core_deployment" helptext:"Core Deployment carrying Devlab"`
	CoreService        string `yaml:"core_service" json:"core_service" helptext:"Paired Core Service"`
	RMSNamespace       string `yaml:"rms_namespace" json:"rms_namespace" helptext:"RMS namespace used by this fleet"`
	SimulatorNamespace string `yaml:"simulator_namespace" json:"simulator_namespace" helptext:"StratumSIM namespace"`
	SimulatorName      string `yaml:"simulator_name" json:"simulator_name" helptext:"StratumSIM deployment name"`
	AgentNamespace     string `yaml:"site_agent_namespace" json:"site_agent_namespace" helptext:"Paired site agent namespace"`
	AgentConfigMap     string `yaml:"site_agent_config_map" json:"site_agent_config_map" helptext:"Paired site agent ConfigMap"`
}

// Router configures the Incus fabric used by a guestless fleet.
type Router struct {
	Switches               []EthernetSwitch `yaml:"switches,omitempty" json:"switches,omitempty" helptext:"Ethernet switch instances and physical links derived from equipment"`
	DPUOSImageFingerprint  string           `yaml:"dpu_os_image_fingerprint,omitempty" json:"dpu_os_image_fingerprint,omitempty" helptext:"Pinned Incus DPU worker image initialized with the attached BlueField hardware before bootstrap"`
	HostOSImageFingerprint string           `yaml:"host_os_image_fingerprint,omitempty" json:"host_os_image_fingerprint,omitempty" helptext:"Pinned upstream Scout Incus image for hosts initialized from live Stratum hardware"`
	Name                   string           `yaml:"name" json:"name" helptext:"Fleet-owned Incus router instance"`
	ImageFingerprint       string           `yaml:"image_fingerprint" json:"image_fingerprint" helptext:"Full fingerprint of a local Debian system image with systemd and apt"`
	RouterID               string           `yaml:"router_id" json:"router_id" helptext:"Unique IPv4 loopback of this ToR"`
	ASN                    uint32           `yaml:"asn" json:"asn" helptext:"Local BGP autonomous system accepted by the worker HBN peers"`
	Workers                []string         `yaml:"workers" json:"workers" helptext:"Exact fleet-owned Incus worker names; each receives two dedicated links"`
}

type EthernetSwitch struct {
	Name     string         `yaml:"name" json:"name"`
	Rack     string         `yaml:"rack" json:"rack"`
	RouterID string         `yaml:"router_id" json:"router_id"`
	Ports    []EthernetPort `yaml:"ports" json:"ports"`
}

type EthernetPort struct {
	Port      string `yaml:"port" json:"port"`
	NIC       string `yaml:"nic" json:"nic"`
	Instance  string `yaml:"instance" json:"instance"`
	Equipment string `yaml:"equipment" json:"equipment"`
}

// TenantEndpoint selects the DPF-managed Kamaji API for guestless workers.
type TenantEndpoint struct {
	Cluster   string `yaml:"cluster" helptext:"DPF cluster and Kamaji control plane name"`
	Namespace string `yaml:"namespace" helptext:"Namespace of the selected DPUCluster"`
	Address   string `yaml:"address" helptext:"Worker-reachable IPv4 address of the management control plane"`
}

// ChartRegistry supplies the registry addresses for DPF's private OCI chart reader.
type ChartRegistry struct {
	Namespace string `yaml:"namespace" json:"namespace" helptext:"DPF service controller namespace"`
	Registry  string `yaml:"registry" json:"registry" helptext:"DNS host and port used in OCI chart references"`
	Endpoint  string `yaml:"endpoint" json:"endpoint" helptext:"Pod-reachable host and port of the HTTP registry"`
}

// DPFAccess identifies the DevLab services needed by NICo's DPF resources.
type DPFAccess struct {
	Fleet          string         `yaml:"fleet" helptext:"Owner of the DevLab chart reader"`
	NetworkImage   string         `yaml:"network_image,omitempty" helptext:"Published image used to serve private charts to DPF"`
	TenantEndpoint TenantEndpoint `yaml:"tenant_endpoint,omitempty" helptext:"Kamaji tenant API used by DPF services"`
	ChartRegistry  ChartRegistry  `yaml:"chart_registry,omitempty" helptext:"Private registry used for DPF service charts"`
}
