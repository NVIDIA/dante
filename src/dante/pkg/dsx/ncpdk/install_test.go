// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testCommit = "0123456789abcdef0123456789abcdef01234567"
	testSum    = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

func validInstall() InstallRequest {
	return InstallRequest{
		Dir: "/var/lib/dante/ncpdk", NCPDKRepository: "https://git.example.com/ncpdk.git", NCPDKRef: testCommit,
		CollectionsRelease: DefaultCollectionsRelease, CollectionsCommit: DefaultCollectionsCommit,
		DeployctlRepository: "https://git.example.com/deployctl.git", DeployctlVersion: "v1.11.0",
		PythonVersion: DefaultPythonVersion,
	}
}

type fakeRemote struct {
	scripts []string
	env     []map[string]string
	output  string
	err     error
}

func (f *fakeRemote) Run(_ context.Context, script string, env map[string]string) ([]byte, error) {
	f.scripts, f.env = append(f.scripts, script), append(f.env, env)
	return []byte(f.output), f.err
}

func TestValidateInstallRequiresPinnedInputs(t *testing.T) {
	if err := ValidateInstall(validInstall()); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*InstallRequest){
		"relative dir":      func(r *InstallRequest) { r.Dir = "ncpdk" },
		"branch ref":        func(r *InstallRequest) { r.NCPDKRef = "main" },
		"no deployctl":      func(r *InstallRequest) { r.DeployctlVersion = "" },
		"option deployctl":  func(r *InstallRequest) { r.DeployctlVersion = "--upload-pack=x" },
		"bad release":       func(r *InstallRequest) { r.CollectionsRelease = "latest" },
		"short commit":      func(r *InstallRequest) { r.CollectionsCommit = "081d76d1" },
		"option repository": func(r *InstallRequest) { r.NCPDKRepository = "--upload-pack=touch" },
		"plain http mirror": func(r *InstallRequest) { r.GoProxy = "file:///tmp" },
		"no python":         func(r *InstallRequest) { r.PythonVersion = "" },
		"python option":     func(r *InstallRequest) { r.PythonVersion = "3.12 --upgrade" },
		"token over ssh":    func(r *InstallRequest) { r.NCPDKRepository = "git@git.example.com:ncpdk.git"; r.NCPDKGitToken = "x" },
		"tool no checksum":  func(r *InstallRequest) { r.HostTools = []HostTool{{Name: "uv", URL: "https://example.com/uv"}} },
		"tool http": func(r *InstallRequest) {
			r.HostTools = []HostTool{{Name: "uv", URL: "http://example.com/uv", SHA256: testSum}}
		},
		"tool bad name": func(r *InstallRequest) {
			r.HostTools = []HostTool{{Name: "../uv", URL: "https://example.com/uv", SHA256: testSum}}
		},
		"tool twice": func(r *InstallRequest) {
			r.HostTools = []HostTool{{Name: "uv", URL: "https://example.com/uv", SHA256: testSum}, {Name: "uv", URL: "https://example.com/uv", SHA256: testSum}}
		},
		"tool escape": func(r *InstallRequest) {
			r.HostTools = []HostTool{{Name: "go", URL: "https://example.com/go.tgz", SHA256: testSum, Archive: "tree", Member: "../go"}}
		},
		"tool no member": func(r *InstallRequest) {
			r.HostTools = []HostTool{{Name: "helm", URL: "https://example.com/h.tgz", SHA256: testSum, Archive: "tar"}}
		},
		"tool member no tar": func(r *InstallRequest) {
			r.HostTools = []HostTool{{Name: "uv", URL: "https://example.com/uv", SHA256: testSum, Member: "uv"}}
		},
		"tool archive kind": func(r *InstallRequest) {
			r.HostTools = []HostTool{{Name: "uv", URL: "https://example.com/uv.zip", SHA256: testSum, Archive: "zip", Member: "uv"}}
		},
	} {
		req := validInstall()
		mutate(&req)
		if err := ValidateInstall(req); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestInstallDryRunPlansPathsWithoutRemoteAccess(t *testing.T) {
	result, err := Client{DryRun: true}.Install(context.Background(), validInstall())
	if err != nil {
		t.Fatal(err)
	}
	if result.Validation != "dry-run" || result.CollectionSource != "/var/lib/dante/ncpdk/ncpdk/dsx-ansible-collections/nvidia/dsx" ||
		result.DeployctlPath != "/var/lib/dante/ncpdk/deployctl/bin/deployctl" ||
		!strings.HasSuffix(result.Blueprint, "/deployctl/cluster-bootstrap/blueprint-oss-common-service.yaml") {
		t.Fatalf("result = %+v", result)
	}
}

func TestInstallPassesPinsToTheScriptAndReadsItsResult(t *testing.T) {
	remote := &fakeRemote{output: "ncpdk-install: building\nNCPDK_INSTALL_RESULT {\"ncpdk_commit\":\"" + testCommit + "\",\"collections_release\":\"3.1.3\",\"deployctl_version\":\"deployctl version v1.11.0\"}\n"}
	req := validInstall()
	req.GoProxy = "https://proxy.example.com/go"
	result, err := Client{remote: remote}.Install(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	env := remote.env[0]
	if env["COLLECTIONS_COMMIT"] != DefaultCollectionsCommit || env["NCPDK_REF"] != testCommit || env["DEPLOYCTL_VERSION"] != "v1.11.0" || env["GOPROXY_URL"] != req.GoProxy || env["PYTHON_VERSION"] != "3.12" {
		t.Fatalf("env = %v", env)
	}
	if !strings.Contains(remote.scripts[0], `uv sync -q --group dev --python "$PYTHON_VERSION"`) {
		t.Fatal("the install script does not pin the collection environment's Python")
	}
	if !strings.Contains(remote.scripts[0], "imports.yaml") || !strings.Contains(remote.scripts[0], "make build") {
		t.Fatal("the install script does not verify imports.yaml and build deployctl")
	}
	// NCPDK's import can leave out the collection CHANGELOG; the commit pin must still suffice.
	if !strings.Contains(remote.scripts[0], `if [ -f "$collections/CHANGELOG.md" ]; then`) || !strings.Contains(remote.scripts[0], "release_check=commit") {
		t.Fatal("the install script requires a CHANGELOG that NCPDK's import may not carry")
	}
	if result.Validation != "installed" || result.CollectionsRelease != "3.1.3" || result.NCPDKCommit != testCommit {
		t.Fatalf("result = %+v", result)
	}
}

func TestInstallFailsWithoutAResultLine(t *testing.T) {
	if _, err := (Client{remote: &fakeRemote{output: "done\n"}}).Install(context.Background(), validInstall()); err == nil {
		t.Fatal("missing result line accepted")
	}
	if _, err := (Client{remote: &fakeRemote{err: errors.New("exit 1")}}).Install(context.Background(), validInstall()); err == nil || !strings.Contains(err.Error(), "install NCPDK tools") {
		t.Fatalf("err = %v", err)
	}
}

func TestInstallPassesHostToolsAndCredentialsByEnvironment(t *testing.T) {
	remote := &fakeRemote{output: "NCPDK_INSTALL_RESULT {\"ncpdk_commit\":\"" + testCommit + "\",\"host_tools\":{\"go\":\"linked\",\"kubectl\":\"present\"}}\n"}
	req := validInstall()
	req.HostTools = []HostTool{{Name: "go", URL: "https://example.com/go.tar.gz", SHA256: testSum, Archive: "tree", Member: "go/bin/go"}}
	req.NCPDKGitUser, req.NCPDKGitToken = "oauth2", "test-only-token-value"
	result, err := Client{remote: remote}.Install(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	env := remote.env[0]
	if env["NCPDK_GIT_TOKEN"] != "test-only-token-value" || env["NCPDK_GIT_USER"] != "oauth2" || !strings.Contains(env["HOST_TOOLS"], `"member":"go/bin/go"`) {
		t.Fatalf("env = %v", env)
	}
	// The pinned-download helpers come with the script.
	if !strings.Contains(remote.scripts[0], "pinned_fetch() {") || !strings.Contains(remote.scripts[0], "pinned_member() {") {
		t.Fatal("the install script was sent without the pinned-download helpers")
	}
	if strings.Contains(remote.scripts[0], "test-only-token-value") || result.HostTools["go"] != "linked" || result.HostTools["kubectl"] != "present" {
		t.Fatalf("result = %+v", result)
	}
}

func TestInstallScriptOwnsOnlyItsToolLinksAndHidesTokens(t *testing.T) {
	for _, want := range []string{
		`"$dir"/*)`, `is the host's own; not replaced`, `pinned_fetch "$D/tools/.downloads"`, `GIT_ASKPASS=$askpass_dir/askpass`, `-c credential.helper=`,
	} {
		if !strings.Contains(installScript, want) {
			t.Fatalf("install.sh lacks %q", want)
		}
	}
	if strings.Contains(installScript, "$NCPDK_GIT_TOKEN@") || strings.Contains(installScript, "$DEPLOYCTL_GIT_TOKEN@") {
		t.Fatal("install.sh puts a token in a URL")
	}
}

// deployctl and the materializer image are catalog artifacts: the request
// passes the registry login as an auth file's content in the environment,
// and the script gets the catalog's functions.
func TestInstallGetsDeployctlAndTheMaterializerFromTheCatalog(t *testing.T) {
	remote := &fakeRemote{output: "NCPDK_INSTALL_RESULT {\"ncpdk_commit\":\"" + testCommit +
		"\",\"materializer_image\":\"dante-ncpdk-materializer:abc\",\"materializer_archive\":\"/var/lib/dante/ncpdk/catalog/m.tar\"}\n"}
	req := validInstall()
	req.Materializer, req.DeployctlImage = true, "registry.example.com/tools/deployctl:1.11.2"
	req.Catalog = Catalog{Registry: "registry.example.com/team/dsx-site", RegistryUser: "robot", RegistryToken: "test-only-registry-token", TLSVerify: true, Publish: true}
	result, err := Client{remote: remote}.Install(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	env := remote.env[0]
	if env["DSX_SITE_REGISTRY"] != "registry.example.com/team/dsx-site" || env["DSX_SITE_ARTIFACT_PUBLISH"] != "true" ||
		env["MATERIALIZER"] != "true" || env["DEPLOYCTL_IMAGE"] != req.DeployctlImage ||
		!strings.Contains(env["DSX_SITE_REGISTRY_AUTH_JSON"], `"registry.example.com":{"auth":"`+base64.StdEncoding.EncodeToString([]byte("robot:test-only-registry-token"))) {
		t.Fatalf("env = %v", env)
	}
	if result.MaterializerImage != "dante-ncpdk-materializer:abc" || result.MaterializerArchive != "/var/lib/dante/ncpdk/catalog/m.tar" {
		t.Fatalf("result = %+v", result)
	}
	for _, want := range []string{"catalog_get() {", `catalog_get deployctl "$deployctl_tag"`, `catalog_get ncpdk-materializer "$materializer_tag"`,
		"build -q -f argocd/docker/Dockerfile", `--build-arg "DEPLOYCTL_IMAGE=$DEPLOYCTL_IMAGE"`, "make build"} {
		if !strings.Contains(remote.scripts[0], want) {
			t.Fatalf("the install script lacks %q", want)
		}
	}
	if strings.Contains(remote.scripts[0], "test-only-registry-token") {
		t.Fatal("the registry token is in the script")
	}
	planned := PlannedInstall(req)
	if planned.MaterializerImage == "" || planned.MaterializerArchive == "" {
		t.Fatalf("planned = %+v", planned)
	}
	for name, mutate := range map[string]func(*InstallRequest){
		"registry url":     func(r *InstallRequest) { r.Catalog.Registry = "https://registry.example.com/x" },
		"registry no path": func(r *InstallRequest) { r.Catalog.Registry = "registry.example.com" },
		"half login":       func(r *InstallRequest) { r.Catalog.RegistryToken = "" },
		"publish, no registry": func(r *InstallRequest) {
			r.Catalog.Registry, r.Catalog.RegistryUser, r.Catalog.RegistryToken = "", "", ""
		},
		"image, no build": func(r *InstallRequest) { r.Materializer = false },
		"image not a ref": func(r *InstallRequest) { r.DeployctlImage = "-x y" },
	} {
		bad := req
		mutate(&bad)
		if err := ValidateInstall(bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A folder the record does not name is someone else's: the install stops
// before it changes anything there.
func TestInstallScriptRefusesAnUnrecordedFolder(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	dir := t.TempDir()
	// A later folder of the four is someone else's: no folder is claimed.
	if err := os.MkdirAll(filepath.Join(dir, "catalog", "keep"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-c", installScript)
	cmd.Env = append(os.Environ(), "NCPDK_DIR="+dir)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "is not in") || !strings.Contains(string(out), "not this task's") {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "catalog", "keep")); err != nil {
		t.Fatal("the folder changed")
	}
	if _, err := os.Stat(ToolsRecord(dir)); err == nil {
		data, _ := os.ReadFile(ToolsRecord(dir))
		if strings.Contains(string(data), "folders") {
			t.Fatalf("the record claims the folder: %s", data)
		}
	}
}

// A symbolic link as the install dir would leave destroy-ncpdk-tools no way
// to remove it: the install refuses it before anything else.
func TestInstallScriptRefusesALinkedDir(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "ncpdk")
	if err := os.Symlink(filepath.Join(dir, "real"), link); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-c", installScript)
	cmd.Env = append(os.Environ(), "NCPDK_DIR="+link)
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "symbolic link") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// A record of another schema, or a recorded folder that is now a symbolic
// link, stops the install before it writes anywhere.
func TestInstallScriptRefusesARecordOrFolderItCannotTrust(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	foreign := t.TempDir()
	if err := os.WriteFile(ToolsRecord(foreign), []byte(`{"schema":"other/v1","folders":["ncpdk"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	linked := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(ToolsRecord(linked), []byte(`{"schema":"dante-ncpdk-tools/v1","folders":["ncpdk","deployctl","catalog","tools"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(linked, "tools")); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]string{foreign: "not a record of this task", linked: "tools is a symbolic link"} {
		cmd := exec.Command("bash", "-c", installScript)
		cmd.Env = append(os.Environ(), "NCPDK_DIR="+dir)
		if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), want) {
			t.Errorf("%s: %v\n%s", want, err, out)
		}
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatal("the install wrote through the linked folder")
	}
}
