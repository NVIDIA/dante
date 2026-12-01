// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package stages

import (
	"context"
	"errors"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_mirage/types"
	"path/filepath"
	"time"
)

type Site struct {
	conf     types.SiteConfig
	workflow tasks.WorkflowConfig
}

func NewSite(conf types.SiteConfig, c tasks.WorkflowConfig) *Site {
	conf.ChartRegistry = conf.ChartRegistry.WithDefaults(c.ChartRegistryDefaults())
	return &Site{conf, c}
}
func (t Site) Prepare(r tasks.WorkflowResults) (*factorytypes.SiteResult, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		return nil, nil
	}
	req := t.conf.SiteRequest
	if req.RMSAddress == "" && r.DeployRms != nil {
		req.RMSAddress = r.DeployRms.Endpoint
	}
	if req.ExistingCoreService != "" && req.SiteID == "" && r.DeployNico != nil && r.DeployNico.DeployNicoSiteAgent != nil {
		req.SiteID = r.DeployNico.DeployNicoSiteAgent.SiteUUID
	}
	if req.ExistingCoreService == "" && req.SiteID == "" && r.DeployNico != nil && r.DeployNico.RegisterNicoSimulatorSite != nil {
		req.SiteID = r.DeployNico.RegisterNicoSimulatorSite.SiteID
		if req.SiteName == "" {
			req.SiteName = r.DeployNico.RegisterNicoSimulatorSite.SiteName
		}
	}
	dry := danteexec.DefaultExecMode == "dry-run"
	if e := nico_factory.ValidateSiteRequest(req, dry); e != nil {
		return nil, e
	}
	var group map[string]any
	if req.ExistingCoreService != "" && t.conf.RackGroupTopology == "" {
		return nil, fmt.Errorf("existing site preparation requires the workshop rack group topology")
	}
	if t.conf.RackGroupTopology != "" {
		file := t.conf.InventoryFile
		if file == "" && r.SetEquipmentInventory != nil {
			file = r.SetEquipmentInventory.InventoryFile
		}
		if file == "" {
			return nil, fmt.Errorf("rack-group preparation requires prepared inventory")
		}
		if !filepath.IsAbs(file) {
			file = filepath.Join(t.workflow.Global.WorkspaceDir, file)
		}
		records, e := nico.ReadExpectedInventory(file)
		if e != nil {
			return nil, e
		}
		group, e = nico_factory.SimulatorRackGroup(req, t.conf.RackGroupTopology, t.conf.RackGroupProtocol, records)
		if e != nil {
			return nil, e
		}
	}
	client := nico_factory.Client{DryRun: dry}
	var admin nico.Client
	if !dry {
		ssh, closeSSH, e := connection.Connect(t.workflow.SSH, t.workflow.Global.WorkspaceDir, "deploy-mirage")
		if e != nil {
			return nil, e
		}
		defer closeSSH()
		client.Kube = kube.NewRemote(ssh, t.workflow.GetKubeConfig(r), false).WithChartRegistry(t.conf.ChartRegistry)
		admin = nico.NewRemoteClient(ssh, t.workflow.GetKubeConfig(r))
	}
	result, e := client.PrepareSite(context.Background(), req)

	if e != nil || group == nil {
		return &result, e
	}
	if dry {
		return &result, client.EnsureSimulatorRackGroup(context.Background(), group)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(req.TimeoutSeconds)*time.Second)
	defer cancel()
	cert, e := admin.CreateClientCertificate(nico.ClientCertificateRequest{CommonName: "dante-nico-vm", TTL: time.Duration(req.TimeoutSeconds+120) * time.Second, TokenSecretNamespace: t.conf.VaultTokenNamespace, TokenSecretName: t.conf.VaultTokenSecret, VaultNamespace: t.conf.VaultNamespace, VaultPod: t.conf.VaultPod, PKIMount: t.conf.VaultPKIMount, Role: t.conf.VaultRole})
	if e != nil {
		return &result, e
	}
	target := nico.ForgeAdminRequest{Namespace: result.Namespace, ServiceName: result.CoreService, ServicePort: 1079, ServerName: result.CoreService + "." + result.Namespace + ".svc.cluster.local"}
	e = admin.WithSimulatorAdmin(ctx, cert, target, time.Duration(req.TimeoutSeconds)*time.Second, func(rpc nico.SimulatorRPC) error {
		core := nico_factory.Client{RPC: rpc}
		if req.ExistingCoreService != "" {
			if err := core.CheckWorkshopRackProfile(ctx, req); err != nil {
				return err
			}
		}
		if err := core.EnsureSimulatorRackGroup(ctx, group); err != nil {
			return err
		}
		if req.ExistingCoreService != "" {
			return core.EnsureWorkshopRacks(ctx, req.RackProfileID, group)
		}
		return nil
	})
	e = errors.Join(e, admin.RevokeClientCertificate(cert))
	return &result, e
}
