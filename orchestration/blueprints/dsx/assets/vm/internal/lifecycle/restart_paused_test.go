// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package lifecycle

import (
	"testing"

	"github.com/nvidia/dante/src/vm/internal/backend"
	qemubackend "github.com/nvidia/dante/src/vm/internal/backend/qemu"
	toolqemu "github.com/nvidia/dante/src/vm/internal/clients/qemu"
	qemudry "github.com/nvidia/dante/src/vm/internal/clients/qemu/dryrun"
	"github.com/nvidia/dante/src/vm/internal/domain"
	"github.com/nvidia/dante/src/vm/internal/state"
)

func TestRestartRecoveryResumesPausedReplacementBeforeClaimingRunning(t *testing.T) {
	store := state.MustNew(t.TempDir())
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	client := qemudry.New(t.TempDir())
	runtimeBackend := qemubackend.NewWithClient(client)
	machine := domain.Machine{ID: "node-id", Name: "node", Arch: "aarch64", CPUs: 1, MemoryMiB: 512, BootIntent: &domain.BootIntent{ID: "accepted-boot", Lifetime: domain.BootOnce, Option: domain.BootOption{Source: domain.BootNetwork}, Force: true}}
	prepared, err := runtimeBackend.PrepareStart(t.Context(), machine, domain.NetworkAttachment{}, backend.StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	machine.Runtime = prepared
	runtime, err := runtimeBackend.Start(t.Context(), machine, domain.NetworkAttachment{}, backend.StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Pause(t.Context(), toolqemu.Target{ID: machine.ID, Name: machine.Name, Runtime: client.Machines()[machine.ID].Runtime}); err != nil {
		t.Fatal(err)
	}
	machine.Runtime = runtime
	machine.Runtime.Phase = domain.RuntimeLaunching
	machine.State = domain.MachineStopped
	if err := store.Add(t.Context(), machine); err != nil {
		t.Fatal(err)
	}
	service := NewMachineService(store, nil, runtimeBackend, nil)
	recovered, err := service.ReconcileRestart(t.Context(), machine.ID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.State != domain.MachineRunning || recovered.BootIntent != nil || recovered.Runtime == nil {
		t.Fatalf("restart did not finish: %#v", recovered)
	}
	if recovered.Runtime.Generation != runtime.Generation {
		t.Fatal("paused replacement was replaced instead of resuming the accepted boot")
	}
	if got := client.Machines()[machine.ID]; got.State != toolqemu.RuntimeRunning || !got.Request.BootOnceNetwork {
		t.Fatalf("retry did not run with the reserved network boot: %#v", got)
	}
}
