// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_dpf

import (
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
)

type Config struct {
	BMC              vmtypes.BMCSourceConfig `yaml:"bmc" helptext:"Shared BMC simulator source and revision overrides"`
	ChartRegistry    charttypes.Config       `yaml:"chart_registry" helptext:"Published Helm chart cache; inherits global chart_registry"`
	ImageRegistry    cachetypes.Config       `yaml:"image_registry" helptext:"Published cache for patched DPF BMC and OVS CNI containers"`
	Skip             *bool                   `yaml:"skip" default:"false" helptext:"Skip DPF modeled-hardware preparation"`
	WorkingDirectory string                  `yaml:"working_directory" path:"true" helptext:"Remote VM workspace; defaults to install-nico-vm-prereqs results"`
	SourcePath       string                  `yaml:"source_path" path:"true" helptext:"Prepared NICo lab checkout; defaults to configure-nico or prepare-nico-lab-config results"`
	KubeconfigPath   string                  `yaml:"kubeconfig_path" path:"true" helptext:"Existing single-node MicroK8s kubeconfig on the VM host"`
	KubectlPath      string                  `yaml:"kubectl_path" path:"true" default:"/snap/microk8s/current/kubectl" helptext:"Remote kubectl executable"`
	DPF              DPFConfig               `yaml:"dpf" helptext:"Modeled-DPU configuration; enabled by default"`
}

type DPFConfig struct {
	MFTARM64PackagePath   string `yaml:"mft_arm64_package_path" path:"true" helptext:"Remote official MFT ARM64 package required by mlx5 DPU images; downloaded from NVIDIA's public CUDA apt repository and cached under the DPF artifact directory when omitted"`
	MFTHostPackagePath    string `yaml:"mft_host_package_path" path:"true" helptext:"Remote official MFT AMD64 package on x86 hosts; ARM64 hosts reuse mft_arm64_package_path. Downloaded from NVIDIA's public CUDA apt repository and cached under the DPF artifact directory when omitted"`
	Enabled               *bool  `yaml:"enabled" default:"true" helptext:"Prepare the three-host DPF lab for the existing MicroK8s control plane"`
	Registry              string `yaml:"registry" helptext:"Existing plain-HTTP registry/repository prefix; defaults to the DPF image build result"`
	ImageTag              string `yaml:"image_tag" helptext:"Published NICo and DPF image tag; defaults to the DPF image build result"`
	ChartVersion          string `yaml:"chart_version" helptext:"Published DPF chart SemVer version; defaults to the DPF image build result"`
	ScoutBinaryPath       string `yaml:"scout_binary_path" path:"true" helptext:"Remote ARM64 forge-scout binary; defaults to the source build result's target-arm64-local output"`
	PXEArtifactBaseImage  string `yaml:"pxe_artifact_base_image" helptext:"Base image for the modeled PXE artifacts; defaults to registry/nico:image_tag"`
	HostPXEArtifactImage  string `yaml:"host_pxe_artifact_image" helptext:"Published x86 boot artifact image for x86 hosts; defaults to registry/boot-artifacts-x86_64:image_tag"`
	CNIArtifactsDirectory string `yaml:"cni_artifacts_directory" path:"true" helptext:"Optional remote validated OVS CNI package directory; builds the pinned CNI sources when omitted"`
	PodCIDR               string `yaml:"pod_cidr" default:"10.1.0.0/16" helptext:"MicroK8s IPv4 pod network used by the scoped modeled-BMC Redfish routing rule"`
}

type Result struct {
	WorkingDirectory string `yaml:"working_directory"`
	AssetDirectory   string `yaml:"asset_directory"`
	AssetSHA256      string `yaml:"asset_sha256"`
	StackPath        string `yaml:"stack_path"`
	PXEArtifactImage string `yaml:"pxe_artifact_image"`
	DPUInterface     string `yaml:"dpu_interface"`
	DPUClusterVIP    string `yaml:"dpu_cluster_vip"`
}
