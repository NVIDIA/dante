// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico

import (
	"errors"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/management"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	deploystages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	analyze_nico_run "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/analyze_nico_run"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	destroy_nico_registry "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/build/destroy_nico_registry"
	destroy_nico_microk8s "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/cluster/destroy_nico_microk8s"
	destroy_nico_prerequisites "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/dpf/destroy_nico_prerequisites"
	destroy_nico_lab "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/lab/destroy_nico_lab"
	destroy_nico_core "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/releases/destroy_nico_core"
	destroy_nico_flow "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/releases/destroy_nico_flow"
	destroy_nico_openapi "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/releases/destroy_nico_openapi"
	destroy_nico_rest "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/releases/destroy_nico_rest"
	destroy_nico_site_agent "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/releases/destroy_nico_site_agent"
	deregister_nico_machines "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/vms/deregister_nico_machines"
	destroy_nico_vms "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/vms/destroy_nico_vms"
	uninstall_nico_vm_prereqs "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/vms/uninstall_nico_vm_prereqs"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/types"
)

const (
	TaskName    = "destroy-nico"
	Description = "Tears the NICo lab down in reverse dependency order: releases, optional simulator, and VM lifecycle stages, prerequisites, lab, cluster, and registry, then analyzes the run"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	conf := c.Tasks.DestroyNico
	conf.Phase = strings.TrimSpace(conf.Phase)
	if conf.Phase == "" {
		conf.Phase = types.PhaseAll
	}
	switch conf.Phase {
	case types.PhaseAll, types.PhaseApplications, types.PhaseInfrastructure:
	default:
		return nil, fmt.Errorf("%s phase must be all, applications, or infrastructure, got %q", TaskName, conf.Phase)
	}
	if enabled(conf.DestroyNicoMicrok8s.MirageMode) != management.IsSelected(c.K8s.KubeConfigPath) {
		return nil, fmt.Errorf("management destroy mode and selected kubeconfig disagree")
	}
	if enabled(conf.DestroyNicoMicrok8s.MirageMode) {
		if conf.ClusterBackend != types.ClusterBackendMicroK8s || enabled(conf.VMLifecycle) {
			return nil, fmt.Errorf("management destroy requires guestless MicroK8s")
		}
		if err := conf.DestroyNicoMicrok8s.Management.Validate(c.K8s.KubeConfigPath); err != nil {
			return nil, err
		}
	}
	switch strings.TrimSpace(conf.ClusterBackend) {
	case types.ClusterBackendMicroK8s, types.ClusterBackendK3s:
	default:
		return nil, fmt.Errorf("%s cluster_backend must be %q or %q, got %q", TaskName, types.ClusterBackendMicroK8s, types.ClusterBackendK3s, conf.ClusterBackend)
	}
	return &Task{conf: conf, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

// step is one teardown stage. Every stage records its own result on the
// accumulator, so the orchestrator only needs the error.
type step struct {
	name string
	run  func() error
}

// Run executes the teardown stages in reverse dependency order. With
// best_effort (the default, matching the former run_when: always settings on
// every teardown task) a failed stage does not stop later stages; all failures
// are reported together. analyze-nico-run always runs last.
func (t Task) Run(r tasks.WorkflowResults) (out tasks.WorkflowResults, err error) {
	managed := enabled(t.conf.DestroyNicoMicrok8s.MirageMode)
	if r.DeployNico != nil && r.DeployNico.DeployNicoMicrok8s != nil {
		prev := r.DeployNico.DeployNicoMicrok8s.Management
		if (prev != nil) != managed || (managed && prev.DeploymentID != t.conf.DestroyNicoMicrok8s.Management.DeploymentID) {
			return r, fmt.Errorf("management placement disagrees with deployment checkpoint")
		}
	}
	var target *management.Config
	if managed {
		target = &t.conf.DestroyNicoMicrok8s.Management
	}
	selected, err := management.Inspect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, target)
	if err != nil {
		return r, err
	}
	sr := &stages.Results{Workflow: r}
	// A phased workflow invokes this task twice. Keep the application cleanup
	// evidence when the later infrastructure phase adds its own results.
	if t.conf.Phase == types.PhaseInfrastructure && r.DestroyNico != nil {
		sr.Result = *r.DestroyNico
	}
	if r.DeployNico != nil {
		sr.Deploy = *r.DeployNico
	}
	defer func() {
		err = errors.Join(err, t.analyze(sr))
		result := sr.Result
		r.DestroyNico = &result
		out = r
	}()
	if selected != nil && selected.SkipApplications() {
		if t.conf.Phase == types.PhaseApplications {
			return r, nil
		}
		// The build host can still own checkouts and builders after an interrupted removal.
		host := t.conf.DestroyNicoLab
		skip := false
		host.CleanNico = &skip
		if _, err = destroy_nico_lab.Run(t.workflowConf, host, sr); err != nil {
			return r, err
		}
		_, err = destroy_nico_microk8s.Run(t.workflowConf, t.conf.DestroyNicoMicrok8s, sr)
		if err != nil {
			return r, err
		}
		_, err = destroy_nico_registry.Run(t.workflowConf, t.conf.DestroyNicoRegistry, sr)
		return r, err
	}
	t, err = t.preparePhasedCleanup(t.restNamespaceAbsent)
	if err != nil {
		return r, err
	}
	bestEffort := t.conf.BestEffort == nil || *t.conf.BestEffort
	return r, runSteps(t.steps(sr), bestEffort && !managed)
}

func runSteps(steps []step, bestEffort bool) error {
	var errs []error
	for _, s := range steps {
		if s.name == "uninstall-nico-vm-prereqs" && len(errs) > 0 {
			errs = append(errs, fmt.Errorf("retaining VM disks and prerequisites because teardown failed; resolve the errors and retry destroy-nico"))
			break
		}
		if stepErr := s.run(); stepErr != nil {
			log.Error(fmt.Sprintf("%s: %s failed: %s", TaskName, s.name, stepErr))
			errs = append(errs, stepErr)
			if !bestEffort {
				break
			}
		}
	}
	return errors.Join(errs...)
}

func (t Task) steps(sr *stages.Results) []step {
	w, c := t.workflowConf, t.conf
	vm := enabled(c.VMLifecycle)
	dpf := enabled(c.DPFLifecycle.Enabled)
	var steps []step
	add := func(name string, run func() error) {
		steps = append(steps, step{name: name, run: run})
	}
	add("destroy-nico-openapi", func() error {
		_, err := destroy_nico_openapi.Run(w, c.DestroyNicoOpenapi, sr)
		return err
	})
	vmCleanupComplete := false
	destroyVMs := func() error {
		result, err := destroy_nico_vms.Run(w, c.DestroyNicoVms, sr)
		vmCleanupComplete = err == nil && !enabled(c.DestroyNicoVms.Skip) && result != nil && result.StackRemoved
		return err
	}
	if vm {
		add("deregister-nico-machines", func() error {
			_, err := deregister_nico_machines.Run(w, c.DeregisterNicoMachines, sr)
			return err
		})
		// Without DPF the managed-host VMs go before the NICo releases; the DPF
		// modeled VM stack is removed after its prerequisites instead.
		if !dpf {
			add("destroy-nico-vms", destroyVMs)
		}
	}
	add("destroy-nico-site-agent", func() error {
		_, err := destroy_nico_site_agent.Run(w, c.DestroyNicoSiteAgent, sr)
		return err
	})
	add("destroy-nico-flow", func() error {
		_, err := destroy_nico_flow.Run(w, c.DestroyNicoFlow, sr)
		return err
	})
	add("destroy-nico-rest", func() error {
		_, err := destroy_nico_rest.Run(w, c.DestroyNicoRest, sr)
		return err
	})
	add("destroy-nico-core", func() error {
		_, err := destroy_nico_core.Run(w, c.DestroyNicoCore, sr)
		return err
	})
	// Attached services such as RMS can be removed after the application phase
	// has stopped their NICo callers, while their cluster is still available.
	infrastructureStart := len(steps)
	add("destroy-nico-prerequisites", func() error {
		_, err := destroy_nico_prerequisites.Run(w, c.DestroyNicoPrerequisites, sr)
		return err
	})
	if vm && dpf {
		add("destroy-nico-vms", destroyVMs)
	}
	add("destroy-nico-lab", func() error {
		_, err := destroy_nico_lab.Run(w, c.DestroyNicoLab, sr)
		return err
	})
	if strings.TrimSpace(c.ClusterBackend) == types.ClusterBackendMicroK8s {
		add("destroy-nico-microk8s", func() error {
			_, err := destroy_nico_microk8s.Run(w, c.DestroyNicoMicrok8s, sr)
			return err
		})
	}
	add("destroy-nico-registry", func() error {
		_, err := destroy_nico_registry.Run(w, c.DestroyNicoRegistry, sr)
		return err
	})
	if vm {
		add("uninstall-nico-vm-prereqs", func() error {
			if !vmCleanupComplete && !enabled(c.UninstallNicoVmPrereqs.Skip) {
				return fmt.Errorf("retaining VM disks and prerequisites because VM cleanup was not completed in this run; enable destroy-nico-vms and retry destroy-nico")
			}
			_, err := uninstall_nico_vm_prereqs.Run(w, c.UninstallNicoVmPrereqs, sr)
			return err
		})
	}
	switch c.Phase {
	case types.PhaseApplications:
		return steps[:infrastructureStart]
	case types.PhaseInfrastructure:
		return steps[infrastructureStart:]
	default:
		return steps
	}
}

// analyze runs the shared analyze-nico-run stage against the deploy-side view
// of the accumulator, which is the shape that stage reads, then records its
// result on the destroy accumulator.
func (t Task) analyze(sr *stages.Results) error {
	view := &deploystages.Results{Result: sr.Deploy, Workflow: sr.Workflow}
	result, err := analyze_nico_run.Run(t.workflowConf, t.conf.AnalyzeNicoRun, view)
	sr.AnalyzeNicoRun = result
	if err != nil {
		log.Error(fmt.Sprintf("%s: analyze-nico-run failed: %s", TaskName, err))
	}
	return err
}

func enabled(value *bool) bool {
	return value != nil && *value
}
