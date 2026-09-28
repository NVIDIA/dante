// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

type Request struct {
	RMSNamespace        string   `yaml:"rms_namespace" helptext:"Dedicated RMS namespace from deploy-nico-rms"`
	RMSRelease          string   `yaml:"rms_release" helptext:"DANTE-owned RMS release from deploy-nico-rms"`
	Workspace           string   `yaml:"-"`
	DatasetFile         string   `yaml:"dataset_file" path:"true" helptext:"Prepared equipment YAML used by deploy-stratum-sim"`
	Name                string   `yaml:"name" default:"simulator-fleet" helptext:"Stable resource owner name"`
	Namespace           string   `yaml:"namespace" helptext:"Dedicated Core namespace; system and vmctl namespaces are forbidden"`
	CoreDeployment      string   `yaml:"core_deployment" helptext:"Dedicated Core Deployment to attach simulator networking to"`
	CoreService         string   `yaml:"core_service" helptext:"Dedicated Core gRPC Service"`
	CoreCASecret        string   `yaml:"core_ca_secret" helptext:"Existing Core certificate Secret containing ca.crt"`
	CoreConfigMap       string   `yaml:"core_config_map" helptext:"Core site configuration ConfigMap"`
	SiteID              string   `yaml:"site_id" helptext:"Registered simulator site UUID"`
	SiteAgentConfigMap  string   `yaml:"site_agent_config_map" helptext:"Site-agent ConfigMap in the Core namespace proving site ownership"`
	ProtectedNamespaces []string `yaml:"protected_namespaces" helptext:"Additional namespaces that must not be changed"`
	BMCNetwork          string   `yaml:"bmc_network" default:"198.18.0.0/20" helptext:"Dedicated Pod-local IPv4 BMC prefix"`
	HostNetwork         string   `yaml:"host_network" default:"198.19.0.0/20" helptext:"Dedicated Pod-local IPv4 Scout source prefix"`
	NetworkImage        string   `yaml:"network_image" helptext:"Image with Python and iproute2; defaults to build-nico-simulator-images result"`
	ScoutImage          string   `yaml:"scout_image" helptext:"Stratum image with persisted Forge credentials and source-interface binding"`
	StorageClass        string   `yaml:"storage_class" helptext:"PVC storage class; empty uses the cluster default"`
	TimeoutSeconds      int      `yaml:"timeout_seconds" default:"1800" helptext:"Whole enrollment deadline, 1 to 7200 seconds"`
}

type Result struct {
	Planned       bool   `json:"planned" yaml:"planned"`
	SiteID        string `json:"site_id" yaml:"site_id"`
	Devices       int    `json:"devices" yaml:"devices"`
	Machines      int    `json:"machines" yaml:"machines"`
	Registered    int    `json:"registered" yaml:"registered"`
	ReadyVerified bool   `json:"ready_verified" yaml:"ready_verified"`
}
