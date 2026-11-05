// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_vms

import (
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
)

type Config struct {
	Bundle                vmtypes.BundleConfig    `yaml:"bundle" helptext:"Complete published VM artifact bundle; empty reuses the prepared local workspace"`
	BMC                   vmtypes.BMCSourceConfig `yaml:"bmc" helptext:"Shared BMC simulator source and revision overrides"`
	ImageRegistry         cachetypes.Config       `yaml:"image_registry" helptext:"Published container cache; inherits global image_registry and supports per-image repository, path and tag overrides"`
	Skip                  *bool                   `yaml:"skip" default:"false" helptext:"If true, skip NICo managed-host VM deployment"`
	WorkingDirectory      string                  `yaml:"working_directory" path:"true" helptext:"Absolute remote NICo VM working directory; may come from install-nico-vm-prereqs"`
	InfraControllerPath   string                  `yaml:"infra_controller_path" path:"true" helptext:"Remote unified infra-controller checkout used for BMC, ARM64 Scout, agent, DHCP, iPXE, and PXE artifact builds"`
	KubeconfigPath        string                  `yaml:"kubeconfig_path" path:"true" helptext:"Remote kubeconfig for the single-node NICo MicroK8s cluster"`
	KubectlPath           string                  `yaml:"kubectl_path" path:"true" default:"/snap/microk8s/current/kubectl" helptext:"Remote kubectl executable used for Multus attachment and NICo readiness"`
	BMCImage              string                  `yaml:"bmc_image" helptext:"BMC mock image consumed by the VM stack; the embedded builder default is used when empty"`
	BMCSourceRepository   string                  `yaml:"bmc_source_repository" helptext:"Separate simulator source cloned on a BMC cache miss; must accept the embedded vm-bmc-mock adapter build"`
	BMCSourceRevision     string                  `yaml:"bmc_source_revision" helptext:"Pinned simulator source revision for BMC source fallback"`
	DPUAgentImage         string                  `yaml:"dpu_agent_image" helptext:"ARM64 NICo DPU agent image consumed by DPU VMs; the embedded builder default is used when empty"`
	DHCPServerImage       string                  `yaml:"dhcp_server_image" helptext:"ARM64 NICo DHCP server image consumed by DPU VMs; the embedded builder default is used when empty"`
	PXEArtifactImage      string                  `yaml:"pxe_artifact_image" helptext:"PXE artifact image injected into nico-pxe; the embedded builder default is used when empty"`
	PXEBuilderBaseImage   string                  `yaml:"pxe_builder_base_image" helptext:"Base image used to prepare the native-architecture PXE build container"`
	PXEArtifactBaseImage  string                  `yaml:"pxe_artifact_base_image" helptext:"ARM64 boot-artifact image used by the generated native-architecture PXE artifact image; defaults to boot-artifacts-aarch64 published by build-nico-images, using loopback when DANTE deployed the registry on the build host"`
	CoreImage             string                  `yaml:"core_image" helptext:"NICo Core image copied into the DPU agent image"`
	RuntimeImage          string                  `yaml:"runtime_image" helptext:"Runtime base image for the DPU agent image"`
	Machines              int                     `yaml:"machines" default:"3" helptext:"Number of managed-host groups to create; each group contains one host, one DPU, one host BMC, and one DPU BMC"`
	ForceInject           int                     `yaml:"force_inject" default:"0" helptext:"Number of leading managed-host groups to inject through the direct agent-registration path; remaining groups are reserved for full lifecycle onboarding"`
	DPUFactoryBMCPassword string                  `yaml:"dpu_factory_bmc_password" envalias:"NICO_VM_DPU_FACTORY_BMC_PASSWORD" secret:"true" default:"0penBmc" helptext:"Factory root password exposed by disposable DPU BMCs and seeded as NICo's global DPU factory default"`
	SudoPassword          string                  `yaml:"sudo_password" envalias:"NICO_VM_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password for Multus and host bridge operations; defaults to ssh.password"`
	DPF                   DPFConfig               `yaml:"dpf" helptext:"Modeled-DPU deployment through DPF; enabled by default"`
	HardwareOnly          *bool                   `yaml:"hardware_only" default:"false" helptext:"Start only the emulated hardware (hosts, DPUs, their BMCs and networks) for an external controller: no NICo builds, infra-controller checkout, Kubernetes or attachment. BMCs serve authenticated Redfish on port 443 with their own self-signed certificates. Requires dpf.enabled: false and force_inject: 0"`
	ExportNetworks        *bool                   `yaml:"hardware_export_networks" default:"false" helptext:"With hardware_only, export the lab networks to host bridges (nico-vm-admin, nico-vm-fabric, nico-vm-host-N) after the stack starts, for a controller that runs on the host. The controller must serve DHCP on bmc-admin; BMCs start Redfish only after they get a lease"`
	NestedVirtualization  *bool                   `yaml:"nested_virtualization" default:"false" helptext:"Start ARM64 managed hosts with the virtual EL2 exposed (QEMU machine virt,virtualization=on) so guests running on them get /dev/kvm; needs the station kernel booted with kvm-arm.mode=nested and install-vmaas-host-qemu (QEMU 10.1.0+). VMaaS labs only; no effect on amd64 hosts"`
}

type DPFConfig struct {
	DiscoveryRetrySeconds int   `yaml:"discovery_retry_seconds" default:"0" helptext:"NICo lab controller reboot retry interval; zero preserves the existing setting, otherwise at least 300 seconds"`
	HostMemoryMiB         int   `yaml:"host_memory_mib" default:"0" helptext:"Managed host RAM in MiB; zero preserves the prepared stack, otherwise at least 4096; DPU memory is unchanged"`
	Enabled               *bool `yaml:"enabled" default:"true" helptext:"Deploy the prepared three-host DPF topology against existing MicroK8s; requires prepare-nico-dpf. Must be true: the non-DPF modeled DPUs were removed"`
	ControlPlaneOnly      *bool `yaml:"control_plane_only" default:"false" helptext:"Reconcile only the DPU-facing API endpoint and server certificate of an activated DPF deployment; do not operate on VMs or retry provisioning"`
}

type Result struct {
	ControlPlaneOnly bool                  `yaml:"control_plane_only,omitempty"`
	DPFEnabled       bool                  `yaml:"dpf_enabled"`
	WorkingDirectory string                `yaml:"working_directory"`
	VMBinaryPath     string                `yaml:"vm_binary_path"`
	StateDirectory   string                `yaml:"state_directory"`
	AssetDirectory   string                `yaml:"asset_directory"`
	AssetSHA256      string                `yaml:"asset_sha256"`
	ToolDirectory    string                `yaml:"tool_directory"`
	ToolSHA256       string                `yaml:"tool_sha256"`
	StackPath        string                `yaml:"stack_path"`
	VMCount          int                   `yaml:"vm_count"`
	MachineCount     int                   `yaml:"machine_count"`
	ForceInjected    int                   `yaml:"force_injected"`
	MultusAttached   bool                  `yaml:"multus_attached"`
	HardwareOnly     bool                  `yaml:"hardware_only,omitempty"`
	ManagedHosts     []ManagedHostTopology `yaml:"managed_hosts"`
}

// ManagedHostTopology is the task-facing, dependency-free VM identity record.
type ManagedHostTopology struct {
	Number               int    `yaml:"number" json:"number"`
	HostName             string `yaml:"host_name" json:"host_name"`
	DPUName              string `yaml:"dpu_name" json:"dpu_name"`
	HostBMCName          string `yaml:"host_bmc_name" json:"host_bmc_name"`
	BMCMACAddress        string `yaml:"bmc_mac_address" json:"bmc_mac_address"`
	DPUBMCMACAddress     string `yaml:"dpu_bmc_mac_address" json:"dpu_bmc_mac_address"`
	DPUFactoryMACAddress string `yaml:"dpu_factory_mac_address" json:"dpu_factory_mac_address"`
	ChassisSerial        string `yaml:"chassis_serial" json:"chassis_serial"`
	DPUSerial            string `yaml:"dpu_serial" json:"dpu_serial"`
	ForceInjected        bool   `yaml:"force_injected" json:"force_injected"`
}
