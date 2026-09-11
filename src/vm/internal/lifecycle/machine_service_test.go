// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package lifecycle_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nvidia/dante/src/vm/internal/domain"
	"github.com/nvidia/dante/src/vm/internal/lifecycle"
	"github.com/nvidia/dante/src/vm/internal/state"
)

func TestDetachConfigDriveClearsStoppedMachineAttachment(t *testing.T) {
	ctx := context.Background()
	store := state.MustNew(t.TempDir())
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	configDrive := filepath.Join(store.Dir(), "config-drive.img")
	if err := os.WriteFile(configDrive, []byte("test config drive"), 0o600); err != nil {
		t.Fatal(err)
	}
	machine := domain.Machine{
		ID: "11111111-1111-1111-1111-111111111111", Name: "test-machine",
		ConfigDrivePath: configDrive, State: domain.MachineStopped,
		CreatedAt: time.Now().UTC(),
	}
	if err := store.Add(ctx, machine); err != nil {
		t.Fatal(err)
	}
	service := lifecycle.NewMachineService(store, nil, nil, nil)
	updated, err := service.DetachConfigDrive(ctx, machine.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ConfigDrivePath != "" {
		t.Fatalf("config drive remains attached at %q", updated.ConfigDrivePath)
	}
	if _, err := os.Stat(configDrive); err != nil {
		t.Fatalf("detached config drive was not retained: %v", err)
	}
	if _, err := service.DetachConfigDrive(ctx, machine.ID); err != nil {
		t.Fatalf("repeated detach failed: %v", err)
	}
}
