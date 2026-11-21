// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package state

import (
	"testing"

	"github.com/nvidia/dante/src/vm/internal/domain"
)

func TestNetworkBootPersistsAndCanBeCleared(t *testing.T) {
	dir := t.TempDir()
	store := MustNew(dir)
	if err := store.Add(t.Context(), domain.Machine{ID: "host", Name: "host", State: domain.MachineStopped, NetworkBoot: domain.NetworkBootHTTP}); err != nil {
		t.Fatal(err)
	}
	closeTestResource(t, store)
	store = MustNew(dir)
	t.Cleanup(func() { closeTestResource(t, store) })
	m, err := store.Resolve(t.Context(), "host")
	if err != nil {
		t.Fatal(err)
	}
	if m.NetworkBoot != domain.NetworkBootHTTP {
		t.Fatalf("network boot after reopen = %q, want %q", m.NetworkBoot, domain.NetworkBootHTTP)
	}
	if _, err := store.Update(t.Context(), m.ID, func(m *domain.Machine) error { m.NetworkBoot = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	m, err = store.Resolve(t.Context(), "host")
	if err != nil {
		t.Fatal(err)
	}
	if m.NetworkBoot != "" {
		t.Fatalf("network boot not cleared: %q", m.NetworkBoot)
	}
}

func TestNetworkBootMigrationDefaultsToEmpty(t *testing.T) {
	dir := t.TempDir()
	db := openStoreAtMigrationVersion(t, dir, 51)
	if _, err := db.ExecContext(t.Context(), `INSERT INTO machines (`+machineColumns+`) VALUES (
 ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"host", "host", "", nil, "", "", "aarch64", "", "", "", "", "", "", "/firmware/QEMU_EFI.fd", 2, 512, 0, 0, 42, "vm", "stopped", "2026-11-20T00:00:00Z", "", "", 8); err != nil {
		t.Fatal(err)
	}
	closeTestResource(t, db)
	store := MustNew(dir)
	t.Cleanup(func() { closeTestResource(t, store) })
	m, err := store.Resolve(t.Context(), "host")
	if err != nil {
		t.Fatal(err)
	}
	if m.NetworkBoot != "" || m.Firmware != "/firmware/QEMU_EFI.fd" {
		t.Fatalf("migrated machine = %+v, want empty network boot", m)
	}
	if backups := migrationBackups(t, dir, 51, latestSchemaVersion); len(backups) != 1 {
		t.Fatalf("backups=%v", backups)
	}
}
