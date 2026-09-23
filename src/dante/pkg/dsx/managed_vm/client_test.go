// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package managed_vm

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestValidateRequest(t *testing.T) {
	for _, r := range []Request{{Name: "../escape", CPUs: 4, MemoryMiB: 16384}, {Name: "x", CPUs: 4, MemoryMiB: 16384}, {Name: "good", CPUs: 0, MemoryMiB: 16384}, {Name: "good", CPUs: 100, MemoryMiB: 16384}, {Name: "good", CPUs: 4, MemoryMiB: 1024}} {
		if ValidateRequest(r) == nil {
			t.Fatalf("accepted invalid request: %+v", r)
		}
	}
	if err := ValidateRequest(Request{Name: "vm-cpu-02", CPUs: 1, MemoryMiB: 16384}); err != nil {
		t.Fatal(err)
	}
}
func TestDryRunCreatesNoRuntime(t *testing.T) {
	old := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	defer func() { dante_exec.DefaultExecMode = old }()
	dir := t.TempDir()
	job := Job{ID: "dry", Status: "running"}
	_ = os.Mkdir(filepath.Join(dir, job.ID), 0700)
	Run(context.Background(), Config{JobsDirectory: dir}, job)
	b, err := os.ReadFile(filepath.Join(dir, job.ID, "status.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(b, &job)
	if job.Stage != "Dry run" {
		t.Fatal(job)
	}
	if _, err = os.Stat(filepath.Join(dir, job.ID, "runner.py")); !os.IsNotExist(err) {
		t.Fatal("dry run staged executable")
	}
}
