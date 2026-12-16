// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package stages

import (
	"context"
	"errors"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	viz "github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_devlab/types"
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
		var records []nico.ExpectedResourceSpec
		if dry && t.conf.InventoryFile == "" && r.SetEquipmentInventory != nil {
			for _, m := range r.SetEquipmentInventory.PlannedRecords {
				records = append(records, nico.ExpectedResourceSpec{Kind: nico.ExpectedResourceKind(m.Kind), RackID: m.RackID, Desired: m.Desired})
			}
		}
		if len(records) == 0 {
			var err error
			records, err = nico.ReadExpectedInventory(file)
			if err != nil {
				return nil, err
			}
		}
		var e error
		group, e = nico_factory.SimulatorRackGroup(req, t.conf.RackGroupTopology, t.conf.RackGroupProtocol, records)
		if e != nil {
			return nil, e
		}
	}
	client := nico_factory.Client{DryRun: dry}
	var admin nico.Client
	var cluster *kube.Client
	if !dry {
		ssh, closeSSH, e := connection.Connect(t.workflow.SSH, t.workflow.Global.WorkspaceDir, "deploy-devlab")
		if e != nil {
			return nil, e
		}
		defer closeSSH()
		cluster = kube.NewRemote(ssh, t.workflow.GetKubeConfig(r), false).WithChartRegistry(t.conf.ChartRegistry)
		client.Kube = cluster
		admin = nico.NewRemoteClient(ssh, t.workflow.GetKubeConfig(r))
	}
	result, e := client.PrepareSite(context.Background(), req)

	if e == nil && t.conf.ProviderIPv4CIDR != "" {
		if r.DeployNico == nil || r.DeployNico.CheckoutNicoSource == nil {
			return &result, fmt.Errorf("provider IPv4 block requires the deployed NICo checkout")
		}
		settings := t.workflow.Global.Visualizer
		rest := viz.NormalizeNICoRESTProxyConfig(settings.NICoRESTProxy)
		keycloak := viz.NormalizeKeycloakProxyConfig(settings.KeycloakProxy)
		auth := settings.NICoUI.DevelopmentAuth
		if auth.Enabled == nil || !*auth.Enabled {
			return &result, fmt.Errorf("workshop provider IPv4 block requires configured NICo development authentication")
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(req.TimeoutSeconds)*time.Second)
		defer cancel()
		contract, err := admin.LoadOpenAPIContract(r.DeployNico.CheckoutNicoSource.SourcePath)
		if err != nil {
			return &result, err
		}
		api := nico.NewLifecycleHTTPClient(nil, false)
		if !dry {
			httpClient := cluster.HTTPClient()
			defer httpClient.CloseIdleConnections()
			api = nico.NewLifecycleHTTPClient(httpClient, false)
		}
		session, _, err := api.OpenInventoryFlow(ctx, nico.MachineFlowRequest{
			BaseURL:  fmt.Sprintf("http://127.0.0.1:%d", rest.RemotePort),
			TokenURL: fmt.Sprintf("http://127.0.0.1:%d%s", keycloak.RemotePort, auth.TokenPath),
			ClientID: auth.ClientID, ClientSecret: auth.ClientSecret, Organization: settings.NICoUI.Organization,
			OpenAPISpec: contract.Document, OpenAPISource: contract.Path, OpenAPIRevision: contract.Revision,
		})
		if err != nil {
			return &result, fmt.Errorf("open workshop provider session: %w", err)
		}
		if _, err = devlab.EnsureProviderIPv4Block(ctx, session, result.SiteID, t.conf.ProviderIPv4CIDR); err != nil {
			return &result, err
		}
	}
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
		if req.ExistingCoreService != "" && (t.conf.AutoRegisterExpectedRack == nil || *t.conf.AutoRegisterExpectedRack) {
			return core.EnsureWorkshopRacks(ctx, req.RackProfileID, group)
		}
		return nil
	})
	e = errors.Join(e, admin.RevokeClientCertificate(cert))
	return &result, e
}
