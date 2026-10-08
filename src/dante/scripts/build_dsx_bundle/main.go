// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// build_dsx_bundle runs the standalone DANTE build tasks in batch CI.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"os"
	"path/filepath"

	"github.com/nvidia/dante/src/dante/pkg/config"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/dsx/build_dpf"
	"github.com/nvidia/dante/src/dante/tasks/dsx/build_nico_vm_images"
	"github.com/nvidia/dante/src/dante/tasks/dsx/build_nico_vm_runtime"
	"github.com/nvidia/dante/src/dante/tasks/dsx/publish_nico_vm_images"
	"github.com/nvidia/dante/src/dante/tasks/dsx/pull_dsx_images"
)

var factories = map[string]func(tasks.WorkflowConfig) (tasks.Task, error){
	"pull-dsx-images":        pull_dsx_images.InitTask,
	"build-dpf":              build_dpf.InitTask,
	"build-nico-vm-images":   build_nico_vm_images.InitTask,
	"build-nico-vm-runtime":  build_nico_vm_runtime.InitTask,
	"publish-nico-vm-images": publish_nico_vm_images.InitTask,
}

func run(filename, report string) error {
	conf, err := config.LoadWorkflowConfig(filename)
	if err != nil {
		return err
	}
	steps := conf.Workflows["build-bundle"]
	expected := []string{"build-nico-vm-images", "build-nico-vm-runtime", "publish-nico-vm-images"}
	revision := conf.Tasks.BuildNicoVmImages.ImageTag
	if len(steps) == 4 {
		expected = append([]string{"build-dpf"}, expected...)
		revision = conf.Tasks.BuildDpf.SourceRevision
	}
	if len(steps) != len(expected) {
		return fmt.Errorf("build-bundle must run VM images, VM runtime and VM publication, optionally preceded by DPF")
	}
	var pending []tasks.Task
	for i, step := range steps {
		if step.Name != expected[i] {
			return fmt.Errorf("build-bundle step %d must be %s", i+1, expected[i])
		}
		invocation, err := conf.WithTaskInvocationConfig(step)
		if err != nil {
			return err
		}
		if step.Name == "build-dpf" && (invocation.Tasks.BuildDpf.Local == nil || !*invocation.Tasks.BuildDpf.Local) {
			return fmt.Errorf("CI build-dpf must run locally")
		}
		task, err := factories[step.Name](invocation)
		if err != nil {
			return err
		}
		pending = append(pending, task)
	}
	danteexec.ConfigureExec(conf)
	// Own a run-specific staging registry for the VM tasks; it is never the
	// externally published destination and must not survive the batch runner.
	sum := sha256.Sum256([]byte(conf.Tasks.BuildNicoVmImages.WorkingDirectory))
	name := fmt.Sprintf("dante-vm-bundle-%x", sum[:6])
	if conf.Tasks.BuildNicoVmImages.Registry != "127.0.0.1:5000/dsx-build" {
		return fmt.Errorf("batch VM publication requires the dedicated loopback staging registry")
	}
	registry := nico_lab.NewLocalClient()
	if _, err := registry.DeployRegistry(nico_lab.RegistryRequest{Name: name, Address: "127.0.0.1", Port: 5000, DataVolume: name}); err != nil {
		return err
	}
	defer func() {
		if _, err := registry.DestroyRegistry(nico_lab.DestroyRegistryRequest{Confirm: true, Name: name, DataVolume: name, RemoveDataVolume: true}); err != nil {
			fmt.Fprintln(os.Stderr, "staging registry cleanup:", err)
		}
	}()
	results := tasks.WorkflowResults{}
	completed := []string{}
	write := func(failure string) error {
		data, err := json.MarshalIndent(publicationReport(results, completed, failure, revision, len(expected)), "", "  ")
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(report), 0755); err != nil {
			return err
		}
		return os.WriteFile(report, append(data, '\n'), 0644)
	}
	if err := write(""); err != nil {
		return err
	}
	for _, task := range pending {
		fmt.Println("Running", task.GetName())
		results, err = task.Run(results)
		if err != nil {
			_ = write(task.GetName() + ": " + err.Error())
			return fmt.Errorf("%s: %w", task.GetName(), err)
		}
		completed = append(completed, task.GetName())
		if err := write(""); err != nil {
			return err
		}
	}
	return nil
}

// publicationReport excludes workflow configuration, credentials and environment.
// Local paths are consumed by the CI packager and never enter the bundle manifest.
func publicationReport(results tasks.WorkflowResults, completed []string, failure, revision string, expected int) map[string]any {
	planned := danteexec.DefaultExecMode == "dry-run"
	report := map[string]any{"report_version": 2, "completed_tasks": completed, "error": failure,
		"planned": planned, "complete": len(completed) == expected && failure == "" && !planned &&
			results.BuildNicoVmImages != nil && results.BuildNicoVmImages.Complete &&
			results.BuildNicoVmRuntime != nil && results.BuildNicoVmRuntime.Complete &&
			results.PublishNicoVmImages != nil && results.PublishNicoVmImages.Complete,
		"nico_source_revision": revision}
	if result := results.BuildNicoVmImages; result != nil {
		report["image_state_directory"] = result.StateDirectory
	}
	if result := results.PublishNicoVmImages; result != nil {
		report["vm_images"] = result.Images
	}
	if result := results.BuildNicoVmRuntime; result != nil {
		report["runtime"] = map[string]any{"working_directory": result.WorkingDirectory,
			"receipt_path": result.ReceiptPath, "cache_images": result.CacheImages, "complete": result.Complete}
	}
	return report
}

func main() {
	filename := flag.String("config", "bundle.yaml", "DANTE build-bundle workspace config")
	report := flag.String("report", "reports/build-bundle.json", "Sanitized task completion report")
	flag.Parse()
	if err := run(*filename, *report); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
