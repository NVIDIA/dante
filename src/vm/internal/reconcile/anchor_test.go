// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package reconcile

import (
	"testing"

	"github.com/nvidia/dante/src/vm/internal/bootselection"
	"github.com/nvidia/dante/src/vm/internal/clients/ip/dryrun"
	"github.com/nvidia/dante/src/vm/internal/domain"
	"github.com/nvidia/dante/src/vm/internal/state"
)

func TestAnchorReconcilerKeepsTheNamespaceOfAStartingMachine(t *testing.T) {
	store := state.MustNew(t.TempDir())
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	ip := dryrun.New()
	// A start has accepted its boot and prepared the uplink namespace, but has
	// not saved a runtime yet. Nothing uses the idle network's namespace.
	for pid, id := range map[int]string{41: "uplink", 42: "idle"} {
		if err := store.AddNetwork(t.Context(), domain.Network{ID: id, Name: id, Bridge: "vmb" + id, MTU: 1500}); err != nil {
			t.Fatal(err)
		}
		ip.AddNamespace(pid, id)
		identity := domain.ProcessIdentity{PID: pid, StartTime: uint64(pid), HostBootID: "dry-run-host-boot"}
		if claimed, err := store.CompareAndSwapNetworkNamespacePID(t.Context(), id, 0, pid, identity); err != nil || !claimed {
			t.Fatalf("claim namespace of %s: claimed=%t err=%v", id, claimed, err)
		}
	}
	starting := domain.Machine{
		ID: "tor", Name: "tor", State: domain.MachineStopped,
		NICs: []domain.MachineNIC{{AttachmentID: "uplink", NetworkID: "uplink", NetworkName: "uplink", MAC: "52:54:00:30:00:01"}},
	}
	if err := store.Add(t.Context(), starting); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(t.Context(), starting.ID, func(current *domain.Machine) error {
		intent := bootselection.Reserve(*current, "boot")
		current.BootIntent = &intent
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := (AnchorReconciler{Store: store, IP: ip}).Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}

	namespaces := ip.Namespaces()
	if !namespaces[41].Alive {
		t.Fatal("the namespace a starting machine prepared was stopped")
	}
	if namespaces[42].Alive {
		t.Fatal("the unused namespace was left running")
	}
	uplink, err := store.ResolveNetwork(t.Context(), "uplink")
	if err != nil {
		t.Fatal(err)
	}
	idle, err := store.ResolveNetwork(t.Context(), "idle")
	if err != nil {
		t.Fatal(err)
	}
	if uplink.NamespacePID != 41 || idle.NamespacePID != 0 {
		t.Fatalf("saved namespace PIDs: uplink=%d idle=%d, want 41 and 0", uplink.NamespacePID, idle.NamespacePID)
	}
}
