// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"

type ImageBuildConfig struct {
	DPUBootDiagnostics *bool             `yaml:"dpu_boot_diagnostics" default:"false" helptext:"Enable stock-BFB initramfs debug shell, block-event capture, libblkid logging, and udev syscall tracing; changes boot timing"`
	DPUMemoryMiB       int               `yaml:"dpu_memory_mib" default:"12288" helptext:"Memory per stock-BFB DPU in MiB; must be positive"`
	BFBMode            string            `yaml:"bfb_mode" default:"auto" helptext:"auto selects stock-rshim on ARM64 and repository on AMD64; stock-rshim builds five images and repository builds six"`
	Architecture       string            `yaml:"architecture" helptext:"Native host architecture, amd64 or arm64; defaults to the build host"`
	SharedDPUImages    map[string]string `yaml:"shared_dpu_images" helptext:"Verified immutable ARM64 dpu-os and dpu-target images reused by AMD64 native builds"`
	RegistryInsecure   *bool             `yaml:"registry_insecure" default:"false" helptext:"Allow plain HTTP manifest lookup only for the selected image_registry repository host; Docker daemon trust must already be configured"`
	BuildSupportImages *bool             `yaml:"build_support_images" default:"false" helptext:"Build and publish missing BMC, CNI and PXE builder inputs on the selected build host before building VM disks"`
	Local              *bool             `yaml:"local" default:"true" helptext:"Run on the DANTE runner; false executes on the configured SSH target with target-local paths"`
	WorkingDirectory   string            `yaml:"working_directory" path:"true" helptext:"Dedicated VM image workspace on the selected build host"`
	SourcePath         string            `yaml:"source_path" path:"true" helptext:"Pinned NICo source checkout used by the embedded VM recipes"`
	VMBinaryPath       string            `yaml:"vm_binary_path" path:"true" helptext:"DANTE vm executable for the native build host"`
	ScoutBinaryPath    string            `yaml:"scout_binary_path" path:"true" helptext:"ARM64 forge-scout extracted from the published build-artifacts container"`
	Registry           string            `yaml:"registry" helptext:"Existing local HTTP registry/repository prefix for staging pulled containers"`
	ImageTag           string            `yaml:"image_tag" helptext:"Pinned NICo source/image revision"`
	ChartVersion       string            `yaml:"chart_version" default:"1.0.0" helptext:"DPF service chart version recorded with the artifacts; prepare-nico-dpf requires the same dpf.chart_version"`
	ImageRegistry      cachetypes.Config `yaml:"image_registry" helptext:"Published container source; inherits global image_registry"`
	Accelerator        string            `yaml:"accelerator" default:"auto" helptext:"Packer VM accelerator: auto selects usable KVM or software TCG; kvm and tcg require the selected mode"`
	ImageBuilder       string            `yaml:"image_builder" default:"packer" helptext:"Disk provisioner: packer boots a guest; native provisions the matching host-architecture filesystem in an isolated native container"`
	NativeBuilderImage string            `yaml:"native_builder_image" helptext:"Immutable Docker image digest for native provisioning; required when image_builder is native"`
	ArtifactCache      *bool             `yaml:"artifact_cache" default:"false" helptext:"Reuse and optionally publish input-addressed VM artifacts using image_registry settings"`
	SetupDaemon        *bool             `yaml:"setup_daemon" default:"false" helptext:"Install and restart the user VM daemon using the selected DANTE binary before building"`
	Rebuild            *bool             `yaml:"rebuild" default:"true" helptext:"Rebuild VM disks even when their recipe inputs match"`
}

type ImageBuildResult struct {
	BFBMode             string `yaml:"bfb_mode"`
	WorkingDirectory    string `yaml:"working_directory"`
	StateDirectory      string `yaml:"state_directory"`
	StackPath           string `yaml:"stack_path"`
	DeploymentStackPath string `yaml:"deployment_stack_path"`
	DPUImagePath        string `yaml:"dpu_image_path"`
	HostImagePath       string `yaml:"host_image_path"`
	Complete            bool   `yaml:"complete"`
}
