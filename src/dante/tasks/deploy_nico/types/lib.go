// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types holds the deploy-nico configuration and result types.
package types

import (
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	build_nico_images "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_images/types"
	build_nico_simulator_images "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_simulator_images/types"
	build_nico_vm_images "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_vm_images/types"
	build_nico_vm_runtime "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_vm_runtime/types"
	configure_nico_registry_trust "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/configure_nico_registry_trust/types"
	deploy_nico_registry "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/deploy_nico_registry/types"
	validate_nico_build_host "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/validate_nico_build_host/types"
	validate_nico_registry "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/validate_nico_registry/types"
	deploy_nico_k3s "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/cluster/deploy_nico_k3s/types"
	deploy_nico_microk8s "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/cluster/deploy_nico_microk8s/types"
	export_nico_kubeconfig "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/cluster/export_nico_kubeconfig/types"
	configure_nico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/config/configure_nico/types"
	prepare_nico_lab_config "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/config/prepare_nico_lab_config/types"
	deploy_nico_prerequisites "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/deploy_nico_prerequisites/types"
	prepare_nico_dpf "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/prepare_nico_dpf/types"
	deploy_nico_core "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_core/types"
	deploy_nico_flow "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_flow/types"
	deploy_nico_openapi "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_openapi/types"
	deploy_nico_rest "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_rest/types"
	deploy_nico_site_agent "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_site_agent/types"
	deploy_rms "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/deploy_rms/types"
	deploy_stratum_sim "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/deploy_stratum_sim/types"
	import_nico_expected_inventory "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/import_nico_expected_inventory/types"
	register_nico_simulator_site "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/register_nico_simulator_site/types"
	checkout_nico_source "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/source/checkout_nico_source/types"
	analyze_nico_run "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/analyze_nico_run/types"
	diagnose_nico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/diagnose_nico/types"
	validate_nico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/validate_nico/types"
	validate_nico_hardware "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/validate_nico_hardware/types"
	deploy_nico_vms "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/deploy_nico_vms/types"
	exercise_nico_machine_flow "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
	install_nico_vm_prereqs "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/install_nico_vm_prereqs/types"
	recreate_nico_hosts "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/recreate_nico_hosts/types"
)

// Cluster backends accepted by Config.ClusterBackend.
const (
	ClusterBackendMicroK8s = "microk8s"
	ClusterBackendK3s      = "k3s"
)

// Config selects which deploy-nico stages run and carries one nested block per
// stage. Each nested block uses the yaml key of the former standalone task, so
// existing per-task configuration moves under deploy-nico unchanged.
type Config struct {
	DeployStratumSim       deploy_stratum_sim.Config    `yaml:"deploy-stratum-sim" helptext:"Optional deploy-stratum-sim stage; disabled unless enabled is true"`
	DeployRms              deploy_rms.Config            `yaml:"deploy-rms" helptext:"Optional deploy-rms stage; disabled unless enabled is true"`
	BuildNicoVmRuntime     build_nico_vm_runtime.Config `yaml:"build-nico-vm-runtime" helptext:"Optional build-nico-vm-runtime stage; disabled unless enabled is true"`
	BuildNicoVmImages      build_nico_vm_images.Config  `yaml:"build-nico-vm-images" helptext:"Optional build-nico-vm-images stage; disabled unless enabled is true"`
	ChartRegistry          charttypes.Config            `yaml:"chart_registry" helptext:"Published Helm chart cache; inherits global chart_registry"`
	ImageRegistry          cachetypes.Config            `yaml:"image_registry" helptext:"Published container cache inherited by NICo stages; defaults to global.image_registry"`
	ClusterBackend         string                       `yaml:"cluster_backend" default:"microk8s" helptext:"Kubernetes backend for the NICo control plane: microk8s (deploy-nico-microk8s, then export-nico-kubeconfig) or k3s (deploy-nico-k3s, then configure-nico-registry-trust)"`
	DPFLifecycle           DPFLifecycleConfig           `yaml:"dpf_lifecycle" helptext:"Selects the DPF stages (prepare-nico-dpf, with install-nico-vm-prereqs moved ahead of it when vm_lifecycle is enabled)"`
	SimulatorSiteLifecycle SimulatorSiteLifecycleConfig `yaml:"simulator_site_lifecycle" helptext:"Selects build-nico-simulator-images (after build-nico-images) and register-nico-simulator-site plus import-nico-expected-inventory (after the NICo releases)"`
	VMLifecycle            *bool                        `yaml:"vm_lifecycle" default:"true" helptext:"Run install-nico-vm-prereqs, deploy-nico-vms, and exercise-nico-machine-flow"`
	RecreateHosts          *bool                        `yaml:"recreate_hosts" default:"false" helptext:"Run recreate-nico-hosts after deploy-nico-vms; requires vm_lifecycle and uses the deploy-nico-vms configuration"`
	HardwareValidation     *bool                        `yaml:"hardware_validation" default:"false" helptext:"Run validate-nico-hardware after the VM lifecycle stages"`

	CheckoutNicoSource          checkout_nico_source.Config           `yaml:"checkout-nico-source" helptext:"Configuration for the checkout-nico-source stage. Clones or updates a pinned unified NICo source checkout"`
	ValidateNicoBuildHost       validate_nico_build_host.Config       `yaml:"validate-nico-build-host" helptext:"Configuration for the validate-nico-build-host stage. Validates the Linux host, NICo checkout, tools, architecture, and free disk space before building images"`
	DeployNicoRegistry          deploy_nico_registry.Config           `yaml:"deploy-nico-registry" helptext:"Configuration for the deploy-nico-registry stage. Deploys an idempotent persistent OCI registry for NICo lab images"`
	ValidateNicoRegistry        validate_nico_registry.Config         `yaml:"validate-nico-registry" helptext:"Configuration for the validate-nico-registry stage. Validates registry reachability and the requested NICo image manifests"`
	BuildNicoImages             build_nico_images.Config              `yaml:"build-nico-images" helptext:"Configuration for the build-nico-images stage. Builds and publishes unified NICo images, including machine-a-tron by default"`
	BuildNicoSimulatorImages    build_nico_simulator_images.Config    `yaml:"build-nico-simulator-images" helptext:"Configuration for the build-nico-simulator-images stage. Clones pinned Stratum and RMS sources, builds native images and publishes them to the configured registry"`
	ConfigureNicoRegistryTrust  configure_nico_registry_trust.Config  `yaml:"configure-nico-registry-trust" helptext:"Configuration for the configure-nico-registry-trust stage. Installs explicit K3s registry transport or certificate trust on the current cluster node"`
	DeployNicoMicrok8s          deploy_nico_microk8s.Config           `yaml:"deploy-nico-microk8s" helptext:"Configuration for the deploy-nico-microk8s stage. Installs or reuses MicroK8s with Multus networking on the remote NICo host"`
	DeployNicoK3s               deploy_nico_k3s.Config                `yaml:"deploy-nico-k3s" helptext:"Configuration for the deploy-nico-k3s stage. Installs the current host as an independently configured K3s server or agent for the NICo lab"`
	ExportNicoKubeconfig        export_nico_kubeconfig.Config         `yaml:"export-nico-kubeconfig" helptext:"Configuration for the export-nico-kubeconfig stage. Securely exports the remote NICo MicroK8s kubeconfig into the current DANTE run report"`
	PrepareNicoLabConfig        prepare_nico_lab_config.Config        `yaml:"prepare-nico-lab-config" helptext:"Configuration for the prepare-nico-lab-config stage. Creates a detached NICo worktree with explicit non-HA services and isolated admin and OOB networks"`
	ConfigureNico               configure_nico.Config                 `yaml:"configure-nico" helptext:"Configuration for the configure-nico stage. Discovers and validates site-specific NVIDIA Infrastructure Controller configuration"`
	PrepareNicoDpf              prepare_nico_dpf.Config               `yaml:"prepare-nico-dpf" helptext:"Configuration for the prepare-nico-dpf stage. Validates prepared DPF artifacts and configures modeled networks and NICo values for the existing MicroK8s control plane"`
	DeployNicoPrerequisites     deploy_nico_prerequisites.Config      `yaml:"deploy-nico-prerequisites" helptext:"Configuration for the deploy-nico-prerequisites stage. Deploys or reuses the ordered storage, PostgreSQL, MetalLB, PKI, Vault, and External Secrets prerequisites for NICo"`
	DeployNicoCore              deploy_nico_core.Config               `yaml:"deploy-nico-core" helptext:"Configuration for the deploy-nico-core stage. Installs or upgrades the NICo Core Helm release"`
	DeployNicoRest              deploy_nico_rest.Config               `yaml:"deploy-nico-rest" helptext:"Configuration for the deploy-nico-rest stage. Installs or upgrades the NICo REST control-plane Helm release"`
	DeployNicoFlow              deploy_nico_flow.Config               `yaml:"deploy-nico-flow" helptext:"Configuration for the deploy-nico-flow stage. Installs or upgrades the NICo Flow Helm release"`
	DeployNicoSiteAgent         deploy_nico_site_agent.Config         `yaml:"deploy-nico-site-agent" helptext:"Configuration for the deploy-nico-site-agent stage. Installs or upgrades the NICo REST site-agent Helm release"`
	DeployNicoOpenapi           deploy_nico_openapi.Config            `yaml:"deploy-nico-openapi" helptext:"Configuration for the deploy-nico-openapi stage. Serves the NICo REST OpenAPI specification with stateless browser mocks from a remote Swagger UI container and opens a Dante-owned SSH forward"`
	InstallNicoVmPrereqs        install_nico_vm_prereqs.Config        `yaml:"install-nico-vm-prereqs" helptext:"Configuration for the install-nico-vm-prereqs stage. Installs apt-based VM host prerequisites, streams DANTE's bundled vm executable into a workspace-local directory, enables owned user lingering, starts its user daemon, and validates readiness with vm doctor"`
	DeployNicoVms               deploy_nico_vms.Config                `yaml:"deploy-nico-vms" helptext:"Configuration for the deploy-nico-vms stage. Creates a scalable NICo managed-host VM lab, directly registers a configurable leading population, and reserves the remaining population for full lifecycle onboarding"`
	ExerciseNicoMachineFlow     exercise_nico_machine_flow.Config     `yaml:"exercise-nico-machine-flow" helptext:"Configuration for the exercise-nico-machine-flow stage. Onboards managed VMs through Expected Machines, observes DPF provisioning when enabled, or exercises the NICo PXE and Machine lifecycle"`
	RecreateNicoHosts           recreate_nico_hosts.Config            `yaml:"recreate-nico-hosts" helptext:"Configuration for the recreate-nico-hosts stage. Recreates selected NICo managed-host guests from the current deploy-nico-vms inputs after a recreate-class host change (for example nested_virtualization); DPUs, BMCs, networks and NICo attachment stay up, the hosts re-enter NICo through PXE, and the deploy markers are refreshed"`
	RegisterNicoSimulatorSite   register_nico_simulator_site.Config   `yaml:"register-nico-simulator-site" helptext:"Configuration for the register-nico-simulator-site stage. Registers an isolated simulator site through the NICo REST API"`
	ImportNicoExpectedInventory import_nico_expected_inventory.Config `yaml:"import-nico-expected-inventory" helptext:"Configuration for the import-nico-expected-inventory stage. Imports observed simulator inventory through the site-scoped NICo Expected Resource APIs"`
	ValidateNico                validate_nico.Config                  `yaml:"validate-nico" helptext:"Configuration for the validate-nico stage. Validates NICo workload readiness and optional authenticated read-only API behavior"`
	ValidateNicoHardware        validate_nico_hardware.Config         `yaml:"validate-nico-hardware" helptext:"Configuration for the validate-nico-hardware stage. Measures explicit hardware-network reachability gates without claiming full machine lifecycle certification"`
	DiagnoseNico                diagnose_nico.Config                  `yaml:"diagnose-nico" helptext:"Configuration for the diagnose-nico stage. Captures read-only Kubernetes state, events, pod descriptions, and container logs from a remote NICo cluster"`
	AnalyzeNicoRun              analyze_nico_run.Config               `yaml:"analyze-nico-run" helptext:"Configuration for the analyze-nico-run stage. Builds a NICo-only lifecycle summary for the Visualizer Analysis tab"`
}

// DPFLifecycleConfig selects the DPF stages. It is distinct from the dpf blocks
// nested inside individual stage configs, which control that stage's own DPF
// behavior once it runs.
type DPFLifecycleConfig struct {
	Enabled *bool `yaml:"enabled" default:"false" helptext:"Run prepare-nico-dpf and order install-nico-vm-prereqs ahead of it"`
}

// SimulatorSiteLifecycleConfig selects the isolated simulator-site stages.
type SimulatorSiteLifecycleConfig struct {
	Enabled *bool `yaml:"enabled" default:"false" helptext:"Run build-nico-simulator-images, register-nico-simulator-site, and import-nico-expected-inventory"`
}

// Result records the latest output of every deploy-nico stage that ran in this
// workflow. Skipped stages retain earlier outputs across deploy-nico invocations;
// a nil field means the stage has not produced a result.
type Result struct {
	DeployStratumSim            *deploy_stratum_sim.Result             `yaml:"deploy-stratum-sim"`
	DeployRms                   *deploy_rms.Result                     `yaml:"deploy-rms"`
	BuildNicoVmRuntime          *build_nico_vm_runtime.Result          `yaml:"build-nico-vm-runtime"`
	BuildNicoVmImages           *build_nico_vm_images.Result           `yaml:"build-nico-vm-images"`
	CheckoutNicoSource          *checkout_nico_source.Result           `yaml:"checkout-nico-source"`
	ValidateNicoBuildHost       *validate_nico_build_host.Result       `yaml:"validate-nico-build-host"`
	DeployNicoRegistry          *deploy_nico_registry.Result           `yaml:"deploy-nico-registry"`
	ValidateNicoRegistry        *validate_nico_registry.Result         `yaml:"validate-nico-registry"`
	BuildNicoImages             *build_nico_images.Result              `yaml:"build-nico-images"`
	BuildNicoSimulatorImages    *build_nico_simulator_images.Result    `yaml:"build-nico-simulator-images"`
	ConfigureNicoRegistryTrust  *configure_nico_registry_trust.Result  `yaml:"configure-nico-registry-trust"`
	DeployNicoMicrok8s          *deploy_nico_microk8s.Result           `yaml:"deploy-nico-microk8s"`
	DeployNicoK3s               *deploy_nico_k3s.Result                `yaml:"deploy-nico-k3s"`
	ExportNicoKubeconfig        *export_nico_kubeconfig.Result         `yaml:"export-nico-kubeconfig"`
	PrepareNicoLabConfig        *prepare_nico_lab_config.Result        `yaml:"prepare-nico-lab-config"`
	ConfigureNico               *configure_nico.Result                 `yaml:"configure-nico"`
	PrepareNicoDpf              *prepare_nico_dpf.Result               `yaml:"prepare-nico-dpf"`
	DeployNicoPrerequisites     *deploy_nico_prerequisites.Result      `yaml:"deploy-nico-prerequisites"`
	DeployNicoCore              *deploy_nico_core.Result               `yaml:"deploy-nico-core"`
	DeployNicoRest              *deploy_nico_rest.Result               `yaml:"deploy-nico-rest"`
	DeployNicoFlow              *deploy_nico_flow.Result               `yaml:"deploy-nico-flow"`
	DeployNicoSiteAgent         *deploy_nico_site_agent.Result         `yaml:"deploy-nico-site-agent"`
	DeployNicoOpenapi           *deploy_nico_openapi.Result            `yaml:"deploy-nico-openapi"`
	InstallNicoVmPrereqs        *install_nico_vm_prereqs.Result        `yaml:"install-nico-vm-prereqs"`
	DeployNicoVms               *deploy_nico_vms.Result                `yaml:"deploy-nico-vms"`
	ExerciseNicoMachineFlow     *exercise_nico_machine_flow.Result     `yaml:"exercise-nico-machine-flow"`
	RecreateNicoHosts           *recreate_nico_hosts.Result            `yaml:"recreate-nico-hosts"`
	RegisterNicoSimulatorSite   *register_nico_simulator_site.Result   `yaml:"register-nico-simulator-site"`
	ImportNicoExpectedInventory *import_nico_expected_inventory.Result `yaml:"import-nico-expected-inventory"`
	ValidateNico                *validate_nico.Result                  `yaml:"validate-nico"`
	ValidateNicoHardware        *validate_nico_hardware.Result         `yaml:"validate-nico-hardware"`
	DiagnoseNico                *diagnose_nico.Result                  `yaml:"diagnose-nico"`
	AnalyzeNicoRun              *analyze_nico_run.Result               `yaml:"analyze-nico-run"`
}
