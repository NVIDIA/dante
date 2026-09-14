// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_vms

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_dpf"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_vms/types"
)

const (
	TaskName    = "deploy-nico-vms"
	Description = "Creates a scalable NICo managed-host VM lab, directly registers a configurable leading population, and reserves the remaining population for full lifecycle onboarding"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployNicoVms, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	workingDirectory := t.conf.WorkingDirectory
	if workingDirectory == "" && r.PrepareNicoDpf != nil {
		workingDirectory = r.PrepareNicoDpf.WorkingDirectory
	}
	if workingDirectory == "" && r.InstallNicoVmPrereqs != nil {
		workingDirectory = r.InstallNicoVmPrereqs.WorkingDirectory
	}
	infraControllerPath := t.conf.InfraControllerPath
	if infraControllerPath == "" && r.ConfigureNico != nil {
		infraControllerPath = r.ConfigureNico.SourcePath
	}
	kubeconfigPath := t.conf.KubeconfigPath
	if kubeconfigPath == "" && r.DeployNicoMicrok8s != nil {
		kubeconfigPath = r.DeployNicoMicrok8s.KubeconfigPath
	}
	machines := t.conf.Machines
	if machines == 0 {
		machines = 3
	}
	if machines < 1 || machines > 99 {
		return r, fmt.Errorf("deploy-nico-vms machines must be between 1 and 99")
	}
	if t.conf.ForceInject < 0 || t.conf.ForceInject > machines {
		return r, fmt.Errorf("deploy-nico-vms force_inject must be between 0 and machines (%d)", machines)
	}
	if t.conf.DPF.Enabled != nil && *t.conf.DPF.Enabled {
		if machines != 3 || t.conf.ForceInject != 0 {
			return r, fmt.Errorf("DPF modeled hardware requires machines: 3 and force_inject: 0")
		}
		return t.deployDPF(r, workingDirectory)
	}
	if r.PrepareNicoDpf != nil {
		return r, fmt.Errorf("deploy-nico-vms must set dpf.enabled when using prepare-nico-dpf results")
	}
	pxeArtifactBaseImage, err := resolvePXEArtifactBaseImage(t.conf.PXEArtifactBaseImage, r)
	if err != nil {
		return r, err
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	sudoPassword := t.conf.SudoPassword
	if sudoPassword == "" {
		sudoPassword = t.workflowConf.SSH.Password
	}
	dpuFactoryBMCPassword := t.conf.DPUFactoryBMCPassword
	if dpuFactoryBMCPassword == "" {
		dpuFactoryBMCPassword = "0penBmc"
	}
	vmClient := nico_vm.NewClient(sshClient)
	result, err := vmClient.Deploy(nico_vm.DeployRequest{
		WorkingDirectory: workingDirectory, InfraControllerPath: infraControllerPath,
		KubeconfigPath: kubeconfigPath, KubectlPath: t.conf.KubectlPath,
		BMCImage: t.conf.BMCImage, DPUAgentImage: t.conf.DPUAgentImage,
		DHCPServerImage: t.conf.DHCPServerImage, PXEArtifactImage: t.conf.PXEArtifactImage, PXEBuilderBaseImage: t.conf.PXEBuilderBaseImage,
		PXEArtifactBaseImage: pxeArtifactBaseImage, CoreImage: t.conf.CoreImage,
		RuntimeImage: t.conf.RuntimeImage, Machines: machines, ForceInject: t.conf.ForceInject,
		DPUFactoryBMCPassword: dpuFactoryBMCPassword,
		SudoPassword:          sudoPassword,
	})
	if err != nil {
		return r, err
	}
	if t.conf.ForceInject > 0 {
		remoteNICo := nico.NewRemoteClient(sshClient, kubeconfigPath)
		if _, err := directlyDiscoverDPUs(context.Background(), remoteNICo, vmClient, workingDirectory, result.ManagedHosts); err != nil {
			return r, err
		}
	}
	if err := vmClient.Verify(nico_vm.VerifyRequest{
		WorkingDirectory: workingDirectory, KubeconfigPath: kubeconfigPath, KubectlPath: t.conf.KubectlPath,
		BMCImage: t.conf.BMCImage, Machines: machines, ForceInject: t.conf.ForceInject,
	}); err != nil {
		return r, err
	}
	r.DeployNicoVms = &types.Result{
		WorkingDirectory: result.WorkingDirectory, VMBinaryPath: result.VMBinaryPath,
		StateDirectory: result.StateDirectory, AssetDirectory: result.AssetDirectory,
		AssetSHA256: result.AssetSHA256, ToolDirectory: result.ToolDirectory,
		ToolSHA256: result.ToolSHA256, StackPath: result.StackPath,
		VMCount: result.VMCount, MachineCount: result.MachineCount,
		ForceInjected: result.ForceInjected, MultusAttached: result.MultusAttached,
		ManagedHosts: managedHostResults(result.ManagedHosts),
	}
	return r, nil
}

func (t Task) deployDPF(r tasks.WorkflowResults, workingDirectory string) (tasks.WorkflowResults, error) {
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	if err := nico_dpf.NewClient(sshClient).Phase(workingDirectory, "deploy"); err != nil {
		return r, err
	}
	hosts := nico_vm.ManagedHostTopologyForCount(3, 0)
	for index := range hosts {
		host := &hosts[index]
		host.HostName = strings.Replace(host.HostName, "nico-local-", "nico-local-dpf-", 1)
		host.DPUName = strings.Replace(host.DPUName, "nico-local-", "nico-local-dpf-", 1)
		host.HostBMCName = strings.Replace(host.HostBMCName, "nico-local-", "nico-local-dpf-", 1)
	}
	result := &types.Result{DPFEnabled: true, WorkingDirectory: workingDirectory,
		VMBinaryPath: path.Join(workingDirectory, "bin/vm"), StateDirectory: path.Join(workingDirectory, "state"),
		AssetDirectory: path.Join(workingDirectory, "dpf/runtime/source"), StackPath: path.Join(workingDirectory, "dpf/runtime/source/examples/nico-local-dpf/vm.yaml"),
		VMCount: 13, MachineCount: 3, MultusAttached: true, ManagedHosts: managedHostResults(hosts)}
	if r.PrepareNicoDpf != nil {
		result.AssetSHA256 = r.PrepareNicoDpf.AssetSHA256
	}
	r.DeployNicoVms = result
	return r, nil
}

func resolvePXEArtifactBaseImage(configured string, r tasks.WorkflowResults) (string, error) {
	if configured = strings.TrimSpace(configured); configured != "" {
		return configured, nil
	}
	if r.BuildNicoImages != nil && includesBuiltImage(r.BuildNicoImages.Images, "boot-artifacts-aarch64") {
		registry := strings.TrimRight(strings.TrimSpace(r.BuildNicoImages.Registry), "/")
		tag := strings.TrimSpace(r.BuildNicoImages.Tag)
		if registry != "" && tag != "" {
			registry = localRegistryReference(registry, r)
			return fmt.Sprintf("%s/boot-artifacts-aarch64:%s", registry, tag), nil
		}
	}
	return "", fmt.Errorf("deploy-nico-vms requires pxe_artifact_base_image, or a prior build-nico-images result that published boot-artifacts-aarch64")
}

func localRegistryReference(registry string, r tasks.WorkflowResults) string {
	if r.DeployNicoRegistry == nil {
		return registry
	}
	endpoint := strings.TrimRight(strings.TrimSpace(r.DeployNicoRegistry.Endpoint), "/")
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
