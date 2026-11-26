// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package configure_nico

// Config defines how DANTE locates and validates a unified NICo checkout.
type Config struct {
	Skip            *bool  `yaml:"skip" default:"false" helptext:"If true, skip NICo configuration discovery"`
	SourcePath      string `yaml:"source_path" path:"true" helptext:"Path to the unified NVIDIA infra-controller checkout"`
	ConfigDirectory string `yaml:"config_directory" path:"true" helptext:"Optional directory containing site-specific NICo values; defaults to helm-prereqs/values under source_path"`
	FlowValuesPath  string `yaml:"flow_values_path" path:"true" helptext:"Optional Flow values file; relative YAML paths resolve from the workspace. Use an absolute target path for remote workflows. Empty discovers the current or legacy Flow layout under source_path"`
	RequireAll      *bool  `yaml:"require_all" default:"true" helptext:"Require values files for prerequisites, Core, REST, Flow, site-agent, and MetalLB"`
}

// Result contains normalized paths consumed by the independent deploy tasks.
type Result struct {
	SourcePath    string `yaml:"source_path"`
	Prerequisites string `yaml:"prerequisites_values"`
	Core          string `yaml:"core_values"`
	REST          string `yaml:"rest_values"`
	Flow          string `yaml:"flow_values"`
	SiteAgent     string `yaml:"site_agent_values"`
	MetalLB       string `yaml:"metallb_values"`
}
