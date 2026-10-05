// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_cnpg_shared_cluster

import charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"

// Config controls the shared CloudNativePG Postgres cluster Helm release.
type Config struct {
	ValuesFiles   []string          `yaml:"values_files" helptext:"Absolute values-file paths already on the target host, applied after the bundled CloudNativePG values"`
	ChartRegistry charttypes.Config `yaml:"chart_registry" helptext:"Helm chart cache repository, enable flag, version and per-chart overrides; inherits global.chart_registry"`
	Skip          *bool             `yaml:"skip" default:"false" helptext:"If true, skip deploy-cnpg-shared-cluster"`
}

// Result records that the shared CNPG cluster was deployed.
type Result struct {
	Done bool `yaml:"done"`
}
