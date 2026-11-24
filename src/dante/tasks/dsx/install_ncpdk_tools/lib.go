// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package install_ncpdk_tools

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/install_ncpdk_tools/types"
)

const (
	TaskName    = "install-ncpdk-tools"
	Description = "Installs an NCPDK snapshot, gets deployctl and the SBOM materializer image through the artifact catalog, and prepares the DSX Ansible Collection on the target host"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// InitTask checks the settings before any task of the workflow runs.
func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{conf: c.Tasks.InstallNcpdkTools, workflowConf: c}
	if t.conf.Skip != nil && *t.conf.Skip {
		return t, nil
	}
	return t, ncpdk.ValidateInstall(t.request())
}

func (Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("install-ncpdk-tools skipped")
		return results, nil
	}
	req := t.request()
	if err := ncpdk.ValidateInstall(req); err != nil {
		return results, err
	}
	connection, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
		Base: t.workflowConf.SSH, WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
	})
	if err != nil {
		return results, fmt.Errorf("connect to the NCPDK host: %w", err)
	}
	defer dante_ssh.CloseClient(connection.Client)
	if err := dante_ssh.RequireClient(connection.Client); err != nil {
		return results, err
	}
	result, err := ncpdk.NewClient(connection.Client).Install(context.Background(), req)
	results.InstallNcpdkTools = &result
	return results, err
}

func (t Task) request() ncpdk.InstallRequest {
	return ncpdk.InstallRequest{
		Dir: t.conf.Dir, NCPDKRepository: t.conf.NCPDKRepository, NCPDKRef: t.conf.NCPDKRef,
		CollectionsRelease: t.conf.CollectionsRelease, CollectionsCommit: t.conf.CollectionsCommit,
		DeployctlRepository: t.conf.DeployctlRepository, DeployctlVersion: t.conf.DeployctlVersion,
		PythonVersion: t.conf.PythonVersion, GoProxy: t.conf.GoProxy, UVIndex: t.conf.UVIndex,
		HostTools:    t.conf.HostTools,
		NCPDKGitUser: t.conf.NCPDKGitUser, NCPDKGitToken: t.conf.NCPDKGitToken,
		DeployctlGitUser: t.conf.DeployctlGitUser, DeployctlGitToken: t.conf.DeployctlGitToken,
		Materializer: t.conf.BuildMaterializer == nil || *t.conf.BuildMaterializer, DeployctlImage: t.conf.DeployctlImage,
		Catalog: ncpdk.Catalog{Registry: t.conf.Registry, RegistryUser: t.conf.RegistryUser, RegistryToken: t.conf.RegistryToken,
			TLSVerify: t.conf.RegistryTLSVerify == nil || *t.conf.RegistryTLSVerify, Publish: t.conf.ArtifactPublish != nil && *t.conf.ArtifactPublish},
	}
}
