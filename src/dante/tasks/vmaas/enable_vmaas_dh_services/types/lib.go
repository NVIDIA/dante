// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package enable_vmaas_dh_services

import (
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	imagebuild_types "github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild/types"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	networktypes "github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer/types"
	nico_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
)

// Config controls enable-vmaas-dh-services. It re-deploys the same DH
// release deploy-launch-layer-dh installed, so it must select the same
// chart: an explicit chart override, then launch_layer_version, then
// deploy-launch-layer-dh's result from the same run, then the default.
type Config struct {
	HelperPod          nico_types.HelperPodImage      `yaml:"helper_pod" helptext:"Credential-check helper image and optional existing namespace-local image pull Secret"`
	TenantNetwork      networktypes.TenantNetwork     `yaml:"tenant_network" helptext:"Tenant gateway provider and modeled-DPF admin network settings"`
	ChartRegistry      charttypes.Config              `yaml:"chart_registry" helptext:"Helm chart cache repository, enable flag, version and per-chart overrides; inherits global.chart_registry"`
	ImageRegistry      cachetypes.Config              `yaml:"image_registry" helptext:"Shared image repository, tag, and per-image overrides; inherits global.image_registry"`
	BuildImages        *bool                          `yaml:"build_images" default:"false" helptext:"Clone and build application images on the runner, sync to the target, push to the registry, and deploy them"`
	GitLabRepo         string                         `yaml:"gitlab_repo" helptext:"Source GitLab HTTPS or SSH repository URL; required when build_images is true"`
	ImageBuild         imagebuild_types.Options       `yaml:"image_build" helptext:"Source revision, destination registry and build platform"`
	NICoOrganization   string                         `yaml:"nico_organization" default:"test-org" helptext:"NICo organization the DH services operate on (the org segment of NICo REST paths)"`
	NICoNodeType       string                         `yaml:"nico_node_type" default:"KVM-Virtual-Machine" helptext:"Inventory node type (machine product_name with spaces as hyphens) the bare-metal instance types select; must match what the lab's hosts report"`
	NICoSitePrefix     string                         `yaml:"nico_site_prefix" helptext:"NICo site fabric prefix vpc-shard carves tenant VPC prefixes from; discovered from the NICo site configuration (site_fabric_prefixes) when empty"`
	NICoSiteID         string                         `yaml:"nico_site_id" helptext:"NICo site id the DH services operate on; discovered from NICo REST when empty (the organization must then have exactly one site)"`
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
