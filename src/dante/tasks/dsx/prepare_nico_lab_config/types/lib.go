// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_lab_config

type Config struct {
	Skip                 *bool  `yaml:"skip" default:"false" helptext:"If true, skip NICo lab worktree generation"`
	SourcePath           string `yaml:"source_path" path:"true" helptext:"Path to the authoritative unified NVIDIA infra-controller checkout"`
	OutputPath           string `yaml:"output_path" path:"true" helptext:"Detached git worktree containing the explicit lab-only configuration"`
	ReplaceExisting      *bool  `yaml:"replace_existing" default:"false" helptext:"Replace output only when it is a registered worktree of source_path"`
	SiteName             string `yaml:"site_name" helptext:"Lowercase site identifier written to NICo prerequisite values"`
	MetalLBInternalRange string `yaml:"metallb_internal_range" helptext:"IPv4 CIDR or range for internal NICo service VIPs"`
	MetalLBExternalRange string `yaml:"metallb_external_range" helptext:"IPv4 CIDR or range for external NICo service VIPs"`
	SchedulableNodes     int    `yaml:"schedulable_nodes" default:"2" helptext:"Minimum schedulable nodes required by the generated lab preflight"`
	PostgresReplicas     int    `yaml:"postgres_replicas" default:"1" helptext:"PostgreSQL replicas in the non-HA lab"`
	VaultReplicas        int    `yaml:"vault_replicas" default:"1" helptext:"Vault replicas in the non-HA lab"`
}

type Result struct {
	SourcePath           string `yaml:"source_path"`
	SiteName             string `yaml:"site_name"`
	MetalLBInternalRange string `yaml:"metallb_internal_range"`
	MetalLBExternalRange string `yaml:"metallb_external_range"`
	SchedulableNodes     int    `yaml:"schedulable_nodes"`
	PostgresReplicas     int    `yaml:"postgres_replicas"`
	VaultReplicas        int    `yaml:"vault_replicas"`
}
