// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_launch_layer_dh

import nico_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"

// Config controls the DH-tier inventory Helm release.
type Config struct {
	Chart              nico_types.HelmReleaseOverride `yaml:"chart" helptext:"Optional chart and final values files on the target host; chart.ref/chart.version win over launch_layer_version"`
	LaunchLayerVersion string                         `yaml:"launch_layer_version" helptext:"LaunchLayer chart version to deploy (default v1.1.34); set once for every LaunchLayer task via global.defaults.launch_layer_version"`
	Skip               *bool                          `yaml:"skip" default:"false" helptext:"If true, skip deploy-launch-layer-dh"`
}

// Result records that the DH-tier launch-layer release was deployed.
type Result struct {
	Done     bool   `yaml:"done"`
	ChartRef string `yaml:"chart_ref"`
	Version  string `yaml:"version"`
}
