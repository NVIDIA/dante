// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_launch_layer_csc

import (
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	imagebuild_types "github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild/types"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	nico_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
)

// Config controls the CSC-tier csc Helm release.
type Config struct {
	HelperPod            nico_types.HelperPodImage      `yaml:"helper_pod" helptext:"Credential-check helper image and optional existing namespace-local image pull Secret"`
	ChartRegistry        charttypes.Config              `yaml:"chart_registry" helptext:"Helm chart cache repository, enable flag, version and per-chart overrides; inherits global.chart_registry"`
	ImageRegistry        cachetypes.Config              `yaml:"image_registry" helptext:"Shared image repository, tag, and per-image overrides; inherits global.image_registry"`
	BuildImages          *bool                          `yaml:"build_images" default:"false" helptext:"Clone and build application images on the runner, sync to the target, push to the registry, and deploy them"`
	GitLabRepo           string                         `yaml:"gitlab_repo" helptext:"Source GitLab HTTPS or SSH repository URL; required when build_images is true"`
	ImageBuild           imagebuild_types.Options       `yaml:"image_build" helptext:"Source revision, destination registry and build platform"`
	Chart                nico_types.HelmReleaseOverride `yaml:"chart" helptext:"Optional chart and final values files on the target host; chart.ref/chart.version win over launch_layer_version"`
	LaunchLayerVersion   string                         `yaml:"launch_layer_version" helptext:"LaunchLayer chart version to deploy (default v1.1.34); set once for every LaunchLayer task via global.defaults.launch_layer_version"`
	Skip                 *bool                          `yaml:"skip" default:"false" helptext:"If true, skip deploy-launch-layer-csc"`
	KeycloakSecretsDir   string                         `yaml:"keycloak_secrets_dir" helptext:"Overrides the directory read for launchlayer.secret (used by the apply-csc-resources preflight this task retries); defaults to the configure-event-bus-keycloak-realm result's SecretsDir"`
	NGCLaunchlayerAPIKey string                         `yaml:"ngc_launchlayer_api_key" envconfig:"ngc_launchlayer_api_key" envalias:"NGC_LAUNCHLAYER_API_KEY" helptext:"NGC API key for the fcypcg1knhby/vmaas-dev org (used by the apply-csc-resources preflight this task retries); leave empty if already seeded" secret:"true"`
}

// Result records that the CSC-tier launch-layer release was deployed.
type Result struct {
	Done     bool   `yaml:"done"`
	ChartRef string `yaml:"chart_ref"`
	Version  string `yaml:"version"`
}
