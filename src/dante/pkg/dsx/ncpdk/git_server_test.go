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
)

func TestGitServerScriptInstallsOnceAndRefusesForeignUnits(t *testing.T) {
	h := newStubHost(t)
	repo := filepath.Join(h.dir, "ncpdk/site/.git")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"ip":  "#!/usr/bin/env bash\necho \"    inet 192.0.2.1/24 scope global eth0\"\n",
		"git": "#!/usr/bin/env bash\n[ \"$1\" = ls-remote ] && exit 0\nexit 0\n",
	} {
		if err := os.WriteFile(filepath.Join(h.bin, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	run := func() (string, error) {
		cmd := exec.Command("bash", "-c", gitServerScript)
		cmd.Env = append(os.Environ(), "PATH="+h.bin+":"+os.Getenv("PATH"), "STUB_STATE="+h.state, "UNIT_DIR="+h.units,
			"GIT_ADDRESS=192.0.2.1", "GIT_PORT=9418", "GIT_BASE_DIR="+filepath.Join(h.dir, "ncpdk"), "GIT_REPO=site", "GIT_UNIT="+GitServerUnit)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	out, err := run()
	unit, _ := os.ReadFile(filepath.Join(h.units, GitServerUnit))
	if err != nil || !strings.Contains(out, "installed") || !strings.Contains(string(unit), "--listen=192.0.2.1 --port=9418") ||
		!strings.HasPrefix(string(unit), "# Managed by DANTE render-ncpdk-site") {
		t.Fatalf("err = %v\n%s\nunit:\n%s", err, out, unit)
	}
	if out, err := run(); err != nil || !strings.Contains(out, "unchanged") {
		t.Fatalf("rerun: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(h.units, GitServerUnit), []byte("[Service]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run(); err == nil || !strings.Contains(out, "not written by DANTE") {
		t.Fatalf("foreign unit: %v\n%s", err, out)
	}
}

func TestServeSiteRepoValidatesAndPlans(t *testing.T) {
	g := GitServer{Address: "192.0.2.1", Port: 9418, BaseDir: "/var/lib/dante/ncpdk"}
	url, err := Client{DryRun: true}.ServeSiteRepo(context.Background(), g, "/var/lib/dante/ncpdk/site")
	if err != nil || url != "git://192.0.2.1/site" {
		t.Fatalf("url = %s, %v", url, err)
	}
	for name, bad := range map[string]GitServer{
		"hostname": {Address: "git.example.com", Port: 9418, BaseDir: "/var/lib/dante/ncpdk"},
		"port":     {Address: "192.0.2.1", Port: 0, BaseDir: "/var/lib/dante/ncpdk"},
		"base":     {Address: "192.0.2.1", Port: 9418, BaseDir: "/srv/git"},
	} {
		if _, err := (Client{DryRun: true}).ServeSiteRepo(context.Background(), bad, "/var/lib/dante/ncpdk/site"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if got := (GitServer{Address: "192.0.2.1", Port: 9419}).URL("/x/site"); got != "git://192.0.2.1:9419/site" {
		t.Fatalf("url = %s", got)
	}
}

func TestRenderScriptWritesAndCommitsSiteFiles(t *testing.T) {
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
    test -f "$work/clusters/site1/files/carbide-api/site.toml" || { echo "site file missing at render time" >&2; exit 3; }
    mkdir -p "$out/apps"; printf '{"apps":[]}' >"$out/apps.json" ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "site")
	run := func() RenderResult {
		cmd := exec.Command("bash", "-c", renderScript)
		cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "SITE_REPO_DIR="+repo, "CLUSTER_NAME=site1",
			"SPEC_PATH=clusters/site1/materialize.cluster-spec.yaml", "SPEC_YAML=kind: Cluster", "COMMIT=true",
			"MATERIALIZER_IMAGE=registry.example.com/m@sha256:"+strings.Repeat("a", 64),
			`SITE_FILES_JSON=[{"path":"carbide-api/site.toml","content":"[site]\nname = \"site1\"\n"}]`)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("render.sh: %v\n%s", err, output)
		}
		var result RenderResult
		if err := decodeMarker(output, "NCPDK_RENDER_RESULT ", &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := run()
	show, err := exec.Command("git", "-C", repo, "show", "HEAD:clusters/site1/files/carbide-api/site.toml").Output()
	if err != nil || string(show) != "[site]\nname = \"site1\"\n" || first.SiteFiles != 1 || !first.Changed {
		t.Fatalf("first = %+v, committed %q %v", first, show, err)
	}
	if second := run(); second.Changed || second.Commit != first.Commit {
		t.Fatalf("a rerun with the same files changed the repository: %+v", second)
	}
}

func TestValidateRenderRejectsUnsafeSiteFiles(t *testing.T) {
	for name, files := range map[string][]SiteFile{
		"escape":    {{Path: "../x", Content: "a"}},
		"absolute":  {{Path: "/etc/x", Content: "a"}},
		"duplicate": {{Path: "a", Content: "a"}, {Path: "a", Content: "b"}},
		"binary":    {{Path: "a", Content: "a\x00b"}},
	} {
		req := validRender()
		req.SiteFiles = files
		if err := ValidateRender(req); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
