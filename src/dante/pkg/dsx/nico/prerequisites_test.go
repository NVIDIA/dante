// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestPrerequisiteOperatorNativeArchitecture(t *testing.T) {
	for _, test := range []struct {
		arch, chart string
		native      bool
	}{
		{"aarch64", "postgres-operator/postgres-operator", true},
		{"arm64", "postgres-operator/postgres-operator", true},
		{"x86_64", "postgres-operator/postgres-operator", false},
		{"aarch64", "jetstack/cert-manager", false},
	} {
		t.Run(test.arch+"/"+test.chart, func(t *testing.T) {
			root := t.TempDir()
			for name, body := range map[string]string{
				"uname":   "#!/bin/sh\nprintf '%s\\n' '" + test.arch + "'\n",
				"helm":    "#!/bin/sh\nprintf '%s\\n' \"$@\"\nfor argument in \"$@\"; do if [ -f \"$argument\" ]; then cat \"$argument\"; fi; done\n",
				"wrapper": prerequisiteHelmDownloadRetry,
			} {
				assert.NilError(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0700))
			}
			command := exec.Command("bash", filepath.Join(root, "wrapper"), "upgrade", "--install", "operator", test.chart, "--version", "1.11.0")
			command.Env = append(os.Environ(), "PATH="+root+":"+os.Getenv("PATH"), "DANTE_NICO_HELM_BINARY="+filepath.Join(root, "helm"), "DANTE_NICO_HELM_RETRY_DIR="+root, "DANTE_NICO_HELM_DOWNLOAD_ATTEMPTS=1")
			output, err := command.CombinedOutput()
			assert.NilError(t, err, string(output))
			assert.Equal(t, strings.Contains(string(output), `"registry":"ghcr.io","repository":"zalando/postgres-operator"`), test.native)
			assert.Assert(t, !strings.Contains(string(output), "--set-string"), "fallback must permit caller values to win")
			assert.Assert(t, strings.Contains(string(output), "--version\n1.11.0\n"))
		})
	}
}

func TestPrerequisiteCallerValuesWinWithoutChangingSourceOrRetryArguments(t *testing.T) {
	for _, operation := range []string{"install", "upgrade", "template", "pull"} {
		t.Run(operation, func(t *testing.T) {
			root := t.TempDir()
			caller := filepath.Join(root, "caller values.json")
			assert.NilError(t, os.WriteFile(caller, []byte(`{"image":{"registry":"nvcr.io","repository":"org/team/postgres-operator"}}`), 0o600))
			for name, body := range map[string]string{
				"uname":   "#!/bin/sh\nprintf 'aarch64\\n'\n",
				"sleep":   "#!/bin/sh\nexit 0\n",
				"wrapper": prerequisiteHelmDownloadRetry,
				"helm": `#!/usr/bin/env python3
import json,os,pathlib,sys
args=sys.argv[1:]; paths=[]; image={}
for index,value in enumerate(args):
 if value in ('-f','--values'):
  paths.append(args[index+1]); image.update(json.loads(pathlib.Path(args[index+1]).read_text()).get('image',{}))
record=pathlib.Path(os.environ['TEST_RECORD'])
with record.open('a') as f:f.write(json.dumps({'args':args,'paths':paths,'image':image})+'\n')
if len(record.read_text().splitlines()) == 1:
 print('Error: failed to fetch https://charts.example.test/operator.tgz : 503 Service Unavailable',file=sys.stderr);sys.exit(1)
`,
			} {
				assert.NilError(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0o700))
			}
			configuration, err := json.Marshal(map[string]nicotypes.PrerequisiteReleaseValues{"postgres-operator": {ValuesFiles: []string{caller}}, "cert-manager": {ValuesFiles: []string{filepath.Join(root, "unselected does not exist")}}})
			assert.NilError(t, err)
			args := []string{filepath.Join(root, "wrapper"), operation, "--namespace", "test", "postgres-operator", "postgres-operator/postgres-operator", "--version", "1.15.1"}
			if operation == "pull" {
				args = []string{filepath.Join(root, "wrapper"), operation, "postgres-operator/postgres-operator", "--version", "1.15.1"}
			}
			command := exec.Command("bash", args...)
			command.Env = append(os.Environ(), "PATH="+root+":"+os.Getenv("PATH"), "DANTE_NICO_HELM_BINARY="+filepath.Join(root, "helm"), "DANTE_NICO_HELM_RETRY_DIR="+root,
				"DANTE_NICO_HELM_RELEASE_VALUES="+string(configuration), "DANTE_NICO_HELM_DOWNLOAD_ATTEMPTS=2", "DANTE_NICO_HELM_DOWNLOAD_DELAY=0", "TEST_RECORD="+filepath.Join(root, "calls"))
			output, err := command.CombinedOutput()
			assert.NilError(t, err, string(output))
			calls, err := os.ReadFile(filepath.Join(root, "calls"))
			assert.NilError(t, err)
			lines := strings.Split(strings.TrimSpace(string(calls)), "\n")
			assert.Equal(t, len(lines), 2)
			assert.Equal(t, lines[0], lines[1], "retry duplicated or changed appended flags")
			var observed struct {
				Paths []string
				Image map[string]string
			}
			assert.NilError(t, json.Unmarshal([]byte(lines[0]), &observed))
			switch operation {
			case "install", "upgrade":
				assert.Equal(t, len(observed.Paths), 2)
				assert.Equal(t, observed.Paths[1], caller)
				assert.Equal(t, observed.Image["registry"], "nvcr.io")
				assert.Equal(t, observed.Image["repository"], "org/team/postgres-operator")
			case "template":
				assert.Equal(t, len(observed.Paths), 1)
				assert.Equal(t, observed.Image["registry"], "ghcr.io")
			case "pull":
				assert.Equal(t, len(observed.Paths), 0)
			}
			if len(observed.Paths) > 0 {
				_, err := os.Stat(observed.Paths[0])
				assert.Assert(t, os.IsNotExist(err), "fallback tempfile survived")
			}
		})
	}
}

func TestPrerequisiteRepositoryReadRetries(t *testing.T) {
	prefix := `Error: looks like "https://charts.example.test" is not a valid chart repository or cannot be reached: Get "https://charts.example.test/index.yaml": `
	for _, test := range []struct {
		name, command, message string
		calls                  int
	}{
		{"DNS recovery", "add", prefix + "dial tcp: lookup charts.example.test on 127.0.0.53:53: server misbehaving", 3},
		{"timeout recovery", "add", prefix + "context deadline exceeded (Client.Timeout exceeded while awaiting headers)", 3},
		{"TLS failure", "add", prefix + "tls: failed to verify certificate: x509: certificate signed by unknown authority", 1},
		{"missing repository", "add", `Error: looks like "https://charts.example.test" is not a valid chart repository or cannot be reached: failed to fetch https://charts.example.test/index.yaml : 404 Not Found`, 1},
		{"authorization failure", "add", prefix + "401 Unauthorized", 1},
		{"additional error", "add", prefix + "i/o timeout\nError: another terminal failure", 1},
		{"other repository command", "remove", prefix + "i/o timeout", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			wrapper := filepath.Join(root, "helm-wrapper")
			realHelm := filepath.Join(root, "real helm")
			assert.NilError(t, os.WriteFile(wrapper, []byte(prerequisiteHelmDownloadRetry), 0o700))
			assert.NilError(t, os.WriteFile(realHelm, []byte(`#!/usr/bin/env bash
set -euo pipefail
[[ $1 == repo && $2 == "$TEST_COMMAND" && $3 == example && $4 == https://charts.example.test && $5 == --force-update ]]
printf 'call\n' >>"$TEST_ROOT/calls"
if [[ $(wc -l <"$TEST_ROOT/calls") -le 2 ]]; then
  printf '%s\n' "$TEST_MESSAGE" >&2
  exit 1
fi
`), 0o700))
			assert.NilError(t, os.WriteFile(filepath.Join(root, "sleep"), []byte("#!/usr/bin/env bash\nexit 0\n"), 0o700))
			cmd := exec.Command("bash", wrapper, "repo", test.command, "example", "https://charts.example.test", "--force-update")
			cmd.Env = append(os.Environ(), "PATH="+root+string(os.PathListSeparator)+os.Getenv("PATH"),
				"DANTE_NICO_HELM_BINARY="+realHelm, "DANTE_NICO_HELM_RETRY_DIR="+root,
				"DANTE_NICO_HELM_DOWNLOAD_ATTEMPTS=3", "DANTE_NICO_HELM_DOWNLOAD_DELAY=5",
				"TEST_ROOT="+root, "TEST_COMMAND="+test.command, "TEST_MESSAGE="+test.message)
			output, err := cmd.CombinedOutput()
			if test.calls == 3 {
				assert.NilError(t, err, string(output))
			} else {
				assert.Assert(t, err != nil, string(output))
			}
			calls, err := os.ReadFile(filepath.Join(root, "calls"))
			assert.NilError(t, err)
			assert.Equal(t, strings.Count(string(calls), "\n"), test.calls)
			assert.Assert(t, strings.Contains(string(output), test.message), "preserve original error evidence")
		})
	}
}

func TestPrerequisiteChartDownloadRetryBoundary(t *testing.T) {
	archiveError := "Error: failed to fetch https://charts.example.test/node-feature-discovery-chart-0.18.3.tgz : "
	for _, test := range []struct {
		name, message                   string
		failures, attempts, exit, calls int
		wantSuccess                     bool
	}{
		{"immediate success", "", 0, 3, 1, 1, true},
		{"504 recovery", archiveError + "504 Gateway Timeout", 2, 3, 1, 3, true},
		{"502 recovery", archiveError + "502 Bad Gateway", 1, 3, 1, 2, true},
		{"503 recovery", archiveError + "503 Service Unavailable", 1, 3, 1, 2, true},
		{"500 recovery", archiveError + "500 Internal Server Error", 1, 3, 1, 2, true},
		{"429 recovery", archiveError + "429 Too Many Requests", 1, 3, 1, 2, true},
		{"name resolution recovery", `Error: Get "https://charts.example.test/releases/download/chart-0.18.3/chart-0.18.3.tgz": dial tcp: lookup charts.example.test on 127.0.0.53:53: server misbehaving`, 1, 3, 1, 2, true},
		{"name server timeout recovery", `Error: Get "https://charts.example.test/chart-0.18.3.tgz": dial tcp: lookup charts.example.test on 127.0.0.53:53: read udp 127.0.0.1:41234->127.0.0.53:53: i/o timeout`, 1, 3, 1, 2, true},
		{"refused connection", `Error: Get "https://charts.example.test/chart-0.18.3.tgz": dial tcp 192.0.2.1:443: connect: connection refused`, 2, 3, 1, 1, false},
		{"retry exhaustion", archiveError + "504 Gateway Timeout", 5, 3, 1, 3, false},
		{"retries disabled", archiveError + "504 Gateway Timeout", 2, 1, 1, 1, false},
		{"unauthorized", archiveError + "401 Unauthorized", 2, 3, 1, 1, false},
		{"forbidden", archiveError + "403 Forbidden", 2, 3, 1, 1, false},
		{"not found", archiveError + "404 Not Found", 2, 3, 1, 1, false},
		{"TLS failure", "Error: Get https://charts.example.test/chart.tgz: x509: certificate signed by unknown authority", 2, 3, 1, 1, false},
		{"readiness failure", "Error: UPGRADE FAILED: context deadline exceeded", 2, 3, 1, 1, false},
		{"hook failure", "Error: INSTALLATION FAILED: failed post-install: 504 Gateway Timeout", 2, 3, 1, 1, false},
		{"API failure", "Error: Kubernetes cluster unreachable: 504 Gateway Timeout", 2, 3, 1, 1, false},
		{"nested download failure", "Error: UPGRADE FAILED: " + archiveError, 2, 3, 1, 1, false},
		{"additional terminal error", archiveError + "504 Gateway Timeout\nError: UPGRADE FAILED: hook failed", 2, 3, 1, 1, false},
		{"cancelled", archiveError + "504 Gateway Timeout", 2, 3, 130, 1, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			bin := filepath.Join(root, "bin with spaces")
			tmp := filepath.Join(root, "tmp")
			installer := filepath.Join(root, "helm-prereqs", "setup.sh")
			for _, dir := range []string{bin, tmp, filepath.Dir(installer)} {
				assert.NilError(t, os.MkdirAll(dir, 0o700))
			}
			writeScript := func(path, body string) {
				t.Helper()
				assert.NilError(t, os.WriteFile(path, []byte("#!/usr/bin/env bash\nset -euo pipefail\n"+body), 0o700))
			}
			writeScript(installer, `printf 'setup\n' >>"$NICO_TEST_RECORD/setup"
[[ $1 == -y && $2 == --skip-core && $3 == --skip-rest && $4 == 'fixture argument' ]]
helmfile sync -l name=previous-release
helmfile sync -l name=node-feature-discovery
printf 'done\n' >"$NICO_TEST_RECORD/done"
`)
			original, err := os.ReadFile(installer)
			assert.NilError(t, err)
			writeScript(filepath.Join(bin, "helmfile"), `release=${3#name=}
exec "$HELMFILE_HELM_BINARY" upgrade --install "$release" "nfd/$release" --version 0.18.3 --values "$NICO_TEST_RECORD/values with spaces.yaml"
`)
			writeScript(filepath.Join(bin, "custom helm"), `[[ $1 == upgrade && $2 == --install && $4 == "nfd/$3" && $5 == --version && $6 == 0.18.3 && $7 == --values && $8 == "$NICO_TEST_RECORD/values with spaces.yaml" ]]
[[ $KUBECONFIG == "$NICO_TEST_RECORD/kube config" ]]
printf 'call\n' >>"$NICO_TEST_RECORD/$3"
if [[ $3 == previous-release ]]; then exit 0; fi
calls=$(wc -l <"$NICO_TEST_RECORD/$3")
if ((calls <= NICO_TEST_FAILURES)); then
  printf '%s\n' "$NICO_TEST_ERROR" >&2
  exit "$NICO_TEST_EXIT"
fi
printf 'applied\n' >>"$NICO_TEST_RECORD/applied"
`)
			writeScript(filepath.Join(bin, "sleep"), `printf '%s\n' "$1" >>"$NICO_TEST_RECORD/delays"`)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("TMPDIR", tmp)
			result, err := NewClient(filepath.Join(root, "kube config")).DeployPrerequisites(PrerequisitesRequest{
				SourcePath: root, ExtraArgs: []string{"fixture argument"},
				ChartDownloadAttempts: test.attempts, ChartDownloadRetryDelay: 5 * time.Second,
				Environment: map[string]string{
					"HELMFILE_HELM_BINARY": filepath.Join(bin, "custom helm"),
					"NICO_TEST_RECORD":     root, "NICO_TEST_ERROR": test.message,
					"NICO_TEST_FAILURES": strconv.Itoa(test.failures), "NICO_TEST_EXIT": strconv.Itoa(test.exit),
				},
			})
			if test.wantSuccess {
				assert.NilError(t, err)
				assert.Assert(t, result.Managed)
			} else {
				assert.Assert(t, err != nil)
			}
			readCount := func(name string) int {
				data, readErr := os.ReadFile(filepath.Join(root, name))
				if os.IsNotExist(readErr) {
					return 0
				}
				assert.NilError(t, readErr)
				return strings.Count(string(data), "\n")
			}
			assert.Equal(t, readCount("setup"), 1)
			assert.Equal(t, readCount("previous-release"), 1)
			assert.Equal(t, readCount("node-feature-discovery"), test.calls)
			assert.Equal(t, readCount("delays"), test.calls-1)
			if test.calls == 3 {
				delays, readErr := os.ReadFile(filepath.Join(root, "delays"))
				assert.NilError(t, readErr)
				assert.Equal(t, string(delays), "5\n10\n")
			}
			if test.wantSuccess {
				assert.Equal(t, readCount("applied"), 1)
				assert.Equal(t, readCount("done"), 1)
			} else {
				assert.Equal(t, readCount("applied"), 0)
				assert.Equal(t, readCount("done"), 0)
			}
			after, readErr := os.ReadFile(installer)
			assert.NilError(t, readErr)
			assert.Equal(t, string(after), string(original))
			entries, readErr := os.ReadDir(tmp)
			assert.NilError(t, readErr)
			assert.Equal(t, len(entries), 0, "temporary Helm wrapper or stderr survived the operation")
		})
	}
}

func TestPrerequisiteDownloadsDryRunAndValidation(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	for _, request := range []PrerequisitesRequest{
		{SourcePath: "/srv/nico", ChartDownloadAttempts: -1},
		{SourcePath: "/srv/nico", ChartDownloadRetryDelay: -time.Second},
	} {
		_, err := NewRemoteClient(nil, "").DeployPrerequisites(request)
		assert.ErrorContains(t, err, "must be positive")
	}
	request := PrerequisitesRequest{SourcePath: "/srv/nico"}
	assert.NilError(t, normalizePrerequisiteDownloads(&request))
	assert.Equal(t, request.ChartDownloadAttempts, 3)
	assert.Equal(t, request.ChartDownloadRetryDelay, 5*time.Second)
	result, err := NewRemoteClient(nil, "/srv/kubeconfig").DeployPrerequisites(request)
	assert.NilError(t, err)
	assert.Assert(t, result.Managed)
	root := t.TempDir()
	installer := filepath.Join(root, "helm-prereqs", "setup.sh")
	assert.NilError(t, os.MkdirAll(filepath.Dir(installer), 0o700))
	assert.NilError(t, os.WriteFile(installer, []byte("exit 99\n"), 0o700))
	_, err = NewClient("").DeployPrerequisites(PrerequisitesRequest{SourcePath: root})
	assert.NilError(t, err)
	// Dry-run records caller-selected files without requiring remote files locally.
	_, err = NewRemoteClient(nil, "").DeployPrerequisites(PrerequisitesRequest{SourcePath: "/srv/nico", Releases: map[string]nicotypes.PrerequisiteReleaseValues{"cert-manager": {ValuesFiles: []string{"/srv/nico-runtime-images.yaml"}}}})
	assert.NilError(t, err)
	for _, releases := range []map[string]nicotypes.PrerequisiteReleaseValues{
		{"unknown": {}}, {"vault": {ValuesFiles: []string{"relative.yaml"}}}, {"metallb": {ValuesFiles: []string{"/a/../values.yaml"}}},
		{"vault": {ValuesFiles: []string{"/values.yaml", "/values.yaml"}}}, {"vault": {ValuesFiles: []string{"/values\n.yaml"}}},
	} {
		_, err := NewRemoteClient(nil, "").DeployPrerequisites(PrerequisitesRequest{SourcePath: "/srv/nico", Releases: releases})
		assert.Assert(t, err != nil)
	}
}

func TestPrerequisiteValuesPreflightRunsBeforeInstaller(t *testing.T) {
	root := t.TempDir()
	installer := filepath.Join(root, "helm-prereqs", "setup.sh")
	assert.NilError(t, os.MkdirAll(filepath.Dir(installer), 0o700))
	assert.NilError(t, os.WriteFile(installer, []byte("#!/bin/sh\ntouch \"$TEST_CALLED\"\n"), 0o700))
	request := PrerequisitesRequest{SourcePath: root, ChartDownloadAttempts: 1, Releases: map[string]nicotypes.PrerequisiteReleaseValues{"kamaji": {ValuesFiles: []string{filepath.Join(root, "missing.yaml")}}}}
	command := exec.Command("bash", "-c", prerequisiteInstallerScript(installer, nil, request))
	command.Env = append(os.Environ(), "TEST_CALLED="+filepath.Join(root, "called"))
	output, err := command.CombinedOutput()
	assert.Assert(t, err != nil)
	assert.Assert(t, strings.Contains(string(output), "values file missing or unreadable"))
	_, err = os.Stat(filepath.Join(root, "called"))
	assert.Assert(t, os.IsNotExist(err))
}

// Helmfile adds each repository once per release sync; only the first add in
// a setup run reaches Helm, and a failed add is attempted again.
func TestPrerequisiteRepositoryIsAddedOncePerSetupRun(t *testing.T) {
	root := t.TempDir()
	log := filepath.Join(root, "helm.log")
	for name, body := range map[string]string{
		"helm":    "#!/bin/sh\nprintf '%s\\n' \"$*\" >>'" + log + "'\n[ \"$3\" != broken ]\n",
		"wrapper": prerequisiteHelmDownloadRetry,
	} {
		assert.NilError(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0700))
	}
	run := func(expectSuccess bool, args ...string) {
		t.Helper()
		command := exec.Command("bash", append([]string{filepath.Join(root, "wrapper")}, args...)...)
		command.Env = append(os.Environ(), "PATH="+root+":"+os.Getenv("PATH"), "DANTE_NICO_HELM_BINARY="+filepath.Join(root, "helm"), "DANTE_NICO_HELM_RETRY_DIR="+root, "DANTE_NICO_HELM_DOWNLOAD_ATTEMPTS=1", "DANTE_NICO_HELM_DOWNLOAD_DELAY=0")
		output, err := command.CombinedOutput()
		assert.Equal(t, err == nil, expectSuccess, string(output))
	}
	run(true, "repo", "add", "jetstack", "https://charts.jetstack.io")
	run(true, "repo", "add", "jetstack", "https://charts.jetstack.io")
	run(true, "repo", "add", "argo", "https://argoproj.github.io/argo-helm")
	run(false, "repo", "add", "broken", "https://charts.example.invalid")
	run(false, "repo", "add", "broken", "https://charts.example.invalid")
	calls, err := os.ReadFile(log)
	assert.NilError(t, err)
	assert.Equal(t, string(calls), "repo add jetstack https://charts.jetstack.io\nrepo add argo https://argoproj.github.io/argo-helm\nrepo add broken https://charts.example.invalid\nrepo add broken https://charts.example.invalid\n")
}
