// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBundleDryRun(t *testing.T) {
	data, err := os.ReadFile("../../../../docs/examples/dsx/images/bundle.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	config := filepath.Join(dir, "bundle.yaml")
	text := strings.Replace(string(data), "global:\n", "global:\n  exec_mode: dry-run\n", 1)
	if err := os.WriteFile(config, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(dir, "report.json")
	if err := run(config, report); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Completed []string `json:"completed_tasks"`
		Complete  bool     `json:"complete"`
		Planned   bool     `json:"planned"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Completed) != 4 || result.Complete || !result.Planned {
		t.Fatalf("unexpected result: %+v", result)
	}
	text = strings.Replace(text, "[build-dpf, build-nico-vm-images,", "[build-nico-vm-images, build-dpf,", 1)
	if err := os.WriteFile(config, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(config, report); err == nil {
		t.Fatal("accepted VM build before DPF Scout output")
	}
}
