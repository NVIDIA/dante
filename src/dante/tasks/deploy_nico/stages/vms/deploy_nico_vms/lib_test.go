// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_vms

import (
	"context"
	"strings"
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	dntypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/tasks"
	buildtypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_images/types"
	registrytypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/deploy_nico_registry/types"
	dpftypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/prepare_nico_dpf/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/deploy_nico_vms/types"
)

type fakeDirectDiscoveryAPI struct {
	request nico.DPUMachineDiscoveryRequest
	revoked bool
}

func (f *fakeDirectDiscoveryAPI) CreateClientCertificate(nico.ClientCertificateRequest) (*nico.ClientCertificate, error) {
	return &nico.ClientCertificate{}, nil
}

func (f *fakeDirectDiscoveryAPI) RevokeClientCertificate(*nico.ClientCertificate) error {
	f.revoked = true
	return nil
}

func (f *fakeDirectDiscoveryAPI) DiscoverDPUMachines(_ context.Context, _ *nico.ClientCertificate, request nico.DPUMachineDiscoveryRequest) ([]nico.DPUMachineDiscoveryResult, error) {
	f.request = request
	return []nico.DPUMachineDiscoveryResult{{
		MachineInterfaceID: request.Machines[0].MachineInterfaceID,
		MachineID:          "dps-example",
	}}, nil
}

type fakeDirectDiscoveryVM struct {
	request nico_vm.DPUDiscoveryRequest
}

func (f *fakeDirectDiscoveryVM) WaitForDPUDiscovery(request nico_vm.DPUDiscoveryRequest) ([]nico_vm.DPUDiscoveryObservation, error) {
	f.request = request
	return []nico_vm.DPUDiscoveryObservation{{
		Number: 1, Name: "nico-local-dpu-1", MachineInterfaceID: "d0f13e06-3640-4dfe-b0ba-34f0b86ed31f", Ready: true,
	}}, nil
}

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

func TestDirectlyDiscoverDPUsUsesOnlyForcedPopulation(t *testing.T) {
	api := &fakeDirectDiscoveryAPI{}
	vm := &fakeDirectDiscoveryVM{}
	topology := nico_vm.ManagedHostTopologyForCount(3, 1)
	results, err := directlyDiscoverDPUs(context.Background(), api, vm, "/home/devtech1/nico/vm", topology)
	if err != nil {
		t.Fatal(err)
	}
	if len(vm.request.DPUNumbers) != 1 || vm.request.DPUNumbers[0] != 1 {
		t.Fatalf("unexpected DPU discovery wait: %#v", vm.request)
	}
	if len(api.request.Machines) != 1 {
		t.Fatalf("unexpected direct discovery request: %#v", api.request)
	}
	machine := api.request.Machines[0]
	if machine.MachineInterfaceID != "d0f13e06-3640-4dfe-b0ba-34f0b86ed31f" ||
		machine.ProductSerial != topology[0].DPUSerial || machine.FactoryMACAddress != topology[0].DPUFactoryMACAddress {
		t.Fatalf("direct discovery did not preserve the forced DPU identity: %#v", machine)
	}
	if len(results) != 1 || !api.revoked {
		t.Fatalf("direct discovery result or certificate cleanup was incomplete: %#v, revoked=%t", results, api.revoked)
	}
}

func TestResolvePXEArtifactBaseImage(t *testing.T) {
	t.Run("explicit configuration wins", func(t *testing.T) {
		got, err := resolvePXEArtifactBaseImage("registry.example/nico/core:pinned", &stages.Results{Result: dntypes.Result{
			BuildNicoImages: &buildtypes.Result{Registry: "ignored", Tag: "ignored", Images: []string{"boot-artifacts-aarch64"}},
		}})
		if err != nil || got != "registry.example/nico/core:pinned" {
			t.Fatalf("got %q, %v", got, err)
		}
	})

	t.Run("uses canonical ARM64 boot artifact build result", func(t *testing.T) {
		got, err := resolvePXEArtifactBaseImage("", &stages.Results{Result: dntypes.Result{
			BuildNicoImages: &buildtypes.Result{
				Registry: "localhost:5000/nico/", Tag: "immutable", Images: []string{"boot-artifacts-aarch64"},
			},
		}})
		if err != nil || got != "localhost:5000/nico/boot-artifacts-aarch64:immutable" {
			t.Fatalf("got %q, %v", got, err)
		}
	})

	t.Run("uses loopback for the registry deployed on the build host", func(t *testing.T) {
		got, err := resolvePXEArtifactBaseImage("", &stages.Results{Result: dntypes.Result{
			DeployNicoRegistry: &registrytypes.Result{Endpoint: "nico-workspace-2:5000"},
			BuildNicoImages: &buildtypes.Result{
				Registry: "nico-workspace-2:5000/nico", Tag: "immutable", Images: []string{"boot-artifacts-aarch64"},
			},
		}})
		if err != nil || got != "127.0.0.1:5000/nico/boot-artifacts-aarch64:immutable" {
			t.Fatalf("got %q, %v", got, err)
		}
	})

	t.Run("preserves an external registry", func(t *testing.T) {
		got, err := resolvePXEArtifactBaseImage("", &stages.Results{Result: dntypes.Result{
			DeployNicoRegistry: &registrytypes.Result{Endpoint: "nico-workspace-2:5000"},
			BuildNicoImages: &buildtypes.Result{
				Registry: "registry.example/nico", Tag: "immutable", Images: []string{"boot-artifacts-aarch64"},
			},
		}})
		if err != nil || got != "registry.example/nico/boot-artifacts-aarch64:immutable" {
			t.Fatalf("got %q, %v", got, err)
		}
	})

	t.Run("fails without a published ARM64 boot artifact image", func(t *testing.T) {
		if _, err := resolvePXEArtifactBaseImage("", &stages.Results{Result: dntypes.Result{
			BuildNicoImages: &buildtypes.Result{Registry: "localhost:5000/nico", Tag: "immutable", Images: []string{"other"}},
		}}); err == nil {
			t.Fatal("expected missing artifact base image error")
		}
	})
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
