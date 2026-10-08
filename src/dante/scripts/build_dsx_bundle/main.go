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
	expected := []string{"build-dpf", "build-nico-vm-images", "build-nico-vm-runtime", "publish-nico-vm-images"}
	if len(steps) == 4 && steps[0].Name == "pull-dsx-images" {
		expected[0] = "pull-dsx-images"
	}
	if len(steps) != len(expected) {
		return fmt.Errorf("build-bundle must run DPF, VM images, VM runtime, then VM publication")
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
		data, err := json.MarshalIndent(map[string]any{"completed_tasks": completed, "error": failure, "vm_publication": results.PublishNicoVmImages, "planned": danteexec.DefaultExecMode == "dry-run", "complete": len(completed) == len(expected) && failure == "" && danteexec.DefaultExecMode != "dry-run"}, "", "  ")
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

func main() {
	filename := flag.String("config", "bundle.yaml", "DANTE build-bundle workspace config")
	report := flag.String("report", "reports/build-bundle.json", "Sanitized task completion report")
	flag.Parse()
	if err := run(*filename, *report); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
