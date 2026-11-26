// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package managed_vm

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

// The creation flow waits on the NVUE DPU shim, which DPF DPUs do not run.
// A DPF lab must be refused when the Visualizer starts, not after a request
// has waited ten minutes; inventory-only mode stays available.
func TestValidateConfigRefusesCreationOnADPFLab(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"bin/vm", "expected.json", "kubectl"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := filepath.Join(dir, "vm.yaml")
	conf := Config{
		RuntimeDirectory: dir, WorkingDirectory: dir, ManifestFile: manifest,
		ExpectedMachineFile: filepath.Join(dir, "expected.json"), JobsDirectory: filepath.Join(dir, "jobs"),
		KubectlPath: filepath.Join(dir, "kubectl"), CLIImage: "cli", CLINamespace: "nico-system",
		CLISecret: "cli", CoreAPIURL: "https://core.invalid",
	}
	write := func(content string) {
		if err := os.WriteFile(manifest, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("vms:\n  nico-local-host-1: {}\n  nico-local-dpu-1: {}\n")
	if err := ValidateConfig(conf); err != nil {
		t.Fatalf("non-DPF template rejected: %v", err)
	}
	write("vms:\n  nico-local-dpf-host-1: {}\n  nico-local-dpf-dpu-1: {}\n")
	if err := ValidateConfig(conf); err == nil || !strings.Contains(err.Error(), "does not support the DPF lab") {
		t.Fatalf("DPF lab was not refused: %v", err)
	}
	inventoryOnly := true
	conf.InventoryOnly = &inventoryOnly
	if err := ValidateConfig(conf); err != nil {
		t.Fatalf("inventory-only DPF lab rejected: %v", err)
	}
}
