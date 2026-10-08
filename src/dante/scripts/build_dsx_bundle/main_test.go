// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"encoding/json"
	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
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
	vmOnly := strings.Replace(text, "[build-dpf, build-nico-vm-images,", "[pull-dsx-images, build-nico-vm-images,", 1)
	vmOnly = strings.Replace(vmOnly, "tasks:\n", "tasks:\n  pull-dsx-images:\n    images:\n      - {name: scout, source: 'nvcr.io/example/build-artifacts:v1', platform: linux/arm64}\n", 1)
	if err := os.WriteFile(config, []byte(vmOnly), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(config, report); err != nil {
		t.Fatal(err)
	}
	text = strings.Replace(text, "[build-dpf, build-nico-vm-images,", "[build-nico-vm-images, build-dpf,", 1)
	if err := os.WriteFile(config, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(config, report); err == nil {
		t.Fatal("accepted VM build before DPF Scout output")
	}
}

func TestPublicationReportContainsVerifiedOutputsOnly(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "live"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	results := tasks.WorkflowResults{BuildNicoVmImages: &vmtypes.ImageBuildResult{StateDirectory: "/owned/state", Complete: true}, BuildNicoVmRuntime: &vmtypes.RuntimeBuildResult{WorkingDirectory: "/owned", ReceiptPath: "/owned/runtime/receipt.json", CacheImages: map[string]string{"nico-dpf-ovs-cni": "nvcr.io/test/cni:v1"}, Complete: true}, PublishNicoVmImages: &vmtypes.ImagePublishResult{Images: []vmtypes.PublishedVMImage{{Image: "disk", Reference: "nvcr.io/test/disk:v1", Digest: "sha256:" + strings.Repeat("a", 64)}}, Complete: true}}
	report := publicationReport(results, []string{"build-dpf", "build-nico-vm-images", "build-nico-vm-runtime", "publish-nico-vm-images"}, "", strings.Repeat("b", 40), 4)
	if report["complete"] != true || report["report_version"] != 2 || report["image_state_directory"] != "/owned/state" || report["vm_images"] == nil || report["runtime"] == nil {
		t.Fatalf("missing publication output: %+v", report)
	}
	results.PublishNicoVmImages.Complete = false
	if publicationReport(results, []string{"a", "b", "c", "d"}, "", "source", 4)["complete"] == true {
		t.Fatal("incomplete task marked complete")
	}
}

func TestBundleDryRunReusesPrebuiltScout(t *testing.T) {
	data, err := os.ReadFile("../../../../docs/examples/dsx/images/bundle.yaml")
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	text := strings.Replace(string(data), "global:\n", "global:\n  exec_mode: dry-run\n", 1)
	text = strings.Replace(text, "[build-dpf, build-nico-vm-images,", "[build-nico-vm-images,", 1)
	filename, report := filepath.Join(directory, "bundle.yaml"), filepath.Join(directory, "report.json")
	if err := os.WriteFile(filename, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(filename, report); err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	raw, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if len(result["completed_tasks"].([]any)) != 3 || result["planned"] != true || result["complete"] != false || result["nico_source_revision"] == "" {
		t.Fatalf("unexpected report: %+v", result)
	}
}
