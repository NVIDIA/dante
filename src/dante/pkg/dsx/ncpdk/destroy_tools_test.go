// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// toolsHost is a target with an install-ncpdk-tools record: three folders, a
// link it made, a link the host changed since, an image, and a site
// repository that is not the task's.
type toolsHost struct {
	dir, bin, d, state string
}

func newToolsHost(t *testing.T) *toolsHost {
	t.Helper()
	for _, tool := range []string{"bash", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	root := t.TempDir()
	h := &toolsHost{dir: root, bin: filepath.Join(root, "bin"), d: filepath.Join(root, "var", "ncpdk"), state: filepath.Join(root, "state")}
	for _, d := range []string{h.bin, h.state, filepath.Join(h.d, "ncpdk", ".venv"), filepath.Join(h.d, "deployctl", "bin"), filepath.Join(h.d, "catalog"),
		filepath.Join(h.d, "tools", "go", "tree"), filepath.Join(h.d, "tools", "uv"), filepath.Join(h.d, "site"), filepath.Join(root, "usrbin")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(h.d, "tools", "go", "tree", "go"), filepath.Join(root, "usrbin", "go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/opt/uv/uv", filepath.Join(root, "usrbin", "uv")); err != nil {
		t.Fatal(err)
	}
	record, _ := json.Marshal(map[string]any{"schema": "dante-ncpdk-tools/v1", "folders": []string{"catalog", "deployctl", "ncpdk", "tools"},
		"links": []string{"go", "uv"}})
	if err := os.WriteFile(ToolsRecord(h.d), record, 0o600); err != nil {
		t.Fatal(err)
	}
	stubs := map[string]string{
		"sudo": "#!/usr/bin/env bash\n[ -z \"${FAIL_STOPS:-}\" ] || exit 1\n[ \"$1\" = -n ] && shift\nexec \"$@\"\n",
	}
	stubs["mountpoint"] = "#!/usr/bin/env bash\nexit 32\n"
	for name, content := range stubs {
		if err := os.WriteFile(filepath.Join(h.bin, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func (h *toolsHost) run(extra ...string) (ToolsDestroyResult, string, error) {
	cmd := exec.Command("bash", "-c", destroyToolsScript)
	cmd.Env = append(os.Environ(), "PATH="+h.bin+":"+os.Getenv("PATH"), "NCPDK_DIR="+h.d, "BIN_DIR="+filepath.Join(h.dir, "usrbin"), "STUB_STATE="+h.state)
	cmd.Env = append(cmd.Env, extra...)
	out, err := cmd.CombinedOutput()
	var result ToolsDestroyResult
	if err == nil {
		err = decodeMarker(out, "NCPDK_TOOLS_DESTROY_RESULT ", &result)
	}
	return result, string(out), err
}

func exists(path string) bool { _, err := os.Lstat(path); return err == nil }

func TestDestroyToolsRemovesOnlyWhatTheRecordNames(t *testing.T) {
	h := newToolsHost(t)
	result, out, err := h.run()
	if err != nil || result.State != "removed" {
		t.Fatalf("%v %+v\n%s", err, result, out)
	}
	for _, gone := range []string{"ncpdk", "deployctl", "catalog", "tools", ".dante-ncpdk-tools.json"} {
		if exists(filepath.Join(h.d, gone)) {
			t.Errorf("%s is still there", gone)
		}
	}
	if exists(filepath.Join(h.dir, "usrbin", "go")) {
		t.Error("the task's link is still there")
	}
	// The link the host changed and the site repository are not the task's.
	if !exists(filepath.Join(h.dir, "usrbin", "uv")) || !exists(filepath.Join(h.d, "site")) {
		t.Error("destroy removed what the task does not own")
	}
	if strings.Join(result.Removed, ",") == "" {
		t.Fatalf("result = %+v", result)
	}
	// A second run finds no record and changes nothing.
	if again, out, err := h.run(); err != nil || again.State != "absent" || !exists(filepath.Join(h.d, "site")) {
		t.Fatalf("second destroy: %v %+v\n%s", err, again, out)
	}
}

func TestDestroyToolsKeepsTheRecordWhenARemovalFails(t *testing.T) {
	h := newToolsHost(t)
	if _, out, err := h.run("FAIL_STOPS=1"); err == nil || strings.Contains(out, "NCPDK_TOOLS_DESTROY_RESULT") {
		t.Fatalf("destroy succeeded with a failing link removal:\n%s", out)
	}
	if !exists(ToolsRecord(h.d)) || !exists(filepath.Join(h.d, "ncpdk")) {
		t.Fatal("the record or the folders went after a failure")
	}
	// The retry finishes the job.
	if result, out, err := h.run(); err != nil || result.State != "removed" || exists(filepath.Join(h.d, "ncpdk")) {
		t.Fatalf("retry: %v %+v\n%s", err, result, out)
	}
}

func TestDestroyToolsValidatesAndDryRuns(t *testing.T) {
	for _, dir := range []string{"relative", "/", "/var", "/var/lib/da nte"} {
		if err := ValidateToolsDestroy(dir); err == nil {
			t.Errorf("%q accepted", dir)
		}
	}
	remote := &fakeRemote{}
	result, err := Client{DryRun: true, remote: remote}.DestroyTools(context.Background(), "/var/lib/dante/ncpdk")
	if err != nil || result.Validation != "dry-run" || result.Record != "/var/lib/dante/ncpdk/.dante-ncpdk-tools.json" || len(remote.scripts) != 0 {
		t.Fatalf("dry-run: %+v %v", result, err)
	}
	remote.output = `NCPDK_TOOLS_DESTROY_RESULT {"state":"absent"}` + "\n"
	if result, err := (Client{remote: remote}).DestroyTools(context.Background(), "/var/lib/dante/ncpdk"); err != nil || result.Validation != "absent" ||
		remote.env[0]["NCPDK_DIR"] != "/var/lib/dante/ncpdk" {
		t.Fatalf("run: %+v %v", result, err)
	}
}

// A record the script cannot read or trust stops it before any removal, and
// stays for a later run.
func TestDestroyToolsRefusesARecordItCannotTrust(t *testing.T) {
	for name, record := range map[string]string{
		"corrupt":        `{"schema": "dante-ncpdk-tools/v1", "folders": [`,
		"foreign folder": `{"schema": "dante-ncpdk-tools/v1", "folders": ["site"]}`,
		"other schema":   `{"schema": "other/v1", "folders": ["ncpdk"]}`,
		"traversal link": `{"schema": "dante-ncpdk-tools/v1", "links": ["../x"]}`,
		"folders object": `{"schema": "dante-ncpdk-tools/v1", "folders": {"ncpdk": false}}`,
	} {
		h := newToolsHost(t)
		if err := os.WriteFile(ToolsRecord(h.d), []byte(record), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, out, err := h.run(); err == nil || !strings.Contains(out, "cannot be read") {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
		if !exists(ToolsRecord(h.d)) || !exists(filepath.Join(h.d, "ncpdk")) || !exists(filepath.Join(h.d, "site")) {
			t.Errorf("%s: something was removed", name)
		}
	}
}

// A recorded folder that is now a symbolic link is not the one the install
// made: destroy stops and keeps the record.
func TestDestroyToolsRefusesALinkedFolder(t *testing.T) {
	h := newToolsHost(t)
	if err := os.RemoveAll(filepath.Join(h.d, "catalog")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(h.d, "site"), filepath.Join(h.d, "catalog")); err != nil {
		t.Fatal(err)
	}
	if _, out, err := h.run(); err == nil || !strings.Contains(out, "catalog is a symbolic link") || !exists(ToolsRecord(h.d)) || !exists(filepath.Join(h.d, "site")) {
		t.Fatalf("%v\n%s", err, out)
	}
}

// A recorded folder that is now a mount point is not the one the install
// made: destroy stops before it removes anything inside.
func TestDestroyToolsRefusesAMountedFolder(t *testing.T) {
	for answer, want := range map[string]string{"0": "is a mount point", "1": "cannot check"} {
		h := newToolsHost(t)
		stub := "#!/usr/bin/env bash\n[ \"$1\" = -q ] && shift\ncase $1 in */catalog) exit " + answer + " ;; esac\nexit 32\n"
		if err := os.WriteFile(filepath.Join(h.bin, "mountpoint"), []byte(stub), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, out, err := h.run(); err == nil || !strings.Contains(out, want) || !exists(ToolsRecord(h.d)) || !exists(filepath.Join(h.d, "catalog")) {
			t.Fatalf("mountpoint %s: %v\n%s", answer, err, out)
		}
	}
}

// A link that only looks as if it pointed into the tools folder, and a
// record that is a symbolic link, are not the install's.
func TestDestroyToolsChecksLinkTargetsAndTheRecordItself(t *testing.T) {
	h := newToolsHost(t)
	link := filepath.Join(h.dir, "usrbin", "go")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(h.d+"/tools/go/../../../other", link); err != nil {
		t.Fatal(err)
	}
	if _, out, err := h.run(); err != nil || !exists(link) {
		t.Fatalf("a link through .. was removed: %v\n%s", err, out)
	}
	h1 := newToolsHost(t)
	link1 := filepath.Join(h1.dir, "usrbin", "go")
	if err := os.Remove(link1); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(h1.d+"/tools/go/..", link1); err != nil {
		t.Fatal(err)
	}
	if _, out, err := h1.run(); err != nil || !exists(link1) {
		t.Fatalf("a link ending in .. was removed: %v\n%s", err, out)
	}
	h2 := newToolsHost(t)
	if err := os.Rename(ToolsRecord(h2.d), filepath.Join(h2.d, "elsewhere.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(h2.d, "missing.json"), ToolsRecord(h2.d)); err != nil {
		t.Fatal(err)
	}
	if _, out, err := h2.run(); err == nil || !strings.Contains(out, "symbolic link") {
		t.Fatalf("a dangling record link: %v\n%s", err, out)
	}
}
