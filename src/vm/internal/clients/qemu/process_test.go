// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package qemu

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWaitForExitTreatsMissingPIDFileAsStopped(t *testing.T) {
	err := WaitForExit(context.Background(), filepath.Join(t.TempDir(), "qemu.pid"))
	if err != nil {
		t.Fatalf("WaitForExit() returned an error after QEMU removed its PID file: %v", err)
	}
}

func TestWaitForExitRejectsInvalidPIDFile(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "qemu.pid")
	if err := os.WriteFile(pidFile, []byte("not-a-pid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := WaitForExit(context.Background(), pidFile)
	if !errors.Is(err, ErrInvalidPIDFile) {
		t.Fatalf("WaitForExit() error = %v, want ErrInvalidPIDFile", err)
	}
}
