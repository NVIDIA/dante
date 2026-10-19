// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import (
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

type Source struct {
	Repository string `yaml:"repository" helptext:"Git source URL using the builder's existing Git credentials"`
	Revision   string `yaml:"revision" helptext:"Pinned source revision or upstream release tag"`
}

type Config struct {
	ImageRegistry        cachetypes.Config `yaml:"image_registry" helptext:"Destination repository and image overrides; inherits global.image_registry"`
	ChartRegistry        charttypes.Config `yaml:"chart_registry" helptext:"Optional pristine DPF chart cache used during image builds; inherits global.chart_registry"`
	Platform             string            `yaml:"platform" default:"linux/arm64" helptext:"Build platform, linux/arm64 or linux/amd64"`
	SinglePlatform       *bool             `yaml:"single_platform" default:"false" helptext:"Build native container leaves for the selected platform; bundle finalization joins and verifies both architectures"`
	WorkDir              string            `yaml:"work_dir" default:"/var/tmp/dante-dsx-images" path:"true" helptext:"Dedicated build workspace on the Linux runner"`
	DanteSourcePath      string            `yaml:"dante_source_path" path:"true" helptext:"DANTE repository root used to build test runners and hardware support binaries"`
	Groups               []string          `yaml:"groups" helptext:"Image groups: launch-layer, exchange, nico, simulators, rms-tests, vm-support; empty selects all"`
	Sources              map[string]Source `yaml:"sources" helptext:"Source overrides keyed by launch-layer, exchange, nico, nico-vm-bmc, stratum, rms, rms-tests, stratum-tests"`
	StagingRegistry      string            `yaml:"staging_registry" default:"127.0.0.1:5000/dsx-build" helptext:"Builder-local registry used by upstream multi-platform build targets"`
	NicoTarget           string            `yaml:"nico_target" default:"images-all" helptext:"Upstream NICo Make target: images, images-all, or images-arm64"`
	NicoTag              string            `yaml:"nico_tag" helptext:"NICo image tag; defaults to its source revision"`
	BuilderName          string            `yaml:"builder_name" default:"dante-dsx-images" helptext:"Dedicated Docker Buildx builder name"`
	PackagingBuilderName string            `yaml:"packaging_builder_name" helptext:"Optional existing Buildx builder for machine-validation and boot-artifact packaging only; empty uses the main builder"`
	BFBKernelVersion     string            `yaml:"bfb_kernel_version" helptext:"Optional Ubuntu kernel version for physical BFB Scout and loader builds; empty preserves upstream kernel selection"`
	ReuseBuilder         *bool             `yaml:"reuse_builder" default:"false" helptext:"Use the existing Buildx builder without recreating it; operator supplies working nodes, registry access and DNS"`
	InventoryOnly        *bool             `yaml:"inventory_only" default:"false" helptext:"Resolve and report all image references without accessing registries or building"`
	FailFast             *bool             `yaml:"fail_fast" default:"false" helptext:"Stop after the first failed image group; the batch publisher also stops subsequent profiles"`
	IncludeDPF           *bool             `yaml:"include_dpf" default:"true" helptext:"Include the NICo DPF service containers and required build artifact"`
	IncludeMachineATron  *bool             `yaml:"include_machine_a_tron" default:"true" helptext:"Include machine-a-tron"`
	IncludePXE           *bool             `yaml:"include_pxe" default:"false" helptext:"Include generated PXE containers; requires the specified VM artifact inputs"`
	IncludeDPFPXE        *bool             `yaml:"include_dpf_pxe" default:"false" helptext:"Include generated DPF static and firmware containers; requires explicit source and artifact inputs"`
	DPUImagePath         string            `yaml:"dpu_image_path" path:"true" helptext:"Existing DPU qcow2 used to build generated PXE containers"`
	PXEArtifactBaseImage string            `yaml:"pxe_artifact_base_image" helptext:"Pinned base image for generated PXE artifacts"`
	DPFPXEBaseImage      string            `yaml:"dpf_pxe_base_image" helptext:"Pinned base image for generated modeled-DPF static PXE containers"`
	DPFHostPXEImage      string            `yaml:"dpf_host_pxe_image" helptext:"Pinned x86 boot-artifact image required for modeled-DPF PXE builds on amd64"`
	DPFScoutBinaryPath   string            `yaml:"dpf_scout_binary_path" path:"true" helptext:"Prebuilt ARM64 Scout; defaults to the pinned NICo build output in work_dir"`
	DPFDPUVMIPath        string            `yaml:"dpf_dpu_vmi_path" path:"true" helptext:"Flattened exported DPU .vmi archive used in modeled-DPF firmware containers"`
	DPFHostVMIPath       string            `yaml:"dpf_host_vmi_path" path:"true" helptext:"Optional flattened exported host .vmi archive included with modeled-DPF firmware"`
	BazelPath            string            `yaml:"bazel_path" default:"bazel" helptext:"Bazel executable matching the pinned Stratum source"`
	Jobs                 int               `yaml:"jobs" default:"16" helptext:"Parallel jobs for native simulator builds"`
	TimeoutSeconds       int               `yaml:"timeout_seconds" default:"28800" helptext:"Build budget per image group; supported clients limit commands and others check the deadline after operations"`
}

type Image struct {
	InputDerived bool   `yaml:"input_derived,omitempty" json:"input_derived,omitempty"`
	Key          string `yaml:"key" json:"key"`
	Group        string `yaml:"group" json:"group"`
	Reference    string `yaml:"reference" json:"reference"`
	Platform     string `yaml:"platform" json:"platform"`
	Source       Source `yaml:"source" json:"source"`
	Status       string `yaml:"status" json:"status"`
}

type Result struct {
	Images   []Image           `yaml:"images" json:"images"`
	Complete bool              `yaml:"complete" json:"complete"`
	Planned  bool              `yaml:"planned" json:"planned"`
	Failures map[string]string `yaml:"failures,omitempty" json:"failures,omitempty"`
}
