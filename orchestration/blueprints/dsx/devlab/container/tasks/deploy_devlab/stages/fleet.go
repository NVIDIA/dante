// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package stages

import (
	"context"
	"errors"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab"
	devlabtypes "github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	inventory "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_devlab/types"
	"time"
)

type Fleet struct {
	StartHostScouts func(context.Context, string, string, []devlabtypes.ScoutBoot) error
	PrepareChassis  func(context.Context, []devlabtypes.Chassis, []devlabtypes.RackDevice) (map[string]string, error)
	conf            types.FleetConfig
	workflow        tasks.WorkflowConfig
}

func FleetEquipment(r tasks.WorkflowResults) *inventory.Result {
	if r.DeployStratumSim != nil {
		return r.DeployStratumSim
	}
	if r.SetEquipmentInventory != nil {
		return r.SetEquipmentInventory.Equipment
	}
	return nil
}

func NewFleet(conf types.FleetConfig, w tasks.WorkflowConfig) Fleet {
	return Fleet{conf: conf, workflow: w}
}
func (t Fleet) Connect(parent context.Context, r tasks.WorkflowResults, site *factorytypes.SiteResult) (result *nico_factory.Result, err error) {
	c := t.conf
	if c.Skip != nil && *c.Skip {
		return result, nil
	}
	equipment := FleetEquipment(r)
	if equipment == nil {
		return result, fmt.Errorf("prepared equipment or deploy-stratum-sim must precede %s", "deploy-devlab")
	}
	req := c.Request
	if r.DeployRms != nil {
		if req.RMSNamespace == "" {
			req.RMSNamespace = r.DeployRms.Namespace
		}
		if req.RMSRelease == "" {
			req.RMSRelease = r.DeployRms.Release
		}
	}
	req.Workspace = t.workflow.Global.WorkspaceDir
	if req.DatasetFile == "" && r.SetEquipmentInventory != nil {
		req.DatasetFile = r.SetEquipmentInventory.DatasetFile
	}
	if site != nil {
		if req.SiteID == "" {
			req.SiteID = site.SiteID
		}
		if req.SharedSiteAgentNamespace == "" {
			req.SharedSiteAgentNamespace = site.SharedSiteAgentNamespace
		}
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
	if e := nico_factory.ValidateRequest(req, *equipment, dry); e != nil {
		return result, e
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(req.TimeoutSeconds)*time.Second)
	defer cancel()
	if dry {
		v, e := (nico_factory.Client{DryRun: true}).Connect(ctx, req, *equipment)
		result = &v
		return result, e
	}
	ssh, closeSSH, e := connection.Connect(t.workflow.SSH, t.workflow.Global.WorkspaceDir, "deploy-devlab")
	if e != nil {
		return result, e
	}
	retainSSH := false
	defer func() {
		if !retainSSH {
			closeSSH()
		}
	}()
	retainSSH, e = t.retainUIForwards(ssh, closeSSH, req.Namespace)
	if e != nil {
		return result, e
	}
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
	fresh := func(callCtx context.Context, run func(nico.SimulatorRPC) error) error {
		return admin.WithSimulatorAdmin(callCtx, cert, target, time.Duration(req.TimeoutSeconds)*time.Second, run)
	}
	err = (nico_factory.Client{WithFreshRPC: fresh}).WithRPCReady(ctx, func(rpc nico.SimulatorRPC) error {
		reconcile := func(callCtx context.Context, credentials []nico.BMCRootCredential) error {
			selected := target
			selected.Credentials = credentials
			return admin.ReconcileBMCRootCredentials(callCtx, cert, selected)
		}
		client := nico_factory.Client{PrepareChassis: t.PrepareChassis, Kube: cluster, HTTP: httpClient, RPC: rpc, WithFreshRPC: fresh, ReconcileBMCCredentials: reconcile}
		client.StartHostScouts = t.StartHostScouts
		if req.RedfishProviders["dpu-bmc"] != "rust" && req.ReconcileFactoryCredentials != nil && *req.ReconcileFactoryCredentials && req.SimulatedNodeAccessSecret != "" {
			store := devlab.DPUCredentialStore{Client: devlab.Client{Kube: cluster}, HTTP: httpClient,
				TokenNamespace: c.VaultTokenNamespace, TokenSecret: c.VaultTokenSecret, VaultNamespace: c.VaultNamespace, VaultPod: c.VaultPod,
				FactoryUsername: req.FactoryBMCUsername, FactoryPassword: req.FactoryBMCPassword}
			client.AlignDPUCredential = store.Align
		}
		v, e := client.Connect(ctx, req, *equipment)
		result = &v
		return e
	})
	return result, err
}
