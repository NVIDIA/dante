// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagecache

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
			cmd := exec.Command("bash", "-c", ShellHelpers()+"\ndante_pull_cached_image registry.example/ns/app:v1 linux/arm64 local-app:v1")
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
