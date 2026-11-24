// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package render_ncpdk_site

import (
	"testing"

	"github.com/creasty/defaults"
	local_identity_types "github.com/nvidia/dante/src/dante/pkg/dsx/local_identity/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/render_ncpdk_site/types"
)

func config(t *testing.T) types.Config {
	t.Helper()
	conf := types.Config{
		ClusterName: "site1", ClusterRole: "common-services", DSXRepo: "https://git.example.com/site.git", ImageRepo: "registry.example.com/dsx",
		MaterializerImage: "registry.example.com/dsx/materializer:1.1.0@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}
	if err := defaults.Set(&conf); err != nil {
		t.Fatal(err)
	}
	return conf
}

func identity() *local_identity_types.Result {
	return &local_identity_types.Result{
		VaultAddress: "https://192.0.2.10:8200", Namespace: "dsx", Realm: "dsx", Audience: "dsx",
		IssuerURL: "https://192.0.2.10:8543/realms/dsx", JWKSURL: "http://192.0.2.10:8580/realms/dsx/protocol/openid-connect/certs",
		TokenURL: "https://192.0.2.10:8543/realms/dsx/protocol/openid-connect/token",
	}
}

func TestRequestTakesTheSecretStoreAndIssuerFromLocalIdentity(t *testing.T) {
	req := Task{conf: config(t)}.request(tasks.WorkflowResults{DeployLocalIdentity: identity()})
	if req.VaultAddress != "https://192.0.2.10:8200" || req.VaultNamespace != "dsx" || req.OAuth.Audience != "dsx" ||
		req.SiteBootstrap == nil || req.SiteBootstrap.URL != "http://192.0.2.10:8580" || req.SiteBootstrap.Realm != "dsx" || req.SiteBootstrap.ClientID != "nico-rest-site" ||
		req.DSXRepoPath != "materialized_files" || req.DSXRepoRef != "main" || !req.Commit {
		t.Fatalf("request = %+v", req)
	}
}

func TestExplicitSettingsWinAndBootstrapCanBeDisabled(t *testing.T) {
	conf := config(t)
	root, off := true, false
	conf.VaultAddress, conf.RootVaultNamespace = "https://vault.example.com:8200", &root
	conf.SiteBootstrap.Enabled = &off
	req := Task{conf: conf}.request(tasks.WorkflowResults{DeployLocalIdentity: identity()})
	if req.VaultAddress != "https://vault.example.com:8200" || req.VaultNamespace != "" || req.SiteBootstrap != nil {
		t.Fatalf("request = %+v", req)
	}
}

func TestDryRunNeedsAVaultAddress(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	if _, err := (Task{conf: config(t)}).Run(tasks.WorkflowResults{}); err == nil {
		t.Fatal("a render without a secret store address was accepted")
	}
	result, err := Task{conf: config(t)}.Run(tasks.WorkflowResults{DeployLocalIdentity: identity()})
	if err != nil || result.RenderNcpdkSite == nil || result.RenderNcpdkSite.Validation != "dry-run" {
		t.Fatalf("result = %+v, err = %v", result.RenderNcpdkSite, err)
	}
}
