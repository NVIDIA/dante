// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/creasty/defaults"
	"github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim/types"
)

// The NVKE settings default to #155's site: csc-host boots the generic node image, and no NVKE ref overrides the lock.
func TestEnvCSCHostImageDefaultsToGeneric(t *testing.T) {
	var site types.Site
	if err := defaults.Set(&site); err != nil {
		t.Fatal(err)
	}
	env := NewClient(nil, site).env("abc")
	if env["DSX_SITE_CSC_HOST_IMAGE"] != "generic" {
		t.Fatalf("DSX_SITE_CSC_HOST_IMAGE = %q, want generic", env["DSX_SITE_CSC_HOST_IMAGE"])
	}
	if env["DSX_SITE_NVKE_REPOSITORY"] != "https://github.com/dsx-ai-factory/nvke.git" {
		t.Fatalf("DSX_SITE_NVKE_REPOSITORY = %q", env["DSX_SITE_NVKE_REPOSITORY"])
	}
	for _, name := range []string{"DSX_SITE_NVKE_NODE_REF", "DSX_SITE_NVKE_NVKECTL_REF", "DSX_SITE_NVKE_CONTROLLER_REF",
		"DSX_SITE_NVKE_CAPI_PROVISIONED_REF"} {
		if value, ok := env[name]; !ok || value != "" {
			t.Errorf("%s = %q (set: %t), want an empty override", name, value, ok)
		}
	}
	// An unset csc_host_image (a Site built without defaults) is generic too.
	if got := NewClient(nil, types.Site{}).env("abc")["DSX_SITE_CSC_HOST_IMAGE"]; got != "generic" {
		t.Fatalf("unset csc_host_image = %q, want generic", got)
	}
}

func TestEnvPassesNVKESettings(t *testing.T) {
	site := types.Site{CSCHostImage: "nvke", NVKE: types.NVKE{Repository: "https://example.com/nvke.git",
		NodeRef: "v0.22.0", NvkectlRef: "cli/v0.3.0-rc.2", ControllerRef: strings.Repeat("a", 40),
		CAPIProvisionedRef: "main"}}
	env := NewClient(nil, site).env("abc")
	for name, want := range map[string]string{"DSX_SITE_CSC_HOST_IMAGE": "nvke",
		"DSX_SITE_NVKE_REPOSITORY": "https://example.com/nvke.git", "DSX_SITE_NVKE_NODE_REF": "v0.22.0",
		"DSX_SITE_NVKE_NVKECTL_REF": "cli/v0.3.0-rc.2", "DSX_SITE_NVKE_CONTROLLER_REF": strings.Repeat("a", 40),
		"DSX_SITE_NVKE_CAPI_PROVISIONED_REF": "main"} {
		if env[name] != want {
			t.Errorf("%s = %q, want %q", name, env[name], want)
		}
	}
}

func TestSiteValidateNVKE(t *testing.T) {
	for name, test := range map[string]struct {
		site  types.Site
		valid bool
	}{
		"unset":               {types.Site{}, true},
		"generic":             {types.Site{CSCHostImage: "generic"}, true},
		"nvke":                {types.Site{CSCHostImage: "nvke"}, true},
		"other image":         {types.Site{CSCHostImage: "tier0"}, false},
		"tag ref":             {types.Site{NVKE: types.NVKE{NvkectlRef: "cli/v0.3.0-rc.2"}}, true},
		"ref with a space":    {types.Site{NVKE: types.NVKE{NodeRef: "v0.22.0 --upload-pack=x"}}, false},
		"ref starting with -": {types.Site{NVKE: types.NVKE{ControllerRef: "-x"}}, false},
		"plain HTTP source":   {types.Site{NVKE: types.NVKE{Repository: "http://example.com/nvke.git"}}, false},
	} {
		if err := test.site.Validate(); (err == nil) != test.valid {
			t.Errorf("%s: Validate() = %v, want valid=%t", name, err, test.valid)
		}
	}
}

type nvkeLock struct {
	Schema       string `json:"schema"`
	Architecture string `json:"architecture"`
	Repository   string `json:"repository"`
	Components   map[string]struct {
		Ref    string `json:"ref"`
		Commit string `json:"commit"`
	} `json:"components"`
	Toolchain map[string]struct {
		Version string `json:"version"`
		SHA256  string `json:"sha256"`
	} `json:"toolchain"`
	NodeImage struct {
		VmctlTag string `json:"vmctlTag"`
	} `json:"nodeImage"`
}

// The lock pins every NVKE component to a full commit and every downloaded tool to a checksum, and pins the coherent
// set the OSS SBOM and the NVKE bootstrap expect.
func TestNVKELockPinsEveryComponent(t *testing.T) {
	content, err := assets.ReadFile("assets/site/nvke/nvke-arm64.lock.json")
	if err != nil {
		t.Fatal(err)
	}
	var lock nvkeLock
	if err := json.Unmarshal(content, &lock); err != nil {
		t.Fatal(err)
	}
	if lock.Schema != "dsx-site-nvke/v1" || lock.Architecture != "arm64" ||
		lock.Repository != "https://github.com/dsx-ai-factory/nvke.git" || lock.NodeImage.VmctlTag != "nvke/node-arm64" {
		t.Fatalf("unexpected lock header: %+v", lock)
	}
	commit := regexp.MustCompile(`^[0-9a-f]{40}$`)
	want := map[string]string{"node": "400c24fb", "nvkectl": "34f021e3", "controller": "229df843",
		"capiProvisioned": "2cfd0008"}
	if len(lock.Components) != len(want) {
		t.Fatalf("components = %v, want %v", lock.Components, want)
	}
	for name, prefix := range want {
		component, ok := lock.Components[name]
		if !ok || !commit.MatchString(component.Commit) || !strings.HasPrefix(component.Commit, prefix) || component.Ref == "" {
			t.Errorf("component %s = %+v, want a full commit starting %s", name, component, prefix)
		}
	}
	for _, tool := range []string{"go", "packer", "packerQemuPlugin"} {
		if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(lock.Toolchain[tool].SHA256) || lock.Toolchain[tool].Version == "" {
			t.Errorf("tool %s is not pinned: %+v", tool, lock.Toolchain[tool])
		}
	}
}

// dsx-site.sh fetches the NVKE artifacts only for csc_host_image nvke, and keeps #155's markers for generic.
func TestDsxSiteWiresNVKE(t *testing.T) {
	content, err := assets.ReadFile("assets/dsx-site.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(content)
	for _, part := range []string{
		`readonly CSC_HOST_IMAGE=${DSX_SITE_CSC_HOST_IMAGE:-generic}`,
		`source "$(dirname "${BASH_SOURCE[0]}")/site/nvke/build-nvke.sh"`,
		"images dante_topology_images nvke_artifacts tpm_ca topology",
		`marker="$MARKERS/dante-topology-images-$PAYLOAD_SHA256"`,
		`if [[ $CSC_HOST_IMAGE == nvke ]]; then` + "\n    nvke_get node \"$CATALOG\"",
		`if [[ $CSC_HOST_IMAGE != nvke ]]; then`,
	} {
		if !strings.Contains(script, part) {
			t.Errorf("dsx-site.sh lacks %q", part)
		}
	}
}

// stagedAssets writes the archive's files to a directory, as Stage does on the host.
func stagedAssets(t *testing.T) string {
	t.Helper()
	archive, _, err := Archive()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, file := range archiveFiles(t, archive) {
		target := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, file.content, os.FileMode(file.mode)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func requireTools(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is unavailable", tool)
		}
	}
}

// Catalog tags are <commit:12>-<recipe:16>: the lock's commit by default, a full-commit override as given, and a
// recipe digest of each component's own inputs.
func TestNVKECatalogTags(t *testing.T) {
	requireTools(t, "bash", "python3", "sha256sum", "realpath")
	dir := stagedAssets(t)
	script := `set -euo pipefail
log() { echo "$*" >&2; }; fail() { echo "FAIL $*" >&2; exit 1; }
source "$1/catalog.sh"; source "$1/site/nvke/build-nvke.sh"
for c in node nvkectl controller capiProvisioned; do echo "$c $(nvke_tag "$c")"; done
DSX_SITE_NVKE_CONTROLLER_REF=` + strings.Repeat("b", 40) + ` nvke_tag controller; echo
`
	command := exec.Command("bash", "-c", script, "test", dir)
	command.Env = append(os.Environ(), "CATALOG="+t.TempDir())
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("nvke_tag: %v\n%s", err, output)
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) != 5 {
		t.Fatalf("unexpected output:\n%s", output)
	}
	tag := regexp.MustCompile(`^[0-9a-f]{12}-[0-9a-f]{16}$`)
	recipes := map[string]bool{}
	for index, prefix := range []string{"node 400c24fb6465-", "nvkectl 34f021e3ba5b-", "controller 229df8438629-",
		"capiProvisioned 2cfd00081b46-"} {
		name, value, _ := strings.Cut(lines[index], " ")
		if !strings.HasPrefix(lines[index], prefix) || !tag.MatchString(value) {
			t.Errorf("%s tag = %q, want %s<recipe>", name, value, prefix)
		}
		recipes[value[13:]] = true
	}
	if len(recipes) != 4 {
		t.Errorf("components share a recipe digest: %v", lines[:4])
	}
	if override := lines[4]; !strings.HasPrefix(override, strings.Repeat("b", 12)+"-") ||
		override[13:] != strings.SplitN(lines[2], "-", 2)[1] {
		t.Errorf("override tag = %q, want the override commit with the controller's recipe (%s)", override, lines[2])
	}
}

// use-nvke-csc-host.py changes csc-host's image (and names its node) and nothing else.
func TestUseNVKECSCHostChangesOnlyCSCHost(t *testing.T) {
	requireTools(t, "python3")
	dir := stagedAssets(t)
	stack := filepath.Join(t.TempDir(), "dsx-site.yaml")
	original, err := os.ReadFile(filepath.Join(dir, "site/stack-arm64.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stack, original, 0o644); err != nil {
		t.Fatal(err)
	}
	for range 2 { // idempotent
		if output, err := exec.Command("python3", filepath.Join(dir, "site/nvke/use-nvke-csc-host.py"), stack,
			"nvke/node-arm64").CombinedOutput(); err != nil {
			t.Fatalf("use-nvke-csc-host.py: %v\n%s", err, output)
		}
	}
	changed, err := os.ReadFile(stack)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(changed), "image: nvke/node-arm64") != 1 ||
		strings.Count(string(changed), "VM_NODE_NAME: {value: csc-host}") != 1 ||
		strings.Count(string(original), "image: nico-local/node-arm64")-strings.Count(string(changed), "image: nico-local/node-arm64") != 1 {
		t.Fatalf("unexpected rewrite:\n%s", changed)
	}
	csc := string(changed)[strings.Index(string(changed), "  csc-host:\n"):]
	csc = csc[:strings.Index(csc, "  csc-dpu:\n")]
	if !strings.Contains(csc, "image: nvke/node-arm64") || !strings.Contains(csc, "VM_NODE_NAME") {
		t.Fatalf("csc-host was not rewritten:\n%s", csc)
	}
}
