// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/site_secrets"
)

// The stubs answer for what exists: images and charts named in $STUB_STATE/known. docker sees nvcr.io only
// with the key in its config, and helm logs in with the key on stdin.
func runPreflight(t *testing.T, env ...string) (PreflightResult, string, error) {
	t.Helper()
	for _, tool := range []string{"bash", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	known := "nvcr.io/org/team/api:2.1\nregistry.example.com/tools/kubectl:1.34\npreflight-1/nico-rest 1.2.3\noci://nvcr.io/org/team/flow 0.1.0\n"
	if err := os.WriteFile(filepath.Join(dir, "known"), []byte(known), 0o644); err != nil {
		t.Fatal(err)
	}
	stubs := map[string]string{
		"docker": `#!/usr/bin/env bash
echo "docker $*" >>"$STUB_STATE/calls"
[ "$1 $2" = "manifest inspect" ] || exit 1
ref=$3
case $ref in nvcr.io/*) grep -qF "$WANT_AUTH" "$DOCKER_CONFIG/config.json" 2>/dev/null || exit 1 ;; esac
grep -qx "$ref" "$STUB_STATE/known"`,
		"helm": `#!/usr/bin/env bash
echo "helm $*" >>"$STUB_STATE/calls"
case "$1 $2" in
  "registry login") [ "$(cat)" = test-only-ngc-key ] && touch "$STUB_STATE/logged-in" ;;
  "repo add") echo "$3" >>"$STUB_STATE/repos"; key=$(cat); case $4 in https://helm.ngc.nvidia.com/*) [ "$5 $6" = '--username $oauthtoken' ] && [ "$key" = test-only-ngc-key ] ;; esac ;;
  "show chart") case $3 in oci://nvcr.io/*) [ -e "$STUB_STATE/logged-in" ] || exit 1 ;; oci://*) ;; *) grep -qx "${3%%/*}" "$STUB_STATE/repos" 2>/dev/null || exit 1 ;; esac; grep -qx "$3 $5" "$STUB_STATE/known" ;;
esac`,
	}
	for name, content := range stubs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(content+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", "-c", preflightScript)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "STUB_STATE="+dir,
		"NGC_API_KEY=", "WANT_AUTH="+base64.StdEncoding.EncodeToString([]byte("$oauthtoken:test-only-ngc-key")),
		`IMAGES_JSON=["nvcr.io/org/team/api:2.1","registry.example.com/tools/kubectl:1.34","nvcr.io/org/team/missing:9"]`,
		`CHARTS_JSON=[{"repo_url":"https://helm.ngc.nvidia.com/org/team","chart":"nico-rest","version":"1.2.3"},{"repo_url":"nvcr.io/org/team","chart":"flow","version":"0.1.0"},{"repo_url":"oci://nvcr.io/org/team","chart":"gone","version":"1.0.0"}]`)
	cmd.Env = append(cmd.Env, env...) // later entries win
	out, err := cmd.CombinedOutput()
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	var result PreflightResult
	if err == nil {
		err = decodeMarker(out, "NCPDK_PREFLIGHT_RESULT ", &result)
	}
	return result, string(out) + string(calls), err
}

func TestPreflightListsWhatCannotBePulled(t *testing.T) {
	result, out, err := runPreflight(t, "NGC_API_KEY=test-only-ngc-key")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if result.Images != 3 || result.Charts != 3 || strings.Join(result.Failed, ",") != "image nvcr.io/org/team/missing:9,chart nvcr.io/org/team/gone 1.0.0" {
		t.Fatalf("result = %+v\n%s", result, out)
	}
	if strings.Contains(out, "test-only-ngc-key") {
		t.Fatal("the NGC key reached a command line or the output")
	}
	// Without the key NGC is reached anonymously: its images, its Helm repository and its OCI charts fail.
	result, out, err = runPreflight(t)
	failed := strings.Join(result.Failed, ",")
	if err != nil || !strings.Contains(failed, "image nvcr.io/org/team/api:2.1") || !strings.Contains(failed, "chart https://helm.ngc.nvidia.com/org/team nico-rest") ||
		!strings.Contains(failed, "chart nvcr.io/org/team/flow") {
		t.Fatalf("anonymous: %+v %v\n%s", result, err, out)
	}
	// Lists it cannot read stop the check: nothing is reported pullable.
	for _, bad := range []string{`IMAGES_JSON={"not":"a list"}`, `CHARTS_JSON=[{"repo_url":"x"}]`, "IMAGES_JSON=[\"a\\nb\"]", `IMAGES_JSON=["--help"]`} {
		if result, out, err := runPreflight(t, bad); err == nil {
			t.Errorf("%s: %+v\n%s", bad, result, out)
		}
	}
}

func TestPreflightFailsWithTheListAndDryRunChecksNothing(t *testing.T) {
	inventory := site_secrets.Inventory{Images: []string{"a:1", "b:2"}, Charts: []site_secrets.Chart{{RepoURL: "nvcr.io/x", Chart: "c", Version: "1"}}}
	remote := &fakeRemote{output: `NCPDK_PREFLIGHT_RESULT {"images":2,"charts":1,"failed":["image b:2"]}` + "\n"}
	result, err := Client{remote: remote}.Preflight(context.Background(), inventory, "test-only-ngc-key")
	if err == nil || !strings.Contains(err.Error(), "1 of 3 images and charts") || !strings.Contains(err.Error(), "image b:2") || result.Validation != "failed" {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if remote.env[0]["NGC_API_KEY"] != "test-only-ngc-key" || strings.Contains(remote.scripts[0], "test-only-ngc-key") {
		t.Fatal("the key must travel in the environment only")
	}
	dry := &fakeRemote{}
	if result, err := (Client{DryRun: true, remote: dry}).Preflight(context.Background(), inventory, ""); err != nil || result.Validation != "dry-run" || len(dry.scripts) != 0 {
		t.Fatalf("dry-run: %+v %v", result, err)
	}
}
