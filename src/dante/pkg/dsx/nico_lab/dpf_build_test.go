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

	"github.com/nvidia/dante/src/dante/pkg/dsx/buildhost"
	"gotest.tools/v3/assert"
)

// Keep the upstream configuration switches in this small chart fixture so
// Helm exercises endpoint, signing, mount, argument, and rollout behavior.
var dpfAgentChartFixture = map[string]string{
	"Chart.yaml":  "apiVersion: v2\nname: nico-dpu-agent\nversion: 0.1.0\n",
	"values.yaml": "fmds:\n  sign_proxy_url: ''\nsupplementalNetworkConfig: {}\n",
	"templates/_helpers.tpl": `{{- define "nico-dpu-agent.fullname" -}}agent{{- end -}}
{{- define "nico-dpu-agent.labels" -}}app: agent{{- end -}}
`,
	"templates/configmap.yaml": `{{- $supplementalCmName := default "" (get (default (dict) .Values.supplementalNetworkConfig) "name") -}}
{{- if or .Values.fmds.sign_proxy_url $supplementalCmName }}
apiVersion: v1
kind: ConfigMap
metadata:
  name: agent-config
data:
  config.toml: |
    {{- with .Values.fmds.sign_proxy_url }}
    [machine-identity]
    sign-proxy-url = {{ . | quote }}
    {{- end }}
    {{- if $supplementalCmName }}
    [network]
    supplemental-config-path = "/etc/forge/supplemental-network-config/supplemental.json"
    {{- end }}
{{- end }}
`,
	"templates/daemonset.yaml": `{{- $supplementalCmName := default "" (get (default (dict) .Values.supplementalNetworkConfig) "name") -}}
{{- $agentConfigEnabled := or .Values.fmds.sign_proxy_url $supplementalCmName -}}
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: agent
spec:
  template:
    metadata:
      annotations:
        {{- if $agentConfigEnabled }}
        checksum/config: {{ include (print $.Template.BasePath "/configmap.yaml") . | sha256sum }}
        {{- end }}
    spec:
      containers:
        - name: nico-dpu-agent
          args:
            {{- if $agentConfigEnabled }}
            - "--config-path=/etc/forge/config.toml"
            {{- end }}
            - run
          {{- if $agentConfigEnabled }}
          volumeMounts:
            - name: agent-config
              mountPath: /etc/forge/config.toml
              subPath: config.toml
              readOnly: true
          {{- end }}
      {{- if $agentConfigEnabled }}
      volumes:
        - name: agent-config
          configMap:
            name: agent-config
      {{- end }}
`,
}

func writeDPFAgentChartFixture(t *testing.T, chart string) {
	t.Helper()
	for name, contents := range dpfAgentChartFixture {
		path := filepath.Join(chart, name)
		assert.NilError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		assert.NilError(t, os.WriteFile(path, []byte(contents), 0o644))
	}
}

func TestDPFAgentChartCoreEndpoint(t *testing.T) {
	for _, tool := range []string{"helm", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is required for chart rendering tests")
		}
	}
	directory := t.TempDir()
	chart := filepath.Join(directory, "chart")
	writeDPFAgentChartFixture(t, chart)
	adapter := filepath.Join(directory, "configure-agent-chart.py")
	assert.NilError(t, os.WriteFile(adapter, []byte(dpfAgentChartAdapter), 0o644))
	command := exec.Command("python3", "test_assets/dpf_chart_test.py", adapter, chart)
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	output, err := command.CombinedOutput()
	assert.NilError(t, err, string(output))
}

func TestDPFBuildVersions(t *testing.T) {
	for _, version := range []string{"1", "1.2", "v1.2.3", "01.2.3", "1.2.3;bad", "1.2.3\n"} {
		req := BuildImagesRequest{DPFEnabled: true, DPFChartVersion: version}
		assert.ErrorContains(t, normalizeDPFBuild(&req), "dpf.chart_version")
	}
	for _, version := range []string{"0.1.0", "1.2.3-test.1", "1.2.3+build.4"} {
		req := BuildImagesRequest{DPFEnabled: true, DPFChartVersion: version}
		assert.NilError(t, normalizeDPFBuild(&req))
	}
	req := BuildImagesRequest{DPFEnabled: true, DPFBuildVersion: "invalid"}
	assert.ErrorContains(t, normalizeDPFBuild(&req), "dpf.build_version")
}

func TestDPFAgentUsesPinnedVendorMFT(t *testing.T) {
	for _, required := range []string{"FROM ubuntu:24.04 AS mft-runtime", "mft_4.34.1-25_arm64.deb", "5a42f6e47957c2c80b4c08b0087da2aa088d958d1a72eda1fb29275d979f8afe", "sha256sum --check --status", "FROM mft-runtime AS dpu-agent"} {
		if !strings.Contains(dpfServicesDockerfile, required) {
			t.Fatalf("missing vendor MFT contract: %s", required)
		}
	}
	if strings.Contains(dpfServicesDockerfile, "flint.go") {
		t.Fatal("DPF must not install simulated flint")
	}
}

func TestDPFBuildCommands(t *testing.T) {
	for _, scenario := range []struct {
		name, failTool, missing, target   string
		enabled, insecure, native, shared bool
	}{
		{name: "http", enabled: true, insecure: true},
		{name: "https", enabled: true},
		{name: "native-amd64", enabled: true, native: true},
		{name: "native-amd64-compiler-fails", enabled: true, native: true, failTool: "compiler"},
		{name: "shared-cargo", enabled: true, shared: true},
		{name: "shared-cargo-compiler-fails", enabled: true, shared: true, failTool: "compiler"},
		{name: "arm-modeled-firmware", enabled: true, target: "images-arm64"},
		{name: "x86-host-pxe", enabled: true, target: "images-all"},
		{name: "disabled"},
		{name: "missing-input", enabled: true, missing: "Cargo.lock"},
		{name: "missing-fmds-recipe", enabled: true, missing: "bluefield/containers/carbide-fmds/Dockerfile"},
		{name: "missing-native-pxe-builder", enabled: true, target: "images-all", missing: "dev/docker/Dockerfile.pxe-build-container"},
		{name: "missing-pxe-submodule", enabled: true, target: "images-all", missing: "pxe/ipxe/upstream/src/Makefile"},
		{name: "compiler-failure", enabled: true, failTool: "compiler"},
		{name: "strip-failure", enabled: true, failTool: "strip"},
		{name: "version-mismatch", enabled: true, failTool: "version"},
		{name: "library-export-failure", enabled: true, failTool: "libraries"},
		{name: "push-failure", enabled: true, failTool: "push"},
		{name: "registry-eof-recovers", enabled: true, failTool: "registry-eof"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			if scenario.shared {
				if _, err := exec.LookPath("flock"); err != nil {
					t.Skip("shared Cargo cache verification requires flock")
				}
			}
			root, bin, temporary := t.TempDir(), t.TempDir(), t.TempDir()
			logPath := filepath.Join(t.TempDir(), "commands")
			for _, file := range []string{"Makefile", "Cargo.lock", "dev/docker/Dockerfile.build-artifacts-container-cross-aarch64", "dev/docker/Dockerfile.pxe-build-container", "pxe/mkosi/bin/mkosi", "pxe/ipxe/upstream/src/Makefile", "bluefield/containers/carbide-fmds/Dockerfile", "bluefield/containers/otelcol-contrib/Dockerfile", "bluefield/containers/transceiver-exporter/Dockerfile"} {
				if file == scenario.missing {
					continue
				}
				name := filepath.Join(root, file)
				assert.NilError(t, os.MkdirAll(filepath.Dir(name), 0o755))
				content := "NICO_ARCHES ?= amd64 arm64\nDPU_ARCHES ?= amd64 arm64\nimages-machine-validation-arm:\nimages-bfb-arm:\n"
				if file == "dev/docker/Dockerfile.pxe-build-container" {
					recipe, err := os.ReadFile("../../../../../ci/dsx-publication/tests/fixtures/cargo-cache/Dockerfile.pxe-build-container")
					assert.NilError(t, err)
					content = string(recipe) + "\nRUN set -eu; \\\n\tln -sf /usr/bin/ld.lld /usr/x86_64-linux-gnu/bin/ld.lld; \\\n\ttrue\n"
				}
				assert.NilError(t, os.WriteFile(name, []byte(content), 0o644))
			}

			if scenario.native {
				for name, text := range map[string]string{
					"carbide-fmds":         "FROM runtime\nCOPY target/aarch64-unknown-linux-gnu/release/carbide-fmds /usr/bin/\n",
					"otelcol-contrib":      "RUN GOARCH=arm64 go build\nCOPY /lib/aarch64-linux-gnu/libudev.so.1 /lib/aarch64-linux-gnu/libudev.so.1\n",
					"transceiver-exporter": "FROM --platform=linux/arm64 runtime\nRUN curl release-linux-arm64.tar.gz\n",
				} {
					assert.NilError(t, os.WriteFile(filepath.Join(root, "bluefield/containers", name, "Dockerfile"), []byte(text), 0644))
				}
			}
			for _, chart := range dpfServiceCharts {
				name := filepath.Join(root, "bluefield/charts", chart, "Chart.yaml")
				assert.NilError(t, os.MkdirAll(filepath.Dir(name), 0o755))
				assert.NilError(t, os.WriteFile(name, []byte("name: "+chart+"\n"), 0o644))
			}
			writeDPFAgentChartFixture(t, filepath.Join(root, "bluefield/charts/nico-dpu-agent"))
			fake := `#!/bin/bash
set -euo pipefail
tool=${0##*/}
printf '%s %s\n' "$tool" "$*" >>"$DPF_TEST_LOG"
if [[ $tool == make && $DPF_TEST_ENABLED == true ]]; then
  for arg in "$@"; do
    case "$arg" in
      images-bfb|images-bfb-arm|images-all) echo 'physical BFB build invoked for modeled DPF hardware' >&2; exit 47;;
    esac
  done
  if [[ " $* " == *' images-boot-artifacts '* ]]; then
    VERSION=v0.0.0-dante cargo make --cwd pxe --env SA_ENABLEMENT=1 build-boot-artifacts-x86-host-sa
  fi
fi
if [[ $tool == docker && ${1:-} == run ]]; then
  case " $* " in
    *' cargo build '*)
      if [[ -n ${DANTE_CARGO_CACHE_ROOT:-} ]] && flock -n "$DANTE_CARGO_CACHE_ROOT/.runtime.lock" true; then
        echo 'shared Cargo cache is not locked' >&2; exit 98
      fi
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
  for binary in forge-dpu-agent forge-dhcp-server; do
    test -x "$context/target-arm64-local/aarch64-unknown-linux-gnu/release/$binary"
  done
fi
if [[ $tool == docker && " $* " == *' --file '*'/bluefield/containers/carbide-fmds/Dockerfile '* ]]; then
  context=${!#}
  binary=$context/target/aarch64-unknown-linux-gnu/release/carbide-fmds
  test -x "$binary"
  cmp "$binary" "$DPF_TEST_ROOT/target-arm64-local/aarch64-unknown-linux-gnu/release/carbide-fmds"
  [[ " $* " != *' --target '* ]]
  test ! -e "$DPF_TEST_ROOT/target/aarch64-unknown-linux-gnu/release/carbide-fmds"
  if [[ $DPF_TEST_FAIL == registry-eof && ! -f $DPF_TEST_ROOT/fmds-failed ]]; then
    touch "$DPF_TEST_ROOT/fmds-failed"
    echo 'ERROR: failed to build: failed to solve: failed to fetch oauth token: unable to decode token response: unexpected EOF' >&2
    exit 48
  fi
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

			if scenario.native {
				fake = strings.NewReplacer("target-arm64-local", "target-amd64-local", "aarch64-unknown-linux-gnu", "x86_64-unknown-linux-gnu", "aarch64-linux-gnu-strip", "strip", "/bluefield/containers/carbide-fmds/Dockerfile", "/containers/carbide-fmds/Dockerfile").Replace(fake)
			}
			for _, tool := range []string{"docker", "make", "helm", "sleep"} {
				assert.NilError(t, os.WriteFile(filepath.Join(bin, tool), []byte(fake), 0o755))
			}
			req := BuildImagesRequest{BuildCache: buildhost.Config{Root: t.TempDir()}, Target: "images", Registry: "registry.example/nico", Tag: "test-dpf", BuilderName: "dante-test", DPFEnabled: scenario.enabled, RegistryInsecure: scenario.insecure}
			architecture := "amd64"
			if scenario.target != "" {
				req.Target = scenario.target
			}
			if req.Target == "images-arm64" {
				architecture = "arm64"
			}
			req.SinglePlatform = scenario.native
			req.Architecture = architecture
			assert.NilError(t, normalizeDPFBuild(&req))
			script := renderBuildImagesCommands(req, root, req.BuilderName, "registry.example", architecture, buildImagesMakeArgs(req, architecture))
			command := exec.Command("bash", "-c", script)
			command.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "TMPDIR="+temporary, "DPF_TEST_LOG="+logPath, "DPF_TEST_ROOT="+root, "DPF_TEST_FAIL="+scenario.failTool, fmt.Sprintf("DPF_TEST_ENABLED=%t", scenario.enabled))
			cacheRoot := req.BuildCache.Root
			output, err := command.CombinedOutput()
			if (scenario.failTool != "" && scenario.failTool != "registry-eof") || scenario.missing != "" {
				assert.Assert(t, err != nil, string(output))
			} else {
				assert.NilError(t, err, string(output))
			}
			entries, readErr := os.ReadDir(temporary)
			assert.NilError(t, readErr)
			assert.Equal(t, len(entries), 0, "temporary build inputs must be cleaned after success or failure: %v", entries)
			commands, readErr := os.ReadFile(logPath)
			if scenario.missing != "" {
				if os.IsNotExist(readErr) {
					return
				}
				assert.NilError(t, readErr)
				assert.Assert(t, !strings.Contains(string(commands), "docker buildx build") && !strings.Contains(string(commands), "make "), "missing inputs must fail before building; read-only chart probes are allowed")
				return
			}
			assert.NilError(t, readErr)
			text := string(commands)
			if scenario.shared {
				for _, part := range []string{"registry", "git"} {
					assert.Assert(t, strings.Contains(text, cacheRoot+"/"+part+":/carbide/target/dante-dpf/cargo/"+part))
					_, err := os.Stat(filepath.Join(cacheRoot, part))
					assert.NilError(t, err, "build cleanup must retain the shared dependency cache")
				}
				assert.NilError(t, exec.Command("flock", "-n", filepath.Join(cacheRoot, ".runtime.lock"), "true").Run(), "build exit must release the cache lock")
			}
			if scenario.failTool == "registry-eof" {
				assert.Equal(t, strings.Count(text, "--file "+filepath.Join(root, "bluefield/containers/carbide-fmds/Dockerfile")), 2)
				assert.Equal(t, strings.Count(text, " cargo build "), 1, "must retain compiled binaries")
				assert.Equal(t, strings.Count(text, "--target dpu-agent"), 1, "must not repeat earlier image builds")
				assert.Equal(t, strings.Count(text, "--target dhcp-server"), 1)
				assert.Equal(t, strings.Count(text, "make "), 1)
				assert.Equal(t, strings.Count(text, "sleep 5\n"), 1)
			}
			if scenario.target == "images-arm64" {
				assert.Assert(t, !strings.Contains(text, "images-boot-artifacts"))
				assert.Assert(t, strings.Contains(text, "NICO_ARCHES=arm64"))
			}
			if scenario.target == "images-all" {
				assert.Assert(t, strings.Contains(text, "images-machine-validation images-boot-artifacts"))
				assert.Assert(t, strings.Contains(text, "Dockerfile.pxe-build-container"))
				assert.Assert(t, strings.Contains(text, "docker run --rm --privileged"))
				assert.Assert(t, strings.Contains(text, "--env PKG_VERSION=0.0.0-dante"))
			}
			if !scenario.enabled {
				assert.Assert(t, !strings.Contains(text, "helm ") && !strings.Contains(text, "dpf-cross"))
				return
			}
			if scenario.failTool == "compiler" || scenario.failTool == "strip" || scenario.failTool == "version" || scenario.failTool == "libraries" {
				assert.Assert(t, !strings.Contains(text, "helm push") && !strings.Contains(text, "--target dpu-agent"))
				return
			}

			if scenario.native {
				assert.Assert(t, strings.Contains(text, "cargo build --locked --release --target=x86_64-unknown-linux-gnu"))
				assert.Assert(t, !strings.Contains(text, "--bin forge-scout"))
				assert.Assert(t, strings.Contains(text, "PKG_CONFIG_PATH=/usr/lib/x86_64-linux-gnu/pkgconfig"))
				for _, image := range dpfServiceImages {
					assert.Assert(t, strings.Contains(text, "--platform linux/amd64 --push"))
					assert.Assert(t, strings.Contains(text, "--tag registry.example/nico/"+image+":test-dpf"))
				}
				return
			}
			for _, image := range dpfServiceImages {
				assert.Assert(t, strings.Contains(text, "--platform linux/arm64 --push"))
				assert.Assert(t, strings.Contains(text, "--tag registry.example/nico/"+image+":test-dpf"), image)
			}
			assert.Assert(t, strings.Contains(text, "cargo build --locked --release --target=aarch64-unknown-linux-gnu"))
			assert.Assert(t, strings.Contains(text, "--bin carbide-fmds --bin forge-dpu-agent --bin forge-dhcp-server --bin forge-scout"))
			assert.Assert(t, strings.Contains(text, "aarch64-linux-gnu-strip"))
			assert.Assert(t, strings.Contains(text, "--file "+filepath.Join(root, "bluefield/containers/carbide-fmds/Dockerfile")), "FMDS must use NICo's own runtime image")
			assert.Assert(t, !strings.Contains(text, "--target fmds"))
			assert.Equal(t, strings.Contains(text, "helm push --plain-http"), scenario.insecure)
			wantPushes := 4
			if scenario.failTool == "push" {
				wantPushes = 1
			}
			assert.Equal(t, strings.Count(text, "helm push"), wantPushes, fmt.Sprintf("commands:\n%s", text))
		})
	}
}
