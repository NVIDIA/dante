// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_event_bus

import (
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	imagebuild_types "github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild/types"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	nico_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
)

// Config controls the event-bus Helm releases (envoy-gateway,
// vault-secrets-operator, event-bus-resources-{csc,dh},
// nats-event-bus-{csc,dh}).
type Config struct {
	ChartRegistry charttypes.Config                         `yaml:"chart_registry" helptext:"Helm chart cache repository, enable flag, version and per-chart overrides; inherits global.chart_registry"`
	ImageRegistry cachetypes.Config                         `yaml:"image_registry" helptext:"Shared image repository, tag, and per-image overrides; inherits global.image_registry"`
	BuildImages   *bool                                     `yaml:"build_images" default:"false" helptext:"Clone and build application images on the runner, sync to the target, push to the registry, and deploy them"`
	GitLabRepo    string                                    `yaml:"gitlab_repo" helptext:"Source GitLab HTTPS or SSH repository URL; required when build_images is true"`
	ImageBuild    imagebuild_types.Options                  `yaml:"image_build" helptext:"Source revision, destination registry and build platform"`
	Releases      map[string]nico_types.HelmReleaseOverride `yaml:"releases" helptext:"Optional chart and values overrides keyed by Helm release name"`
	Skip          *bool                                     `yaml:"skip" default:"false" helptext:"If true, skip deploying event-bus Helm releases"`
}

// Result records that the event-bus Helm releases were deployed.
type Result struct {
	Deployed bool `yaml:"deployed"`
}
