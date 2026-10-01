// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package enable_vault_agent_injector

import charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"

// Config controls enabling the Vault Agent Injector on the cluster's
// existing vault Helm release.
type Config struct {
	ChartRegistry charttypes.Config `yaml:"chart_registry" helptext:"Helm chart cache repository, enable flag, version and per-chart overrides; inherits global.chart_registry"`
	Skip          *bool             `yaml:"skip" default:"false" helptext:"If true, skip enable-vault-agent-injector"`
}

// Result records that the Vault Agent Injector was enabled.
type Result struct {
	Done bool `yaml:"done"`
}
