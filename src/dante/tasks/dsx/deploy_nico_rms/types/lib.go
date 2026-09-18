// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_rms

import rms "github.com/nvidia/dante/src/dante/pkg/dsx/rms/types"

type Config struct {
	Skip               *bool  `yaml:"skip" default:"false" helptext:"Skip RMS deployment"`
	ChartPath          string `yaml:"chart_path" path:"true" helptext:"Absolute remote path to the authoritative nv-rms Helm chart"`
	ValuesPath         string `yaml:"values_path" path:"true" helptext:"Remote site values file; required for secure mode or external PostgreSQL"`
	ImageRepository    string `yaml:"image_repository" helptext:"Explicit RMS container image repository without its tag"`
	ImageTag           string `yaml:"image_tag" helptext:"Pinned RMS image version; moving aliases such as latest or main are rejected"`
	Namespace          string `yaml:"namespace" default:"rack-manager" helptext:"Dedicated RMS namespace"`
	Release            string `yaml:"release" default:"rack-manager" helptext:"DANTE-owned RMS Helm release name"`
	DatabaseMode       string `yaml:"database_mode" default:"memory" helptext:"memory for disposable labs or external for a pre-provisioned database"`
	Insecure           *bool  `yaml:"insecure" default:"false" helptext:"Explicit lab opt-in to plaintext RMS API and insecure outbound switch transport"`
	ImagePullSecret    string `yaml:"image_pull_secret" helptext:"Existing image-pull Secret in the RMS namespace"`
	WaitTimeoutSeconds int    `yaml:"wait_timeout_seconds" default:"600" helptext:"Overall deployment timeout in seconds, up to 3600"`
}

type Result = rms.DeployResult
