// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestDPFBuildVersions(t *testing.T) {
	for _, version := range []string{"1", "1.2", "v1.2.3", "01.2.3", "1.2.3;bad", "1.2.3\n"} {
		req := BuildImagesRequest{DPFEnabled: true, DPFChartVersion: version}
		assert.ErrorContains(t, normalizeDPFBuild(&req), "dpf_chart_version")
	}
	for _, version := range []string{"0.1.0", "1.2.3-test.1", "1.2.3+build.4"} {
		req := BuildImagesRequest{DPFEnabled: true, DPFChartVersion: version}
		assert.NilError(t, normalizeDPFBuild(&req))
	}
	req := BuildImagesRequest{DPFEnabled: true, DPFBuildVersion: "invalid"}
	assert.ErrorContains(t, normalizeDPFBuild(&req), "dpf_build_version")
}

func TestDPFLabFlintFirmwareQuery(t *testing.T) {
	directory := t.TempDir()
	assert.NilError(t, os.WriteFile(filepath.Join(directory, "flint.go"), []byte(dpfFlintSource), 0o644))
	fixture := `package main
import (
 "bytes"
 "errors"
 "strings"
 "testing"
)
func TestQuery(t *testing.T) {
 args := []string{"-d", "/dev/mst/mt41692_pciconf0", "q", "full"}
 var output bytes.Buffer
 read := func(path string) ([]byte, error) {
  if path != args[1] { t.Fatalf("unexpected firmware path %q", path) }
  return []byte("02:00:00:01:00:03\n"), nil
 }
 if err := run(args, &output, read); err != nil { t.Fatal(err) }
 if !strings.Contains(output.String(), "Base MAC: 020000010003 1\n") || !strings.Contains(output.String(), "FW Version: 32.47.2682\n") {
  t.Fatalf("unexpected firmware query: %q", output.String())
 }
 if err := run([]string{"burn"}, &output, read); err == nil { t.Fatal("accepted unsupported firmware mutation") }
 if err := run(args, &output, func(string) ([]byte, error) { return []byte("invalid"), nil }); err == nil { t.Fatal("accepted invalid MAC") }
 missing := errors.New("firmware absent")
 if err := run(args, &output, func(string) ([]byte, error) { return nil, missing }); !errors.Is(err, missing) { t.Fatalf("lost firmware read error: %v", err) }
}
`
	assert.NilError(t, os.WriteFile(filepath.Join(directory, "flint_test.go"), []byte(fixture), 0o644))
	command := exec.Command("go", "test", ".")
	command.Dir = directory
	command.Env = append(os.Environ(), "GO111MODULE=off", "GOFLAGS=-buildvcs=false", "GOWORK=off")
	output, err := command.CombinedOutput()
	assert.NilError(t, err, string(output))
}

func TestDPFBuildCommands(t *testing.T) {
	for _, scenario := range []struct {
		name, failTool, missing string
		enabled, insecure       bool
	}{
		{name: "http", enabled: true, insecure: true},
		{name: "https", enabled: true},
		{name: "disabled"},
		{name: "missing-input", enabled: true, missing: "Cargo.lock"},
		{name: "compiler-failure", enabled: true, failTool: "compiler"},
		{name: "strip-failure", enabled: true, failTool: "strip"},
		{name: "version-mismatch", enabled: true, failTool: "version"},
		{name: "library-export-failure", enabled: true, failTool: "libraries"},
		{name: "push-failure", enabled: true, failTool: "push"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			root, bin, temporary := t.TempDir(), t.TempDir(), t.TempDir()
			logPath := filepath.Join(t.TempDir(), "commands")
			for _, file := range []string{"Makefile", "Cargo.lock", "dev/docker/Dockerfile.build-artifacts-container-cross-aarch64", "bluefield/containers/otelcol-contrib/Dockerfile", "bluefield/containers/transceiver-exporter/Dockerfile"} {
				if file == scenario.missing {
					continue
				}
				name := filepath.Join(root, file)
				assert.NilError(t, os.MkdirAll(filepath.Dir(name), 0o755))
				assert.NilError(t, os.WriteFile(name, []byte("test\n"), 0o644))
			}
			for _, chart := range dpfServiceCharts {
				name := filepath.Join(root, "bluefield/charts", chart, "Chart.yaml")
				assert.NilError(t, os.MkdirAll(filepath.Dir(name), 0o755))
				assert.NilError(t, os.WriteFile(name, []byte("name: "+chart+"\n"), 0o644))
			}
			fake := `#!/bin/bash
set -euo pipefail
tool=${0##*/}
printf '%s %s\n' "$tool" "$*" >>"$DPF_TEST_LOG"
if [[ $tool == docker && ${1:-} == run ]]; then
  case " $* " in
    *' cargo build '*)
      [[ $DPF_TEST_FAIL != compiler ]] || exit 42
      mkdir -p "$DPF_TEST_ROOT/target-arm64-local/aarch64-unknown-linux-gnu/release"
      for binary in forge-dpu-agent forge-dhcp-server carbide-fmds forge-scout; do
        version=v0.0.0-dante
        [[ $DPF_TEST_FAIL != version ]] || version=v0.0.0-wrong
        printf 'fake ELF %s\n' "$version" >"$DPF_TEST_ROOT/target-arm64-local/aarch64-unknown-linux-gnu/release/$binary"
      done
      ;;
    *' aarch64-linux-gnu-strip '*) [[ $DPF_TEST_FAIL != strip ]] || exit 44;;
    *' /dpf-libs/'*)
      [[ $DPF_TEST_FAIL != libraries ]] || exit 45
      for arg in "$@"; do
        if [[ $arg == *:/dpf-libs ]]; then
          touch "${arg%:/dpf-libs}/libudev.so.1" "${arg%:/dpf-libs}/libudev.so.1.7.5"
        fi
      done
      ;;
  esac
fi
if [[ $tool == docker && " $* " == *' --target '* ]]; then
  context=${!#}
  test -f "$context/cross-libs/libudev.so.1"
  test -f "$context/cross-libs/libudev.so.1.7.5"
  for binary in forge-dpu-agent forge-dhcp-server carbide-fmds; do
    test -x "$context/target-arm64-local/aarch64-unknown-linux-gnu/release/$binary"
  done
fi
if [[ $tool == helm && ${1:-} == show ]]; then
  printf 'name: %s\n' "${3##*/}"
fi
if [[ $tool == helm && ${1:-} == package ]]; then
  [[ $2 != "$DPF_TEST_ROOT/"* ]] || { echo 'packaging must use a chart copy' >&2; exit 46; }
  test -f "$2/Chart.yaml"
  chart=${2##*/}
  shift 2
  while [[ $# -gt 0 ]]; do
    case $1 in
      --destination) destination=$2; shift 2;;
      --version) version=$2; shift 2;;
      *) shift;;
    esac
  done
  touch "$destination/$chart-$version.tgz"
fi
if [[ $tool == helm && ${1:-} == push ]]; then
  [[ $DPF_TEST_FAIL != push ]] || exit 43
  for arg in "$@"; do
    if [[ $arg == *.tgz ]]; then test -f "$arg"; fi
  done
fi
`
			for _, tool := range []string{"docker", "make", "helm"} {
				assert.NilError(t, os.WriteFile(filepath.Join(bin, tool), []byte(fake), 0o755))
			}
			req := BuildImagesRequest{Target: "images", Registry: "registry.example/nico", Tag: "test-dpf", BuilderName: "dante-test", DPFEnabled: scenario.enabled, RegistryInsecure: scenario.insecure}
			assert.NilError(t, normalizeDPFBuild(&req))
			script := renderBuildImagesCommands(req, root, req.BuilderName, "registry.example", "amd64", buildImagesMakeArgs(req, "amd64"))
			command := exec.Command("bash", "-c", script)
			command.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "TMPDIR="+temporary, "DPF_TEST_LOG="+logPath, "DPF_TEST_ROOT="+root, "DPF_TEST_FAIL="+scenario.failTool)
			output, err := command.CombinedOutput()
			if scenario.failTool != "" || scenario.missing != "" {
				assert.Assert(t, err != nil, string(output))
			} else {
				assert.NilError(t, err, string(output))
			}
			entries, readErr := os.ReadDir(temporary)
			assert.NilError(t, readErr)
			assert.Equal(t, len(entries), 0, "temporary build inputs must be cleaned after success or failure")
			commands, readErr := os.ReadFile(logPath)
			if scenario.missing != "" {
				assert.Assert(t, os.IsNotExist(readErr), "missing inputs must fail before the build")
				return
			}
			assert.NilError(t, readErr)
			text := string(commands)
			if !scenario.enabled {
				assert.Assert(t, !strings.Contains(text, "helm ") && !strings.Contains(text, "dpf-cross"))
				return
			}
			if scenario.failTool == "compiler" || scenario.failTool == "strip" || scenario.failTool == "version" || scenario.failTool == "libraries" {
				assert.Assert(t, !strings.Contains(text, "helm push") && !strings.Contains(text, "--target dpu-agent"))
				return
			}
			for _, image := range dpfServiceImages {
				assert.Assert(t, strings.Contains(text, "--platform linux/arm64 --push"))
				assert.Assert(t, strings.Contains(text, "--tag registry.example/nico/"+image+":test-dpf"), image)
			}
			assert.Assert(t, strings.Contains(text, "cargo build --locked --release --target=aarch64-unknown-linux-gnu"))
			assert.Assert(t, strings.Contains(text, "--bin carbide-fmds --bin forge-dpu-agent --bin forge-dhcp-server --bin forge-scout"))
			assert.Assert(t, strings.Contains(text, "aarch64-linux-gnu-strip"))
			assert.Equal(t, strings.Contains(text, "helm push --plain-http"), scenario.insecure)
			wantPushes := 4
			if scenario.failTool == "push" {
				wantPushes = 1
			}
			assert.Equal(t, strings.Count(text, "helm push"), wantPushes, fmt.Sprintf("commands:\n%s", text))
		})
	}
}
