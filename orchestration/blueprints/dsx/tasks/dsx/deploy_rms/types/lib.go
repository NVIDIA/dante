// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_rms

import (
	charttypes "github.com/nvidia/dante/src/dante/pkg/chartcache/types"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	rms_deploy "github.com/nvidia/dante/src/dante/pkg/dsx/rms_deploy/types"
)

// Config builds or selects an RMS image and installs the authoritative Helm chart.
type Config struct {
	ChartRegistry      charttypes.Config `yaml:"chart_registry" helptext:"Helm chart cache repository, enable flag, version and per-chart overrides; inherits global.chart_registry; explicit chart_path bypasses the cache"`
	ImageRegistry      cachetypes.Config `yaml:"image_registry" helptext:"Shared image repository, tag, and per-image overrides; inherits global.image_registry"`
	Skip               *bool             `yaml:"skip" default:"false" helptext:"Skip RMS deployment"`
	Repository         string            `yaml:"repository" default:"https://github.com/dsx-ai-factory/nv-rms.git" helptext:"RMS Git repository used when building from source"`
	Revision           string            `yaml:"revision" helptext:"RMS commit, branch, or tag to build; required with source_path"`
	SourcePath         string            `yaml:"source_path" helptext:"Absolute clean source checkout path on the MicroK8s host"`
	ChartPath          string            `yaml:"chart_path" path:"true" helptext:"Remote authoritative nv-rms Helm chart; defaults to source_path/helm for source builds"`
	ValuesPath         string            `yaml:"values_path" path:"true" helptext:"Optional remote Helm values file, overridden by inline values and lifecycle safeguards"`
	Values             map[string]any    `yaml:"values" helptext:"Inline Helm values; mandatory image and lifecycle safeguards take precedence"`
	ImageRepository    string            `yaml:"image_repository" helptext:"Prebuilt RMS container repository without tag; mutually exclusive with source_path/revision"`
	ImageTag           string            `yaml:"image_tag" helptext:"Prebuilt RMS image version; moving aliases such as latest or main are rejected"`
	Namespace          string            `yaml:"namespace" default:"rms" helptext:"Dedicated RMS Kubernetes namespace"`
	Release            string            `yaml:"release" default:"rms" helptext:"DANTE-owned RMS Helm release name"`
	DatabaseMode       string            `yaml:"database_mode" default:"memory" helptext:"memory for disposable labs or external for a pre-provisioned database"`
	Insecure           *bool             `yaml:"insecure" default:"false" helptext:"Lab opt-in to a plaintext RMS API and, unless switch_mtls is enabled, plaintext switch transport"`
	SwitchMTLS         *bool             `yaml:"switch_mtls" default:"false" helptext:"Keep outbound switch mTLS enabled when using a plaintext RMS API; supply the switch domain and certificate Secret references in Helm values"`
	ImagePullSecret    string            `yaml:"image_pull_secret" helptext:"Existing image-pull Secret in the RMS namespace"`
	WaitTimeoutSeconds int               `yaml:"wait_timeout_seconds" default:"600" helptext:"Overall Helm deployment timeout in seconds, up to 3600"`
}

type Result = rms_deploy.Result
