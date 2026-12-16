// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestCachedNICoBuildPreservesExistingTagsAndAllPlatforms(t *testing.T) {
	for _, mode := range []string{"hit", "missing", "denied", "network", "platform", "partial-index", "missing-platform"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			log := filepath.Join(dir, "commands")
			docker := `#!/bin/bash
printf 'docker %s\n' "$*" >>"$CACHE_TEST_LOG"
if [[ $1 == manifest && $3 == *'/nico-rest-api:'* ]]; then
 case "$CACHE_TEST_MODE" in
 missing) echo 'manifest unknown' >&2; exit 1;;
 denied) echo 'unauthorized: authentication required' >&2; exit 1;;
 network) echo 'connection refused' >&2; exit 1;;
 esac
fi
`
			skopeo := `#!/bin/bash
printf 'skopeo %s\n' "$*" >>"$CACHE_TEST_LOG"
if [[ $1 == inspect ]]; then
 requested_arch=
 reference=${@: -1}
 while [[ $# -gt 0 ]]; do
   if [[ $1 == --override-arch ]]; then requested_arch=$2; break; fi
   shift
 done
 if [[ $CACHE_TEST_MODE == platform && $reference == *'/carbide-pxe-builder:'* ]]; then
   printf 'linux/amd64\n'
 elif [[ $requested_arch == arm64 && $reference == *'/nico-rest-api:'* && $CACHE_TEST_MODE == partial-index ]]; then
   printf 'linux/amd64\n'
 elif [[ $requested_arch == arm64 && $reference == *'/nico-rest-api:'* && $CACHE_TEST_MODE == missing-platform ]]; then
   echo 'no image found in image index for architecture arm64' >&2
   exit 1
 else
   printf 'linux/%s\n' "$requested_arch"
 fi
fi
`
			for name, body := range map[string]string{"docker": docker, "skopeo": skopeo} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0755); err != nil {
					t.Fatal(err)
				}
			}
			req := BuildImagesRequest{Registry: "localhost:5000/nico", Tag: "source-sha", Target: "images-all", RegistryInsecure: true, ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
			inventory, err := ImageInventory(req)
			if err != nil {
				t.Fatal(err)
			}
			script, err := renderCachedBuild(req, "arm64", "printf 'BUILD\\n' >>\"$CACHE_TEST_LOG\"\n")
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("bash", "-c", script)
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "CACHE_TEST_LOG="+log, "CACHE_TEST_MODE="+mode)
			output, err := cmd.CombinedOutput()
			failed := mode == "denied" || mode == "network" || mode == "platform" || mode == "partial-index" || mode == "missing-platform"
			if (err != nil) != failed {
				t.Fatalf("unexpected result: %v %s", err, output)
			}
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			commands := string(data)
			if strings.Contains(commands, "BUILD\n") != (mode == "missing") {
				t.Fatalf("wrong source fallback:\n%s", commands)
			}
			if mode == "hit" {
				for _, arch := range []string{"amd64", "arm64"} {
					if !strings.Contains(commands, "--override-os linux --override-arch "+arch+" --format {{.Os}}/{{.Architecture}} docker://nvcr.io/org/team/nico-rest-api:source-sha") {
						t.Fatalf("multiarch cache accepted without validating %s", arch)
					}
				}
			}
			var publications, mirrors, stagingPushes int
			for _, line := range strings.Split(commands, "\n") {
				if !strings.HasPrefix(line, "skopeo copy ") {
					continue
				}
				if strings.Contains(line, "docker-daemon:") {
					stagingPushes++
					if line != "skopeo copy --dest-no-creds --dest-tls-verify=false docker-daemon:localhost:5000/nico/machine-validation-runner:source-sha docker://localhost:5000/nico/machine-validation-runner:source-sha" {
						t.Fatalf("incorrect source staging transport: %s", line)
					}
					continue
				}
				if !strings.Contains(line, "copy --all --authfile") {
					t.Fatalf("platforms/auth omitted: %s", line)
				}
				if strings.Contains(line, "--src-tls-verify=false") {
					publications++
					if !strings.HasSuffix(line, "docker://nvcr.io/org/team/nico-rest-api:source-sha") {
						t.Fatalf("overwrote cached member: %s", line)
					}
				} else {
					mirrors++
					if !strings.Contains(line, "--dest-tls-verify=false") {
						t.Fatalf("missing staging TLS setting: %s", line)
					}
				}
			}
			if mode == "missing" && (publications != 1 || mirrors != len(inventory)-1) {
				t.Fatalf("wrong copies: publications=%d mirrors=%d", publications, mirrors)
			}
			if mode == "hit" && (publications != 0 || mirrors != len(inventory)) {
				t.Fatalf("wrong cache hit copies: publications=%d mirrors=%d", publications, mirrors)
			}
			if (stagingPushes == 1) != (mode == "missing") || stagingPushes > 1 {
				t.Fatalf("incorrect number of source staging uploads: %d", stagingPushes)
			}
			if failed && (publications != 0 || mirrors != 0) {
				t.Fatal("registry failure performed copies")
			}
		})
	}
}

func TestCompilerInventorySeparatesNativeAndTargetPlatforms(t *testing.T) {
	for _, architecture := range []string{"arm64", "amd64"} {
		specs, err := ImageInventory(BuildImagesRequest{Target: "images-all", Architecture: architecture, Tag: "source", DPFEnabled: true})
		if err != nil {
			t.Fatal(err)
		}
		platforms := map[string]string{}
		for _, spec := range specs {
			platforms[spec.Key] = spec.Platform
		}
		for _, key := range []string{"nico-pxe-builder", "nico-dpf-arm64-builder"} {
			if platforms[key] != "linux/"+architecture {
				t.Errorf("%s on %s: got %s", key, architecture, platforms[key])
			}
		}
		for _, key := range []string{"nico-dpf-build-artifacts", "nico-dpf-forge-dpu-agent", "nico-dpf-forge-dhcp-server"} {
			if platforms[key] != "linux/arm64" {
				t.Errorf("ARM64 output %s advertised %s", key, platforms[key])
			}
		}
	}
}

func TestDPFInventoryIncludesScoutArtifactAndDistinctVariants(t *testing.T) {
	specs, err := ImageInventory(BuildImagesRequest{Target: "images", Tag: "abcdef", DPFEnabled: true, SourceRevision: strings.Repeat("a", 40), ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, spec := range specs {
		seen[spec.Key] = true
	}
	for _, key := range []string{"nico-dpf-forge-dpu-agent", "nico-dpf-build-artifacts"} {
		if !seen[key] {
			t.Fatalf("missing %s", key)
		}
	}
}

func TestCachedDPFArtifactExtractionUsesSelectedImage(t *testing.T) {
	for _, tc := range []struct {
		mode, artifact string
		build, failed  bool
	}{
		{mode: "hit", artifact: "cached"},
		{mode: "other-miss", artifact: "cached", build: true},
		{mode: "artifact-miss", artifact: "built", build: true},
		{mode: "pull-denied", failed: true},
		{mode: "pull-network", failed: true},
		{mode: "cached-platform", failed: true},
		{mode: "built-platform", build: true, failed: true},
		{mode: "copy-failed", failed: true},
		{mode: "staging-runner-failed", build: true, failed: true},
		{mode: "staging-compiler-failed", build: true, failed: true},
		{mode: "staging-artifact-failed", build: true, failed: true},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			dir := t.TempDir()
			root := filepath.Join(dir, "source")
			release := filepath.Join(root, "target-arm64-local/aarch64-unknown-linux-gnu/release")
			if err := os.MkdirAll(filepath.Join(root, "bluefield/charts"), 0755); err != nil {
				t.Fatal(err)
			}
			const docker = `#!/bin/bash
set -eu
printf 'docker %s\n' "$*" >>"$CACHE_TEST_LOG"
if [[ $1 == manifest ]]; then
 if [[ $3 == */nico-rest-api:* && $CACHE_TEST_MODE == other-miss ]] ||
    [[ $3 == */build-artifacts:* && ( $CACHE_TEST_MODE == artifact-miss || $CACHE_TEST_MODE == built-platform || $CACHE_TEST_MODE == staging-* ) ]]; then
   echo 'manifest unknown' >&2; exit 1
 fi
elif [[ $1 == pull ]]; then
 [[ ${@: -1} == nvcr.io/org/team/build-artifacts:source-sha ]] || { echo 'Docker attempted a staging-registry pull' >&2; exit 98; }
 case "$CACHE_TEST_MODE" in
 pull-denied) echo 'unauthorized: authentication required' >&2; exit 1;;
 pull-network) echo 'connection reset by peer' >&2; exit 1;;
 esac
elif [[ $1 == image && $2 == inspect ]]; then
 if [[ $3 == --help ]]; then printf '  --platform string  Inspect selected image platform\n'; exit 0; fi
 [[ $3 == --platform && $4 == linux/arm64 ]] || { echo 'Unqualified Docker inspect' >&2; exit 97; }
 if [[ $CACHE_TEST_MODE == cached-platform || $CACHE_TEST_MODE == built-platform ]]; then
   echo linux/amd64
 else
   echo linux/arm64
 fi
elif [[ $1 == push ]]; then
 echo 'Source staging used Docker TLS instead of its configured transport' >&2; exit 93
elif [[ $1 == version ]]; then
 echo '1.54 1.54'
elif [[ $1 == create ]]; then
 [[ $2 == --pull=never && $3 == --platform && $4 == linux/arm64 ]] || exit 96
 case "$5" in
 nvcr.io/org/team/build-artifacts:source-sha) container=cached;;
 192.0.2.10:5000/nico/nico-dpf-build-artifacts:source-sha)
   [[ -f $CACHE_TEST_BUILT ]] || exit 95
   container=built;;
 *) exit 94;;
 esac
 printf '%s' "$container" >"$CACHE_TEST_CONTAINER"
 printf '%s\n' "$container"
elif [[ $1 == cp ]]; then
 if [[ $CACHE_TEST_MODE == copy-failed ]]; then echo 'copy failed' >&2; exit 17; fi
 printf '%s' "${2%%:*}" >"$3/forge-scout"
elif [[ $1 == rm ]]; then
 rm -f "$CACHE_TEST_CONTAINER"
elif [[ $1 == build ]]; then
 printf '%s' "${@: -1}" >"$CACHE_TEST_ARTIFACT_WORKDIR"
 cat >/dev/null
fi
`
			const skopeo = `#!/bin/bash
set -eu
printf 'skopeo %s\n' "$*" >>"$CACHE_TEST_LOG"
if [[ $1 == inspect ]]; then
 while [[ $# -gt 0 ]]; do
   if [[ $1 == --override-arch ]]; then printf 'linux/%s\n' "$2"; exit 0; fi
   shift
 done
 exit 92
elif [[ $1 == copy && $* == *docker-daemon:* ]]; then
 [[ $2 == --dest-no-creds && $3 == --dest-tls-verify=false ]] || exit 91
 [[ $4 == docker-daemon:192.0.2.10:5000/nico/* && $5 == docker://192.0.2.10:5000/nico/* && $# == 5 ]] || exit 90
 case "$CACHE_TEST_MODE:$5" in
 staging-runner-failed:*/machine-validation-runner:*) exit 31;;
 staging-compiler-failed:*/nico-dpf-arm64-builder:*) exit 32;;
 staging-artifact-failed:*/nico-dpf-build-artifacts:*) exit 33;;
 esac
fi
`
			for name, body := range map[string]string{"git": "#!/bin/bash\nif [[ $3 == rev-parse ]]; then printf '%s\\n' " + strings.Repeat("a", 40) + "; fi\n", "docker": docker, "skopeo": skopeo, "helm": "#!/bin/bash\nexit 0\n", "python3": "#!/bin/bash\nexit 0\n"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0755); err != nil {
					t.Fatal(err)
				}
			}
			req := BuildImagesRequest{SourcePath: root, Registry: "192.0.2.10:5000/nico", Tag: "source-sha", Target: "images-all", RegistryInsecure: true, DPFEnabled: true, SourceRevision: strings.Repeat("a", 40), DPFChartVersion: "0.1.0", BuilderName: "test-builder", ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
			build := `printf 'BUILD\n' >>"$CACHE_TEST_LOG"
touch "$CACHE_TEST_BUILT"
mkdir -p "$CACHE_TEST_RELEASE"
for binary in forge-scout forge-dpu-agent forge-dhcp-server carbide-fmds; do
 printf 'grouped-build' >"$CACHE_TEST_RELEASE/$binary"
done
`
			script, err := renderCachedBuild(req, "arm64", build)
			if err != nil {
				t.Fatal(err)
			}
			log := filepath.Join(dir, "commands")
			container := filepath.Join(dir, "container")
			cmd := exec.Command("bash", "-c", script)
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "CACHE_TEST_LOG="+log, "CACHE_TEST_MODE="+tc.mode, "CACHE_TEST_BUILT="+filepath.Join(dir, "built"), "CACHE_TEST_RELEASE="+release, "CACHE_TEST_CONTAINER="+container, "CACHE_TEST_ARTIFACT_WORKDIR="+filepath.Join(dir, "artifact-workdir"))
			output, err := cmd.CombinedOutput()
			if (err != nil) != tc.failed {
				t.Fatalf("unexpected result: %v\n%s", err, output)
			}
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			commands := string(data)
			if strings.Contains(commands, "BUILD\n") != tc.build {
				t.Fatalf("incorrect grouped source fallback:\n%s", commands)
			}
			stagingTargets := []string{"machine-validation-runner", "nico-dpf-arm64-builder", "nico-dpf-build-artifacts"}
			for index, target := range stagingTargets {
				wantPush := tc.build
				if tc.mode == "staging-runner-failed" && index > 0 {
					wantPush = false
				}
				if tc.mode == "staging-compiler-failed" && index > 1 {
					wantPush = false
				}
				if strings.Contains(commands, "docker-daemon:192.0.2.10:5000/nico/"+target+":source-sha") != wantPush {
					t.Fatalf("incorrect source staging boundary for %s:\n%s", target, commands)
				}
			}
			if strings.HasPrefix(tc.mode, "staging-") && (strings.Contains(commands, "skopeo copy --all") || strings.Contains(commands, "docker create ")) {
				t.Fatalf("failed staging upload continued into registry publication or artifact consumption:\n%s", commands)
			}
			if workdir, err := os.ReadFile(filepath.Join(dir, "artifact-workdir")); err == nil {
				if _, err := os.Stat(string(workdir)); !os.IsNotExist(err) {
					t.Fatalf("artifact packaging directory leaked: %v", err)
				}
			}
			if strings.Contains(commands, "docker pull --platform linux/arm64 192.0.2.10") {
				t.Fatalf("pulled artifact from HTTP staging registry:\n%s", commands)
			}
			if _, err := os.Stat(container); !os.IsNotExist(err) {
				t.Fatalf("temporary extraction container leaked: %v", err)
			}
			if tc.mode == "copy-failed" && !strings.Contains(commands, "docker rm -f cached") {
				t.Fatal("failed extraction did not run cleanup")
			}
			if tc.mode == "artifact-miss" || tc.mode == "built-platform" {
				if strings.Contains(commands, "docker pull ") {
					t.Fatal("source-built artifact used a network pull")
				}
			}
			if !tc.failed {
				binary, err := os.ReadFile(filepath.Join(release, "forge-scout"))
				if err != nil || string(binary) != tc.artifact {
					t.Fatalf("wrong artifact selected: %q, %v", binary, err)
				}
			}
			if tc.mode == "other-miss" {
				for _, line := range strings.Split(commands, "\n") {
					if strings.HasPrefix(line, "skopeo copy ") && strings.HasSuffix(line, "docker://nvcr.io/org/team/build-artifacts:source-sha") {
						t.Fatal("grouped source fallback replaced existing cached artifact")
					}
				}
			}
		})
	}
}

func TestLocalNICoClientDryRunDoesNotExecute(t *testing.T) {
	before := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = before })
	file := filepath.Join(t.TempDir(), "unexpected")
	if _, err := NewLocalClient().run("touch " + shellQuote(file)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("dry-run performed a write")
	}
}

func TestGeneratedStagingPushKeepsRegistryAndCredentialBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, registry, image string
		insecure, staging     bool
	}{
		{name: "http staging", registry: "192.0.2.10:5000/nico", image: "192.0.2.10:5000/nico/artifact:source", insecure: true, staging: true},
		{name: "secure staging", registry: "registry.example/nico", image: "registry.example/nico/artifact:source"},
		{name: "secure NVCR staging", registry: "nvcr.io/custom/team", image: "nvcr.io/custom/team/artifact:source"},
		{name: "different cache registry", registry: "192.0.2.10:5000/nico", image: "nvcr.io/custom/team/artifact:source", insecure: true},
		{name: "port lookalike", registry: "192.0.2.10:5000", image: "192.0.2.10:50001/nico/artifact:source", insecure: true},
		{name: "host lookalike", registry: "registry.example", image: "registry.example.invalid/nico/artifact:source", insecure: true},
		{name: "namespace lookalike", registry: "registry.example/nico", image: "registry.example/nico-other/artifact:source", insecure: true},
		{name: "unset registry", image: "nvcr.io/custom/team/artifact:source", insecure: true},
	} {
		for _, fail := range []bool{false, true} {
			t.Run(tc.name+map[bool]string{false: "-success", true: "-failure"}[fail], func(t *testing.T) {
				root := t.TempDir()
				log := filepath.Join(root, "calls")
				for _, tool := range []string{"docker", "skopeo"} {
					fake := "#!/bin/sh\nprintf '%s %s\\n' " + shellQuote(tool) + " \"$*\" >>\"$STAGING_TEST_LOG\"\nexit \"$STAGING_TEST_STATUS\"\n"
					if err := os.WriteFile(filepath.Join(root, tool), []byte(fake), 0755); err != nil {
						t.Fatal(err)
					}
				}
				req := BuildImagesRequest{Registry: tc.registry, RegistryInsecure: tc.insecure}
				script := "set -euo pipefail\n" + renderStagingImagePush(req, tc.image) + "touch " + shellQuote(filepath.Join(root, "completed")) + "\n"
				command := exec.Command("bash", "-c", script)
				command.Env = append(os.Environ(), "PATH="+root+":"+os.Getenv("PATH"), "STAGING_TEST_LOG="+log, "STAGING_TEST_STATUS="+map[bool]string{false: "0", true: "47"}[fail])
				output, err := command.CombinedOutput()
				if (err != nil) != fail {
					t.Fatalf("unexpected transfer outcome: %v %s", err, output)
				}
				calls, err := os.ReadFile(log)
				if err != nil {
					t.Fatal(err)
				}
				want := "docker push " + tc.image + "\n"
				if tc.staging {
					want = "skopeo copy --dest-no-creds --dest-tls-verify=false docker-daemon:" + tc.image + " docker://" + tc.image + "\n"
				}
				if string(calls) != want {
					t.Fatalf("wrong transport or credential selection: %q, want %q", calls, want)
				}
				_, err = os.Stat(filepath.Join(root, "completed"))
				if (err == nil) == fail {
					t.Fatalf("transfer failure did not stop caller: %v", err)
				}
			})
		}
	}
}

func TestDPFServiceIdentityIncludesActualAdapterInputs(t *testing.T) {
	req := BuildImagesRequest{SourceRevision: strings.Repeat("a", 40), Tag: "runtime-alias", DPFBuildVersion: "v0.0.1"}
	identity := func(request BuildImagesRequest, service, platform, dockerfile string) string {
		t.Helper()
		value, err := dpfServiceIdentity(request, service, platform, dockerfile)
		if err != nil {
			t.Fatal(err)
		}
		if len(value) != 64 {
			t.Fatalf("not full SHA256: %s", value)
		}
		return value
	}
	baseline := identity(req, "forge-dpu-agent", "linux/arm64", "Dockerfile one")
	relocated := req
	relocated.SourcePath = "/another/checkout"
	relocated.Registry = "another:5000/staging"
	if baseline != identity(relocated, "forge-dpu-agent", "linux/arm64", "Dockerfile one") {
		t.Fatal("workspace/staging relocation changed key")
	}
	changedSource := req
	changedSource.SourceRevision = strings.Repeat("b", 40)
	changedVersion := req
	changedVersion.DPFBuildVersion = "v0.0.2"
	for _, got := range []string{
		identity(changedSource, "forge-dpu-agent", "linux/arm64", "Dockerfile one"),
		identity(changedVersion, "forge-dpu-agent", "linux/arm64", "Dockerfile one"),
		identity(req, "forge-dpu-agent", "linux/arm64", "Dockerfile two"),
		identity(req, "forge-dpu-agent", "linux/amd64", "Dockerfile one"),
	} {
		if got == baseline {
			t.Fatal("changed build input retained key")
		}
	}
	for _, revision := range []string{"", "main", "abcdef", strings.Repeat("A", 40)} {
		invalid := req
		invalid.SourceRevision = revision
		if _, err := dpfServiceRevision(invalid); err == nil {
			t.Fatalf("noncanonical source accepted: %q", revision)
		}
	}
	fallback := req
	fallback.SourceRevision = ""
	fallback.Tag = strings.Repeat("a", 40)
	if revision, err := dpfServiceRevision(fallback); err != nil || revision != req.SourceRevision {
		t.Fatalf("canonical tag fallback: %s %v", revision, err)
	}
}

func TestDPFServiceInventoryKeepsRuntimeAliasAndRecipeKey(t *testing.T) {
	req := BuildImagesRequest{SourceRevision: strings.Repeat("a", 40), Registry: "local:5000/nico", Tag: "runtime-alias", DPFEnabled: true, ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team", Tag: "common", Images: map[string]cachetypes.Reference{"nico-dpf-forge-dpu-agent": {Tag: "explicit"}}}}
	inventory, err := ImageInventory(req)
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range inventory {
		if !isAdaptedDPFService(spec.Name) {
			continue
		}
		prefix := "common-dpf-"
		if spec.Name == "forge-dpu-agent" {
			prefix = "explicit-dpf-"
		}
		if !strings.HasPrefix(spec.Tag, prefix) || len(spec.Tag) != len(prefix)+64 {
			t.Fatalf("lost recipe suffix: %+v", spec)
		}
		if spec.Reference != "nvcr.io/org/team/"+spec.Name+":"+spec.Tag {
			t.Fatalf("wrong immutable ref: %+v", spec)
		}
		if localImageReference(req, spec) != "local:5000/nico/"+spec.Name+":runtime-alias" {
			t.Fatalf("runtime alias changed: %+v", spec)
		}
	}
}

func TestDPFServiceCacheRejectsWrongCheckoutBeforeRegistryLookup(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\nprintf '%s\\n' "+strings.Repeat("b", 40)+"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "registry-was-called")
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\ntouch "+shellQuote(marker)+"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	req := BuildImagesRequest{SourcePath: dir, SourceRevision: strings.Repeat("a", 40), Tag: "runtime", DPFEnabled: true, ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
	script, err := renderCachedBuild(req, "arm64", "exit 88\n")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "checkout does not match") {
		t.Fatalf("wrong source accepted: %v %s", err, output)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("wrong source reached registry")
	}
}

func TestDPFServiceCacheValidatesUntrackedSourceBeforeRegistryLookup(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		changedSource, untrackedSource bool
	}{
		{name: "validated generated ARM64 output"},
		{name: "untracked Rust source", untrackedSource: true},
		{name: "tracked source modification", changedSource: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			outputGuardGit(t, root, "init", "-q")
			writeTestFile(t, filepath.Join(root, "source.rs"), "original\n", 0644)
			outputGuardGit(t, root, "add", "source.rs")
			outputGuardGit(t, root, "commit", "-qm", "source fixture")
			revision := strings.TrimSpace(outputGuardGit(t, root, "rev-parse", "HEAD"))
			release := filepath.Join(root, "target-arm64-local/aarch64-unknown-linux-gnu/release")
			if err := os.MkdirAll(release, 0755); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(release, "forge-dpu-agent"), "generated binary\n", 0755)
			if tc.untrackedSource {
				writeTestFile(t, filepath.Join(root, "local.rs"), "untracked source\n", 0644)
			}
			if tc.changedSource {
				writeTestFile(t, filepath.Join(root, "source.rs"), "modified source\n", 0644)
			}
			toolsDir := t.TempDir()
			marker := filepath.Join(toolsDir, "registry-called")
			writeTestFile(t, filepath.Join(toolsDir, "docker"), "#!/bin/sh\ntouch "+shellQuote(marker)+"\necho 'fixture registry failure' >&2\nexit 79\n", 0755)
			writeTestFile(t, filepath.Join(toolsDir, "skopeo"), "#!/bin/sh\nexit 79\n", 0755)
			req := BuildImagesRequest{SourcePath: root, SourceRevision: revision, Tag: "runtime", DPFEnabled: true, ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
			script, err := renderCachedBuild(req, "arm64", "exit 88\n")
			if err != nil {
				t.Fatal(err)
			}
			command := exec.Command("bash", "-c", script)
			command.Env = append(os.Environ(), "PATH="+toolsDir+":"+os.Getenv("PATH"))
			out, err := command.CombinedOutput()
			if err == nil {
				t.Fatal("fixture must stop before builds")
			}
			_, statErr := os.Stat(marker)
			reject := tc.untrackedSource || tc.changedSource
			if reject {
				if !os.IsNotExist(statErr) || !strings.Contains(string(out), "uncommitted changes") {
					t.Fatalf("unsafe source reached registry: %v %s", statErr, out)
				}
			} else if statErr != nil {
				t.Fatalf("generated output blocked registry lookup: %v %s", statErr, out)
			}
		})
	}
}

func TestRetainedNativeImageProbe(t *testing.T) {
	req := BuildImagesRequest{Target: "images", Architecture: "arm64", Registry: "lab:5000/nico", Tag: strings.Repeat("a", 40), RegistryInsecure: true}
	dir := t.TempDir()
	const skopeo = `#!/bin/bash
ref=${@: -1}
echo "$ref" >> "$INSPECTIONS"
[[ " $* " == *" --tls-verify=false "* && " $* " == *" --override-arch arm64 "* ]] || exit 1
if [[ "$ref" == *"/nico-runtime-container:"* ]]; then
  case "$SCENARIO" in
    missing) echo 'reading manifest: manifest unknown' >&2; exit 1 ;;
    index) echo 'no image found in image index for architecture arm64' >&2; exit 1 ;;
    architecture) printf 'linux/amd64 sha256:%064d\n' 0; exit 0 ;;
    unauthorized) echo 'authentication required' >&2; exit 1 ;;
    invalid) echo 'linux/arm64 sha256:bad'; exit 0 ;;
  esac
fi
printf 'linux/arm64 sha256:%064d\n' 0
`
	if err := os.WriteFile(filepath.Join(dir, "skopeo"), []byte(skopeo), 0755); err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"hit", "missing", "index", "architecture", "unauthorized", "invalid"} {
		t.Run(scenario, func(t *testing.T) {
			logPath := filepath.Join(t.TempDir(), "inspections")
			cmd := exec.Command("bash", "-c", retainedNativeImageProbe(req)+"echo NORMAL_BUILD")
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "INSPECTIONS="+logPath, "SCENARIO="+scenario)
			out, err := cmd.CombinedOutput()
			fatal := scenario == "unauthorized" || scenario == "invalid"
			if (err != nil) != fatal || strings.Contains(string(out), "NORMAL_BUILD") != (!fatal && scenario != "hit") ||
				strings.Contains(string(out), "Reusing verified") != (scenario == "hit") {
				t.Fatalf("unexpected build decision: %v, %s", err, out)
			}
			if scenario == "hit" {
				data, err := os.ReadFile(logPath)
				if err != nil {
					t.Fatal(err)
				}
				inventory, err := ImageInventory(req)
				if err != nil {
					t.Fatal(err)
				}
				var want []string
				for _, image := range inventory {
					want = append(want, "docker://"+localImageReference(req, image))
				}
				if string(data) != strings.Join(want, "\n")+"\n" {
					t.Fatalf("inspected references: %s", data)
				}
			}
		})
	}
}

func TestRetainedImagesRequirePinnedNativeBuild(t *testing.T) {
	pin := strings.Repeat("a", 40)
	req := BuildImagesRequest{ReuseRetainedImages: true, Target: "images", SourceRevision: pin, Tag: pin}
	for _, tc := range []struct {
		name   string
		change func(*BuildImagesRequest)
		want   bool
	}{
		{"pinned native", func(*BuildImagesRequest) {}, true},
		{"default", func(r *BuildImagesRequest) { r.ReuseRetainedImages = false }, false},
		{"different revision", func(r *BuildImagesRequest) { r.SourceRevision = strings.Repeat("b", 40) }, false},
		{"mutable tag", func(r *BuildImagesRequest) { r.Tag, r.SourceRevision = "latest", "latest" }, false},
		{"external cache", func(r *BuildImagesRequest) { r.ImageRegistry.Repository = "registry.example/cache" }, false},
		{"DPF", func(r *BuildImagesRequest) { r.DPFEnabled = true }, false},
		{"multiarch", func(r *BuildImagesRequest) { r.Target = "images-all" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := req
			tc.change(&input)
			script := renderBuildImagesScript(input, "/src", "builder", "registry", 60, "arm64", nil)
			if strings.Contains(script, "Reusing verified") != tc.want {
				t.Fatal("unexpected retained image policy")
			}
		})
	}
}
