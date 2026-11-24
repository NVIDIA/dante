// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_ncpdk_site

import (
	"strings"
	"testing"

	"github.com/creasty/defaults"
	nvke_types "github.com/nvidia/dante/src/dante/pkg/dsx/nvke/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	deploy_ncpdk "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_ncpdk/types"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_ncpdk_site/types"
)

func config(t *testing.T) types.Config {
	t.Helper()
	conf := types.Config{Site: "site1"}
	if err := defaults.Set(&conf); err != nil {
		t.Fatal(err)
	}
	return conf
}

func TestInitTaskRejectsUnsupportedCombinations(t *testing.T) {
	off := false
	workflow := tasks.WorkflowConfig{}
	workflow.Tasks.DestroyNcpdkSite = config(t)
	workflow.Tasks.DestroyNcpdkSite.Site = ""
	if _, err := InitTask(workflow); err == nil {
		t.Fatal("no site accepted")
	}
	workflow.Tasks.DestroyNcpdkSite = config(t)
	workflow.Tasks.DestroyNcpdkSite.ClusterObjects = &off
	workflow.Tasks.DestroyNcpdkSite.PrerequisiteManifests = []deploy_ncpdk.ManifestConfig{{Path: "x.yaml"}}
	if _, err := InitTask(workflow); err == nil {
		t.Fatal("manifests without cluster objects accepted")
	}
}

func TestRequestTakesTheKubeconfigFromProvisionNvkeCscAndCanSkipTheCluster(t *testing.T) {
	csc := &nvke_types.ProvisionResult{KubeconfigPath: "/var/lib/dante/nvke/site1.kubeconfig"}
	req, err := Task{conf: config(t)}.request(tasks.WorkflowResults{ProvisionNvkeCsc: csc})
	if err != nil || req.KubeconfigPath != csc.KubeconfigPath || req.Purge || req.SiteConfigDir != "/var/lib/dante/ncpdk/site-config" {
		t.Fatalf("request = %+v, %v", req, err)
	}
	if _, err := (Task{conf: config(t)}).request(tasks.WorkflowResults{}); err == nil || !strings.Contains(err.Error(), "cluster_objects") {
		t.Fatalf("err = %v", err)
	}
	off := false
	conf := config(t)
	conf.ClusterObjects = &off
	req, err = Task{conf: conf}.request(tasks.WorkflowResults{ProvisionNvkeCsc: csc})
	if err != nil || req.KubeconfigPath != "" {
		t.Fatalf("request = %+v, %v", req, err)
	}
}

func TestDryRunListsWhatWouldBeRemoved(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	purge := true
	conf := config(t)
	conf.Purge = &purge
	conf.KubeconfigPath = "/var/lib/dante/nvke/site1.kubeconfig"
	result, err := Task{conf: conf}.Run(tasks.WorkflowResults{})
	if err != nil || result.DestroyNcpdkSite == nil || result.DestroyNcpdkSite.Validation != "dry-run" ||
		!strings.Contains(strings.Join(result.DestroyNcpdkSite.Removed, ","), "/var/lib/dante/ncpdk/site") {
		t.Fatalf("result = %+v, %v", result.DestroyNcpdkSite, err)
	}
}

func TestAnAbsentClusterLeavesOnlyTheHostSide(t *testing.T) {
	absent := &nvke_types.ProvisionResult{State: nvke_types.StateAbsent}
	req, err := Task{conf: config(t)}.request(tasks.WorkflowResults{ProvisionNvkeCsc: absent})
	if err != nil || req.KubeconfigPath != "" || req.PrerequisiteManifests != nil {
		t.Fatalf("absent cluster: %+v, %v", req, err)
	}
	// An explicit kubeconfig is not second-guessed.
	conf := config(t)
	conf.KubeconfigPath = "/var/lib/dante/nvke/site1.kubeconfig"
	if req, err := (Task{conf: conf}).request(tasks.WorkflowResults{ProvisionNvkeCsc: absent}); err != nil || req.KubeconfigPath != conf.KubeconfigPath {
		t.Fatalf("explicit kubeconfig: %+v, %v", req, err)
	}
}
