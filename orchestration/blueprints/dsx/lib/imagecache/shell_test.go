// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagecache

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRegistryLookupDoesNotBuildOnErrors(t *testing.T) {
	for _, tc := range []struct {
		name, message       string
		inspect, pull, exit int
		expectPull          bool
	}{
		{"cached", "", 0, 0, 0, true},
		{"absent", "manifest unknown: manifest unknown", 1, 0, 3, false},
		{"absentDocker", "no such manifest: registry.example/ns/app:v1", 1, 0, 3, false},
		{"denied", "unauthorized: authentication required", 1, 0, 1, false},
		{"deniedWithMissing", "unauthorized: manifest unknown", 1, 0, 1, false},
		{"http401WithMissing", "HTTP status: 401: manifest unknown", 1, 0, 1, false},
		{"http403WithMissing", "HTTP/1.1 403\nmanifest unknown", 1, 0, 1, false},
		{"status429WithMissing", "unexpected status code=429: manifest unknown", 1, 0, 1, false},
		{"http500WithMissing", "HTTP 500: manifest_unknown", 1, 0, 1, false},
		{"status503WithMissing", "status code:503; no such manifest", 1, 0, 1, false},
		{"head403WithMissing", "unexpected status from HEAD request to https://registry.example:5000/v2/app/manifests/v1: 403\nmanifest unknown", 1, 0, 1, false},
		{"get502WithMissing", "unexpected status from GET request to https://registry.example/v2/app/manifests/v1: 502\nno such manifest", 1, 0, 1, false},
		{"multipleStatusesWithMissing", "HTTP/2 404\nHTTP/2 503\nmanifest unknown", 1, 0, 1, false},
		{"redirectWithMissing", "unexpected status: 307; manifest unknown", 1, 0, 1, false},
		{"http404Missing", "HTTP/1.1 404: manifest unknown", 1, 0, 3, false},
		{"head404Missing", "unexpected status from HEAD request to https://registry.example:5000/v2/app/manifests/503: 404\nmanifest unknown", 1, 0, 3, false},
		{"http404WithoutMissing", "HTTP status code: 404", 1, 0, 1, false},
		{"numericImageTag", "no such manifest: registry.example/ns/app:503", 1, 0, 3, false},
		{"numericRegistryPort", "manifest unknown: registry.example:500/ns/app:401", 1, 0, 3, false},
		{"statusImageName", "no such manifest: registry.example/ns/status:403", 1, 0, 3, false},
		{"httpImageName", "no such manifest: registry.example/ns/http:500", 1, 0, 3, false},
		{"bareStatusImageName", "no such manifest: status:403", 1, 0, 3, false},
		{"bareHTTPImageName", "no such manifest: http:500", 1, 0, 3, false},
		{"numericImagePath", "manifest unknown: registry.example/http/503/status/401:403", 1, 0, 3, false},
		{"network", "connection refused", 1, 0, 1, false},
		{"rateLimited", "429 Too Many Requests", 1, 0, 1, false},
		{"pullFailure", "", 0, 1, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			logPath := filepath.Join(dir, "calls")
			script := "#!/bin/bash\nprintf '%s\\n' \"$*\" >> \"$TEST_CALLS\"\ncase \"$1\" in\n manifest) printf '%s\\n' \"$TEST_ERROR\" >&2; exit \"$TEST_INSPECT\";;\n pull) exit \"$TEST_PULL\";;\n image) printf 'linux/arm64\\n';;\nesac\n"
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("bash", "-c", ShellHelpers()+"\nsleep() { :; }\ndante_pull_cached_image registry.example/ns/app:v1 linux/arm64 local-app:v1")
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TEST_CALLS="+logPath, "TEST_ERROR="+tc.message, "TEST_INSPECT="+string(rune('0'+tc.inspect)), "TEST_PULL="+string(rune('0'+tc.pull)))
			out, err := cmd.CombinedOutput()
			status := 0
			if e, ok := err.(*exec.ExitError); ok {
				status = e.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if status != tc.exit {
				t.Fatalf("status %d, want %d: %s", status, tc.exit, out)
			}
			calls, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(calls), "pull --platform") != tc.expectPull {
				t.Fatalf("unexpected calls: %s", calls)
			}
			if tc.exit != 0 && strings.Contains(string(calls), "tag ") {
				t.Fatal("tagged a failed pull")
			}
		})
	}
}

func TestSuccessfulPullWithWrongPlatformCannotBeUsed(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls")
	script := `#!/bin/bash
printf '%s\n' "$*" >> "$TEST_CALLS"
case "$1" in
 manifest|pull) exit 0 ;;
 image) printf 'linux/arm64\n' ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-c", ShellHelpers()+"\ndante_pull_cached_image registry.example/ns/compiler:v1 linux/amd64 local-compiler:v1")
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TEST_CALLS="+logPath)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "has platform linux/arm64; required linux/amd64") {
		t.Fatalf("mismatched image accepted: err=%v output=%s", err, out)
	}
	calls, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(calls), "tag ") {
		t.Fatal("mismatched image was tagged for use")
	}
}

func TestSelectedPlatformInspectionAndLegacyCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name, help, versions, selected, legacy string
		inspectFails, wantSelected, wantError  bool
	}{
		{name: "cached native sibling", help: "  --platform string", versions: "1.56 1.56", selected: "linux/amd64", legacy: "linux/arm64", wantSelected: true},
		{name: "old CLI", help: "  --format string", legacy: "linux/amd64"},
		{name: "old daemon", help: "  --platform string", versions: "1.56 1.48", legacy: "linux/amd64"},
		{name: "API override", help: "  --platform string", versions: "1.48 1.56", legacy: "linux/amd64"},
		{name: "supported API boundary", help: "  --platform string", versions: "1.49 1.49", selected: "linux/amd64", legacy: "linux/arm64", wantSelected: true},
		{name: "wrong single platform", help: "  --platform string", versions: "1.56 1.56", selected: "linux/arm64", wantSelected: true, wantError: true},
		{name: "selected platform unavailable", help: "  --platform string", versions: "1.56 1.56", legacy: "linux/amd64", inspectFails: true, wantSelected: true, wantError: true},
		{name: "legacy wrong platform", help: "  --format string", legacy: "linux/arm64", wantError: true},
		{name: "invalid API response", help: "  --platform string", versions: "unknown 1.56", legacy: "linux/amd64", wantError: true},
		{name: "malformed numeric API", help: "  --platform string", versions: "156 1.56", legacy: "linux/amd64", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			calls := filepath.Join(dir, "calls")
			fake := `#!/bin/sh
printf '%s\n' "$*" >>"$TEST_CALLS"
case "$1 $2" in
 'manifest inspect') exit 0 ;;
 'version --format') printf '%s\n' "$TEST_API_VERSIONS" ;;
 'image inspect')
   case "$3" in
     --help) printf '%s\n' "$TEST_INSPECT_HELP" ;;
     --platform)
       [ "$TEST_INSPECT_FAILURE" != true ] || { echo 'requested platform is unavailable' >&2; exit 1; }
       printf '%s\n' "$TEST_SELECTED_PLATFORM" ;;
     --format) printf '%s\n' "$TEST_LEGACY_PLATFORM" ;;
     *) exit 2 ;;
   esac ;;
esac
`
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fake), 0700); err != nil {
				t.Fatal(err)
			}
			// Two pulls in one process also verify capability discovery is cached.
			cmd := exec.Command("sh", "-c", ShellHelpers()+"\nset -e\ndante_pull_cached_image registry.example/multi:v1 linux/amd64 local:v1\ndante_pull_cached_image registry.example/multi:v2 linux/amd64 local:v2\n")
			failure := "false"
			if tc.inspectFails {
				failure = "true"
			}
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TEST_CALLS="+calls,
				"TEST_INSPECT_HELP="+tc.help, "TEST_API_VERSIONS="+tc.versions, "TEST_SELECTED_PLATFORM="+tc.selected, "TEST_LEGACY_PLATFORM="+tc.legacy, "TEST_INSPECT_FAILURE="+failure)
			out, err := cmd.CombinedOutput()
			if (err != nil) != tc.wantError {
				t.Fatalf("unexpected selected-platform result: %v %s", err, out)
			}
			data, err := os.ReadFile(calls)
			if err != nil {
				t.Fatal(err)
			}
			commands := string(data)
			if strings.Contains(commands, "image inspect --platform linux/amd64 --format") != tc.wantSelected {
				t.Fatalf("wrong platform inspection capability: %s", commands)
			}
			if tc.wantSelected && strings.Contains(commands, "image inspect --format") {
				t.Fatalf("selected-platform inspection fell back to a sibling: %s", commands)
			}
			if tc.wantError && strings.Contains(commands, "tag ") {
				t.Fatalf("failed platform validation tagged an image: %s", commands)
			}
			if !tc.wantError && strings.Count(commands, "image inspect --help\n") != 1 {
				t.Fatalf("capability discovery was not cached: %s", commands)
			}
			if strings.Contains(tc.help, "--platform") && strings.Count(commands, "version --format") != 1 {
				t.Fatalf("API discovery was not cached: %s", commands)
			}
		})
	}
}

const tokenServiceUnavailable = `Error response from daemon: unknown: failed to resolve reference "nvcr.io/example/team/mono-settings:v1.1.0-rc.11": failed to authorize: failed to fetch oauth token: unexpected status from POST request to https://nvcr.io/proxy_auth: 503 Service Unavailable`

func TestRegistryRetriesAreBoundedAndPreserveMissingAndCancellation(t *testing.T) {
	for _, tc := range []struct {
		name, operation, initial, final                                   string
		failures, initialStatus, finalStatus, sleepStatus, attempts, exit int
		delays                                                            string
	}{
		{name: "token service recovers on fifth pull", operation: "pull", initial: tokenServiceUnavailable, failures: 4, attempts: 5, delays: "2\n4\n8\n16\n"},
		{name: "token service exhausts pull", operation: "pull", initial: tokenServiceUnavailable, failures: 5, attempts: 5, exit: 1, delays: "2\n4\n8\n16\n"},
		{name: "manifest service recovers", operation: "manifest", initial: tokenServiceUnavailable, failures: 1, attempts: 2, delays: "2\n"},
		{name: "manifest missing after retry", operation: "manifest", initial: tokenServiceUnavailable, failures: 1, final: "HTTP/1.1 404: manifest unknown", finalStatus: 1, attempts: 2, exit: 3, delays: "2\n"},
		{name: "POST failure with missing phrase remains an error", operation: "manifest", initial: tokenServiceUnavailable + "; manifest unknown", failures: 5, attempts: 5, exit: 1, delays: "2\n4\n8\n16\n"},
		{name: "bare transient status with missing phrase remains an error", operation: "manifest", initial: "503 Service Unavailable: manifest unknown", failures: 5, attempts: 5, exit: 1, delays: "2\n4\n8\n16\n"},
		{name: "transport failure with missing phrase remains an error", operation: "manifest", initial: "unexpected EOF; manifest unknown", failures: 5, attempts: 5, exit: 1, delays: "2\n4\n8\n16\n"},
		{name: "cancelled manifest lookup is not a miss", operation: "manifest", initial: "context canceled; manifest unknown", failures: 1, attempts: 1, exit: 1},
		{name: "auth denial after retry stops", operation: "manifest", initial: tokenServiceUnavailable, failures: 1, final: "HTTP/1.1 401: unauthorized", finalStatus: 1, attempts: 2, exit: 1, delays: "2\n"},
		{name: "push recovers", operation: "push", initial: "unexpected EOF", failures: 1, attempts: 2, delays: "2\n"},
		{name: "push exhausts", operation: "push", initial: "unexpected HTTP status: 502 Bad Gateway", failures: 5, attempts: 5, exit: 1, delays: "2\n4\n8\n16\n"},
		{name: "cancelled Docker is not retried", operation: "pull", initial: tokenServiceUnavailable, failures: 1, initialStatus: 130, attempts: 1, exit: 130},
		{name: "signaled Docker is not retried", operation: "pull", initial: tokenServiceUnavailable, failures: 1, initialStatus: -1, attempts: 1, exit: 143},
		{name: "cancelled sleep stops retries", operation: "pull", initial: tokenServiceUnavailable, failures: 1, sleepStatus: 143, attempts: 1, exit: 143, delays: "2\n"},
	} {
		for _, shell := range []string{"bash", "sh"} {
			t.Run(tc.name+"/"+shell, func(t *testing.T) {
				dir := t.TempDir()
				fake := `#!/bin/sh
printf '%s\n' "$*" >> "$TEST_ROOT/calls"
if [ "$1" != "$TEST_OPERATION" ]; then
  if [ "$TEST_OPERATION" = push ] && [ "$1" = manifest ]; then
    echo 'manifest unknown' >&2
    exit 1
  fi
  exit 0
fi
count=0
[ ! -f "$TEST_ROOT/count" ] || count=$(cat "$TEST_ROOT/count")
count=$((count + 1))
printf '%s\n' "$count" > "$TEST_ROOT/count"
printf 'streaming %s %s\n' "$1" "$count"
if [ "$count" -le "$TEST_FAILURES" ]; then
  printf '%s\n' "$TEST_INITIAL" >&2
  [ "$TEST_INITIAL_STATUS" != -1 ] || kill -TERM $$
  exit "$TEST_INITIAL_STATUS"
fi
printf '%s\n' "$TEST_FINAL" >&2
exit "$TEST_FINAL_STATUS"
`
				if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fake), 0700); err != nil {
					t.Fatal(err)
				}
				sleep := "#!/bin/sh\nprintf '%s\\n' \"$1\" >> \"$TEST_ROOT/delays\"\nexit \"$TEST_SLEEP_STATUS\"\n"
				if err := os.WriteFile(filepath.Join(dir, "sleep"), []byte(sleep), 0700); err != nil {
					t.Fatal(err)
				}
				invocation := "dante_pull_cached_image nvcr.io/example/team/image:1 '' local:1"
				if tc.operation == "push" {
					invocation = "dante_publish_cached_image local:1 nvcr.io/example/team/image:1"
				}
				initialStatus := tc.initialStatus
				if initialStatus == 0 {
					initialStatus = 1
				}
				cmd := exec.Command(shell, "-c", ShellHelpers()+"\n"+invocation)
				cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TEST_ROOT="+dir,
					"TEST_OPERATION="+tc.operation, "TEST_INITIAL="+tc.initial, "TEST_FINAL="+tc.final,
					"TEST_FAILURES="+strconv.Itoa(tc.failures), "TEST_INITIAL_STATUS="+strconv.Itoa(initialStatus),
					"TEST_FINAL_STATUS="+strconv.Itoa(tc.finalStatus), "TEST_SLEEP_STATUS="+strconv.Itoa(tc.sleepStatus))
				out, err := cmd.CombinedOutput()
				status := 0
				if exit, ok := err.(*exec.ExitError); ok {
					status = exit.ExitCode()
				} else if err != nil {
					t.Fatal(err)
				}
				if status != tc.exit {
					t.Fatalf("status %d, want %d: %s", status, tc.exit, out)
				}
				count, err := os.ReadFile(filepath.Join(dir, "count"))
				if err != nil || strings.TrimSpace(string(count)) != strconv.Itoa(tc.attempts) {
					t.Fatalf("attempts %q, want %d: %v\n%s", count, tc.attempts, err, out)
				}
				delays, err := os.ReadFile(filepath.Join(dir, "delays"))
				if err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
				if string(delays) != tc.delays {
					t.Fatalf("delays %q, want %q", delays, tc.delays)
				}
				calls, err := os.ReadFile(filepath.Join(dir, "calls"))
				if err != nil {
					t.Fatal(err)
				}
				if tc.operation == "manifest" && tc.exit != 0 && strings.Contains(string(calls), "pull ") {
					t.Fatalf("failed lookup attempted a pull: %s", calls)
				}
				if tc.operation != "push" && tc.exit != 0 && strings.Contains(string(calls), "tag ") {
					t.Fatalf("failed pull was tagged: %s", calls)
				}
				if tc.operation != "manifest" && !strings.Contains(string(out), "streaming "+tc.operation+" 1") {
					t.Fatalf("lost command stdout: %s", out)
				}
			})
		}
	}
}

func TestRegistryRetryClassification(t *testing.T) {
	for _, tc := range []struct {
		message string
		retry   bool
	}{
		{tokenServiceUnavailable, true},
		{"HTTP/1.1 408 Request Timeout", true},
		{"unexpected status code=429: manifest unknown", true},
		{"HTTP 500: manifest_unknown", true},
		{"unexpected status from GET request to https://registry.example/v2/a: 502", true},
		{"status code:503; no such manifest", true},
		{"HTTP/2 504 Gateway Timeout", true},
		{"429 Too Many Requests", true},
		{"net/http: TLS handshake timeout", true},
		{"dial tcp: i/o timeout", true},
		{"context deadline exceeded", true},
		{"network unreachable", true},
		{"connection reset by peer", true},
		{"connection refused", true},
		{"unexpected EOF", true},
		{"Get https://nvcr.io/v2/: EOF", true},
		{"temporary failure in name resolution", true},
		{"HTTP 401 unauthorized: HTTP 503 Service Unavailable", false},
		{"status code:403: timeout", false},
		{"HTTP 404: manifest unknown", false},
		{"unauthorized: authentication required", false},
		{"requested access to the resource is denied", false},
		{"x509: certificate signed by unknown authority: timeout", false},
		{"digest mismatch: unexpected EOF", false},
		{"digest verification failed: timeout", false},
		{"unexpected content digest: timeout", false},
		{"invalid reference format: timeout", false},
		{"invalid manifest: timeout", false},
		{"invalid config: timeout", false},
		{"unknown flag: --platform: timeout", false},
		{"no matching manifest for linux/amd64: timeout", false},
		{"no image found in manifest list: timeout", false},
		{"wrong platform: timeout", false},
		{"unsupported platform: timeout", false},
		{"context canceled: timeout", false},
		{"Cannot connect to the Docker daemon: connection refused", false},
		{"no such host", false},
		{"no such host: timeout", false},
		{"no such manifest: registry.example/ns/app:503", false},
		{"manifest unknown: registry.example:500/ns/app:401", false},
		{"no such manifest: registry.example/ns/status:503", false},
		{"no such manifest: registry.example/ns/http:500", false},
		{"unexpected status: 307; manifest unknown", false},
	} {
		t.Run(tc.message, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "error")
			if err := os.WriteFile(path, []byte(tc.message), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("sh", "-c", ShellHelpers()+"\ndante_registry_transient_failure \"$TEST_ERROR_FILE\"")
			cmd.Env = append(os.Environ(), "TEST_ERROR_FILE="+path)
			out, err := cmd.CombinedOutput()
			if (err == nil) != tc.retry {
				t.Fatalf("retry=%v, want %v: %s", err == nil, tc.retry, out)
			}
		})
	}
}

func TestRegistryRetryStreamsCommandStdout(t *testing.T) {
	dir := t.TempDir()
	fake := `#!/bin/sh
if [ "$1" = pull ]; then
  printf 'layer progress\n'
  attempts=0
  while [ ! -f "$TEST_ROOT/received" ]; do
    attempts=$((attempts + 1))
    [ "$attempts" -lt 200 ] || exit 42
    sleep 0.01
  done
fi
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", ShellHelpers()+"\ndante_pull_cached_image nvcr.io/example/team/image:1")
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TEST_ROOT="+dir)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || line != "layer progress\n" {
		t.Fatalf("did not stream live pull output: %q %v", line, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "received"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPManifestLookupIsRestrictedToSelectedRegistry(t *testing.T) {
	for _, test := range []struct{ image, want string }{
		{"spark:5000/nico:v1", "manifest inspect --insecure spark:5000/nico:v1"},
		{"nvcr.io/team/nico:v1", "manifest inspect nvcr.io/team/nico:v1"},
		{"spark:50001/nico:v1", "manifest inspect spark:50001/nico:v1"},
	} {
		script := ShellHelpersForInsecureRegistry("spark:5000") + "\ndocker() { printf '%s\\n' \"$*\"; }; dante_registry_inspect_selected " + test.image
		output, err := exec.Command("bash", "-c", script).CombinedOutput()
		if err != nil || strings.TrimSpace(string(output)) != test.want {
			t.Fatalf("%s: %s %v", test.image, output, err)
		}
	}
}
