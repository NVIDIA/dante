// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package enable_vmaas_dh_services

import nico_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"

// Config controls enable-vmaas-dh-services. It re-deploys the same DH
// release deploy-launch-layer-dh installed, so it must select the same
// chart: an explicit chart override, then launch_layer_version, then
// deploy-launch-layer-dh's result from the same run, then the default.
type Config struct {
	Skip               *bool                          `yaml:"skip" default:"false" helptext:"If true, skip enable-vmaas-dh-services"`
	Chart              nico_types.HelmReleaseOverride `yaml:"chart" helptext:"Optional chart and final values files on the target host; chart.ref/chart.version win over launch_layer_version"`
	LaunchLayerVersion string                         `yaml:"launch_layer_version" helptext:"LaunchLayer chart version to deploy (default v1.1.34); set once for every LaunchLayer task via global.defaults.launch_layer_version"`
}

// Result records what enable-vmaas-dh-services produced.
type Result struct {
	Done     bool   `yaml:"done"`
	ChartRef string `yaml:"chart_ref"`
	Version  string `yaml:"version"`
}
