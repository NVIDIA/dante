// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

type Request struct {
	AttestHostScouts            *bool             `yaml:"attest_host_scouts,omitempty" default:"false" helptext:"Enable stock NICo site attestation for the selected Devlab site. Requires a trusted EK issuer and an independently reviewed Host OS measurement bundle."`
	DPFServiceProfile           string            `yaml:"dpf_service_profile,omitempty" helptext:"Optional service profile (spark2-registration) for the GB200 DPUDeployment owning the Incus fleet. Omit to use the NICo deployment defaults."`
	InitializeHardware          *bool             `yaml:"initialize_hardware,omitempty" default:"false" helptext:"Retrieve the active Stratum hardware at initialization. Selecting a local Redfish service or a Scout host image enables this automatically."`
	InitializeFromEquipment     *bool             `yaml:"initialize_from_equipment,omitempty" default:"false" helptext:"Bind native Incus tray hardware directly from the equipment file selected for fleet enrollment"`
	RedfishProviders            map[string]string `yaml:"redfish_providers,omitempty" helptext:"Device service owner per role: rust (host-bmc, dpu-bmc, GB200 power-shelf or GB200 nvlink-switch-tray), local (legacy OpenBMC for host-bmc or dpu-bmc), or stratum. A native switch tray serves its own NVOS endpoints. Image-backed providers require an endpoint image fingerprint."`
	EndpointImages              map[string]string `yaml:"endpoint_images,omitempty" helptext:"Incus system image fingerprints keyed by role: power-shelf, nvlink-switch-tray, host-bmc or dpu-bmc"`
	DevlabImage                 string            `yaml:"devlab_image" helptext:"Immutable Devlab Engine image supervising the proxy and both Go agents; keeps their enrolled identities and probe image pins"`
	SimulatedNodeAccessSecret   string            `yaml:"simulated_node_access_secret" helptext:"Scoped DPF and tenant Node credentials for isolated workshop devices; mount only in the shared DPU agent"`
	SharedSiteAgentNamespace    string            `yaml:"shared_site_agent_namespace" helptext:"Opt into an existing site's Core and RMS. The site-agent ConfigMap in this namespace must pair the selected site UUID with the exact Core service."`
	HostScoutRuntimeImage       string            `yaml:"host_scout_runtime_image" helptext:"Optional immutable host Scout runtime image. The validation catalog continues to use go_scout_image."`
	DPUAgentImage               string            `yaml:"dpu_agent_image" helptext:"Optional immutable DANTE agent image for all workshop DPUs, replacing the native Scout sidecar; requires go_scout_image"`
	CompatibilityProxyImage     string            `yaml:"compatibility_proxy_image" helptext:"Optional immutable Go compatibility proxy image; defaults to go_scout_image and can be upgraded without changing Scout credentials or catalog"`
	NMXCHelloMinor              uint32            `yaml:"nmxc_hello_minor" default:"0" helptext:"Explicit plaintext simulator NMX-C Hello minor translation: 0 disables; supported simulator minors are 4, 5 and 20"`
	RequireDPFIngestion         *bool             `yaml:"require_dpf_ingestion" default:"false" helptext:"Wait for NICo Ready and native DPF ingestion of each source-owned compute host"`
	WaitReady                   *bool             `yaml:"wait_ready" default:"false" helptext:"After registration, require all selected host and DPU machines to reach NICo Ready before task success"`
	GoScoutImage                string            `yaml:"go_scout_image" helptext:"Optional DANTE DSX runner image containing /usr/local/bin/dsx-scout; owns host Scout while StratumSIM owns DPU agents"`
	GoScoutWorkers              int               `yaml:"go_scout_workers" default:"32" helptext:"Maximum simultaneous Go host Scout operations, 1 to 128"`
	RuntimeBinary               string            `yaml:"runtime_binary" default:"/stratumsim" helptext:"Scout executable /stratumsim or /infrasim; must match the selected simulator image"`
	HardwareBootReceiptSecret   string            `yaml:"hardware_boot_receipt_secret" helptext:"Existing boot receipt token Secret in the owned hardware simulator namespace; copy into the owned Core namespace and mount with runtime-only source bindings"`
	ValidationCatalogTag        string            `yaml:"validation_catalog_tag" helptext:"Optional native validation catalog tag for explicitly modeled simulator probes; omitted preserves normal command selection"`
	AdminNetwork                string            `yaml:"admin_network" default:"10.224.0.0/20" helptext:"Admin source prefix for host PF links backed by attached DPUs"`
	DPUOSNetwork                string            `yaml:"dpu_os_network" default:"198.20.0.0/20" helptext:"Underlay source prefix for the DPU OS, distinct from host PF Admin and BMC prefixes"`
	WaitExpectedInventory       *bool             `yaml:"wait_expected_inventory" default:"false" helptext:"Wait within the enrollment deadline for missing Day 0 Expected device declarations; conflicting identities still fail immediately"`
	ReconcileFactoryCredentials *bool             `yaml:"reconcile_factory_credentials" default:"false" helptext:"For an owned simulator replay, reconcile per-device NICo credentials only when the configured factory credentials authenticate at that exact observed BMC endpoint"`
	FactoryBMCUsername          string            `yaml:"factory_bmc_username" helptext:"Factory username for explicitly enabled simulator credential reconciliation"`
	FactoryBMCPassword          string            `yaml:"factory_bmc_password" secret:"true" helptext:"Factory password for simulator BMC authentication; never serialized into results"`
	ExploreMode                 string            `yaml:"explore_mode" default:"nv-redfish" helptext:"NICo Site Explorer client: nv-redfish or libredfish; select the one compatible with the simulated hardware contracts"`
	InstanceServicesEnabled     *bool             `yaml:"instance_services_enabled" default:"false" helptext:"Enable the native simulated DPU instance HTTP services on each private source IP, port 7777"`
	RMSNamespace                string            `yaml:"rms_namespace" helptext:"RMS namespace from deploy-rms"`
	RMSRelease                  string            `yaml:"rms_release" helptext:"DANTE-owned RMS release from deploy-rms"`
	Workspace                   string            `yaml:"-"`
	DatasetFile                 string            `yaml:"dataset_file" path:"true" helptext:"Prepared equipment YAML used by deploy-stratum-sim"`
	Name                        string            `yaml:"name" default:"simulator-fleet" helptext:"Stable resource owner name"`
	Namespace                   string            `yaml:"namespace" helptext:"Core namespace. Sharing the vmctl Core requires shared_site_agent_namespace and the paired site UUID."`
	CoreDeployment              string            `yaml:"core_deployment" helptext:"Selected Core Deployment to attach simulator networking to"`
	CoreService                 string            `yaml:"core_service" helptext:"Selected Core gRPC Service"`
	CoreCASecret                string            `yaml:"core_ca_secret" helptext:"Existing Core certificate Secret containing ca.crt"`
	CoreConfigMap               string            `yaml:"core_config_map" helptext:"Core site configuration ConfigMap"`
	SiteID                      string            `yaml:"site_id" helptext:"Registered simulator site UUID"`
	SiteAgentConfigMap          string            `yaml:"site_agent_config_map" helptext:"Site-agent ConfigMap in the Core namespace proving site ownership"`
	ProtectedNamespaces         []string          `yaml:"protected_namespaces" helptext:"Additional namespaces that must not be changed"`
	BMCNetwork                  string            `yaml:"bmc_network" default:"198.18.0.0/20" helptext:"Dedicated Pod-local IPv4 BMC prefix"`
	HostNetwork                 string            `yaml:"host_network" default:"198.19.0.0/20" helptext:"HostInband source prefix for standalone host NICs"`
	NetworkImage                string            `yaml:"network_image" helptext:"Image with Python and iproute2; defaults to build-nico-simulator-images result"`
	ScoutImage                  string            `yaml:"scout_image" helptext:"Stratum image with persisted Forge credentials and source-interface binding"`
	StorageClass                string            `yaml:"storage_class" helptext:"PVC storage class; empty uses the cluster default"`
	TimeoutSeconds              int               `yaml:"timeout_seconds" default:"1800" helptext:"Whole enrollment deadline, 1 to 7200 seconds"`
}

type Result struct {
	Planned              bool   `json:"planned" yaml:"planned"`
	SiteID               string `json:"site_id" yaml:"site_id"`
	Devices              int    `json:"devices" yaml:"devices"`
	Machines             int    `json:"machines" yaml:"machines"`
	Registered           int    `json:"registered" yaml:"registered"`
	DPFIngestionVerified bool   `json:"dpf_ingestion_verified,omitempty" yaml:"dpf_ingestion_verified,omitempty"`
	ReadyVerified        bool   `json:"ready_verified" yaml:"ready_verified"`
}
