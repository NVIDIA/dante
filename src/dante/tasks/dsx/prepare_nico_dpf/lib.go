// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_dpf

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_dpf"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/prepare_nico_dpf/types"
	"path"
	"strings"
)

const TaskName = "prepare-nico-dpf"
const Description = "Prepares DPF boot images, CNI, modeled networks and NICo values for the existing MicroK8s control plane"

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.PrepareNicoDpf, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if (t.conf.Skip != nil && *t.conf.Skip) || t.conf.DPF.Enabled == nil || !*t.conf.DPF.Enabled {
		log.Notice(TaskName + " skipped (DPF disabled)")
		return r, nil
	}
	req, err := resolveRequest(t.conf, r)
	if err != nil {
		return r, err
	}
	ssh, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	result, err := nico_dpf.NewClient(ssh).Prepare(req)
	if err != nil {
		return r, err
	}
	r.PrepareNicoDpf = &types.Result{WorkingDirectory: result.WorkingDirectory, AssetDirectory: result.AssetDirectory, AssetSHA256: result.AssetSHA256,
		StackPath: result.StackPath, PXEArtifactImage: result.PXEArtifactImage, DPUInterface: result.DPUInterface, DPUClusterVIP: result.DPUClusterVIP}
	return r, nil
}

func resolveRequest(conf types.Config, r tasks.WorkflowResults) (nico_dpf.PrepareRequest, error) {
	dpf := conf.DPF
	req := nico_dpf.PrepareRequest{WorkingDirectory: conf.WorkingDirectory, SourcePath: conf.SourcePath, KubeconfigPath: conf.KubeconfigPath, KubectlPath: conf.KubectlPath,
		Registry: dpf.Registry, ImageTag: dpf.ImageTag, ChartVersion: dpf.ChartVersion, ScoutBinaryPath: dpf.ScoutBinaryPath,
		PXEArtifactBaseImage: dpf.PXEArtifactBaseImage, HostPXEArtifactImage: dpf.HostPXEArtifactImage, CNIArtifactsDirectory: dpf.CNIArtifactsDirectory, PodCIDR: dpf.PodCIDR}
	if install := r.InstallNicoVmPrereqs; install != nil {
		if req.WorkingDirectory == "" {
			req.WorkingDirectory = install.WorkingDirectory
		}
		if strings.Contains(install.VMBinarySource, "bundled") {
			return req, fmt.Errorf("DPF requires the current vmctl runtime from the reference checkout; configure an explicit local_vm_binary_path, remote_vm_binary_path or remote_vm_source_path in install-nico-vm-prereqs")
		}
	}
	if req.SourcePath == "" && r.ConfigureNico != nil {
		req.SourcePath = r.ConfigureNico.SourcePath
	}
	if req.SourcePath == "" && r.PrepareNicoLabConfig != nil {
		req.SourcePath = r.PrepareNicoLabConfig.SourcePath
	}
	if req.KubeconfigPath == "" && r.DeployNicoMicrok8s != nil {
		req.KubeconfigPath = r.DeployNicoMicrok8s.KubeconfigPath
	}
	if build := r.BuildNicoImages; build != nil && build.DPFEnabled {
		if req.Registry == "" {
			req.Registry = build.Registry
		}
		if req.ImageTag == "" {
			req.ImageTag = build.Tag
		}
		if req.ScoutBinaryPath == "" {
			req.ScoutBinaryPath = path.Join(build.SourcePath, "target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout")
		}
		for _, chart := range build.DPFCharts {
			_, version, found := strings.Cut(chart, "/nico-dpu-agent:")
			if found && req.ChartVersion == "" {
				req.ChartVersion = strings.ReplaceAll(version, "_", "+")
				break
			}
		}
	}
	return req, nil
}
