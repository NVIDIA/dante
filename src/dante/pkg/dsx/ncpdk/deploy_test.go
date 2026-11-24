// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"context"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func validDeploy(action string) DeployRequest {
	installed := PlannedInstall(validInstall())
	return DeployRequest{
		Action: action, CollectionsDir: installed.CollectionsDir, CollectionSource: installed.CollectionSource,
		Blueprint: installed.Blueprint, Deployctl: installed.DeployctlPath,
		SpecPath: DefaultSpecPath("/var/lib/dante/ncpdk/site-config", "site1"), InventoryRoot: "/var/lib/dante/ncpdk/site-config/inventory",
		VaultPasswordFile: "/var/lib/dante/ncpdk/site-config/.vault-password", Site: "site1", DSXEnv: "lab",
		ArgocdURL: "https://argocd.site1.example.com",
		Connectivity: Connectivity{Mode: "direct", KubeconfigPath: "/home/ubuntu/.kube/site1.config",
			IdentityPath: "/home/ubuntu/.config/dsx/cluster-identities/site1.json"},
		Components: map[string]any{"bootstrapSecrets": map[string]any{"parameters": map[string]any{"teleportTokenEnabled": false}},
			"siteHealth": map[string]any{"enabled": false}, "machineIngest": map[string]any{"enabled": false}},
		SummaryFile: "/var/lib/dante/ncpdk/site-config/summary-site1.json",
		CAFile:      "/etc/kubernetes/pki/ca.crt",
	}
}

func TestClusterSpecUsesTheLocalCollectionAndOSSBlueprint(t *testing.T) {
	data, err := ClusterSpec(validDeploy(ActionApply))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		APIVersion string `yaml:"apiVersion"`
		Spec       map[string]any
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.APIVersion != "dsx.nvidia.com/v1" || !strings.HasSuffix(doc.Spec["blueprint"].(string), "/blueprint-oss-common-service.yaml") ||
		!strings.HasSuffix(doc.Spec["dsxCollectionSource"].(string), "/dsx-ansible-collections/nvidia/dsx") || doc.Spec["ngc"] != nil ||
		doc.Spec["connectivity"].(map[string]any)["identityPath"] != "/home/ubuntu/.config/dsx/cluster-identities/site1.json" ||
		doc.Spec["components"].(map[string]any)["machineIngest"].(map[string]any)["enabled"] != false {
		t.Fatalf("spec:\n%s", data)
	}
}

func TestValidateDeployGuardsDestructiveAndIncompleteRuns(t *testing.T) {
	for _, action := range []string{ActionValidate, ActionPreview, ActionApply, ActionCheck, ActionEnroll} {
		if err := ValidateDeploy(validDeploy(action)); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	del := validDeploy(ActionDelete)
	del.Selector, del.ConfirmSite = "argocdApps", "site1"
	if err := ValidateDeploy(del); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*DeployRequest){
		"unknown action":        func(r *DeployRequest) { r.Action = "upgrade" },
		"delete no selector":    func(r *DeployRequest) { r.Action, r.ConfirmSite = ActionDelete, "site1" },
		"delete unconfirmed":    func(r *DeployRequest) { r.Action, r.Selector = ActionDelete, "argocdApps" },
		"bulk delete":           func(r *DeployRequest) { r.Action, r.Selector, r.ConfirmSite = ActionDelete, "argocdApps...", "site1" },
		"apply no argocd url":   func(r *DeployRequest) { r.ArgocdURL = "" },
		"proxy no jump host":    func(r *DeployRequest) { r.Connectivity.Mode = "proxy" },
		"identity = kubeconf":   func(r *DeployRequest) { r.Connectivity.IdentityPath = r.Connectivity.KubeconfigPath },
		"relative kubeconfig":   func(r *DeployRequest) { r.Connectivity.KubeconfigPath = "~/.kube/config" },
		"selector injection":    func(r *DeployRequest) { r.Selector = "argocd;rm" },
		"apply no vault file":   func(r *DeployRequest) { r.VaultPasswordFile = "" },
		"apply no summary file": func(r *DeployRequest) { r.SummaryFile = "" },
	} {
		req := validDeploy(ActionApply)
		mutate(&req)
		if err := ValidateDeploy(req); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestDeployRunsTheActionAndReadsItsResult(t *testing.T) {
	remote := &fakeRemote{output: `NCPDK_DEPLOY_RESULT {"action":"apply","site":"site1","summary_file":"/var/lib/dante/ncpdk/site-config/summary-site1.json"}` + "\n"}
	result, err := Client{remote: remote}.Deploy(context.Background(), validDeploy(ActionApply))
	if err != nil {
		t.Fatal(err)
	}
	env := remote.env[0]
	if env["ACTION"] != "apply" || !strings.Contains(env["SPEC_YAML"], "kind: Cluster") || env["VAULT_PASSWORD_FILE"] == "" {
		t.Fatalf("env = %v", env)
	}
	if !strings.Contains(remote.scripts[0], "deployctl apply -f \"$SPEC_PATH\" --yes") || !strings.Contains(remote.scripts[0], "ansible-playbook nvidia.dsx.enroll_cluster_identity ") {
		t.Fatal("the deploy script does not run deployctl apply non-interactively or the enrollment playbook")
	}
	if result.Validation != "apply-succeeded" || result.SummaryFile == "" {
		t.Fatalf("result = %+v", result)
	}
}

func TestDeployDryRunPlansWithoutRemoteAccess(t *testing.T) {
	result, err := Client{DryRun: true}.Deploy(context.Background(), validDeploy(ActionEnroll))
	if err != nil {
		t.Fatal(err)
	}
	if result.Validation != "dry-run" || result.IdentityPath != "/home/ubuntu/.config/dsx/cluster-identities/site1.json" {
		t.Fatalf("result = %+v", result)
	}
}
