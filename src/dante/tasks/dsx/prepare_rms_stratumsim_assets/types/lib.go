// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_rms_stratumsim_assets

import assets "github.com/nvidia/dante/src/dante/pkg/dsx/assets/types"

type Config struct {
	Skip               *bool    `yaml:"skip" default:"false" helptext:"Skip RMS and StratumSIM asset preparation"`
	ChartArchive       string   `yaml:"chart_archive" path:"true" helptext:"Packaged RMS Helm .tgz within the workspace"`
	ChartPath          string   `yaml:"chart_path" helptext:"Absolute remote .tgz path for the staged chart"`
	RegistryConfigFile string   `yaml:"registry_config_file" path:"true" helptext:"Optional workspace Docker config JSON containing inline registry credentials"`
	ImagePullSecret    string   `yaml:"image_pull_secret" default:"dante-simulator-registry" helptext:"Owned image-pull Secret name to reconcile"`
	Namespaces         []string `yaml:"namespaces" helptext:"Secret namespaces; defaults to stratumsim and rack-manager"`
	TimeoutSeconds     int      `yaml:"timeout_seconds" default:"300" helptext:"Overall remote staging and Secret reconciliation timeout, 1-3600 seconds"`
}

type Result = assets.Result
