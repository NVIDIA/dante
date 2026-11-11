// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_vms

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/deploy_nico_vms/types"
)

const (
	stageName = "deploy-nico-vms"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the deploy-nico-vms stage: Creates a scalable NICo managed-host
// VM lab, directly registers a configurable leading population, and reserves
// the remaining population for full lifecycle onboarding. It records its
// result on prior.DeployNicoVms so later stages can consume it, and also
// returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DeployNicoVms, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	workingDirectory := t.conf.WorkingDirectory
	if workingDirectory == "" && prior.PrepareNicoDpf != nil {
		workingDirectory = prior.PrepareNicoDpf.WorkingDirectory
	}
	if workingDirectory == "" && prior.InstallNicoVmPrereqs != nil {
		workingDirectory = prior.InstallNicoVmPrereqs.WorkingDirectory
	}
	infraControllerPath := t.conf.InfraControllerPath
	if infraControllerPath == "" && prior.ConfigureNico != nil {
		infraControllerPath = prior.ConfigureNico.SourcePath
	}
	kubeconfigPath := t.conf.KubeconfigPath
	if kubeconfigPath == "" && prior.DeployNicoMicrok8s != nil {
		kubeconfigPath = prior.DeployNicoMicrok8s.KubeconfigPath
	}
	machines := t.conf.Machines
	if machines == 0 {
		machines = 3
	}
	if machines < 1 || machines > 99 {
		return fmt.Errorf("deploy-nico-vms machines must be between 1 and 99")
	}
	if t.conf.HardwareOnly != nil && *t.conf.HardwareOnly {
		if t.conf.DPF.Enabled != nil && *t.conf.DPF.Enabled {
			return fmt.Errorf("deploy-nico-vms hardware_only requires dpf.enabled: false")
		}
		if t.conf.ForceInject != 0 {
			return fmt.Errorf("deploy-nico-vms hardware_only requires force_inject: 0; an external controller provisions every DPU")
		}
		if t.conf.Bundle.Reference != "" {
			return fmt.Errorf("deploy-nico-vms hardware_only requires no bundle.reference; it builds its own hardware images")
		}
		if prior.PrepareNicoDpf != nil {
			return fmt.Errorf("deploy-nico-vms hardware_only requires no prepare-nico-dpf results; it does not use DPF")
		}
		return t.deployHardware(prior, workingDirectory, machines)
	}
	if t.conf.ExportNetworks != nil && *t.conf.ExportNetworks {
		return fmt.Errorf("deploy-nico-vms hardware_export_networks requires hardware_only: true")
	}
	if t.conf.DPF.Enabled != nil && *t.conf.DPF.Enabled {
		if machines != 3 {
			return fmt.Errorf("DPF modeled hardware requires machines: 3")
		}
		return t.deployDPF(prior, workingDirectory)
	}
	if t.conf.Bundle.Reference != "" {
		return fmt.Errorf("VM bundle selection requires dpf.enabled")
	}
	if t.conf.ForceInject < 0 || t.conf.ForceInject > machines {
		return fmt.Errorf("deploy-nico-vms force_inject must be between 0 and machines (%d)", machines)
	}
	if prior.PrepareNicoDpf != nil {
		return fmt.Errorf("deploy-nico-vms must set dpf.enabled when using prepare-nico-dpf results")
	}
	pxeArtifactBaseImage, err := resolvePXEArtifactBaseImage(t.conf.PXEArtifactBaseImage, prior)
	if err != nil {
		return err
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	sudoPassword := t.sudoPassword()
	dpuFactoryBMCPassword := t.conf.DPUFactoryBMCPassword
	if dpuFactoryBMCPassword == "" {
		dpuFactoryBMCPassword = "0penBmc"
	}
	vmClient := nico_vm.NewClient(sshClient)
	result, err := vmClient.Deploy(nico_vm.DeployRequest{
		ImageRegistry:    t.conf.ImageRegistry,
		WorkingDirectory: workingDirectory, InfraControllerPath: infraControllerPath,
		KubeconfigPath: kubeconfigPath, KubectlPath: t.conf.KubectlPath,
		BMC:      t.conf.BMC,
		BMCImage: t.conf.BMCImage, DPUAgentImage: t.conf.DPUAgentImage,
		BMCSourceRepository: t.conf.BMCSourceRepository, BMCSourceRevision: t.conf.BMCSourceRevision,
		DHCPServerImage: t.conf.DHCPServerImage, PXEArtifactImage: t.conf.PXEArtifactImage, PXEBuilderBaseImage: t.conf.PXEBuilderBaseImage,
		PXEArtifactBaseImage: pxeArtifactBaseImage, CoreImage: t.conf.CoreImage,
		RuntimeImage: t.conf.RuntimeImage, Machines: machines, ForceInject: t.conf.ForceInject,
		DPUFactoryBMCPassword: dpuFactoryBMCPassword,
		SudoPassword:          sudoPassword,
		NestedVirtualization:  t.conf.NestedVirtualization != nil && *t.conf.NestedVirtualization,
	})
	if err != nil {
		return err
	}
	if t.conf.ForceInject > 0 {
		remoteNICo := nico.NewRemoteClient(sshClient, kubeconfigPath)
		if _, err := directlyDiscoverDPUs(context.Background(), remoteNICo, vmClient, workingDirectory, result.ManagedHosts); err != nil {
			return err
		}
	}
	if err := vmClient.Verify(nico_vm.VerifyRequest{
		WorkingDirectory: workingDirectory, KubeconfigPath: kubeconfigPath, KubectlPath: t.conf.KubectlPath,
		BMCImage: t.conf.BMCImage, Machines: machines, ForceInject: t.conf.ForceInject,
	}); err != nil {
		return err
	}
	prior.DeployNicoVms = &types.Result{
		WorkingDirectory: result.WorkingDirectory, VMBinaryPath: result.VMBinaryPath,
		StateDirectory: result.StateDirectory, AssetDirectory: result.AssetDirectory,
		AssetSHA256: result.AssetSHA256, ToolDirectory: result.ToolDirectory,
		ToolSHA256: result.ToolSHA256, StackPath: result.StackPath,
		VMCount: result.VMCount, MachineCount: result.MachineCount,
		ForceInjected: result.ForceInjected, MultusAttached: result.MultusAttached,
		ManagedHosts: managedHostResults(result.ManagedHosts),
	}
	return nil
}

// sudoPassword is the configured sudo_password, or the SSH password when it
// is empty, for host network operations.
func (t stage) sudoPassword() string {
	if t.conf.SudoPassword != "" {
		return t.conf.SudoPassword
	}
	return t.workflowConf.SSH.Password
}

// deployHardware starts the hardware-only lab: no NICo control plane, so no
// direct DPU discovery and no NICo readiness verification follow.
func (t stage) deployHardware(prior *stages.Results, workingDirectory string, machines int) error {
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	result, err := nico_vm.NewClient(sshClient).DeployHardware(nico_vm.HardwareDeployRequest{
		ImageRegistry: t.conf.ImageRegistry, WorkingDirectory: workingDirectory,
		BMC: t.conf.BMC, BMCImage: t.conf.BMCImage,
		BMCSourceRepository: t.conf.BMCSourceRepository, BMCSourceRevision: t.conf.BMCSourceRevision,
		Machines:             machines,
		SudoPassword:         t.sudoPassword(),
		ExportNetworks:       t.conf.ExportNetworks != nil && *t.conf.ExportNetworks,
		NestedVirtualization: t.conf.NestedVirtualization != nil && *t.conf.NestedVirtualization,
	})
	if err != nil {
		return err
	}
	prior.DeployNicoVms = &types.Result{
		WorkingDirectory: result.WorkingDirectory, VMBinaryPath: result.VMBinaryPath,
		StateDirectory: result.StateDirectory, AssetDirectory: result.AssetDirectory,
		AssetSHA256: result.AssetSHA256, ToolDirectory: result.ToolDirectory,
		ToolSHA256: result.ToolSHA256, StackPath: result.StackPath,
		VMCount: result.VMCount, MachineCount: result.MachineCount,
		HardwareOnly: true,
		ManagedHosts: managedHostResults(result.ManagedHosts),
	}
	return nil
}

func resolvePXEArtifactBaseImage(configured string, prior *stages.Results) (string, error) {
	if configured = strings.TrimSpace(configured); configured != "" {
		return configured, nil
	}
	if prior.BuildNicoImages != nil && includesBuiltImage(prior.BuildNicoImages.Images, "boot-artifacts-aarch64") {
		registry := strings.TrimRight(strings.TrimSpace(prior.BuildNicoImages.Registry), "/")
		tag := strings.TrimSpace(prior.BuildNicoImages.Tag)
		if registry != "" && tag != "" {
			registry = localRegistryReference(registry, prior)
			return fmt.Sprintf("%s/boot-artifacts-aarch64:%s", registry, tag), nil
		}
	}
	return "", fmt.Errorf("deploy-nico-vms requires pxe_artifact_base_image, or a prior build-nico-images result that published boot-artifacts-aarch64")
}

func localRegistryReference(registry string, prior *stages.Results) string {
	if prior.DeployNicoRegistry == nil {
		return registry
	}
	endpoint := strings.TrimRight(strings.TrimSpace(prior.DeployNicoRegistry.Endpoint), "/")
	if endpoint == "" || (registry != endpoint && !strings.HasPrefix(registry, endpoint+"/")) {
		return registry
	}
	_, port, err := net.SplitHostPort(endpoint)
	if err != nil {
		return registry
	}
	return net.JoinHostPort("127.0.0.1", port) + strings.TrimPrefix(registry, endpoint)
}

func includesBuiltImage(images []string, expected string) bool {
	for _, image := range images {
		if strings.TrimSpace(image) == expected {
			return true
		}
	}
	return false
}

func managedHostResults(hosts []nico_vm.ManagedHostTopology) []types.ManagedHostTopology {
	results := make([]types.ManagedHostTopology, 0, len(hosts))
	for _, host := range hosts {
		results = append(results, types.ManagedHostTopology{
			Number: host.Number, HostName: host.HostName, DPUName: host.DPUName,
			HostBMCName: host.HostBMCName, BMCMACAddress: host.BMCMACAddress,
			DPUBMCMACAddress:     host.DPUBMCMACAddress,
			DPUFactoryMACAddress: host.DPUFactoryMACAddress,
			ChassisSerial:        host.ChassisSerial, DPUSerial: host.DPUSerial,
			ForceInjected: host.ForceInjected,
		})
	}
	return results
}

type directDiscoveryAPI interface {
	CreateClientCertificate(nico.ClientCertificateRequest) (*nico.ClientCertificate, error)
	RevokeClientCertificate(*nico.ClientCertificate) error
	DiscoverDPUMachines(context.Context, *nico.ClientCertificate, nico.DPUMachineDiscoveryRequest) ([]nico.DPUMachineDiscoveryResult, error)
}

type directDiscoveryVM interface {
	WaitForDPUDiscovery(nico_vm.DPUDiscoveryRequest) ([]nico_vm.DPUDiscoveryObservation, error)
}

func directlyDiscoverDPUs(ctx context.Context, api directDiscoveryAPI, vm directDiscoveryVM, workingDirectory string, topology []nico_vm.ManagedHostTopology) (results []nico.DPUMachineDiscoveryResult, err error) {
	forced := make([]nico_vm.ManagedHostTopology, 0, len(topology))
	numbers := make([]int, 0, len(topology))
	for _, host := range topology {
		if !host.ForceInjected {
			continue
		}
		forced = append(forced, host)
		numbers = append(numbers, host.Number)
	}
	if len(forced) == 0 {
		return nil, nil
	}
	observations, err := vm.WaitForDPUDiscovery(nico_vm.DPUDiscoveryRequest{
		WorkingDirectory: workingDirectory, DPUNumbers: numbers,
	})
	if err != nil {
		return nil, err
	}
	interfaces := make(map[int]string, len(observations))
	for _, observation := range observations {
		interfaces[observation.Number] = observation.MachineInterfaceID
	}
	machines := make([]nico.DPUMachineDiscovery, 0, len(forced))
	for _, host := range forced {
		interfaceID := interfaces[host.Number]
		if interfaceID == "" {
			return nil, fmt.Errorf("direct NICo DPU discovery did not observe a Machine interface for %s", host.DPUName)
		}
		machines = append(machines, nico.DPUMachineDiscovery{
			MachineInterfaceID: interfaceID, ProductSerial: host.DPUSerial,
			BoardSerial: "Unspecified Base Board Serial Number", ChassisSerial: "Unspecified Chassis Board Serial Number",
			FactoryMACAddress: host.DPUFactoryMACAddress,
		})
	}
	certificate, err := api.CreateClientCertificate(nico.ClientCertificateRequest{})
	if err != nil {
		return nil, fmt.Errorf("create NICo Forge client certificate for direct DPU discovery: %w", err)
	}
	defer func() {
		if revokeErr := api.RevokeClientCertificate(certificate); revokeErr != nil {
			err = errors.Join(err, fmt.Errorf("revoke NICo Forge client certificate after direct DPU discovery: %w", revokeErr))
		}
	}()
	results, err = api.DiscoverDPUMachines(ctx, certificate, nico.DPUMachineDiscoveryRequest{Machines: machines})
	if err != nil {
		return nil, fmt.Errorf("directly discover force-injected NICo DPUs: %w", err)
	}
	return results, nil
}
