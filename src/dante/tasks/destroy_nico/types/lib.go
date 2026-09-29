// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types holds the destroy-nico configuration and result types.
package types

import (
	analyze_nico_run "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/analyze_nico_run/types"
	destroy_nico_registry "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/build/destroy_nico_registry/types"
	destroy_nico_microk8s "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/cluster/destroy_nico_microk8s/types"
	destroy_nico_prerequisites "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/dpf/destroy_nico_prerequisites/types"
	destroy_nico_lab "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/lab/destroy_nico_lab/types"
	destroy_nico_core "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/releases/destroy_nico_core/types"
	destroy_nico_flow "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/releases/destroy_nico_flow/types"
	destroy_nico_openapi "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/releases/destroy_nico_openapi/types"
	destroy_nico_rest "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/releases/destroy_nico_rest/types"
	destroy_nico_site_agent "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/releases/destroy_nico_site_agent/types"
	destroy_nico_machine_a_tron "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/simulator/destroy_nico_machine_a_tron/types"
	deregister_nico_machines "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/vms/deregister_nico_machines/types"
	destroy_nico_vms "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/vms/destroy_nico_vms/types"
	uninstall_nico_vm_prereqs "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/vms/uninstall_nico_vm_prereqs/types"
)

// Cluster backends accepted by Config.ClusterBackend.
const (
	ClusterBackendMicroK8s = "microk8s"
	ClusterBackendK3s      = "k3s"

	PhaseAll            = "all"
	PhaseApplications   = "applications"
	PhaseInfrastructure = "infrastructure"
)

// Config selects which destroy-nico stages run and carries one nested block
// per stage. Each nested block uses the yaml key of the former standalone task,
// so existing per-task configuration moves under destroy-nico unchanged.
type Config struct {
	Phase                 string                      `yaml:"phase" default:"all" helptext:"Teardown phase: all, applications (machines, VMs and NICo releases), or infrastructure (prerequisites, lab, cluster and build resources); run applications before removing attached services, then infrastructure"`
	ClusterBackend        string                      `yaml:"cluster_backend" default:"microk8s" helptext:"Kubernetes backend used by deploy-nico: microk8s runs destroy-nico-microk8s; k3s leaves cluster cleanup to destroy-nico-lab"`
	DPFLifecycle          DPFLifecycleConfig          `yaml:"dpf_lifecycle" helptext:"Selects DPF teardown ordering: destroy-nico-vms runs after destroy-nico-prerequisites instead of before the NICo releases"`
	MachineATronLifecycle MachineATronLifecycleConfig `yaml:"machine_a_tron_lifecycle" helptext:"Selects the destroy-nico-machine-a-tron stage, which runs after destroy-nico-openapi and before the other NICo releases"`
	VMLifecycle           *bool                       `yaml:"vm_lifecycle" default:"true" helptext:"Run deregister-nico-machines, destroy-nico-vms, and uninstall-nico-vm-prereqs"`
	BestEffort            *bool                       `yaml:"best_effort" default:"true" helptext:"Keep running later teardown stages after a stage fails and report every failure; if false, stop at the first failure. analyze-nico-run always runs"`

	DeregisterNicoMachines   deregister_nico_machines.Config    `yaml:"deregister-nico-machines" helptext:"Configuration for the deregister-nico-machines stage. Deletes selected or explicitly all Expected Machines from one NICo Site without changing VMs, Multus, or the NICo control plane"`
	DestroyNicoVms           destroy_nico_vms.Config            `yaml:"destroy-nico-vms" helptext:"Configuration for the destroy-nico-vms stage. Removes task-created Expected Machines, stops workspace-owned DPU image builds, detaches NICo Multus networks, removes exported VM bridges, destroys the managed-host VM stack, removes its user daemon, restores owned lingering, and optionally deletes its DANTE workspace"`
	UninstallNicoVmPrereqs   uninstall_nico_vm_prereqs.Config   `yaml:"uninstall-nico-vm-prereqs" helptext:"Configuration for the uninstall-nico-vm-prereqs stage. Removes the vm user daemon, restores owned user lingering, removes task-specific NICo VM apt dependencies and host policy, and optionally deletes the VM workspace"`
	DestroyNicoCore          destroy_nico_core.Config           `yaml:"destroy-nico-core" helptext:"Configuration for the destroy-nico-core stage. Uninstalls the NICo Core Helm release"`
	DestroyNicoRest          destroy_nico_rest.Config           `yaml:"destroy-nico-rest" helptext:"Configuration for the destroy-nico-rest stage. Uninstalls the NICo REST and Temporal releases and removes their namespaces"`
	DestroyNicoFlow          destroy_nico_flow.Config           `yaml:"destroy-nico-flow" helptext:"Configuration for the destroy-nico-flow stage. Uninstalls the NICo Flow Helm release and removes its namespace"`
	DestroyNicoSiteAgent     destroy_nico_site_agent.Config     `yaml:"destroy-nico-site-agent" helptext:"Configuration for the destroy-nico-site-agent stage. Uninstalls the NICo site-agent Helm release"`
	DestroyNicoOpenapi       destroy_nico_openapi.Config        `yaml:"destroy-nico-openapi" helptext:"Configuration for the destroy-nico-openapi stage. Removes the DANTE-owned NICo Swagger UI container and staged browser-mock assets"`
	DestroyNicoPrerequisites destroy_nico_prerequisites.Config  `yaml:"destroy-nico-prerequisites" helptext:"Configuration for the destroy-nico-prerequisites stage. Runs the unified NICo repository prerequisite cleanup contract"`
	DestroyNicoMachineATron  destroy_nico_machine_a_tron.Config `yaml:"destroy-nico-machine-a-tron" helptext:"Configuration for the destroy-nico-machine-a-tron stage. Runs the upstream simulation-only Machine-a-Tron cleanup contract"`
	DestroyNicoMicrok8s      destroy_nico_microk8s.Config       `yaml:"destroy-nico-microk8s" helptext:"Configuration for the destroy-nico-microk8s stage. Resets the Dante-owned remote MicroK8s cluster and optionally removes its snap"`
	DestroyNicoRegistry      destroy_nico_registry.Config       `yaml:"destroy-nico-registry" helptext:"Configuration for the destroy-nico-registry stage. Removes the explicitly named remote NICo registry container and optional data volume"`
	DestroyNicoLab           destroy_nico_lab.Config            `yaml:"destroy-nico-lab" helptext:"Configuration for the destroy-nico-lab stage. Performs explicitly confirmed NICo, K3s, registry-container, and generated-worktree cleanup"`
	AnalyzeNicoRun           analyze_nico_run.Config            `yaml:"analyze-nico-run" helptext:"Configuration for the analyze-nico-run stage. Builds a NICo-only lifecycle summary for the Visualizer Analysis tab"`
}

// DPFLifecycleConfig selects DPF teardown ordering.
type DPFLifecycleConfig struct {
	Enabled *bool `yaml:"enabled" default:"false" helptext:"Destroy the DPF modeled VM stack after destroy-nico-prerequisites"`
}

// MachineATronLifecycleConfig selects the machine-a-tron teardown stage.
type MachineATronLifecycleConfig struct {
	Enabled *bool `yaml:"enabled" default:"false" helptext:"Run destroy-nico-machine-a-tron"`
}

// Result records the result of every destroy-nico stage that ran. A nil field
// means the stage did not run (not selected, skipped, or not reached).
type Result struct {
	DeregisterNicoMachines   *deregister_nico_machines.Result    `yaml:"deregister-nico-machines"`
	DestroyNicoVms           *destroy_nico_vms.Result            `yaml:"destroy-nico-vms"`
	UninstallNicoVmPrereqs   *uninstall_nico_vm_prereqs.Result   `yaml:"uninstall-nico-vm-prereqs"`
	DestroyNicoCore          *destroy_nico_core.Result           `yaml:"destroy-nico-core"`
	DestroyNicoRest          *destroy_nico_rest.Result           `yaml:"destroy-nico-rest"`
	DestroyNicoFlow          *destroy_nico_flow.Result           `yaml:"destroy-nico-flow"`
	DestroyNicoSiteAgent     *destroy_nico_site_agent.Result     `yaml:"destroy-nico-site-agent"`
	DestroyNicoOpenapi       *destroy_nico_openapi.Result        `yaml:"destroy-nico-openapi"`
	DestroyNicoPrerequisites *destroy_nico_prerequisites.Result  `yaml:"destroy-nico-prerequisites"`
	DestroyNicoMachineATron  *destroy_nico_machine_a_tron.Result `yaml:"destroy-nico-machine-a-tron"`
	DestroyNicoMicrok8s      *destroy_nico_microk8s.Result       `yaml:"destroy-nico-microk8s"`
	DestroyNicoRegistry      *destroy_nico_registry.Result       `yaml:"destroy-nico-registry"`
	DestroyNicoLab           *destroy_nico_lab.Result            `yaml:"destroy-nico-lab"`
	AnalyzeNicoRun           *analyze_nico_run.Result            `yaml:"analyze-nico-run"`
}
