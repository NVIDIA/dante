// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package integrate_nico_stratum_sim

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/dsx/stratumsim/integrate_nico_stratum_sim/types"
)

// Dataset mode must never fall through to the H100 profile replacement and
// singleton Scout identity. Register each selected device with its own identity.
func (t Task) enrollDataset(r tasks.WorkflowResults, client stratumsim.Client) (result tasks.WorkflowResults, err error) {
	loaded := r.DeployStratumSim.Dataset
	if !loaded.Loaded {
		return r, fmt.Errorf("dataset loading did not complete; resume deploy-stratum-sim first")
	}
	if err := t.prepareDatasetUIEndpoints(r); err != nil {
		return r, fmt.Errorf("restore dataset UI endpoints: %w", err)
	}
	image := r.DeployStratumSim.RedfishProxyImage
	cachedImage := false
	if image == "" {
		if build := r.BuildNicoImages; build != nil && build.Registry != "" {
			image, err = stratumsim.ResolveStratumSIMRedfishProxyImage("", build.Registry, build.Tag, build.Architecture)
		} else if registry := r.ValidateNicoRegistry; registry != nil && registry.Reachable && r.ValidateNicoBuildHost != nil {
			image, err = stratumsim.ResolveStratumSIMCachedRedfishProxyImage(registry.Endpoint, registry.VerifiedImages, r.ValidateNicoBuildHost.Architecture)
			cachedImage = true
		} else {
			return r, fmt.Errorf("dataset enrollment requires a resolved proxy image or verified cached-image results")
		}
		if err != nil {
			return r, err
		}
	}
	// Older loader checkpoints did not retain the cached runtime image. Recover
	// it from verified results, not another task's configuration or a fixed SHA.
	if cachedImage {
		if err := client.CheckStratumSIMProxyImage(image, strings.HasPrefix(r.ValidateNicoRegistry.Endpoint, "http://")); err != nil {
			return r, fmt.Errorf("dataset proxy image preflight: %w", err)
		}
	}
	// Report serialization intentionally omits the potentially large source
	// payload. Resume reads the deployment's own recorded input and pins its SHA.
	if len(loaded.Manifest.Payload) == 0 {
		manifest, readErr := stratumsim.ReadStratumSIMDataset(t.workflowConf.Global.WorkspaceDir, loaded.SourceFile)
		if readErr != nil {
			return r, fmt.Errorf("reload dataset source for enrollment: %w", readErr)
		}
		if manifest.SHA256 != loaded.Manifest.SHA256 {
			return r, fmt.Errorf("workspace dataset differs from deployed fingerprint")
		}
		loaded.Manifest.Payload = manifest.Payload
	}
	selected, err := stratumsim.SelectStratumSIMDatasetRacks(loaded.Manifest, t.conf.DatasetRacks)
	if err != nil {
		return r, err
	}
	hosts := 0
	for _, item := range selected {
		if item.Enabled && strings.Contains(item.Type, "compute") {
			hosts++
		}
	}
	if hosts > 0 {
		t.conf.HostNetworkCIDR, err = stratumsim.SizeStratumSIMDatasetPrefix(t.conf.HostNetworkCIDR, hosts)
		if err != nil {
			return r, err
		}
		ipPrefix, e := stratumsim.SizeStratumSIMDatasetPrefix(fmt.Sprintf("%s/%d", t.conf.IPBlockPrefix, t.conf.IPBlockPrefixLength), hosts)
		if e != nil {
			return r, e
		}
		prefix, _ := netip.ParsePrefix(ipPrefix)
		t.conf.IPBlockPrefixLength = prefix.Bits()
		if t.conf.SubnetPrefixLength > prefix.Bits() && hosts > (1<<(32-t.conf.SubnetPrefixLength))-7 {
			t.conf.SubnetPrefixLength = prefix.Bits()
		}
		t.conf.DiscoveryTimeoutSeconds = max(t.conf.DiscoveryTimeoutSeconds, hosts*10)
		log.Notice("Dataset capacity plan", "hosts", hosts, "host_network", t.conf.HostNetworkCIDR, "tenant_pool", ipPrefix, "phase_timeout_seconds", t.conf.DiscoveryTimeoutSeconds)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(t.conf.DiscoveryTimeoutSeconds)*time.Second)
	defer cancel()
	if err := client.VerifyStratumSIMDataset(ctx, r.DeployStratumSim.PrivateEndpoint, loaded.Manifest); err != nil {
		return r, err
	}
	if err := client.StartStratumSIMDatasetEquipment(ctx, r.DeployStratumSim.PrivateEndpoint, selected); err != nil {
		return r, err
	}
	report, err := client.InspectStratumSIMDatasetModel(ctx, r.DeployStratumSim.PrivateEndpoint, loaded.Manifest, selected)
	report.SelectedRacks = t.conf.DatasetRacks
	if len(report.SelectedRacks) == 0 {
		report.SelectedRacks = loaded.Manifest.Racks[:1]
	} else if len(report.SelectedRacks) == 1 && report.SelectedRacks[0] == "*" {
		report.SelectedRacks = loaded.Manifest.Racks
	}
	r.IntegrateNicoStratumSim = &types.Result{Dataset: report}
	if err != nil {
		return r, fmt.Errorf("dataset host-model gate: %w; no NICo registration was attempted", err)
	}
	if report.Planned {
		return r, nil
	}
	certificate, err := client.CreateClientCertificate(nico.ClientCertificateRequest{CommonName: "dante-stratumsim-dataset", TTL: max(time.Hour, time.Duration(t.conf.DiscoveryTimeoutSeconds)*2*time.Second+10*time.Minute)})
	if err != nil {
		return r, err
	}
	defer func() { err = errors.Join(err, client.RevokeClientCertificate(certificate)) }()
	if err := client.ReconcileSiteExplorerCredentials(nico.SiteExplorerCredentialsRequest{
		SiteRootUsername: t.conf.SiteRootUsername, SiteRootPassword: t.conf.SiteRootPassword,
		UEFIUsername: t.conf.UEFIUsername, DPUUEFIPassword: t.conf.UEFIPassword, HostUEFIPassword: t.conf.UEFIPassword,
	}); err != nil {
		return r, err
	}
	preserved, err := client.StratumSIMDatasetPreservedBMCs(ctx, certificate, report.Model)
	if err != nil {
		return r, err
	}
	report.Router, err = client.PrepareStratumSIMDatasetRouter(stratumsim.StratumSIMDatasetRouterRequest{
		Namespace: r.DeployStratumSim.Namespace, Service: r.DeployStratumSim.Service,
		SHA256: loaded.Manifest.SHA256, Image: image, Model: report.Model,
		Preserved: preserved, Username: t.conf.BMCUsername, Password: t.conf.BMCPassword,
	})
	if err != nil {
		return r, err
	}
	if t.conf.SimulateHostLifecycle != nil && *t.conf.SimulateHostLifecycle {
		first := report.Model.Devices[0]
		err = client.PrepareStratumSIMDatasetNetworking(ctx, certificate, stratumsim.StratumSIMDatasetNetworkRequest{
			Manifest: &loaded.Manifest, Model: report.Model,
			Network: stratumsim.StratumSIMNativeNetworkRequest{
				Endpoint: r.DeployStratumSim.PrivateEndpoint, Namespace: r.DeployStratumSim.Namespace, Service: r.DeployStratumSim.Service,
				SystemUUID: first.SystemUUID, Label: first.Label, BMCIPAddress: first.BMCAddress, BMCMACAddress: first.BMCMAC, RedfishPort: first.RedfishPort,
				CIDR: t.conf.HostNetworkCIDR, Gateway: t.conf.HostDHCPRelayAddress, TransitCIDR: t.conf.HostTransitCIDR,
				NetworkName: datasetHostNetworkName(r.DeployStratumSim.Namespace), DomainBMCIPAddress: t.conf.BMCIPAddress,
			},
		})
		if err != nil {
			return r, err
		}
		if err = client.StartStratumSIMDatasetEquipment(ctx, r.DeployStratumSim.PrivateEndpoint, selected); err != nil {
			return r, err
		}
		report.Hardware, err = client.RefreshStratumSIMDatasetHardware(ctx, r.DeployStratumSim.PrivateEndpoint, selected, report.Hardware)
		if err != nil {
			return r, err
		}
		report.Model, err = stratumsim.ModelStratumSIMDataset(loaded.Manifest, report.Hardware)
		if err != nil {
			return r, err
		}
		// Pod replacement can change every listener's address and port.
		report.Router, err = client.PrepareStratumSIMDatasetRouter(stratumsim.StratumSIMDatasetRouterRequest{
			Namespace: r.DeployStratumSim.Namespace, Service: r.DeployStratumSim.Service, SHA256: loaded.Manifest.SHA256,
			Image: image, Model: report.Model, Preserved: preserved, Username: t.conf.BMCUsername, Password: t.conf.BMCPassword,
		})
		if err != nil {
			return r, err
		}
	}
	req := stratumsim.StratumSIMDatasetEnrollmentRequest{Model: report.Model, SHA256: report.SHA256, Username: t.conf.BMCUsername, Password: t.conf.BMCPassword, Router: report.Router}
	if err := client.EnsureStratumSIMDatasetRackProfiles(req); err != nil {
		return r, err
	}
	if err := client.WaitForStratumSIMDatasetAPI(ctx, certificate); err != nil {
		return r, err
	}
	client, closeSession, err := client.OpenStratumSIMDatasetSession(ctx, certificate)
	if err != nil {
		return r, err
	}
	defer closeSession()
	if err := client.SetSiteExplorerBMCProxy(ctx, certificate, report.Router); err != nil {
		return r, err
	}
	report.Enrollment, err = client.RegisterStratumSIMDataset(ctx, certificate, req)
	if err != nil {
		return r, err
	}
	credentials := make([]nico.BMCRootCredential, 0, len(report.Model.Devices))
	for _, device := range report.Model.Devices {
		credentials = append(credentials, nico.BMCRootCredential{MACAddress: device.BMCMAC, Username: t.conf.BMCUsername, Password: t.conf.BMCPassword})
	}
	if err := client.ReconcileStratumSIMDatasetCredentials(ctx, certificate, nico.ForgeAdminRequest{Credentials: credentials}); err != nil {
		return r, err
	}
	if err := client.SetSiteExplorerMachineCreation(ctx, certificate, true); err != nil {
		return r, err
	}
	report.Enrollment.Endpoints, err = client.ObserveStratumSIMDatasetEnrollment(ctx, certificate, report.Model, true)
	if err != nil {
		return r, err
	}
	if err = t.waitForDatasetHosts(ctx, r, client, certificate); err != nil {
		return r, err
	}
	cancel()
	return t.populateDatasetUI(r, client, certificate)
}

func datasetHostNetworkName(namespace string) string {
	return "dante-host-" + strings.TrimPrefix(namespace, "stratumsim-")
}

func (t Task) datasetHostRequest(r tasks.WorkflowResults, d dataset.Device, expectedID string) stratumsim.StratumSIMHostRequest {
	return stratumsim.StratumSIMHostRequest{
		Enabled:           t.conf.SimulateHostLifecycle != nil && *t.conf.SimulateHostLifecycle,
		ExpectedMachineID: expectedID, BMCIPAddress: d.BMCAddress, DHCPRelayAddress: t.conf.HostDHCPRelayAddress,
		NativeEndpoint: r.DeployStratumSim.PrivateEndpoint, SimulatorLabel: d.Label, HostNetworkCIDR: t.conf.HostNetworkCIDR,
		HostNetworkName: datasetHostNetworkName(r.DeployStratumSim.Namespace), DatasetNamespace: r.DeployStratumSim.Namespace,
		DatasetSHA256: r.DeployStratumSim.Dataset.Manifest.SHA256,
		Identity: stratumsim.StratumSIMNICoIdentity{SystemUUID: d.SystemUUID, BMCMACAddress: d.BMCMAC, ChassisSerialNumber: d.SourceSystem.Serial,
			ExpectedSerialNumber: d.ExpectedSerial, HostMACAddress: d.HostMAC, MachineArchitecture: "AARCH64", ProductName: d.SourceSystem.Model},
	}
}

func (t Task) waitForDatasetHosts(ctx context.Context, r tasks.WorkflowResults, client stratumsim.Client, cert *stratumsim.ClientCertificate) error {
	report := r.IntegrateNicoStratumSim.Dataset
	report.Enrollment.Hosts = map[string]dataset.HostEnrollment{}
	ticker := time.NewTicker(time.Duration(t.conf.PollIntervalSeconds) * time.Second)
	defer ticker.Stop()
	for {
		links, err := client.GetStratumSIMDatasetDeviceLinks(ctx, cert, report.Model)
		if err != nil {
			return err
		}
		report.Enrollment.Links = links
		byLabel := map[string]dataset.DeviceLink{}
		for _, link := range links {
			byLabel[link.Label] = link
		}
		var requests []stratumsim.StratumSIMHostRequest
		for _, d := range report.Model.Devices {
			link := byLabel[d.Label]
			if d.Role == "host" && link.DeviceID != "" {
				request := t.datasetHostRequest(r, d, link.ExpectedID)
				if request.Enabled {
					requests = append(requests, request)
				}
			}
		}
		scoutResults, err := client.ReconcileStratumSIMDatasetHosts(ctx, cert, requests)
		if err != nil {
			return err
		}
		ready := 0
		for _, d := range report.Model.Devices {
			link := byLabel[d.Label]
			if link.DeviceID == "" {
				continue
			}
			if d.Role != "host" {
				if !link.Provisional {
					ready++
				}
				continue
			}
			request := t.datasetHostRequest(r, d, link.ExpectedID)
			scout := scoutResults[link.ExpectedID]
			if !request.Enabled {
				scout.State, _, err = client.GetForgeMachineState(ctx, cert, link.DeviceID)
				if err != nil {
					return err
				}
				scout.MachineID = link.DeviceID
			}
			previous := report.Enrollment.Hosts[d.Label]
			previous.MachineID, previous.State = scout.MachineID, scout.State
			previous.SimulatedActions = append(previous.SimulatedActions, scout.Actions...)
			report.Enrollment.Hosts[d.Label] = previous
			if scout.State == "Ready" || scout.State == "Assigned/Ready" {
				ready++
			}
		}
		log.Notice("Dataset managed enrollment progress", "ready_devices", ready, "selected_devices", len(report.Model.Devices))
		if ready == len(report.Model.Devices) {
			report.Enrollment.ManagedVerified = true
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("dataset managed enrollment %d/%d: %w", ready, len(report.Model.Devices), ctx.Err())
		case <-ticker.C:
		}
	}
}
