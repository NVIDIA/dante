// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_dsx_site_host

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/creasty/defaults"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_dsx_site_host/types"
)

func defaultConfig(t *testing.T) types.Config {
	t.Helper()
	config := types.Config{}
	if err := defaults.Set(&config); err != nil {
		t.Fatal(err)
	}
	return config
}

// dryRun switches to dry-run exec mode for one test and returns a reader for the recorded actions as
// "action payload" lines.
func dryRun(t *testing.T) func() []string {
	t.Helper()
	previousMode, previousRecord := dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile
	t.Cleanup(func() { dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile = previousMode, previousRecord })
	record := filepath.Join(t.TempDir(), "actions.jsonl")
	dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile = "dry-run", record
	return func() []string {
		t.Helper()
		file, err := os.Open(record)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		var lines []string
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			var event dante_exec.RecordEvent
			if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
				t.Fatal(err)
			}
			payload, _ := event.Payload.(string)
			lines = append(lines, event.Action+" "+payload)
		}
		return lines
	}
}

// dsxSiteActions keeps the actions that the dsx-site client records, without the generic SSH events.
func dsxSiteActions(lines []string) []string {
	var out []string
	for _, line := range lines {
		for _, action := range []string{"stage dsx-site ", "run dsx-site ", "start dsx-site ", "remove dsx-site "} {
			if strings.HasPrefix(line, action) {
				out = append(out, line)
			}
		}
	}
	return out
}

func workflow(config types.Config) tasks.WorkflowConfig {
	var c tasks.WorkflowConfig
	c.Tasks.ValidateDsxSiteHost = config
	return c
}

func TestSkipReturnsBeforeAnyAction(t *testing.T) {
	events := dryRun(t)
	config := defaultConfig(t)
	if config.Skip == nil || *config.Skip {
		t.Fatal("skip must default to false")
	}
	*config.Skip = true
	task, err := InitTask(workflow(config))
	if err != nil {
		t.Fatal(err)
	}
	results, err := task.Run(tasks.WorkflowResults{})
	if err != nil {
		t.Fatal(err)
	}
	if results.ValidateDsxSiteHost != nil {
		t.Fatalf("skipped task set a result: %+v", results.ValidateDsxSiteHost)
	}
	if lines := events(); len(lines) != 0 {
		t.Fatalf("skipped task recorded actions: %v", lines)
	}
}

func runDryRun(t *testing.T, config types.Config) (tasks.WorkflowResults, []string) {
	t.Helper()
	events := dryRun(t)
	task, err := InitTask(workflow(config))
	if err != nil {
		t.Fatal(err)
	}
	if task.GetName() != TaskName {
		t.Fatalf("GetName = %q, want %q", task.GetName(), TaskName)
	}
	results, err := task.Run(tasks.WorkflowResults{})
	if err != nil {
		t.Fatal(err)
	}
	return results, dsxSiteActions(events())
}

func requireActions(t *testing.T, lines []string, want ...string) {
	t.Helper()
	if len(lines) != len(want) {
		t.Fatalf("recorded %d dsx-site actions, want %d: %v", len(lines), len(want), lines)
	}
	for index, prefix := range want {
		if !strings.HasPrefix(lines[index], prefix) {
			t.Fatalf("action %d = %q, want prefix %q", index, lines[index], prefix)
		}
	}
}

func requireContains(t *testing.T, line string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(line, part) {
			t.Errorf("%q lacks %s", line, part)
		}
	}
}

func TestDefaults(t *testing.T) {
	config := defaultConfig(t)
	if config.Fix == nil || *config.Fix || config.MinCPUs != 72 || config.MinMemoryGiB != 350 || config.MinDiskGiB != 1000 {
		t.Fatalf("unexpected defaults: %+v", config)
	}
}

func TestDryRunChecksTheHostOutsideTheContainer(t *testing.T) {
	config := defaultConfig(t)
	*config.Fix = true
	*config.HostContainer.Enabled = true
	results, lines := runDryRun(t, config)
	if results.ValidateDsxSiteHost == nil {
		t.Fatal("no result")
	}
	requireActions(t, lines, "stage dsx-site assets", "run dsx-site script")
	requireContains(t, lines[1], `"script":"validate-host.sh"`, `"host_container":false`, `"DSX_SITE_FIX":"true"`,
		`"DSX_SITE_CONTAINER":"true"`, `"DSX_SITE_MIN_CPUS":"72"`)
}

// An invalid site setting fails at initialization, before any task of the workflow runs.
func TestInitTaskRejectsAnInvalidSite(t *testing.T) {
	config := defaultConfig(t)
	config.VmctlRevision = "main"
	if _, err := InitTask(workflow(config)); err == nil || !strings.Contains(err.Error(), "vmctl_revision") {
		t.Fatalf("InitTask() = %v, want the vmctl_revision error", err)
	}
}
