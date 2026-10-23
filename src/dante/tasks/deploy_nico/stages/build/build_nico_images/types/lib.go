// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_nico_images

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/buildhost"
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

type Config struct {
	BuildCache buildhost.Config `yaml:"build_cache" helptext:"Shared Cargo dependency caches and cold-build controls"`

	SourceRevision       string            `yaml:"source_revision" helptext:"Full NICo source commit for DPF service caching; empty uses a full commit in tag"`
	ChartRegistry        charttypes.Config `yaml:"chart_registry" helptext:"Published Helm chart cache; inherits global chart_registry"`
	ImageRegistry        cachetypes.Config `yaml:"image_registry" helptext:"Published container cache; inherits global image_registry and supports per-image repository, path and tag overrides"`
	Skip                 *bool             `yaml:"skip" default:"false" helptext:"If true, skip NICo image builds"`
	SourcePath           string            `yaml:"source_path" path:"true" helptext:"Path to the unified NVIDIA infra-controller checkout"`
	Registry             string            `yaml:"registry" helptext:"Destination registry namespace reachable by every cluster node"`
	Tag                  string            `yaml:"tag" helptext:"Immutable image tag"`
	Target               string            `yaml:"target" default:"images" helptext:"Build scope: images (native services), images-all (upstream multi-architecture), or images-arm64 (ARM-only services and ARM boot artifacts; requires an ARM host)"`
	BuilderName          string            `yaml:"builder_name" default:"dante-nico" helptext:"Dedicated Docker Buildx builder whose cache is owned by this NICo deployment"`
	PackagingBuilderName string            `yaml:"packaging_builder_name" helptext:"Optional existing Buildx builder for machine-validation and boot-artifact packaging only; empty uses the main builder"`
	BFBKernelVersion     string            `yaml:"bfb_kernel_version" helptext:"Optional Ubuntu kernel version for physical BFB Scout and loader builds; empty preserves upstream kernel selection"`
	RegistryInsecure     *bool             `yaml:"registry_insecure" default:"true" helptext:"Configure the dedicated builder to push to the registry over insecure HTTP"`
	IncludeMachineATron  *bool             `yaml:"include_machine_a_tron" default:"true" helptext:"Build and publish the machine-a-tron simulator image for the detected target architecture"`
	DPF                  DPFConfig         `yaml:"dpf" helptext:"DPF configuration; enabled by default"`
	TimeoutSeconds       int               `yaml:"timeout_seconds" default:"28800" helptext:"Maximum time allowed for the complete image build"`
}

type Result struct {
	SourcePath   string   `yaml:"source_path"`
	Registry     string   `yaml:"registry"`
	Tag          string   `yaml:"tag"`
	Target       string   `yaml:"target"`
	Architecture string   `yaml:"architecture"`
	Images       []string `yaml:"images"`
	DPFEnabled   bool     `yaml:"dpf_enabled"`
	DPFCharts    []string `yaml:"dpf_charts"`
}

// DPFConfig contains the task-owned DPF options.
type DPFConfig struct {
	Enabled      *bool  `yaml:"enabled" default:"true" helptext:"Build and publish ARM64 DPF lab service images and OCI Helm charts"`
	ChartVersion string `yaml:"chart_version" default:"0.1.0" helptext:"SemVer version assigned to the four published DPF service charts"`
	BuildVersion string `yaml:"build_version" default:"v0.0.0-dante" helptext:"Version embedded in the cross-compiled NICo DPF service binaries"`
}
