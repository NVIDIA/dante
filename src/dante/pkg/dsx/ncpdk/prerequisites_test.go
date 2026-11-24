// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ncpdk_types "github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk/types"
	"gopkg.in/yaml.v3"
)

const (
	testNGCKey   = "ngc-key-0123456789abcdefghijklmnopqrstuvwxyz"
	testRepoPass = "repo-token-0123456789"
	stubCRD      = `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: widgets.example.com
`
	stubPolicy = `apiVersion: example.com/v1
kind: Widget
metadata:
  name: site-widget
`
)

func prepared(action string) DeployRequest {
	req := validDeploy(action)
	req.Inventory = &Inventory{Values: map[string]any{"argocd_apps_repo_url": "git://192.0.2.1/site"}, NGCAPIKey: testNGCKey}
	req.ArgocdRepositories = []ArgocdRepository{{Name: "charts", SecretName: "dante-repo-charts", URL: "registry.example.com/charts",
		Type: "helm", EnableOCI: true, Username: "reader", Password: testRepoPass}}
	req.PrerequisiteManifests = []Manifest{{Name: "widget-crd", Content: stubCRD},
		{Name: "site-widget", Content: stubPolicy, AfterCRD: "widgets.example.com"}}
	return req
}

func TestValidatePrerequisitesRejectsUnusableSettings(t *testing.T) {
	for _, action := range []string{ActionPrepare, ActionApply} {
		if err := ValidateDeploy(prepared(action)); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	for name, mutate := range map[string]func(*DeployRequest){
		"sealed value set":     func(r *DeployRequest) { r.Inventory.Values["nvcr_auth_token"] = "x" },
		"bad value name":       func(r *DeployRequest) { r.Inventory.Values["Bad-Name"] = 1 },
		"no dsx env":           func(r *DeployRequest) { r.DSXEnv = "" },
		"multiline key":        func(r *DeployRequest) { r.Inventory.NGCAPIKey = "a\nb" },
		"bad secret name":      func(r *DeployRequest) { r.ArgocdRepositories[0].SecretName = "Bad_Name" },
		"bad repo type":        func(r *DeployRequest) { r.ArgocdRepositories[0].Type = "s3" },
		"registry without oci": func(r *DeployRequest) { r.ArgocdRepositories[0].EnableOCI = false },
		"user without pass":    func(r *DeployRequest) { r.ArgocdRepositories[0].Password = "" },
		"duplicate secret": func(r *DeployRequest) {
			r.ArgocdRepositories = append(r.ArgocdRepositories, r.ArgocdRepositories[0])
		},
		"manifest not yaml":  func(r *DeployRequest) { r.PrerequisiteManifests[0].Content = "a: [" },
		"empty manifest":     func(r *DeployRequest) { r.PrerequisiteManifests[0].Content = " " },
		"bad crd name":       func(r *DeployRequest) { r.PrerequisiteManifests[1].AfterCRD = "widgets" },
		"duplicate manifest": func(r *DeployRequest) { r.PrerequisiteManifests[1].Name = "widget-crd" },
		"relative kubeconfig": func(r *DeployRequest) {
			r.Connectivity.KubeconfigPath = "kubeconfig"
		},
		"crd timeout": func(r *DeployRequest) { r.CRDTimeoutSeconds = -1 },
	} {
		req := prepared(ActionPrepare)
		mutate(&req)
		if err := ValidateDeploy(req); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestDeployPassesPrerequisitesOverStdinOnlyAndKeepsSecretsOutOfTheResult(t *testing.T) {
	remote := &fakeRemote{output: `NCPDK_DEPLOY_RESULT {"action":"prepare","site":"site1"}` + "\n"}
	result, err := Client{remote: remote}.Deploy(context.Background(), prepared(ActionPrepare))
	if err != nil {
		t.Fatal(err)
	}
	env := remote.env[0]
	if env["INVENTORY_GENERATE"] != "true" || env["NGC_API_KEY"] != testNGCKey || env["CRD_TIMEOUT_SECONDS"] != "1800" ||
		!strings.Contains(env["INVENTORY_VALUES_YAML"], "argocd_sso_enabled: false") ||
		!strings.Contains(env["INVENTORY_VALUES_YAML"], "argocd_apps_repo_url: git://192.0.2.1/site") ||
		!strings.Contains(env["REPOSITORIES_JSON"], `"enable_oci":true`) || !strings.Contains(env["MANIFESTS_JSON"], `"after_crd":"widgets.example.com"`) {
		t.Fatalf("env = %v", env)
	}
	if result.Validation != "prepared" {
		t.Fatalf("result = %+v", result)
	}
	for _, text := range []string{result.SpecPath, result.SummaryFile, result.Validation, env["SPEC_YAML"]} {
		if strings.Contains(text, testNGCKey) || strings.Contains(text, testRepoPass) {
			t.Fatal("a secret reached the result or the cluster specification")
		}
	}
	bad := prepared(ActionPrepare)
	bad.ArgocdRepositories[0].Type = "s3"
	if _, err := (Client{remote: &fakeRemote{}}).Deploy(context.Background(), bad); err == nil || strings.Contains(err.Error(), testRepoPass) {
		t.Fatalf("err = %v", err)
	}
}

func TestReadManifestsNamesFilesAndResolvesTheWorkspace(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Site_Issuer Policy.yaml"), []byte(stubPolicy), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadManifests(dir, []ManifestFile{{Path: "Site_Issuer Policy.yaml", AfterCRD: "widgets.example.com"}})
	if err != nil || len(got) != 1 || got[0].Name != "site-issuer-policy" || got[0].Content != stubPolicy {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := ReadManifests(dir, []ManifestFile{{Path: "missing.yaml"}}); err == nil {
		t.Fatal("missing manifest accepted")
	}
}

// deployHarness runs deploy.sh with stubs that model the real tools: kubectl
// keeps objects as files and knows a CRD only once its marker exists,
// ansible-vault seals from standard input, and deployctl apply installs the
// CRD a little after it starts, as an Argo CD application would.
type deployHarness struct {
	dir, bin, state, collections string
	env                          []string
}

func newDeployHarness(t *testing.T) *deployHarness {
	t.Helper()
	for _, tool := range []string{"bash", "python3", "base64"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	h := &deployHarness{dir: t.TempDir()}
	h.bin, h.state, h.collections = filepath.Join(h.dir, "bin"), filepath.Join(h.dir, "state"), filepath.Join(h.dir, "collections")
	for _, d := range []string{h.bin, h.state, filepath.Join(h.collections, ".venv/bin"), filepath.Join(h.collections, "inventory/group_vars/all")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		filepath.Join(h.collections, ".venv/bin/activate"):                "",
		filepath.Join(h.collections, "inventory/hosts.yml"):               "all: {}\n",
		filepath.Join(h.collections, "inventory/group_vars/all/main.yml"): "a: 1\n",
	}
	for p, content := range files {
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stubs := map[string]string{
		"kubectl": `#!/usr/bin/env bash
state=$STUB_STATE
args=(); for a in "$@"; do case $a in --kubeconfig=*|--request-timeout=*) ;; *) args+=("$a") ;; esac; done
set -- "${args[@]}"; [ "$1" = --kubeconfig ] && shift 2; [ "${1#--request-timeout}" != "$1" ] && shift
echo "$*" >> "$state/kubectl.log"
case "$1 $2" in
  "get namespace") [ -e "$state/ns-$3" ] ;;
  "create namespace") touch "$state/ns-$3" ;;
  "get crd") [ -e "$state/crd-$3" ] ;;
  "apply -f")
    if [ "$3" = - ]; then cat > "$state/applied-stdin.yaml"; exit 0; fi
    if grep -q 'kind: Widget' "$3" && [ ! -e "$state/crd-widgets.example.com" ]; then echo "no matches for kind Widget" >&2; exit 1; fi
    if grep -q 'kind: Widget' "$3" && [ -e "$state/webhook-down" ]; then rm "$state/webhook-down"; echo "webhook: context deadline exceeded" >&2; exit 1; fi
    cp "$3" "$state/applied-$(basename "$3")" ;;
  *) ;;
esac
`,
		"ansible-vault": `#!/usr/bin/env bash
name=""; while [ $# -gt 0 ]; do case $1 in --stdin-name) name=$2; shift ;; esac; shift; done
echo "Reading plaintext input from stdin." >&2
v=$(cat); echo "$v" > "$STUB_STATE/sealed-$name"
printf '%s: !vault |\n  $ANSIBLE_VAULT;1.1;AES256\n  %s\n' "$name" "$(printf %s "$v" | sha256sum | cut -c1-16)"
`,
		"deployctl": `#!/usr/bin/env bash
echo "deployctl $*" >> "$STUB_STATE/deployctl.log"
case $1 in
  check) s=""; while [ $# -gt 0 ]; do [ "$1" = --summary-file ] && s=$2; shift; done
    printf '{"components":[{"name":"argocd","status":"success"},{"name":"siteHealth","status":"skipped","reason":"Disabled in Cluster"}]}' > "$s" ;;
  apply) [ -e "$STUB_STATE/never-crd" ] || { sleep 2; touch "$STUB_STATE/crd-widgets.example.com"; }; sleep 1 ;;
esac
`,
		"sleep": `#!/usr/bin/env bash
exec /bin/sleep 0.05
`,
	}
	for name, content := range stubs {
		if err := os.WriteFile(filepath.Join(h.bin, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// deployctl apply really waits: give it the real sleep.
	deployctl, _ := os.ReadFile(filepath.Join(h.bin, "deployctl"))
	if err := os.WriteFile(filepath.Join(h.bin, "deployctl"), []byte(strings.ReplaceAll(string(deployctl), "sleep ", "/bin/sleep 0.")), 0o755); err != nil {
		t.Fatal(err)
	}
	inv := filepath.Join(h.dir, "site-config/inventory")
	h.env = append(os.Environ(), "PATH="+h.bin+":"+os.Getenv("PATH"), "STUB_STATE="+h.state,
		"COLLECTIONS_DIR="+h.collections, "DEPLOYCTL="+filepath.Join(h.bin, "deployctl"),
		"SPEC_PATH="+filepath.Join(h.dir, "site-config/configs/site1/cluster-spec.yaml"), "SPEC_YAML=kind: Cluster",
		"SITE=site1", "DSX_ENV=lab", "SUMMARY_FILE="+filepath.Join(h.dir, "site-config/summaries/site1.json"),
		"INVENTORY_ROOT="+inv, "VAULT_PASSWORD_FILE="+filepath.Join(h.dir, "site-config/.vault-password"),
		"KUBECONFIG_PATH="+filepath.Join(h.dir, "kubeconfig"), "CONNECTIVITY_MODE=direct",
		"INVENTORY_GENERATE=true", "INVENTORY_VALUES_YAML=argocd_sso_enabled: false", "NGC_API_KEY="+testNGCKey,
		`REPOSITORIES_JSON=[{"name":"charts","secret_name":"dante-repo-charts","url":"registry.example.com/charts","type":"helm","enable_oci":true,"username":"reader","password":"`+testRepoPass+`"}]`,
		`MANIFESTS_JSON=[{"name":"widget-crd","content":"kind: CustomResourceDefinition\n"},{"name":"site-widget","content":"kind: Widget\n","after_crd":"widgets.example.com"}]`,
		"CRD_TIMEOUT_SECONDS=20")
	return h
}

func (h *deployHarness) run(t *testing.T, action string, extra ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("bash", "-c", deployScript)
	cmd.Env = append(append(h.env, "ACTION="+action), extra...)
	done := make(chan struct{})
	var out []byte
	var err error
	go func() { out, err = cmd.CombinedOutput(); close(done) }()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("deploy.sh %s hung", action)
	}
	return string(out), err
}

func TestDeployScriptPrepareGeneratesTheInventoryAndPrerequisitesIdempotently(t *testing.T) {
	h := newDeployHarness(t)
	out, err := h.run(t, ActionPrepare)
	if err != nil {
		t.Fatalf("prepare: %v\n%s", err, out)
	}
	inv := filepath.Join(h.dir, "site-config/inventory")
	vars, _ := os.ReadFile(filepath.Join(inv, "group_vars/lab/vars.yml"))
	site, _ := os.ReadFile(filepath.Join(inv, "group_vars/site1/main.yml"))
	sealed, _ := os.ReadFile(filepath.Join(h.state, "sealed-nvcr_auth_token"))
	if !strings.Contains(string(vars), "argocd_sso_enabled: false") || !strings.Contains(string(vars), "nvcr_auth_token: !vault") ||
		!strings.Contains(string(vars), "argocd_oidc_client_secret: !vault") || strings.Contains(string(vars), testNGCKey) ||
		string(site) != "---\nconnectivity_mode: direct\n" {
		t.Fatalf("vars.yml:\n%s\nsite main.yml:\n%s", vars, site)
	}
	if _, err := os.Stat(filepath.Join(inv, "hosts.yml")); err != nil {
		t.Fatal(err)
	}
	if want := "JG9hdXRodG9rZW46" + ""; !strings.HasPrefix(string(sealed), want) { // base64 of "$oauthtoken:"
		t.Fatalf("sealed NGC token = %q", sealed)
	}
	secret, _ := os.ReadFile(filepath.Join(h.state, "applied-stdin.yaml"))
	if !strings.Contains(string(secret), `"argocd.argoproj.io/secret-type": "repository"`) || !strings.Contains(string(secret), `"dante.nvidia.com/ncpdk-site": "site1"`) ||
		!strings.Contains(string(secret), `"enableOCI": "true"`) {
		t.Fatalf("repository secret:\n%s", secret)
	}
	if strings.Contains(out, testNGCKey) || strings.Contains(out, testRepoPass) {
		t.Fatalf("a secret reached the output:\n%s", out)
	}
	// The CRD does not exist yet: prepare defers the dependent manifest instead of waiting for it.
	if !strings.Contains(out, "prerequisite widget-crd applied") || !strings.Contains(out, "site-widget waits for CRD widgets.example.com") {
		t.Fatalf("output:\n%s", out)
	}
	password, _ := os.ReadFile(filepath.Join(h.dir, "site-config/.vault-password"))
	oidc, _ := os.ReadFile(filepath.Join(h.state, "sealed-argocd_oidc_client_secret"))
	if out, err := h.run(t, ActionPrepare); err != nil {
		t.Fatalf("second prepare: %v\n%s", err, out)
	}
	password2, _ := os.ReadFile(filepath.Join(h.dir, "site-config/.vault-password"))
	oidc2, _ := os.ReadFile(filepath.Join(h.state, "sealed-argocd_oidc_client_secret"))
	if len(password) < 32 || string(password) != string(password2) || string(oidc) != string(oidc2) {
		t.Fatal("a rerun changed the vault password or the Argo CD client secret")
	}
	if info, err := os.Stat(filepath.Join(h.dir, "site-config/.vault-password")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("vault password mode: %v %v", info.Mode(), err)
	}
}

func TestDeployScriptApplyAppliesLateManifestsOnceTheirCRDExists(t *testing.T) {
	h := newDeployHarness(t)
	// The first apply after the CRD appears meets a webhook that is not ready yet.
	if err := os.WriteFile(filepath.Join(h.state, "webhook-down"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := h.run(t, ActionApply)
	if err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(h.state, "applied-01-site-widget.yaml")); err != nil {
		t.Fatalf("the late manifest was not applied:\n%s", out)
	}
	log, _ := os.ReadFile(filepath.Join(h.state, "deployctl.log"))
	if !strings.Contains(string(log), "deployctl validate") || !strings.Contains(string(log), "deployctl apply -f") {
		t.Fatalf("deployctl.log:\n%s", log)
	}
}

func TestDeployScriptApplyFailsWhenALateManifestNeverApplies(t *testing.T) {
	h := newDeployHarness(t)
	if err := os.WriteFile(filepath.Join(h.state, "never-crd"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := h.run(t, ActionApply, "CRD_TIMEOUT_SECONDS=1")
	if err == nil || !strings.Contains(out, "a prerequisite manifest was not applied") || !strings.Contains(out, "CRD widgets.example.com did not appear") {
		t.Fatalf("err = %v\n%s", err, out)
	}
}

func TestDeployScriptWithoutPrerequisitesRunsDeployctlOnly(t *testing.T) {
	h := newDeployHarness(t)
	out, err := h.run(t, ActionCheck, "INVENTORY_GENERATE=false", "REPOSITORIES_JSON=[]", "MANIFESTS_JSON=[]")
	if err == nil {
		t.Fatalf("check without an inventory passed:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(h.state, "kubectl.log")); err == nil {
		t.Fatal("check touched the cluster with kubectl")
	}
}

func TestDeployScriptCheckReportsSkippedComponentsAsNotValidated(t *testing.T) {
	h := newDeployHarness(t)
	out, err := h.run(t, ActionCheck, "REPOSITORIES_JSON=[]", "MANIFESTS_JSON=[]")
	if err != nil {
		t.Fatalf("check: %v\n%s", err, out)
	}
	var result DeployResult
	if err := decodeMarker([]byte(out), "NCPDK_DEPLOY_RESULT ", &result); err != nil {
		t.Fatal(err)
	}
	if strings.Join(result.Succeeded, ",") != "argocd" || strings.Join(result.NotValidated, ",") != "siteHealth: Disabled in Cluster" {
		t.Fatalf("result = %+v", result)
	}
}

func TestSecretStoreCAManifestLabelsTheSecretInEachNamespace(t *testing.T) {
	m := SecretStoreCAManifest("site1", ncpdk_types.SecretStoreCA{Secret: SecretStoreCASecret, Namespaces: []string{"vso", "dsx-identity"}, PEM: "PEM"})
	if err := validatePrerequisites(DeployRequest{PrerequisiteManifests: []Manifest{m}, Connectivity: Connectivity{KubeconfigPath: "/k/config"}}); err != nil {
		t.Fatal(err)
	}
	decoder := yaml.NewDecoder(strings.NewReader(m.Content))
	var kinds []string
	for {
		var doc struct {
			Kind     string
			Metadata struct {
				Name, Namespace string
				Labels          map[string]string
			}
			StringData map[string]string `yaml:"stringData"`
		}
		if decoder.Decode(&doc) != nil {
			break
		}
		kinds = append(kinds, doc.Kind+"/"+doc.Metadata.Namespace+"/"+doc.Metadata.Name)
		if doc.Kind == "Secret" && (doc.StringData["ca.crt"] != "PEM" || doc.Metadata.Labels["dante.nvidia.com/ncpdk-site"] != "site1" || doc.Metadata.Labels["app.kubernetes.io/managed-by"] != "dante") {
			t.Fatalf("secret = %+v", doc)
		}
	}
	if m.Name != SecretStoreCASecret || m.AfterCRD != "" || strings.Join(kinds, " ") != "Namespace//vso Secret/vso/dante-secret-store-ca Namespace//dsx-identity Secret/dsx-identity/dante-secret-store-ca" {
		t.Fatalf("manifest %s: %v", m.Name, kinds)
	}
}
