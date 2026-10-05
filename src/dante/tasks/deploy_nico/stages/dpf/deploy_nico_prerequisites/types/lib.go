// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_prerequisites

import (
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
	"time"
)

// Config controls the upstream NICo prerequisites-only installer path.
type Config struct {
	Releases                map[string]nicotypes.PrerequisiteReleaseValues `yaml:"releases" helptext:"Per-release operator values overrides, applied last; keys must match the supported NICo prerequisite release names"`
	ChartRegistry           charttypes.Config                              `yaml:"chart_registry" helptext:"Published Helm chart cache; inherits global chart_registry"`
	Skip                    *bool                                          `yaml:"skip" default:"false" helptext:"If true, skip NICo prerequisite deployment"`
	Manage                  *bool                                          `yaml:"manage" default:"true" helptext:"If false, treat prerequisites as DSX-managed and record reuse without changing them"`
	DPF                     DPFConfig                                      `yaml:"dpf" helptext:"DPF configuration; enabled by default"`
	SourcePath              string                                         `yaml:"source_path" path:"true" helptext:"Path to the unified NVIDIA infra-controller checkout; may come from configure-nico"`
	Environment             map[string]string                              `yaml:"environment" helptext:"Non-secret environment overrides passed to the upstream prerequisites installer"`
	ExtraArgs               []string                                       `yaml:"extra_args" helptext:"Additional supported arguments passed to helm-prereqs/setup.sh"`
	ChartDownloadAttempts   int                                            `yaml:"chart_download_attempts" default:"3" helptext:"Maximum Helmfile chart archive and repository-index download attempts for transient errors; 1 disables retries"`
	ChartDownloadRetryDelay time.Duration                                  `yaml:"chart_download_retry_delay" default:"5s" helptext:"Base delay between chart download attempts, multiplied by the failed attempt number"`
}

// Result describes whether DANTE managed or reused the prerequisite stack.
type Result struct {
	SourcePath string `yaml:"source_path"`
	Managed    bool   `yaml:"managed"`
}

// DPFConfig contains the task-owned DPF options.
type DPFConfig struct {
	Enabled       *bool  `yaml:"enabled" default:"true" helptext:"Install the DPF operator and prerequisites before deploying DPF-enabled Core"`
	DPUInterface  string `yaml:"dpu_interface" helptext:"Control-plane network interface where DPF keepalived configures the DPU cluster VIP"`
	DPUClusterVIP string `yaml:"dpu_cluster_vip" helptext:"Virtual IP used by DPUs to reach the NICo control plane"`
}
