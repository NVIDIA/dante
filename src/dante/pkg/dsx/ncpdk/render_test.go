// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"archive/tar"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const testImage = "registry.example.com/dsx/materializer:1.1.0@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func validRender() RenderRequest {
	return RenderRequest{
		SiteRepoDir: "/var/lib/dante/site", ClusterName: "site1", ClusterRole: "common-services",
		MaterializerImage: testImage, DSXRepo: "https://git.example.com/site.git", DSXRepoPath: "materialized_files", DSXRepoRef: "main",
		ImageRepo: "registry.example.com/dsx/images", VaultAddress: "https://192.0.2.10:8200", VaultNamespace: "dsx",
		OAuth: OAuth{IssuerURL: "https://192.0.2.10:8543/realms/dsx", JWKSURL: "http://192.0.2.10:8580/realms/dsx/protocol/openid-connect/certs",
			TokenURL: "https://192.0.2.10:8543/realms/dsx/protocol/openid-connect/token", Audience: "dsx"},
		SiteBootstrap: &SiteBootstrapKeycloak{URL: "http://192.0.2.10:8580", Realm: "dsx", ClientID: "nico-rest-site"},
		Apps:          map[string]any{"dsxSbomLegacy": map[string]any{"enabled": false}},
		Overrides:     map[string]any{"nicoRestSiteAgentBootstrap": map[string]any{"image": "x"}},
		Spec:          map[string]any{"vault": "ignored", "extra": "kept"},
		Commit:        true,
	}
}

func TestMaterializeSpecCarriesTheSiteIdentityAndWinsOverExtras(t *testing.T) {
	data, err := MaterializeSpec(validRender())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		APIVersion string `yaml:"apiVersion"`
		Metadata   struct{ Name string }
		Spec       map[string]any
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	spec := doc.Spec
	vault := spec["vault"].(map[string]any)
	oauth := spec["authServices"].(map[string]any)["oauth"].(map[string]any)
	bootstrap := spec["overrides"].(map[string]any)["nicoRestSiteAgentBootstrap"].(map[string]any)
	if doc.APIVersion != "deployctl.nvidia.com/v1" || doc.Metadata.Name != "site1" || spec["blueprint"] != "oci://"+testImage ||
		vault["address"] != "https://192.0.2.10:8200" || vault["namespace"] != "dsx" || oauth["audience"] != "dsx" ||
		spec["extra"] != "kept" || bootstrap["image"] != "x" || bootstrap["keycloak"].(map[string]any)["clientId"] != "nico-rest-site" ||
		bootstrap["ssa"].(map[string]any)["enabled"] != false {
		t.Fatalf("spec:\n%s", data)
	}
}

func TestValidateRenderRejectsUnusableInputs(t *testing.T) {
	if err := ValidateRender(validRender()); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*RenderRequest){
		"moving image":   func(r *RenderRequest) { r.MaterializerImage = "registry.example.com/dsx/materializer:latest" },
		"no vault":       func(r *RenderRequest) { r.VaultAddress = "" },
		"no image repo":  func(r *RenderRequest) { r.ImageRepo = "" },
		"bad cluster":    func(r *RenderRequest) { r.ClusterName = "Site_1" },
		"escaping path":  func(r *RenderRequest) { r.DSXRepoPath = "../x" },
		"option as repo": func(r *RenderRequest) { r.DSXRepo = "--upload-pack=x" },
		"repo no host":   func(r *RenderRequest) { r.DSXRepo = "git:///site" },
		"partial oauth":  func(r *RenderRequest) { r.OAuth.TokenURL = "" },
		"no audience":    func(r *RenderRequest) { r.OAuth.Audience = "" },
		"half bootstrap": func(r *RenderRequest) { r.SiteBootstrap.ClientID = "" },
	} {
		req := validRender()
		mutate(&req)
		if err := ValidateRender(req); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestValidateRenderAcceptsHostServedSiteRepositories(t *testing.T) {
	for _, repository := range []string{"git://192.0.2.10/site", "http://192.0.2.10:8080/site.git", "ssh://git@git.example.com/site.git", "git@git.example.com:site.git"} {
		req := validRender()
		req.DSXRepo = repository
		if err := ValidateRender(req); err != nil {
			t.Errorf("%s: %v", repository, err)
		}
	}
}

func TestRenderPassesTheSpecAndReadsTheResult(t *testing.T) {
	remote := &fakeRemote{output: `NCPDK_RENDER_RESULT {"site_repo_dir":"/var/lib/dante/site","commit":"abc","changed":true,"apps":42,"warnings":1}` + "\n"}
	result, err := Client{remote: remote}.Render(context.Background(), validRender())
	if err != nil {
		t.Fatal(err)
	}
	env := remote.env[0]
	if env["SPEC_PATH"] != "clusters/site1/materialize.cluster-spec.yaml" || !strings.Contains(env["SPEC_YAML"], "clusterRole: common-services") || env["COMMIT"] != "true" {
		t.Fatalf("env = %v", env)
	}
	if !strings.Contains(remote.scripts[0], "<no value>") || !strings.Contains(remote.scripts[0], `-u "$(id -u):$(id -g)"`) {
		t.Fatal("the render script does not check unresolved keys or run as the SSH user")
	}
	if result.Validation != "rendered" || result.Apps != 42 || result.Warnings != 1 || !result.Changed {
		t.Fatalf("result = %+v", result)
	}
}

func TestRenderDryRunPlansPaths(t *testing.T) {
	result, err := Client{DryRun: true}.Render(context.Background(), validRender())
	if err != nil {
		t.Fatal(err)
	}
	if result.Validation != "dry-run" || result.OutputDir != "/var/lib/dante/site/materialized_files/site1" {
		t.Fatalf("result = %+v", result)
	}
}

// TestRenderScriptCommitsTheRenderAsWritten runs render.sh against a stub docker that writes a render. The
// commit holds the materializer's output unchanged: images and charts stay where the SBOM puts them.
func TestRenderScriptCommitsTheRenderAsWritten(t *testing.T) {
	for _, tool := range []string{"bash", "git", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	stub := `#!/usr/bin/env bash
case $1 in
  info|image) exit 0 ;;
  run) work=$(printf '%s\n' "$@" | sed -n 's#^\(.*\):/work$#\1#p'); out=$work/materialized_files/site1
    mkdir -p "$out/apps" "$out/assets"
    printf 'repoURL: https://helm.example.com/org/team/\nimage: nvcr.io/org/team/core:v1\n' >"$out/apps/app-core.yaml"
    printf 'repository: nvcr.io/org/team/flow\nother: nvcr.io/org/other/x\n' >"$out/assets/values.yaml"
    printf '{"apps":[{"name":"core"}]}' >"$out/apps.json" ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "site")
	cmd := exec.Command("bash", "-c", renderScript)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "PATH="+bin+":"+os.Getenv("PATH"), "SITE_REPO_DIR="+repo, "CLUSTER_NAME=site1",
		"SPEC_PATH=clusters/site1/materialize.cluster-spec.yaml", "SPEC_YAML=kind: Cluster", "COMMIT=true",
		"MATERIALIZER_IMAGE=registry.example.com/m@sha256:"+strings.Repeat("a", 64))
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("render.sh: %v\n%s", err, output)
	}
	var result RenderResult
	if err := decodeMarker(output, "NCPDK_RENDER_RESULT ", &result); err != nil {
		t.Fatal(err)
	}
	app, _ := os.ReadFile(filepath.Join(repo, "materialized_files/site1/apps/app-core.yaml"))
	values, _ := os.ReadFile(filepath.Join(repo, "materialized_files/site1/assets/values.yaml"))
	if !result.Changed || result.Apps != 1 ||
		string(app) != "repoURL: https://helm.example.com/org/team/\nimage: nvcr.io/org/team/core:v1\n" ||
		string(values) != "repository: nvcr.io/org/team/flow\nother: nvcr.io/org/other/x\n" {
		t.Fatalf("result = %+v\napp:\n%s\nvalues:\n%s\noutput:\n%s", result, app, values, output)
	}
	show, err := exec.Command("git", "-C", repo, "-c", "core.hooksPath=/dev/null", "show", "HEAD:materialized_files/site1/apps/app-core.yaml").Output()
	if err != nil || string(show) != string(app) {
		t.Fatalf("committed render: %s %v", show, err)
	}
}

// Without a pinned image, the render runs the image install-ncpdk-tools built: render.sh loads its archive
// once and fails closed when the archive is missing or holds another image.
func TestRenderLoadsTheMaterializerArchiveOnce(t *testing.T) {
	req := validRender()
	req.MaterializerImage, req.MaterializerArchive = "dante-ncpdk-materializer:abc", "/var/lib/dante/ncpdk/catalog/m.tar"
	if err := ValidateRender(req); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*RenderRequest){
		"relative archive": func(r *RenderRequest) { r.MaterializerArchive = "m.tar" },
		"untagged image":   func(r *RenderRequest) { r.MaterializerImage = "dante-ncpdk-materializer" },
		"no archive":       func(r *RenderRequest) { r.MaterializerArchive = "" },
	} {
		bad := req
		mutate(&bad)
		if err := ValidateRender(bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	remote := &fakeRemote{output: "NCPDK_RENDER_RESULT {}\n"}
	if _, err := (Client{remote: remote}).Render(context.Background(), req); err != nil || remote.env[0]["MATERIALIZER_ARCHIVE"] != req.MaterializerArchive {
		t.Fatalf("env = %v, err = %v", remote.env, err)
	}
	for _, tool := range []string{"bash", "git", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	// The stub docker keeps "<tag> <id>" lines: load reads them from the archive's manifest, and
	// image inspect -f {{.Id}} answers from them.
	stub := `#!/usr/bin/env bash
state=` + dir + `/loaded
echo "docker $*" >>` + dir + `/calls
case $1 in
  info) exit 0 ;;
  image) [ -e "$state" ] && awk -v t="$5" '$1 == t {print $2; f=1} END {exit !f}' "$state" ;;
  load) python3 -c 'import io, json, os, sys, tarfile
with tarfile.open(fileobj=io.BytesIO(sys.stdin.buffer.read())) as a:
    m = json.load(a.extractfile("manifest.json"))[0]
    a.getmember(m["Config"])
print(m["RepoTags"][0], "sha256:" + os.path.basename(m["Config"]).removesuffix(".json"))' >"$state" ;;
  pull) exit 1 ;;
  run) work=$(printf '%s\n' "$@" | sed -n 's#^\(.*\):/work$#\1#p'); out=$work/materialized_files/site1
    mkdir -p "$out/apps"; printf 'kind: Application\n' >"$out/apps/a.yaml"; printf '{"apps":[]}' >"$out/apps.json" ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "m.tar")
	run := func(image string) (string, error) {
		cmd := exec.Command("bash", "-c", renderScript)
		cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "SITE_REPO_DIR="+filepath.Join(dir, "site"), "CLUSTER_NAME=site1",
			"SPEC_PATH=clusters/site1/materialize.cluster-spec.yaml", "SPEC_YAML=kind: Cluster", "COMMIT=false",
			"MATERIALIZER_IMAGE="+image, "MATERIALIZER_ARCHIVE="+archive)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := run("dante-ncpdk-materializer:abc"); err == nil || !strings.Contains(out, "archive") {
		t.Fatalf("a missing archive: %v\n%s", err, out)
	}
	id := strings.Repeat("a", 64)
	// The classic docker save layout names the config <id>.json; the OCI layout names it blobs/sha256/<id>.
	writeImageArchive(t, archive, "dante-ncpdk-materializer:abc", id+".json")
	if out, err := run("dante-ncpdk-materializer:other"); err == nil || !strings.Contains(out, "does not hold") {
		t.Fatalf("an archive with another image: %v\n%s", err, out)
	}
	// A fresh Docker: the first render loads the archive, the second finds the image.
	if err := os.Remove(filepath.Join(dir, "loaded")); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if out, err := run("dante-ncpdk-materializer:abc"); err != nil {
			t.Fatalf("render %d: %v\n%s", i, err, out)
		}
	}
	// The tag names another image now: the render loads the archive again.
	if err := os.WriteFile(filepath.Join(dir, "loaded"), []byte("dante-ncpdk-materializer:abc sha256:"+strings.Repeat("b", 64)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run("dante-ncpdk-materializer:abc"); err != nil {
		t.Fatalf("render with a changed tag: %v\n%s", err, out)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	if strings.Count(string(calls), "docker load") != 3 || strings.Contains(string(calls), "docker pull") {
		t.Fatalf("calls:\n%s", calls)
	}
}

// writeImageArchive writes a docker save archive whose manifest names tag and the image config id.
func writeImageArchive(t *testing.T, path, tag, id string) {
	t.Helper()
	config := "blobs/sha256/" + id
	if strings.HasSuffix(id, ".json") {
		config = id
	}
	manifest, _ := json.Marshal([]map[string]any{{"Config": config, "RepoTags": []string{tag}}})
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := tar.NewWriter(f)
	if err := w.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o644, Size: int64(len(manifest)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(manifest); err != nil {
		t.Fatal(err)
	}
	// The image config the manifest names: docker load needs it.
	imageConfig := []byte(`{"architecture":"arm64","os":"linux","rootfs":{"type":"layers","diff_ids":[]}}`)
	if err := w.WriteHeader(&tar.Header{Name: config, Mode: 0o644, Size: int64(len(imageConfig)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(imageConfig); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// With the preflight on, the task renders without a commit and commits only
// after the preflight passes: render.sh leaves HEAD alone, commit_render.sh
// commits once and a second run finds nothing to commit.
func TestRenderWithoutACommitThenCommitRender(t *testing.T) {
	for _, tool := range []string{"bash", "git", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	stub := "#!/usr/bin/env bash\ncase $1 in\n  info|image) exit 0 ;;\n  run) work=$(printf '%s\\n' \"$@\" | sed -n 's#^\\(.*\\):/work$#\\1#p'); out=$work/materialized_files/site1\n    mkdir -p \"$out/apps\"; printf 'kind: Application\\n' >\"$out/apps/a.yaml\"; printf '{\"apps\":[]}' >\"$out/apps.json\" ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "site")
	// The host's Git configuration (commit signing, for example) stays out of the test.
	env := append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "PATH="+bin+":"+os.Getenv("PATH"), "SITE_REPO_DIR="+repo, "CLUSTER_NAME=site1",
		"SPEC_PATH=clusters/site1/materialize.cluster-spec.yaml", "SPEC_YAML=kind: Cluster",
		"MATERIALIZER_IMAGE=registry.example.com/m@sha256:"+strings.Repeat("a", 64))
	run := func(script string, extra ...string) string {
		t.Helper()
		cmd := exec.Command("bash", "-c", script)
		cmd.Env = append(append([]string{}, env...), extra...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return string(out)
	}
	run(renderScript, "COMMIT=false")
	if err := exec.Command("git", "-C", repo, "rev-parse", "--verify", "HEAD").Run(); err == nil {
		t.Fatal("a render without a commit made one")
	}
	for i, want := range []bool{true, false} {
		var committed struct {
			Commit  string `json:"commit"`
			Changed bool   `json:"changed"`
		}
		if err := decodeMarker([]byte(run(commitRenderScript)), "NCPDK_COMMIT_RESULT ", &committed); err != nil || committed.Changed != want || len(committed.Commit) != 40 {
			t.Fatalf("commit %d: %+v %v", i, committed, err)
		}
	}
}

const testCA = "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"

func TestSecretStoreCAReachesTheClientsThatAreNotSet(t *testing.T) {
	req := validRender()
	req.SecretStoreCA = testCA
	req.Apps["vaultSecretsOperator"] = map[string]any{"namespace": "vso"}
	vso := map[string]any{"defaultVaultConnection": map[string]any{"address": "kept"}}
	req.Overrides["vaultSecretsOperator"] = vso
	req.Overrides["eventBusResources"] = map[string]any{"vault": map[string]any{"caBundle": "mine"}}
	data, err := MaterializeSpec(req)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Spec struct{ Overrides map[string]any }
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	connection := doc.Spec.Overrides["vaultSecretsOperator"].(map[string]any)["defaultVaultConnection"].(map[string]any)
	caCert := doc.Spec.Overrides["dsxIdentity"].(map[string]any)["spire"].(map[string]any)["spire-server"].(map[string]any)["upstreamAuthority"].(map[string]any)["vault"].(map[string]any)["caCert"].(map[string]any)
	bundle := doc.Spec.Overrides["eventBusResources"].(map[string]any)["vault"].(map[string]any)["caBundle"]
	if connection["caCertSecret"] != SecretStoreCASecret || connection["address"] != "kept" || caCert["type"] != "Secret" ||
		caCert["name"] != SecretStoreCASecret || bundle != "mine" || len(vso["defaultVaultConnection"].(map[string]any)) != 1 {
		t.Fatalf("overrides:\n%s", data)
	}
	delete(req.Overrides, "eventBusResources")
	data, _ = MaterializeSpec(req)
	if !strings.Contains(string(data), "caBundle: LS0tLS1CRUdJTiBDRVJUSUZJQ0FURS0tLS0tCkFBQUEKLS0tLS1FTkQgQ0VSVElGSUNBVEUtLS0tLQo=") {
		t.Fatalf("the event bus issuer has no base64 CA:\n%s", data)
	}
	result, err := Client{remote: &fakeRemote{output: "NCPDK_RENDER_RESULT {}\n"}}.Render(context.Background(), req)
	if err != nil || result.SecretStoreCA == nil || strings.Join(result.SecretStoreCA.Namespaces, ",") != "vso,dsx-identity" || result.SecretStoreCA.PEM != testCA {
		t.Fatalf("result = %+v, err = %v", result.SecretStoreCA, err)
	}
	req.Overrides["dsxIdentity"] = map[string]any{"spire": map[string]any{"spire-server": map[string]any{"upstreamAuthority": map[string]any{"vault": map[string]any{"caCert": map[string]any{"name": "own"}}}}}}
	if result, _ := (Client{remote: &fakeRemote{output: "NCPDK_RENDER_RESULT {}\n"}}).Render(context.Background(), req); strings.Join(result.SecretStoreCA.Namespaces, ",") != "vso" {
		t.Fatalf("a configured SPIRE CA still needs the Secret: %+v", result.SecretStoreCA)
	}
	req.SecretStoreCA = ""
	if data, _ := MaterializeSpec(req); strings.Contains(string(data), SecretStoreCASecret) {
		t.Fatalf("no CA, but the overrides name the Secret:\n%s", data)
	}
}

func TestReadCAAcceptsOnlyAPEMCertificate(t *testing.T) {
	remote := &fakeRemote{output: testCA}
	if pem, err := (Client{remote: remote}).ReadCA(context.Background(), "/var/lib/dante/local-identity/pki/ca.pem"); err != nil || pem != testCA ||
		remote.env[0]["CA_FILE"] != "/var/lib/dante/local-identity/pki/ca.pem" {
		t.Fatalf("pem = %q, err = %v", pem, err)
	}
	if _, err := (Client{remote: &fakeRemote{output: "not a certificate"}}).ReadCA(context.Background(), "/x/ca.pem"); err == nil {
		t.Fatal("a file that is not a PEM certificate was accepted")
	}
	if pem, err := (Client{DryRun: true}).ReadCA(context.Background(), "/x/ca.pem"); err != nil || pem != "" {
		t.Fatalf("dry-run: pem = %q, err = %v", pem, err)
	}
}
