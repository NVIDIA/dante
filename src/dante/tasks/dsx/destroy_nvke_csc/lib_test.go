// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nvke_csc

import (
	"strings"
	"testing"

	"github.com/creasty/defaults"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nvke_csc/types"
)

func config(t *testing.T) types.Config {
	t.Helper()
	conf := types.Config{ConfirmCluster: "dsx-sim-csc"}
	if err := defaults.Set(&conf); err != nil {
		t.Fatal(err)
	}
	return conf
}

func dryRun(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
}

func TestDefaultsMatchProvisionNvkeCsc(t *testing.T) {
	req := Task{conf: config(t)}.request()
	if req.HostContainer != "dsx-site-host" || req.Operator != "ubuntu" || req.Guest != "csc-host" || req.GuestDir != "/opt/dante-nvke" ||
		req.Dir != "/var/lib/dante/nvke" || req.ClusterName != "dsx-sim-csc" || !req.ResetNode {
		t.Fatalf("request = %+v", req)
	}
}

func TestDryRunPlansTheTeardownWithoutConnecting(t *testing.T) {
	dryRun(t)
	results, err := Task{conf: config(t)}.Run(tasks.WorkflowResults{})
	r := results.DestroyNvkeCsc
	if err != nil || r == nil || r.Validation != "dry-run" || !r.NodeReset ||
		strings.Join(r.RemovedFiles, ",") != "/var/lib/dante/nvke/dsx-sim-csc.kubeconfig,/var/lib/dante/nvke/dsx-sim-csc-ca.crt,"+
			"/var/lib/dante/nvke/dsx-sim-csc-etcd-encryption-key.json,/var/lib/dante/nvke/dsx-sim-csc.dante-state.json" {
		t.Fatalf("result = %+v, err = %v", r, err)
	}
}

func TestInitTaskRejectsUnusableSettings(t *testing.T) {
	for name, mutate := range map[string]func(*types.Config){
		"no confirm":      func(c *types.Config) { c.ConfirmCluster = "" },
		"wrong confirm":   func(c *types.Config) { c.ConfirmCluster = "other" },
		"root operator":   func(c *types.Config) { c.Operator = "root" },
		"relative dir":    func(c *types.Config) { c.Dir = "var/lib/nvke" },
		"bad cluster":     func(c *types.Config) { c.ClusterName, c.ConfirmCluster = "Bad_Name", "Bad_Name" },
		"bad guest":       func(c *types.Config) { c.Guest = "csc host" },
		"bad guest dir":   func(c *types.Config) { c.GuestDir = "/" },
		"bad host contnr": func(c *types.Config) { c.HostContainer = "a b" },
	} {
		conf := config(t)
		mutate(&conf)
		var wc tasks.WorkflowConfig
		wc.Tasks.DestroyNvkeCsc = conf
		if _, err := InitTask(wc); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	var wc tasks.WorkflowConfig
	wc.Tasks.DestroyNvkeCsc = config(t)
	if _, err := InitTask(wc); err != nil {
		t.Fatal(err)
	}
	// A skipped task is not validated.
	skip := true
	wc.Tasks.DestroyNvkeCsc.ConfirmCluster, wc.Tasks.DestroyNvkeCsc.Skip = "", &skip
	if _, err := InitTask(wc); err != nil {
		t.Fatal(err)
	}
}

func TestSkip(t *testing.T) {
	conf := config(t)
	skip := true
	conf.Skip = &skip
	results, err := Task{conf: conf}.Run(tasks.WorkflowResults{})
	if err != nil || results.DestroyNvkeCsc != nil {
		t.Fatalf("results = %+v, err = %v", results.DestroyNvkeCsc, err)
	}
}
