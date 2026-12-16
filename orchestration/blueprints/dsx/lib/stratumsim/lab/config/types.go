// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

// Config is embedded at the workspace composition boundary to preserve YAML.
type Config struct {
	DevlabRackProfile                   string `yaml:"devlab_rack_profile,omitempty" helptext:"Named Devlab site profile to install in NICo Core (nvl72)"`
	StratumSIMDatasetPerformanceProfile string `yaml:"stratumsim_dataset_performance_profile" default:"standard" helptext:"Dedicated dataset lab resource profile: standard or stress; stress requires both StratumSIM lifecycle and proxy options"`
	StratumSIMHostLifecycle             *bool  `yaml:"stratumsim_host_lifecycle" default:"false" helptext:"Dedicated StratumSIM-only lab: disable physical machine validation jobs, without reporting them as passed"`
	StratumSIMBMCProxy                  *bool  `yaml:"stratumsim_bmc_proxy" default:"false" helptext:"Opt in only for the separate StratumSIM lab: permit its runtime Site Explorer BMC proxy setting"`
}
