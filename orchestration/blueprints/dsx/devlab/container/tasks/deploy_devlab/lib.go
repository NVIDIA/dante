// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package deploy_devlab

import (
	"context"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/management"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/rackbuild"
	target "github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	nicostages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	importstage "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/import_nico_expected_inventory"
	"github.com/nvidia/dante/src/dante/tasks/dsx/deploy_devlab/stages"
	"github.com/nvidia/dante/src/dante/tasks/dsx/deploy_devlab/types"
	"golang.org/x/sync/errgroup"
	"maps"
	"time"
)

const TaskName = "deploy-devlab"
const Description = "Prepares a NICo site and enrolls the full NVL72 DevLab fleet"

func validateRackDataset(workspace, file, preparedDigest string) error {
	dataset, err := api.ReadDataset(workspace, file)
	if err != nil {
		return err
	}
	if dataset.SHA256 != preparedDigest {
		return fmt.Errorf("Devlab rack equipment differs from the prepared inventory")
	}
	counts := make(map[string]int)
	for _, item := range dataset.Equipment {
		if item.Enabled {
			counts[item.Type]++
		}
	}
	if len(dataset.Racks) != 1 || counts["gb200-nvl72-rack"] != 1 || counts["gb200-compute-tray"] != 18 ||
		counts["bluefield-dpu"] != 36 || counts["network-switch"] != 6 ||
		counts["gb200-nvl-switch-tray"] != 9 || counts["gb200-power-shelf-33kw"] != 8 {
		return fmt.Errorf("Devlab requires the full NVL72 equipment inventory with 18 compute trays, 36 DPUs, 6 Ethernet switches, 9 NVLink trays and 8 power shelves")
	}
	return nil
}

type Task struct{ workflow tasks.WorkflowConfig }

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) { return &Task{c}, nil }
func (t Task) GetName() string                            { return TaskName }
func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	c := t.workflow.Tasks.DeployDevlab
	if c.Skip != nil && *c.Skip {
		return results, nil
	}
	buildRackImages := c.RackImages.Configured()
	imagesOnly := buildRackImages && c.Site.Skip != nil && *c.Site.Skip && c.Fleet.Skip != nil && *c.Fleet.Skip
	attach := c.Fleet.Skip == nil || !*c.Fleet.Skip
	if c.Site.Skip != nil && *c.Site.Skip && !imagesOnly {
		return results, fmt.Errorf("deploy-devlab requires the site stage")
	}
	equipment := stages.FleetEquipment(results)
	buildRuntime := attach && buildRackImages && c.Rack == "nvl72" && c.Fleet.DevlabImage == ""
	if attach && (equipment == nil || (c.Fleet.DevlabImage == "" && !buildRuntime)) {
		return results, fmt.Errorf("deploy-devlab requires prepared equipment or deploy-stratum-sim, and fleet.devlab_image")
	}
	if attach {
		file := c.Fleet.DatasetFile
		if file == "" && results.SetEquipmentInventory != nil {
			file = results.SetEquipmentInventory.DatasetFile
		}
		if err := validateRackDataset(t.workflow.Global.WorkspaceDir, file, equipment.DatasetSHA256); err != nil {
			return results, err
		}
	}
	if c.Rack != "" {
		const workerCount = 36
		if c.Rack != "nvl72" {
			return results, fmt.Errorf("unsupported deploy-devlab.rack %q (expected nvl72)", c.Rack)
		}
		if attach && len(c.Router.Workers) != workerCount {
			return results, fmt.Errorf("deploy-devlab.rack %q expects %d DPU workers, found %d; regenerate the workspace with the selected rack", c.Rack, workerCount, len(c.Router.Workers))
		}
	}
	if err := devlab.ValidateRouter(c.Fleet.Name, c.Router); err != nil {
		return results, err
	}
	if c.Router.Name != "" && !attach && !imagesOnly {
		return results, fmt.Errorf("configured router requires fleet enrollment")
	}
	roleImages := buildRackImages || c.Router.HostOSImageFingerprint != "" || c.Router.DPUOSImageFingerprint != ""
	if roleImages && c.HostSSHPublicKey == "" && !imagesOnly {
		return results, fmt.Errorf("role OS image fingerprints require workshop chassis")
	}
	if attach && c.Fleet.InitializeFromEquipment != nil && *c.Fleet.InitializeFromEquipment && c.HostSSHPublicKey == "" {
		return results, fmt.Errorf("initialize_from_equipment requires workshop chassis")
	}
	if len(c.Fleet.EndpointImages) > 0 && (c.HostSSHPublicKey == "" || (c.Fleet.DevlabImage == "" && !buildRuntime)) {
		return results, fmt.Errorf("endpoint_images requires a Devlab chassis deployment")
	}
	if len(c.ConnectXAddresses) > 0 && c.HostSSHPublicKey == "" {
		return results, fmt.Errorf("connectx_addresses requires workshop chassis")
	}
	reserved := []string{c.Fleet.HostNetwork, c.Fleet.BMCNetwork, c.Fleet.AdminNetwork, c.Fleet.DPUOSNetwork, c.Site.HostNetwork, c.Site.BMCNetwork, c.Site.AdminNetwork, c.Site.FabricNetwork, c.Site.LoopbackNetwork}
	if err := devlab.ValidateConnectX(c.ConnectXAddresses, reserved...); err != nil {
		return results, err
	}
	if c.HostSSHPublicKey != "" {
		if c.Router.Name == "" || c.Fleet.RequireDPFIngestion == nil || !*c.Fleet.RequireDPFIngestion {
			return results, fmt.Errorf("host_ssh_public_key requires a configured Devlab router and DPF ingestion")
		}
		if e := devlab.ValidateChassisKey(c.HostSSHPublicKey); e != nil {
			return results, e
		}
	}
	result := &types.Result{Router: c.Router}
	results.DeployDevlab = result
	if buildRackImages {
		client, closeSSH, err := connection.Connect(t.workflow.SSH, t.workflow.Global.WorkspaceDir, TaskName)
		if err != nil {
			return results, err
		}
		buildCtx, cancelBuild := context.WithTimeout(context.Background(), 8*time.Hour)
		builder := rackbuild.Client{
			SSH:             client,
			WorkerImage:     c.Fleet.DevlabImage,
			BuildRuntime:    buildRuntime,
			DryRun:          danteexec.DefaultExecMode == "dry-run",
			BuildPowerShelf: c.Fleet.RedfishProviders["power-shelf"] == "rust" && c.Fleet.EndpointImages["power-shelf"] == "",
			BuildSwitchTray: c.Fleet.RedfishProviders["nvlink-switch-tray"] == "rust" && c.Fleet.EndpointImages["nvlink-switch-tray"] == "",
		}
		builder.DeviceImagesOnly = imagesOnly && (builder.BuildPowerShelf || builder.BuildSwitchTray)
		images, err := builder.Prepare(buildCtx, *c.RackImages)
		cancelBuild()
		closeSSH()
		if err != nil {
			return results, err
		}
		result.RackImages = images
		if buildRuntime {
			c.Fleet.DevlabImage = builder.WorkerImage
			if c.Fleet.GoScoutImage == "" {
				c.Fleet.GoScoutImage = builder.WorkerImage
			}
			if c.Fleet.DPUAgentImage == "" {
				c.Fleet.DPUAgentImage = builder.WorkerImage
			}
			if !builder.DryRun {
				result.RuntimeImage = builder.WorkerImage
			}
		}
		if builder.DeviceImagesOnly {
			return results, nil
		}
		if images != nil {
			c.Router.HostOSImageFingerprint = images["host-os"].Fingerprint
			c.Router.DPUOSImageFingerprint = images["dpu-os"].Fingerprint
			c.Fleet.EndpointImages = maps.Clone(c.Fleet.EndpointImages)
			if c.Fleet.EndpointImages == nil {
				c.Fleet.EndpointImages = map[string]string{}
			}
			c.Fleet.RedfishProviders = maps.Clone(c.Fleet.RedfishProviders)
			if c.Fleet.RedfishProviders == nil {
				c.Fleet.RedfishProviders = map[string]string{}
			}
			for _, role := range []string{"host-bmc", "dpu-bmc"} {
				c.Fleet.EndpointImages[role] = images[role].Fingerprint
				c.Fleet.RedfishProviders[role] = "rust"
			}
			if builder.BuildPowerShelf {
				c.Fleet.EndpointImages["power-shelf"] = images["power-shelf"].Fingerprint
			}
			if builder.BuildSwitchTray {
				c.Fleet.EndpointImages["nvlink-switch-tray"] = images["nvlink-switch-tray"].Fingerprint
			}
			result.Router = c.Router
		}
	}
	if imagesOnly {
		return results, nil
	}
	prepared, err := stages.NewSite(c.Site, t.workflow).Prepare(results)
	result.Site = prepared
	if err != nil {
		return results, err
	}
	if c.Inventory.InventoryFile != "" || c.Inventory.APIBaseURL != "" {
		if c.Inventory.SiteID != "" && c.Inventory.SiteID != prepared.SiteID {
			return results, fmt.Errorf("inventory targets another NICo site")
		}
		c.Inventory.SiteID = prepared.SiteID
		result.Inventory, err = importstage.Run(t.workflow, c.Inventory, &nicostages.Results{Workflow: results})
		if err != nil {
			return results, err
		}
	}
	if !attach {
		return results, nil
	}
	s := result.Site
	f := c.Fleet
	if roleImages {
		enabled := true
		f.InitializeHardware = &enabled
	}
	if (f.SiteID != "" && f.SiteID != s.SiteID) || (f.Namespace != "" && f.Namespace != s.Namespace) || (f.CoreService != "" && f.CoreService != s.CoreService) || (f.SharedSiteAgentNamespace != "" && f.SharedSiteAgentNamespace != s.SharedSiteAgentNamespace) {
		return results, fmt.Errorf("fleet settings conflict with prepared NICo site")
	}
	agent := s.SharedSiteAgentNamespace
	if agent == "" {
		agent = s.Namespace
	}
	dep := f.CoreDeployment
	if dep == "" {
		dep = s.CoreService
	}
	cm := f.SiteAgentConfigMap
	if cm == "" {
		cm = "nico-rest-site-agent-config"
	}
	rms := f.RMSNamespace
	if rms == "" && results.DeployRms != nil {
		rms = results.DeployRms.Namespace
	}
	result.Target = target.Target{Name: f.Name, SiteID: s.SiteID, Namespace: s.Namespace, CoreDeployment: dep, CoreService: s.CoreService, RMSNamespace: rms, SimulatorNamespace: equipment.Namespace, SimulatorName: equipment.Name, AgentNamespace: agent, AgentConfigMap: cm}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(f.TimeoutSeconds)*time.Second)
	defer cancel()
	connector := stages.NewFleet(f, t.workflow)
	hasTenant := c.TenantEndpoint != (target.TenantEndpoint{})
	hasRegistry := c.ChartRegistry != (target.ChartRegistry{})
	bootstrapCredential := c.InitializeSiteCredential != nil && *c.InitializeSiteCredential
	if c.Router.Name == "" && !hasTenant && !hasRegistry && !bootstrapCredential {
		result.Fleet, err = connector.Connect(ctx, results, prepared)
		return results, err
	}
	router := devlab.RouterClient{RequireChassis: c.HostSSHPublicKey != "", DryRun: danteexec.DefaultExecMode == "dry-run"}
	router.AttestHostScouts = f.AttestHostScouts != nil && *f.AttestHostScouts
	router.InitializeFromEquipment = f.InitializeFromEquipment != nil && *f.InitializeFromEquipment
	if path := t.workflow.GetKubeConfig(results); management.IsSelected(path) {
		router.ManagementKubeconfig = path
	}
	tenant := devlab.Client{DryRun: router.DryRun}
	if !router.DryRun {
		client, closeSSH, e := connection.Connect(t.workflow.SSH, t.workflow.Global.WorkspaceDir, TaskName)
		if e != nil {
			return results, e
		}
		defer closeSSH()
		router.SSH = client
		tenant.Kube = kube.NewRemote(client, t.workflow.GetKubeConfig(results), false)
	}
	// These prerequisites own separate resources. Complete all of them before
	// admitting the fleet or attaching worker interfaces.
	setup, setupCtx := errgroup.WithContext(ctx)
	if bootstrapCredential {
		setup.Go(func() error {
			sim := equipment
			if sim.EndpointMode == "static" {
				return tenant.EnsureSiteCredentials(setupCtx, f.VaultTokenNamespace, f.VaultTokenSecret, f.VaultNamespace, f.VaultPod, c.UEFISecretNamespace, "", c.InitialUEFISecret)
			}
			deployment := sim.Name
			if sim.EndpointMode == "metadata" {
				deployment = ""
			}
			return tenant.EnsureSiteCredentials(setupCtx, f.VaultTokenNamespace, f.VaultTokenSecret, f.VaultNamespace, f.VaultPod, sim.Namespace, deployment, sim.InitialUEFISecret)
		})
	}
	if hasRegistry {
		image := f.NetworkImage
		if image == "" && results.DeployNico != nil && results.DeployNico.BuildNicoSimulatorImages != nil {
			image = results.DeployNico.BuildNicoSimulatorImages.NetworkImage
		}
		charts := devlab.ChartClient{SSH: router.SSH, Kubeconfig: t.workflow.GetKubeConfig(results), DryRun: router.DryRun}
		setup.Go(func() error {
			err := charts.Configure(setupCtx, f.Name, image, c.ChartRegistry)
			if err == nil {
				result.ChartNamespace = c.ChartRegistry.Namespace
			}
			return err
		})
	}
	if hasTenant {
		setup.Go(func() error { return tenant.PrepareTenant(setupCtx, c.TenantEndpoint) })
	}
	if c.Router.Name != "" {
		setup.Go(func() error { return router.Prepare(setupCtx, f.Name, c.Router) })
	}
	if c.HostSSHPublicKey != "" {
		if s.SharedSiteAgentNamespace == "" {
			return results, fmt.Errorf("Incus chassis BMCs require a shared Devlab site")
		}
		if c.Router.HostOSImageFingerprint != "" {
			connector.StartHostScouts = func(ctx context.Context, pxe, caDigest string, hosts []target.ScoutBoot) error {
				if c.Router.DPUOSImageFingerprint != "" && f.RedfishProviders["dpu-bmc"] == "rust" && hasTenant {
					if err := router.BootstrapWorkers(ctx, f.Name, result.Target.Namespace, t.workflow.GetKubeConfig(results), c.Router, c.TenantEndpoint, c.ChartRegistry); err != nil {
						return err
					}
				}
				return router.StartHostScouts(ctx, f.Name, c.Router.HostOSImageFingerprint, pxe, caDigest, hosts)
			}
		}
		connector.PrepareChassis = func(ctx context.Context, pairs []target.Chassis, devices []target.RackDevice) (map[string]string, error) {
			addresses := map[string]string{}
			matched := 0
			for i := range pairs {
				if cidr, ok := c.ConnectXAddresses[pairs[i].Name]; ok {
					if pairs[i].ConnectX != "" && pairs[i].ConnectX != cidr {
						return nil, fmt.Errorf("%s: connectx_addresses conflicts with equipment CIDR %s", pairs[i].Name, pairs[i].ConnectX)
					}
					pairs[i].ConnectX = cidr
					matched++
				}
				if pairs[i].ConnectX != "" {
					addresses[pairs[i].Name] = pairs[i].ConnectX
				}
			}
			if matched != len(c.ConnectXAddresses) {
				return nil, fmt.Errorf("connectx_addresses refers to a host outside the selected chassis")
			}
			if err := devlab.ValidateConnectX(addresses, reserved...); err != nil {
				return nil, err
			}
			svc, err := tenant.Kube.Get(ctx, "kube-system", "service", "kube-dns")
			if err != nil {
				return nil, err
			}
			spec, _ := svc["spec"].(map[string]any)
			dns, _ := spec["clusterIP"].(string)
			upstream := ""
			if equipment.Name != "" {
				upstream = equipment.Name + "-fleet-runtime." + equipment.Namespace + ".svc.cluster.local"
			}
			return router.PrepareChassis(ctx, f.Name, c.Router, pairs, devices, dns, upstream, result.Target.Namespace, c.HostSSHPublicKey,
				[2]string{f.FactoryBMCUsername, f.FactoryBMCPassword}, [2]string{f.NVOSUsername, f.NVOSPassword})
		}
	}
	if err := setup.Wait(); err != nil {
		return results, err
	}
	if c.Router.Name == "" {
		result.Fleet, err = connector.Connect(ctx, results, prepared)
		return results, err
	}
	group, gctx := errgroup.WithContext(ctx)
	group.Go(func() error {
		e := router.WaitReady(gctx, f.Name, c.Router)
		result.RouterReady = e == nil && !router.DryRun
		return e
	})
	group.Go(func() error { v, e := connector.Connect(gctx, results, prepared); result.Fleet = v; return e })
	return results, group.Wait()
}
