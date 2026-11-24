// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package install_ncpdk_tools

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/creasty/defaults"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/install_ncpdk_tools/types"
)

func config(t *testing.T) types.Config {
	t.Helper()
	conf := types.Config{
		NCPDKRepository: "https://git.example.com/ncpdk.git", NCPDKRef: "0123456789abcdef0123456789abcdef01234567",
		DeployctlRepository: "https://git.example.com/deployctl.git", DeployctlVersion: "v1.11.0",
	}
	if err := defaults.Set(&conf); err != nil {
		t.Fatal(err)
	}
	return conf
}

func TestDefaultsFollowTheNCPDKCollectionPin(t *testing.T) {
	conf := config(t)
	if conf.CollectionsRelease != "3.1.3" || conf.CollectionsCommit != "081d76d16f301799446fde2f384861a23b9ad9df" || conf.Dir != "/var/lib/dante/ncpdk" || conf.PythonVersion != "3.12" {
		t.Fatalf("defaults = %+v", conf)
	}
}

func TestDryRunReportsPlannedPaths(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	result, err := Task{conf: config(t)}.Run(tasks.WorkflowResults{})
	if err != nil {
		t.Fatal(err)
	}
	got := result.InstallNcpdkTools
	if got == nil || got.Validation != "dry-run" || got.CollectionsRelease != "3.1.3" || !strings.HasSuffix(got.DeployctlPath, "/deployctl/bin/deployctl") {
		t.Fatalf("result = %+v", got)
	}
}

func TestDeployctlVersionIsRequired(t *testing.T) {
	conf := config(t)
	conf.DeployctlVersion = ""
	if _, err := (Task{conf: conf}).Run(tasks.WorkflowResults{}); err == nil || !strings.Contains(err.Error(), "deployctl version is required") {
		t.Fatalf("err = %v", err)
	}
}

func TestGitTokenNeedsAnHTTPSRepositoryAndStaysOutOfResults(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	conf := config(t)
	conf.DeployctlGitToken = "test-only-token-value"
	result, err := Task{conf: conf}.Run(tasks.WorkflowResults{})
	if err != nil {
		t.Fatal(err)
	}
	if out, _ := json.Marshal(result.InstallNcpdkTools); strings.Contains(string(out), conf.DeployctlGitToken) {
		t.Fatal("the token reached the result")
	}
	if conf.NCPDKGitUser != "oauth2" || conf.DeployctlGitUser != "x-access-token" {
		t.Fatalf("user defaults = %q %q", conf.NCPDKGitUser, conf.DeployctlGitUser)
	}
	conf.DeployctlRepository = "file:///var/lib/dante/stage/deployctl.git"
	if _, err := (Task{conf: conf}).Run(tasks.WorkflowResults{}); err == nil || !strings.Contains(err.Error(), "https://") {
		t.Fatalf("err = %v", err)
	}
}

// Settings that cannot work fail before any task of the workflow runs.
func TestInitTaskRefusesUnusableSettings(t *testing.T) {
	for name, mutate := range map[string]func(*types.Config){
		"image without build": func(c *types.Config) {
			off := false
			c.BuildMaterializer, c.DeployctlImage = &off, "registry.example.com/tools/deployctl:1"
		},
		"publish, no registry": func(c *types.Config) { on := true; c.ArtifactPublish = &on },
		"credentials in a URL": func(c *types.Config) { c.DeployctlRepository = "https://user:secret@git.example.com/deployctl.git" },
	} {
		conf := config(t)
		mutate(&conf)
		var workflow tasks.WorkflowConfig
		workflow.Tasks.InstallNcpdkTools = conf
		if _, err := InitTask(workflow); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	var workflow tasks.WorkflowConfig
	workflow.Tasks.InstallNcpdkTools = config(t)
	if _, err := InitTask(workflow); err != nil {
		t.Fatal(err)
	}
}
