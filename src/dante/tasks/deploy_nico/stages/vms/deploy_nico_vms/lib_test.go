// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_vms

import (
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	dpftypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/prepare_nico_dpf/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/deploy_nico_vms/types"
)

func TestManagedHostResultsPreservesDPUCredentialIdentity(t *testing.T) {
	hosts := managedHostResults([]nico_vm.ManagedHostTopology{{
		Number:           1,
		HostName:         "nico-local-host-1",
		BMCMACAddress:    "02:00:00:01:00:04",
		DPUBMCMACAddress: "02:00:00:01:00:01",
		ForceInjected:    true,
	}})
	if len(hosts) != 1 || hosts[0].DPUBMCMACAddress != "02:00:00:01:00:01" || !hosts[0].ForceInjected {
		t.Fatalf("DPU identity and onboarding mode were not preserved in deployment output: %#v", hosts)
	}
}

func TestRunRequiresDPF(t *testing.T) {
	disabled := false
	for name, enabled := range map[string]*bool{"unset": nil, "disabled": &disabled} {
		t.Run(name, func(t *testing.T) {
			conf := types.Config{DPF: types.DPFConfig{Enabled: enabled}}
			err := stage{conf: conf}.run(&stages.Results{})
			if err == nil || !strings.Contains(err.Error(), "dpf.enabled must be true unless hardware_only") {
				t.Fatalf("non-DPF deployment was not rejected: %v", err)
			}
		})
	}
}

func TestRunRejectsNonDefaultMachineCountWithDPF(t *testing.T) {
	enabled := true
	conf := types.Config{Machines: 4, DPF: types.DPFConfig{Enabled: &enabled}}
	err := stage{conf: conf}.run(&stages.Results{})
	if err == nil || !strings.Contains(err.Error(), "machines: 3") {
		t.Fatalf("unsupported DPF machine count was not rejected: %v", err)
	}
}

func TestHardwareOnlyRejectsControlPlanePopulations(t *testing.T) {
	enabled, disabled := true, false
	bundle := types.Config{HardwareOnly: &enabled, DPF: types.DPFConfig{Enabled: &disabled}}
	bundle.Bundle.Reference = "registry.example.com/nico/vm-bundle:1"
	for name, conf := range map[string]types.Config{
		"dpf":          {HardwareOnly: &enabled, DPF: types.DPFConfig{Enabled: &enabled}},
		"force inject": {HardwareOnly: &enabled, DPF: types.DPFConfig{Enabled: &disabled}, ForceInject: 1},
		"bundle":       bundle,
	} {
		t.Run(name, func(t *testing.T) {
			// Validation fails before any SSH connection is attempted.
			_, err := Run(tasks.WorkflowConfig{}, conf, &stages.Results{})
			if err == nil || !strings.Contains(err.Error(), "hardware_only requires") {
				t.Fatalf("Run error = %v, want a hardware_only validation error", err)
			}
		})
	}
}

// hardware_only runs ahead of the DPF-only checks (DPF requires machines: 3),
// so any machine count in range passes validation and the stage goes on to
// connect to the host. Keep the hardware_only branch first when the DPF
// checks change.
func TestHardwareOnlyAcceptsAnyMachineCountBeforeDPFChecks(t *testing.T) {
	enabled, disabled := true, false
	for _, machines := range []int{1, 2, 5} {
		conf := types.Config{HardwareOnly: &enabled, DPF: types.DPFConfig{Enabled: &disabled}, Machines: machines}
		_, err := Run(tasks.WorkflowConfig{}, conf, &stages.Results{})
		if err == nil {
			t.Fatalf("machines %d: Run succeeded without an SSH target", machines)
		}
		for _, validation := range []string{"hardware_only", "machines", "DPF", "dpf.enabled"} {
			if strings.Contains(err.Error(), validation) {
				t.Fatalf("machines %d: hardware_only failed validation instead of reaching the SSH connection: %v", machines, err)
			}
		}
	}
}

// prepare-nico-dpf results mean DPF preparation ran for nothing; hardware_only
// rejects them instead of ignoring them.
func TestHardwareOnlyRejectsPreparedDPF(t *testing.T) {
	enabled, disabled := true, false
	conf := types.Config{HardwareOnly: &enabled, DPF: types.DPFConfig{Enabled: &disabled}}
	prior := &stages.Results{}
	prior.PrepareNicoDpf = &dpftypes.Result{}
	_, err := Run(tasks.WorkflowConfig{}, conf, prior)
	if err == nil || !strings.Contains(err.Error(), "hardware_only requires no prepare-nico-dpf") {
		t.Fatalf("Run error = %v, want a prepare-nico-dpf validation error", err)
	}
}

func TestHardwareExportNetworksRequiresHardwareOnly(t *testing.T) {
	enabled, disabled := true, false
	conf := types.Config{DPF: types.DPFConfig{Enabled: &disabled}, ExportNetworks: &enabled}
	_, err := Run(tasks.WorkflowConfig{}, conf, &stages.Results{})
	if err == nil || !strings.Contains(err.Error(), "hardware_export_networks requires hardware_only") {
		t.Fatalf("Run error = %v, want a hardware_export_networks validation error", err)
	}
}

// Hardware-only mode passes the same sudo password as attached mode, so the
// host network export and unexport work on hosts that need one.
func TestSudoPasswordFallsBackToSSHPassword(t *testing.T) {
	w := tasks.WorkflowConfig{}
	w.SSH.Password = "ssh-secret"
	if got := (stage{workflowConf: w}).sudoPassword(); got != "ssh-secret" {
		t.Errorf("sudo password = %q, want the SSH password", got)
	}
	if got := (stage{conf: types.Config{SudoPassword: "sudo-secret"}, workflowConf: w}).sudoPassword(); got != "sudo-secret" {
		t.Errorf("sudo password = %q, want sudo_password", got)
	}
}
