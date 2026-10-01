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
			var publications, mirrors int
			for _, line := range strings.Split(commands, "\n") {
				if !strings.HasPrefix(line, "skopeo copy ") {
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
	specs, err := ImageInventory(BuildImagesRequest{Target: "images", Tag: "abcdef", DPFEnabled: true, ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}})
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
