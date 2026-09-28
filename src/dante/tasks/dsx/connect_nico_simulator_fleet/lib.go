// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package connect_nico_simulator_fleet

import (
	"context"
	"errors"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/connect_nico_simulator_fleet/types"
	"time"
)

const TaskName = "connect-nico-simulator-fleet"
const Description = "Reconciles isolated simulator networking, expected bindings and source-owned Scout registration"

type Task struct {
	conf     types.Config
	workflow tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{c.Tasks.ConnectNicoSimulatorFleet, c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (result tasks.WorkflowResults, err error) {
	result = r
	c := t.conf
	if c.Skip != nil && *c.Skip {
		return result, nil
	}
	if r.DeployStratumSim == nil {
		return result, fmt.Errorf("deploy-stratum-sim must run before connect-nico-simulator-fleet")
	}
	req := c.Request
	if r.DeployNicoRms != nil {
		if req.RMSNamespace == "" {
			req.RMSNamespace = r.DeployNicoRms.Namespace
		}
		if req.RMSRelease == "" {
			req.RMSRelease = r.DeployNicoRms.Release
		}
	}
	req.Workspace = t.workflow.Global.WorkspaceDir
	if req.DatasetFile == "" && r.PrepareNicoSimulatorInventory != nil {
		req.DatasetFile = r.PrepareNicoSimulatorInventory.DatasetFile
	}
	if r.PrepareNicoSimulatorSite != nil {
		site := r.PrepareNicoSimulatorSite
		if req.Namespace == "" {
			req.Namespace = site.Namespace
		}
		if req.CoreService == "" {
			req.CoreService = site.CoreService
		}
		if req.CoreDeployment == "" {
			req.CoreDeployment = site.CoreService
		}
		if req.CoreConfigMap == "" {
			req.CoreConfigMap = site.CoreService + "-site-config-files"
		}
		if req.CoreCASecret == "" {
			req.CoreCASecret = site.CoreService + "-certificate"
		}
		if req.SiteAgentConfigMap == "" {
			req.SiteAgentConfigMap = "nico-rest-site-agent-config"
		}
	}

	if r.DeployNico != nil {
		if req.SiteID == "" && r.DeployNico.RegisterNicoSimulatorSite != nil {
			req.SiteID = r.DeployNico.RegisterNicoSimulatorSite.SiteID
		}
		if images := r.DeployNico.BuildNicoSimulatorImages; images != nil {
			if req.NetworkImage == "" {
				req.NetworkImage = images.NetworkImage
			}
			if req.ScoutImage == "" {
				req.ScoutImage = images.StratumImage
			}
		}
	}
	dry := danteexec.DefaultExecMode == "dry-run"
	if e := nico_factory.ValidateRequest(req, *r.DeployStratumSim, dry); e != nil {
		return result, e
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(req.TimeoutSeconds)*time.Second)
	defer cancel()
	if dry {
		v, e := (nico_factory.Client{DryRun: true}).Connect(ctx, req, *r.DeployStratumSim)
		result.ConnectNicoSimulatorFleet = &v
		return result, e
	}
	ssh, closeSSH, e := connection.Connect(t.workflow.SSH, t.workflow.Global.WorkspaceDir, TaskName)
	if e != nil {
		return result, e
	}
	defer closeSSH()
	cluster := kube.NewRemote(ssh, t.workflow.GetKubeConfig(r), false)
	httpClient := cluster.HTTPClient()
	defer httpClient.CloseIdleConnections()
	admin := nico.NewRemoteClient(ssh, t.workflow.GetKubeConfig(r))
	cert, e := admin.CreateClientCertificate(nico.ClientCertificateRequest{CommonName: "dante-nico-vm", TTL: time.Duration(req.TimeoutSeconds+120) * time.Second, TokenSecretNamespace: c.VaultTokenNamespace, TokenSecretName: c.VaultTokenSecret, VaultNamespace: c.VaultNamespace, VaultPod: c.VaultPod, PKIMount: c.VaultPKIMount, Role: c.VaultRole})
	if e != nil {
		return result, e
	}
	defer func() { err = errors.Join(err, admin.RevokeClientCertificate(cert)) }()
	target := nico.ForgeAdminRequest{Namespace: req.Namespace, ServiceName: req.CoreService, ServicePort: 1079, ServerName: req.CoreService + "." + req.Namespace + ".svc.cluster.local"}
	err = admin.WithSimulatorAdmin(ctx, cert, target, time.Duration(req.TimeoutSeconds)*time.Second, func(rpc nico.SimulatorRPC) error {
		v, e := (nico_factory.Client{Kube: cluster, HTTP: httpClient, RPC: rpc}).Connect(ctx, req, *r.DeployStratumSim)
		result.ConnectNicoSimulatorFleet = &v
		return e
	})
	return result, err
}
