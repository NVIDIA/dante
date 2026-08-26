// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_vms

import (
	"fmt"
	"net"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_vms/types"
)

const (
	TaskName    = "deploy-nico-vms"
	Description = "Streams DANTE's bundled DPU simulation tools, reuses or builds NICo managed-host VM images, installs Multus, exports their networks, attaches NICo workloads, and validates pre-provision readiness"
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
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	sudoPassword := t.conf.SudoPassword
	if sudoPassword == "" {
		sudoPassword = t.workflowConf.SSH.Password
	}
	pxeArtifactBaseImage, err := resolvePXEArtifactBaseImage(t.conf.PXEArtifactBaseImage, r)
	if err != nil {
		return r, err
	}
	result, err := nico_vm.NewClient(sshClient).Deploy(nico_vm.DeployRequest{
		WorkingDirectory: workingDirectory, InfraControllerPath: infraControllerPath,
		KubeconfigPath: kubeconfigPath, KubectlPath: t.conf.KubectlPath,
		BMCImage: t.conf.BMCImage, DPUAgentImage: t.conf.DPUAgentImage,
		DHCPServerImage: t.conf.DHCPServerImage, PXEArtifactImage: t.conf.PXEArtifactImage, PXEBuilderBaseImage: t.conf.PXEBuilderBaseImage,
		PXEArtifactBaseImage: pxeArtifactBaseImage, CoreImage: t.conf.CoreImage,
		RuntimeImage: t.conf.RuntimeImage, SudoPassword: sudoPassword,
	})
	if err != nil {
		return r, err
	}
	r.DeployNicoVms = &types.Result{
		WorkingDirectory: result.WorkingDirectory, VMBinaryPath: result.VMBinaryPath,
		StateDirectory: result.StateDirectory, AssetDirectory: result.AssetDirectory,
		AssetSHA256: result.AssetSHA256, ToolDirectory: result.ToolDirectory,
		ToolSHA256: result.ToolSHA256, StackPath: result.StackPath,
		VMCount: result.VMCount, MultusAttached: result.MultusAttached,
		ManagedHosts: managedHostResults(result.ManagedHosts),
	}
	return r, nil
}

func resolvePXEArtifactBaseImage(configured string, r tasks.WorkflowResults) (string, error) {
	if configured = strings.TrimSpace(configured); configured != "" {
		return configured, nil
	}
	if r.BuildNicoImages != nil && includesBuiltImage(r.BuildNicoImages.Images, "nico") {
		registry := strings.TrimRight(strings.TrimSpace(r.BuildNicoImages.Registry), "/")
		tag := strings.TrimSpace(r.BuildNicoImages.Tag)
		if registry != "" && tag != "" {
			registry = localRegistryReference(registry, r)
			return fmt.Sprintf("%s/nico:%s", registry, tag), nil
		}
	}
	return "", fmt.Errorf("deploy-nico-vms requires pxe_artifact_base_image, or a prior build-nico-images result that published the nico image")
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
			ChassisSerial: host.ChassisSerial, DPUSerial: host.DPUSerial,
		})
	}
	return results
}

func resolvePXEArtifactBaseImage(configured string, r tasks.WorkflowResults) (string, error) {
	if configured = strings.TrimSpace(configured); configured != "" {
		return configured, nil
	}
	if r.BuildNicoImages != nil && includesBuiltImage(r.BuildNicoImages.Images, "nvmetal-carbide") {
		registry := strings.TrimRight(strings.TrimSpace(r.BuildNicoImages.Registry), "/")
		tag := strings.TrimSpace(r.BuildNicoImages.Tag)
		if registry != "" && tag != "" {
			registry = localRegistryReference(registry, r)
			return fmt.Sprintf("%s/nvmetal-carbide:%s", registry, tag), nil
		}
	}
	return "", fmt.Errorf("deploy-nico-vms requires pxe_artifact_base_image, or a prior build-nico-images result that published the nvmetal-carbide alias")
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
