// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_ncpdk

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_ncpdk/types"
)

func withPrerequisites(t *testing.T, action string) (types.Config, tasks.WorkflowConfig) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "site-issuer-policy.yaml"), []byte("kind: Widget\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	on, oci := true, true
	conf := config(t, action)
	conf.Inventory = types.InventoryConfig{Generate: &on, Values: map[string]any{"argocd_apps_repo_url": "git://192.0.2.1/site"}}
	conf.ArgocdRepositories = []types.ArgocdRepositoryConfig{{Name: "charts", URL: "registry.example.com/charts", EnableOCI: &oci,
		Username: "reader", PasswordEnv: "TEST_DEPLOY_NCPDK_REPO_TOKEN"}}
	conf.PrerequisiteManifests = []types.ManifestConfig{{Path: "site-issuer-policy.yaml", AfterCRD: "widgets.example.com"}}
	workflow := tasks.WorkflowConfig{}
	workflow.Global.WorkspaceDir = dir
	workflow.NGC.APIKey = "ngc-key-0123456789abcdefghijklmnopqrstuvwxyz"
	workflow.Tasks.DeployNcpdk = conf
	return conf, workflow
}

func TestRequestBuildsTheInventoryRepositoriesAndManifests(t *testing.T) {
	t.Setenv("TEST_DEPLOY_NCPDK_REPO_TOKEN", "repo-token")
	conf, workflow := withPrerequisites(t, "prepare")
	req, err := Task{conf: conf, workflowConf: workflow}.request(tasks.WorkflowResults{InstallNcpdkTools: installed()})
	if err != nil {
		t.Fatal(err)
	}
	if req.Inventory == nil || req.Inventory.NGCAPIKey != workflow.NGC.APIKey || req.Inventory.InventoryValues()["argocd_sso_enabled"] != false ||
		req.Inventory.InventoryValues()["argocd_apps_repo_url"] != "git://192.0.2.1/site" {
		t.Fatalf("inventory = %+v", req.Inventory)
	}
	repo := req.ArgocdRepositories[0]
	if repo.SecretName != "dante-repo-charts" || repo.Type != "helm" || !repo.EnableOCI || repo.Password != "repo-token" {
		t.Fatalf("repository = %+v", repo)
	}
	m := req.PrerequisiteManifests[0]
	if m.Name != "site-issuer-policy" || m.Content != "kind: Widget\n" || m.AfterCRD != "widgets.example.com" || req.CRDTimeoutSeconds != 1800 {
		t.Fatalf("manifest = %+v, timeout %d", m, req.CRDTimeoutSeconds)
	}
}

func TestRequestFailsOnAnEmptyPasswordEnvironmentVariable(t *testing.T) {
	t.Setenv("TEST_DEPLOY_NCPDK_REPO_TOKEN", "")
	conf, workflow := withPrerequisites(t, "prepare")
	if _, err := (Task{conf: conf, workflowConf: workflow}).request(tasks.WorkflowResults{InstallNcpdkTools: installed()}); err == nil ||
		!strings.Contains(err.Error(), "TEST_DEPLOY_NCPDK_REPO_TOKEN is empty") {
		t.Fatalf("err = %v", err)
	}
}

func TestInitTaskRejectsUnsupportedCombinations(t *testing.T) {
	for name, mutate := range map[string]func(*types.Config){
		"inventory without dsx_env":    func(c *types.Config) { c.DSXEnv = "" },
		"inventory without vault file": func(c *types.Config) { c.VaultPasswordFile = "" },
		"repository without url":       func(c *types.Config) { c.ArgocdRepositories[0].URL = "" },
		"password and password_env":    func(c *types.Config) { c.ArgocdRepositories[0].Password = "x" },
		"password without username":    func(c *types.Config) { c.ArgocdRepositories[0].Username = "" },
		"manifest without path":        func(c *types.Config) { c.PrerequisiteManifests[0].Path = "" },
		"crd timeout out of range":     func(c *types.Config) { c.CRDTimeoutSeconds = 0 },
	} {
		conf, workflow := withPrerequisites(t, "apply")
		mutate(&conf)
		workflow.Tasks.DeployNcpdk = conf
		if _, err := InitTask(workflow); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	conf, workflow := withPrerequisites(t, "apply")
	if _, err := InitTask(workflow); err != nil {
		t.Fatal(err)
	}
	skip := true
	conf.DSXEnv, conf.Skip = "", &skip
	workflow.Tasks.DeployNcpdk = conf
	if _, err := InitTask(workflow); err != nil {
		t.Fatalf("a skipped task was validated: %v", err)
	}
}

func TestPrepareAndDeleteDryRunTouchNothing(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	t.Setenv("TEST_DEPLOY_NCPDK_REPO_TOKEN", "repo-token")
	conf, workflow := withPrerequisites(t, "prepare")
	result, err := Task{conf: conf, workflowConf: workflow}.Run(tasks.WorkflowResults{InstallNcpdkTools: installed()})
	if err != nil || result.DeployNcpdk.Validation != "dry-run" || result.DeployNcpdk.Action != "prepare" {
		t.Fatalf("prepare: %+v, %v", result.DeployNcpdk, err)
	}
	force := true
	del := config(t, "delete")
	del.Selector, del.ForceBulk, del.ConfirmSite = "argocdApps...", &force, "site1"
	result, err = Task{conf: del}.Run(tasks.WorkflowResults{InstallNcpdkTools: installed()})
	if err != nil || result.DeployNcpdk.Validation != "dry-run" || result.DeployNcpdk.Selector != "argocdApps..." ||
		result.DeployNcpdk.SummaryFile != "/var/lib/dante/ncpdk/site-config/summaries/site1-delete.json" {
		t.Fatalf("delete: %+v, %v", result.DeployNcpdk, err)
	}
	// A bulk selector without force_bulk, and a delete without a selector, stop before any host work.
	del.ForceBulk = nil
	if _, err := (Task{conf: del}).Run(tasks.WorkflowResults{InstallNcpdkTools: installed()}); err == nil || !strings.Contains(err.Error(), "force_bulk") {
		t.Fatalf("bulk delete without force_bulk: %v", err)
	}
	del.Selector = ""
	if _, err := (Task{conf: del}).Run(tasks.WorkflowResults{InstallNcpdkTools: installed()}); err == nil || !strings.Contains(err.Error(), "selector") {
		t.Fatalf("delete without a selector: %v", err)
	}
}
