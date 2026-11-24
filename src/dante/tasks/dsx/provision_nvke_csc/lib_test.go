// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package provision_nvke_csc

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/creasty/defaults"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/provision_nvke_csc/types"
)

func config(t *testing.T) types.Config {
	t.Helper()
	conf := types.Config{
		NVKEControllerImage:      "registry.example.com/nvke/nvke-controller:v0.2.0",
		ProvisionedProviderImage: "registry.example.com/nvke/cluster-api-provider-provisioned:v0.3.0",
	}
	if err := defaults.Set(&conf); err != nil {
		t.Fatal(err)
	}
	return conf
}

func TestDefaultsDescribeThe155SiteCSC(t *testing.T) {
	req, err := Task{conf: config(t)}.request()
	if err != nil {
		t.Fatal(err)
	}
	if req.HostContainer != "dsx-site-host" || req.Operator != "ubuntu" || req.Guest != "csc-host" || req.NodeIP != "10.44.0.13" ||
		req.ClusterName != "dsx-sim-csc" || req.K8sVersion != "1.36.3" || req.CNIName != "ovn-kubernetes" || req.MaxPods != 220 ||
		!req.EtcdEncryption || !req.DataVolume || req.TimeoutMinutes != 45 || req.KeepBootstrapCluster || req.RetryFailed {
		t.Fatalf("request = %+v", req)
	}
}

func TestDryRunPlansTheClusterPaths(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	results, err := Task{conf: config(t)}.Run(tasks.WorkflowResults{})
	r := results.ProvisionNvkeCsc
	if err != nil || r == nil || r.Validation != "dry-run" || r.KubeconfigPath != "/var/lib/dante/nvke/dsx-sim-csc.kubeconfig" ||
		r.CAPath != "/var/lib/dante/nvke/dsx-sim-csc-ca.crt" {
		t.Fatalf("result = %+v, err = %v", r, err)
	}
}

func TestImagesAreRequired(t *testing.T) {
	conf := config(t)
	conf.ProvisionedProviderImage = ""
	if _, err := (Task{conf: conf}).Run(tasks.WorkflowResults{}); err == nil || !strings.Contains(err.Error(), "provisioned_provider_image") {
		t.Fatalf("err = %v", err)
	}
}

func TestSkip(t *testing.T) {
	conf := config(t)
	skip := true
	conf.Skip = &skip
	results, err := Task{conf: conf}.Run(tasks.WorkflowResults{})
	if err != nil || results.ProvisionNvkeCsc != nil {
		t.Fatalf("results = %+v, err = %v", results.ProvisionNvkeCsc, err)
	}
}

func TestInitTaskRejectsUnusableSettings(t *testing.T) {
	for name, mutate := range map[string]func(*types.Config){
		"routes without container": func(c *types.Config) { c.HostContainer, c.HostRoutes = "", []string{"10.44.0.0/15"} },
		"route not a network":      func(c *types.Config) { c.HostRoutes = []string{"10.44.0.13/15"} },
		"no images":                func(c *types.Config) { c.ProvisionedProviderImage = "" },
	} {
		conf := config(t)
		mutate(&conf)
		var wc tasks.WorkflowConfig
		wc.Tasks.ProvisionNvkeCsc = conf
		if _, err := InitTask(wc); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	conf := config(t)
	conf.HostRoutes = []string{"10.44.0.0/15"}
	var wc tasks.WorkflowConfig
	wc.Tasks.ProvisionNvkeCsc = conf
	if _, err := InitTask(wc); err != nil {
		t.Fatal(err)
	}
	if req, err := (Task{conf: conf}).request(); err != nil || len(req.HostRoutes) != 1 {
		t.Fatalf("request = %+v, err = %v", req, err)
	}
}

func TestSecretsStayOutOfTheResult(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	conf := config(t)
	conf.RegistryHost, conf.RegistryUser, conf.RegistryToken = "registry.example.com:5005", "reader", "secret-value-123"
	results, err := Task{conf: conf}.Run(tasks.WorkflowResults{})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(results.ProvisionNvkeCsc)
	if strings.Contains(string(data), "secret-value-123") || !strings.Contains(string(data), conf.ClusterName) {
		t.Fatalf("result = %s", data)
	}
}
