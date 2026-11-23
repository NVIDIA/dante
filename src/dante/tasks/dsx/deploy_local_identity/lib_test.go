// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_local_identity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/creasty/defaults"
	local_identity "github.com/nvidia/dante/src/dante/pkg/dsx/local_identity"
	local_identity_types "github.com/nvidia/dante/src/dante/pkg/dsx/local_identity/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_local_identity/types"
)

const digest = "@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func config(t *testing.T, planPath string) types.Config {
	t.Helper()
	conf := types.Config{
		Address: "192.0.2.10", OpenBaoImage: "quay.io/openbao/openbao:2.4.1" + digest, KeycloakImage: "quay.io/keycloak/keycloak:26.4.2" + digest,
		Namespace: "site-ns", SeedPlanPath: planPath,
		TransitKeys: []local_identity.TransitKey{{Name: "dsx-identity-keys", Type: "rsa-2048"}},
	}
	if err := defaults.Set(&conf); err != nil {
		t.Fatal(err)
	}
	return conf
}

func writePlan(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDryRunPlansEndpointsFromTheSeedPlanWithoutSecrets(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	plan := writePlan(t, `{"secrets":[{"type":"kv-v2","mount":"kv/ngc","path":"dsx/api-key","fields":{"key":"ngc_api_key"}},
{"type":"kv-v1","mount":"services/dsx/clients/carbide-event-bus","path":"client","fields":{"client_secret":"keycloak_client_secret:carbide-event-bus"}}]}`)
	workflow := tasks.WorkflowConfig{}
	workflow.NGC.APIKey = "test-only-runtime-key"
	result, err := Task{conf: config(t, plan), workflowConf: workflow}.Run(tasks.WorkflowResults{})
	if err != nil {
		t.Fatal(err)
	}
	got := result.DeployLocalIdentity
	if got == nil || got.Validation != "dry-run" || got.VaultAddress != "https://192.0.2.10:8200" || got.Realm != "dsx" ||
		len(got.Clients) != 1 || got.Clients[0] != "carbide-event-bus" {
		t.Fatalf("result = %+v", got)
	}
	serialized, _ := json.Marshal(got)
	if strings.Contains(string(serialized), workflow.NGC.APIKey) {
		t.Fatal("the NGC key reached the result")
	}
}

func TestPlanNeedingTheNGCKeyFailsWithoutIt(t *testing.T) {
	plan := writePlan(t, `{"secrets":[{"type":"kv-v2","mount":"kv/ngc","path":"dsx/api-key","fields":{"key":"ngc_api_key"}}]}`)
	_, err := Task{conf: config(t, plan)}.Run(tasks.WorkflowResults{})
	if err == nil || !strings.Contains(err.Error(), "NGC API key") {
		t.Fatalf("err = %v", err)
	}
}

func TestSkipLeavesResultsUnchanged(t *testing.T) {
	skip := true
	conf := config(t, "")
	conf.Skip = &skip
	result, err := Task{conf: conf}.Run(tasks.WorkflowResults{})
	if err != nil || result.DeployLocalIdentity != nil {
		t.Fatalf("result = %+v, err = %v", result.DeployLocalIdentity, err)
	}
}

func TestClusterTrustIsOffWithoutAKubeconfigAndRefusedHalfSet(t *testing.T) {
	conf := config(t, "")
	req, err := Task{conf: conf}.request()
	if err != nil || req.ClusterTrust != nil {
		t.Fatalf("req.ClusterTrust = %+v, err = %v", req.ClusterTrust, err)
	}
	// Any cluster_trust setting without kubeconfig_path is refused, not ignored.
	for name, set := range map[string]func(*types.Config){
		"roles":     func(c *types.Config) { c.ClusterTrust.Roles = []string{"vault-secrets-reader"} },
		"policies":  func(c *types.Config) { c.ClusterTrust.Policies = []string{"site-read"} },
		"audiences": func(c *types.Config) { c.ClusterTrust.Audiences = []string{"site"} },
		"ttl":       func(c *types.Config) { c.ClusterTrust.TTL = "1h" },
		"role_bindings": func(c *types.Config) {
			c.ClusterTrust.RoleBindings = map[string]local_identity_types.RoleBinding{"r": {}}
		},
	} {
		half := config(t, "")
		set(&half)
		if _, err := (Task{conf: half}).request(); err == nil || !strings.Contains(err.Error(), "kubeconfig_path") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	conf.ClusterTrust.Roles = []string{"vault-secrets-reader"}
	conf.ClusterTrust.KubeconfigPath = "/var/lib/dante/site.kubeconfig"
	if req, err := (Task{conf: conf}).request(); err != nil || req.ClusterTrust == nil || req.ClusterTrust.KubeconfigPath != conf.ClusterTrust.KubeconfigPath {
		t.Fatalf("req.ClusterTrust = %+v, err = %v", req.ClusterTrust, err)
	}
}

func TestInitAcceptsValidAndSkippedSettings(t *testing.T) {
	workflow := tasks.WorkflowConfig{}
	workflow.Tasks.DeployLocalIdentity = config(t, "")
	if _, err := InitTask(workflow); err != nil {
		t.Fatal(err)
	}
	skip := true
	workflow.Tasks.DeployLocalIdentity = types.Config{Skip: &skip}
	if _, err := InitTask(workflow); err != nil {
		t.Fatalf("a skipped step was checked: %v", err)
	}
}

func TestSeedClusterSettingsAreCheckedBeforeConnecting(t *testing.T) {
	for name, mutate := range map[string]func(*types.Config){
		"plan and cluster":       func(c *types.Config) { c.SeedCluster, c.SeedPlanPath = "site1", "plan.json" },
		"overrides alone":        func(c *types.Config) { c.SeedOverridesPath = "overrides.yaml" },
		"cluster not a DNS name": func(c *types.Config) { c.SeedCluster = "Site_1" },
		"relative repository":    func(c *types.Config) { c.SeedCluster, c.SiteRepoDir = "site1", "site" },
	} {
		conf := config(t, "")
		mutate(&conf)
		workflow := tasks.WorkflowConfig{}
		workflow.Tasks.DeployLocalIdentity = conf
		if _, err := InitTask(workflow); err == nil {
			t.Errorf("%s: accepted at init", name)
		}
		if _, err := (Task{conf: conf}).Run(tasks.WorkflowResults{}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSeedOverridesFollowTheBuiltInOnes(t *testing.T) {
	conf := config(t, "")
	conf.SeedCluster = "site1"
	conf.SeedOverridesPath = filepath.Join(t.TempDir(), "overrides.yaml")
	if err := os.WriteFile(conf.SeedOverridesPath, []byte("secrets:\n  - {mount: kv/ngc, path: site/api-key, fields: {key: ngc_api_key}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	overrides, err := Task{conf: conf}.seedOverrides()
	if err != nil {
		t.Fatal(err)
	}
	last := overrides.Secrets[len(overrides.Secrets)-1]
	if len(overrides.Secrets) < 2 || last.Mount != "kv/ngc" || last.Path != "site/api-key" {
		t.Fatalf("overrides = %+v", overrides.Secrets)
	}
	if err := os.WriteFile(conf.SeedOverridesPath, []byte("secrets:\n  - {mount: kv/ngc, path: x, fields: {key: tls}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (Task{conf: conf}).seedOverrides(); err == nil {
		t.Fatal("an unsupported value kind was accepted")
	}
}

func TestDryRunWithSeedClusterReadsNoRender(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	conf := config(t, "")
	conf.SeedCluster = "site1"
	result, err := Task{conf: conf}.Run(tasks.WorkflowResults{})
	if err != nil || result.DeployLocalIdentity == nil || result.DeployLocalIdentity.Validation != "dry-run" {
		t.Fatalf("result = %+v, err = %v", result.DeployLocalIdentity, err)
	}
}

func TestInitRefusesAClusterTrustRoleWithoutABinding(t *testing.T) {
	workflow := tasks.WorkflowConfig{}
	conf := config(t, "")
	conf.ClusterTrust.KubeconfigPath, conf.ClusterTrust.ClusterName = "/var/lib/dante/site.kubeconfig", "site"
	conf.ClusterTrust.Roles = []string{"vault-secrets-reader"}
	workflow.Tasks.DeployLocalIdentity = conf
	if _, err := InitTask(workflow); err == nil || !strings.Contains(err.Error(), "role_bindings.vault-secrets-reader") {
		t.Fatalf("err = %v", err)
	}
	conf.ClusterTrust.RoleBindings = map[string]local_identity.RoleBinding{"vault-secrets-reader": {BoundSubject: "system:serviceaccount:site:vault-secrets-reader"}}
	workflow.Tasks.DeployLocalIdentity = conf
	if _, err := InitTask(workflow); err != nil {
		t.Fatal(err)
	}
}
