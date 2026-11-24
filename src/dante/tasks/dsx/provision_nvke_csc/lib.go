// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package provision_nvke_csc

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nvke"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/provision_nvke_csc/types"
)

const (
	TaskName    = "provision-nvke-csc"
	Description = "Creates the NVKE common-services cluster on the simulated site's csc-host with nvkectl bootstrap site (no Tier-0)"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// InitTask rejects unusable settings, such as host_routes without
// host_container or a credential whose variable is empty, before the
// workflow starts.
func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{conf: c.Tasks.ProvisionNvkeCsc, workflowConf: c}
	if t.conf.Skip == nil || !*t.conf.Skip {
		req, err := t.request()
		if err == nil {
			err = nvke.ValidateProvision(req)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", TaskName, err)
		}
	}
	return t, nil
}

func (Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("provision-nvke-csc skipped")
		return results, nil
	}
	req, err := t.request()
	if err != nil {
		return results, err
	}
	if err := nvke.ValidateProvision(req); err != nil {
		return results, err
	}
	// Each remote step opens its own SSH session: the bootstrap runs for tens of minutes and a dropped
	// session must cost one poll, not the run.
	client := nvke.NewClient(func() (dante_ssh.Client, func(), error) {
		connection, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
			Base: t.workflowConf.SSH, WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("connect to the site host: %w", err)
		}
		if err := dante_ssh.RequireClient(connection.Client); err != nil {
			dante_ssh.CloseClient(connection.Client)
			return nil, nil, err
		}
		return connection.Client, func() { dante_ssh.CloseClient(connection.Client) }, nil
	})
	run := client.Provision
	if boolValue(t.conf.ReportOnly, false) {
		run = client.Report
	}
	result, err := run(context.Background(), req)
	results.ProvisionNvkeCsc = &result
	return results, err
}

func boolValue(b *bool, fallback bool) bool {
	if b == nil {
		return fallback
	}
	return *b
}

func (t Task) request() (nvke.ProvisionRequest, error) {
	c := t.conf
	return nvke.ProvisionRequest{
		HostContainer: c.HostContainer, Operator: c.Operator, Guest: c.Guest, GuestDir: c.GuestDir, Dir: c.Dir,
		ClusterName: c.ClusterName, NodeName: c.NodeName, NodeIP: c.NodeIP, K8sVersion: c.K8sVersion,
		CNIName: c.CNIName, CNIVersion: c.CNIVersion, PodCIDR: c.PodCIDR, ServiceCIDR: c.ServiceCIDR,
		EtcdEncryption: boolValue(c.EtcdEncryption, true), SystemReservedMemory: c.SystemReservedMemory,
		TrustDomain: c.TrustDomain, OIDCProviders: c.OIDCProviders, MaxPods: c.MaxPods,
		DataVolume: boolValue(c.DataVolume, true), NVKEControllerImage: c.NVKEControllerImage,
		ProvisionedProviderImage: c.ProvisionedProviderImage, ArtifactsDir: c.ArtifactsDir, Tools: c.Tools, RegistryHost: c.RegistryHost,
		RegistryUser: c.RegistryUser, RegistryToken: c.RegistryToken, Env: c.Env, TimeoutMinutes: c.TimeoutMinutes,
		KeepBootstrapCluster: boolValue(c.KeepBootstrapCluster, false), RetryFailed: boolValue(c.RetryFailed, false),
		HostRoutes: c.HostRoutes,
	}, nil
}
