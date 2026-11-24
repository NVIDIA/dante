// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_ncpdk

import (
	"strings"
	"testing"

	"github.com/creasty/defaults"
	ncpdk_types "github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk/types"
	nvke_types "github.com/nvidia/dante/src/dante/pkg/dsx/nvke/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_ncpdk/types"
)

func config(t *testing.T, action string) types.Config {
	t.Helper()
	conf := types.Config{
		Action: action, Site: "site1", DSXEnv: "lab", ArgocdURL: "https://argocd.site1.example.com",
		VaultPasswordFile: "/var/lib/dante/ncpdk/site-config/.vault-password",
		Connectivity: types.ConnectivityConfig{KubeconfigPath: "/home/ubuntu/.kube/site1.config",
			IdentityPath: "/home/ubuntu/.config/dsx/cluster-identities/site1.json"},
	}
	if err := defaults.Set(&conf); err != nil {
		t.Fatal(err)
	}
	return conf
}

func installed() *ncpdk_types.InstallResult {
	return &ncpdk_types.InstallResult{CollectionsDir: "/var/lib/dante/ncpdk/ncpdk/dsx-ansible-collections", DeployctlPath: "/var/lib/dante/ncpdk/deployctl/bin/deployctl"}
}

func TestRequestTakesToolPathsFromTheInstallResult(t *testing.T) {
	req, err := Task{conf: config(t, "apply")}.request(tasks.WorkflowResults{InstallNcpdkTools: installed()})
	if err != nil {
		t.Fatal(err)
	}
	if req.CollectionSource != "/var/lib/dante/ncpdk/ncpdk/dsx-ansible-collections/nvidia/dsx" || req.Connectivity.Mode != "direct" ||
		req.InventoryRoot != "/var/lib/dante/ncpdk/site-config/inventory" || req.SpecPath != "/var/lib/dante/ncpdk/site-config/configs/site1/cluster-spec.yaml" ||
		req.SummaryFile != "/var/lib/dante/ncpdk/site-config/summaries/site1-apply.json" || req.CAFile != "/etc/kubernetes/pki/ca.crt" {
		t.Fatalf("request = %+v", req)
	}
	if _, err := (Task{conf: config(t, "apply")}).request(tasks.WorkflowResults{}); err == nil || !strings.Contains(err.Error(), "install-ncpdk-tools") {
		t.Fatalf("err = %v", err)
	}
}

func TestDefaultActionIsAPreviewAndDryRunPlansIt(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	conf := config(t, "")
	if conf.Action != "preview" {
		t.Fatalf("default action = %q", conf.Action)
	}
	result, err := Task{conf: conf}.Run(tasks.WorkflowResults{InstallNcpdkTools: installed()})
	if err != nil || result.DeployNcpdk == nil || result.DeployNcpdk.Validation != "dry-run" || result.DeployNcpdk.Action != "preview" {
		t.Fatalf("result = %+v, err = %v", result.DeployNcpdk, err)
	}
}

func TestDeleteNeedsTheSiteConfirmed(t *testing.T) {
	conf := config(t, "delete")
	conf.Selector = "argocdApps"
	if _, err := (Task{conf: conf}).Run(tasks.WorkflowResults{InstallNcpdkTools: installed()}); err == nil || !strings.Contains(err.Error(), "confirm_site") {
		t.Fatalf("err = %v", err)
	}
}

func TestConnectivityComesFromProvisionNvkeCscUnlessConfigured(t *testing.T) {
	csc := &nvke_types.ProvisionResult{KubeconfigPath: "/var/lib/dante/nvke/dsx-sim-csc.kubeconfig", CAPath: "/var/lib/dante/nvke/dsx-sim-csc-ca.crt"}
	conf := config(t, "enroll")
	conf.Connectivity.KubeconfigPath = ""
	req, err := Task{conf: conf}.request(tasks.WorkflowResults{InstallNcpdkTools: installed(), ProvisionNvkeCsc: csc})
	if err != nil || req.Connectivity.KubeconfigPath != csc.KubeconfigPath || req.CAFile != csc.CAPath {
		t.Fatalf("request = %+v, err = %v", req, err)
	}
	conf = config(t, "enroll")
	conf.CAFile = "/srv/ca.crt"
	req, _ = Task{conf: conf}.request(tasks.WorkflowResults{InstallNcpdkTools: installed(), ProvisionNvkeCsc: csc})
	if req.Connectivity.KubeconfigPath != "/home/ubuntu/.kube/site1.config" || req.CAFile != "/srv/ca.crt" {
		t.Fatalf("configured values were replaced: %+v", req)
	}
	// Without provision-nvke-csc nothing changes: kubeadm's CA path stays the default.
	req, _ = Task{conf: config(t, "enroll")}.request(tasks.WorkflowResults{InstallNcpdkTools: installed()})
	if req.CAFile != DefaultCAFile || req.Connectivity.KubeconfigPath != "/home/ubuntu/.kube/site1.config" {
		t.Fatalf("request = %+v", req)
	}
}

func TestApplyAddsTheRendersSecretStoreCASecret(t *testing.T) {
	results := tasks.WorkflowResults{InstallNcpdkTools: installed(), RenderNcpdkSite: &ncpdk_types.RenderResult{
		SecretStoreCA: &ncpdk_types.SecretStoreCA{Secret: "dante-secret-store-ca", Namespaces: []string{"vso"}, PEM: "PEM"}}}
	req, err := Task{conf: config(t, "apply")}.request(results)
	if err != nil || len(req.PrerequisiteManifests) != 1 || req.PrerequisiteManifests[0].Name != "dante-secret-store-ca" {
		t.Fatalf("manifests = %+v, err = %v", req.PrerequisiteManifests, err)
	}
	if req, _ := (Task{conf: config(t, "check")}).request(results); len(req.PrerequisiteManifests) != 0 {
		t.Fatalf("check applies manifests: %+v", req.PrerequisiteManifests)
	}
}
