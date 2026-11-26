// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"

type Config struct {
	Skip                     *bool  `yaml:"skip" default:"false" helptext:"If true, skip NICo and StratumSIM Redfish integration"`
	SourcePath               string `yaml:"source_path" path:"true" helptext:"Unified NICo checkout used to validate the deployed REST OpenAPI contract"`
	SiteName                 string `yaml:"site_name" helptext:"Exact NICo REST Site that owns the StratumSIM Expected Machine"`
	APIBaseURL               string `yaml:"api_base_url" helptext:"Optional NICo REST base URL; defaults to the private Visualizer REST forward"`
	APITokenURL              string `yaml:"api_token_url" helptext:"Optional Keycloak token URL; defaults to the private Visualizer Keycloak forward"`
	APIClientID              string `yaml:"api_client_id" helptext:"Optional provider-admin service-account client ID; defaults to NICo UI development auth"`
	APIClientSecret          string `yaml:"api_client_secret" envalias:"NICO_STRATUMSIM_API_CLIENT_SECRET" secret:"true" helptext:"Optional provider-admin service-account secret; defaults to NICo UI development auth"`
	APIOrganization          string `yaml:"api_organization" helptext:"NICo organization used in REST paths; defaults to the NICo UI organization"`
	APIInsecureSkipVerify    *bool  `yaml:"api_insecure_skip_verify" default:"false" helptext:"Allow an explicitly trusted lab endpoint with a self-signed TLS certificate"`
	BMCIPAddress             string `yaml:"bmc_ip_address" default:"192.168.50.250" helptext:"Static lab OOB address NICo assigns to the simulated BMC"`
	BMCUsername              string `yaml:"bmc_username" default:"root" helptext:"Factory username registered for the simulated BMC"`
	BMCPassword              string `yaml:"bmc_password" default:"0penBmc" secret:"true" helptext:"Factory password registered for the simulated BMC"`
	SiteRootUsername         string `yaml:"site_root_username" default:"root" helptext:"Username for NICo's lab-only site-wide BMC rotation credential"`
	SiteRootPassword         string `yaml:"site_root_password" default:"NicoSiteRoot1" secret:"true" helptext:"Lab-only site-wide BMC rotation password; must differ from the factory BMC password"`
	UEFIUsername             string `yaml:"uefi_username" default:"admin" helptext:"Username for NICo's required lab-only host and DPU UEFI defaults"`
	UEFIPassword             string `yaml:"uefi_password" default:"bluefield" secret:"true" helptext:"Non-empty lab-only password for NICo's required host and DPU UEFI defaults"`
	StratumSIMNamespace      string `yaml:"stratumsim_namespace" default:"stratumsim" helptext:"Namespace containing the DANTE-owned StratumSIM Service"`
	StratumSIMService        string `yaml:"stratumsim_service" default:"stratumsim" helptext:"DANTE-owned StratumSIM Service used as the NICo BMC proxy"`
	StratumSIMRedfishPort    int    `yaml:"stratumsim_redfish_port" default:"10000" helptext:"HTTPS Redfish port exposed by the StratumSIM Service"`
	StratumSIMSimulatorLabel string `yaml:"stratumsim_simulator_label" default:"nico-dgx-h100" helptext:"Simulator label whose Redfish identity is registered with NICo"`
	PollIntervalSeconds      int    `yaml:"poll_interval_seconds" default:"5" helptext:"Seconds between NICo Expected Machine linkage observations"`
	DiscoveryTimeoutSeconds  int    `yaml:"discovery_timeout_seconds" default:"600" helptext:"Independent timeout for each phase: machine discovery and enrollment, then logical-resource creation and readiness"`
	RecreateLinkedMachine    *bool  `yaml:"recreate_linked_machine" default:"false" helptext:"One-time recovery: force-delete the currently linked simulated Machine through Forge so Site Explorer can rediscover it from the reconciled Expected Machine"`
	SimulateHostLifecycle    *bool  `yaml:"simulate_host_lifecycle" default:"false" helptext:"Explicit lab-only scout protocol emulation for the exact StratumSIM machine; does not execute physical boots, erasure, or attestations"`
	HostDHCPRelayAddress     string `yaml:"host_dhcp_relay_address" default:"198.18.0.1" helptext:"First usable address of the dedicated native StratumSIM HOST_INBAND network"`
	HostNetworkCIDR          string `yaml:"host_network_cidr" default:"198.18.0.0/24" helptext:"Dedicated non-overlapping native simulator host IPv4 range"`
	HostTransitCIDR          string `yaml:"host_transit_cidr" default:"169.254.254.252/30" helptext:"Dedicated single-pod Multus transit link-local IPv4 /30; global addresses are rejected to prevent MicroK8s certificate-triggered restarts"`
	PopulateUIData           *bool  `yaml:"populate_ui_data" default:"true" helptext:"Create the complementary Tenant, network, allocation, OS, access, and Instance inventory through NICo REST"`
	CreateInstance           *bool  `yaml:"create_instance" default:"true" helptext:"Create a NICo Instance targeted to the StratumSIM-discovered Machine"`
	ResourcePrefix           string `yaml:"resource_prefix" default:"dante-stratumsim" helptext:"Stable prefix for idempotent NICo API-created resources"`
	IPBlockPrefix            string `yaml:"ip_block_prefix" default:"10.250.0.0" helptext:"Site-level IPv4 prefix contributed through the NICo IP Block API"`
	IPBlockPrefixLength      int    `yaml:"ip_block_prefix_length" default:"24" helptext:"Prefix length of the site-level IPv4 block"`
	SubnetPrefixLength       int    `yaml:"subnet_prefix_length" default:"28" helptext:"Prefix length allocated to the Tenant and used by the NICo Subnet"`

	DatasetRacks              []string `yaml:"dataset_racks,omitempty" helptext:"Dataset rack labels or [*] for every rack; defaults to the first physical rack; models one compute tray per lab host"`
	DatasetPerformanceProfile string   `yaml:"dataset_performance_profile" default:"standard" helptext:"Dataset-only throughput profile: standard preserves existing limits; stress enables experimental higher concurrency in a dedicated lab"`
}

type Result struct {
	SiteID                  string          `yaml:"site_id"`
	ExpectedMachineID       string          `yaml:"expected_machine_id"`
	MachineID               string          `yaml:"machine_id"`
	CoreMachineCandidateID  string          `yaml:"core_machine_candidate_id"`
	BMCMACAddress           string          `yaml:"bmc_mac_address"`
	BMCIPAddress            string          `yaml:"bmc_ip_address"`
	ChassisSerialNumber     string          `yaml:"chassis_serial_number"`
	ExpectedSerialNumber    string          `yaml:"expected_serial_number"`
	ExploredEndpointAddress string          `yaml:"explored_endpoint_address"`
	BMCProxy                string          `yaml:"bmc_proxy"`
	Created                 bool            `yaml:"created"`
	TenantID                string          `yaml:"tenant_id"`
	TenantAccountID         string          `yaml:"tenant_account_id"`
	InstanceTypeID          string          `yaml:"instance_type_id"`
	ComputeAllocationID     string          `yaml:"compute_allocation_id"`
	IPBlockID               string          `yaml:"ip_block_id"`
	IPAllocationID          string          `yaml:"ip_allocation_id"`
	TenantIPBlockID         string          `yaml:"tenant_ip_block_id"`
	VPCID                   string          `yaml:"vpc_id"`
	SubnetID                string          `yaml:"subnet_id"`
	FlatVPCID               string          `yaml:"flat_vpc_id"`
	OperatingSystemID       string          `yaml:"operating_system_id"`
	SSHKeyGroupID           string          `yaml:"ssh_key_group_id"`
	InstanceID              string          `yaml:"instance_id"`
	CreatedResources        map[string]bool `yaml:"created_resources"`

	Dataset   *dataset.Compatibility `yaml:"dataset,omitempty"`
	DatasetUI *dataset.UIInventory   `yaml:"dataset_ui,omitempty"`
}
