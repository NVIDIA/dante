// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// The SDK and host contract tests share one checksum-verified source tree.
var releaseTemp string
var fetchVMRelease = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "dante-vmctl-test-*")
	if err != nil {
		return "", err
	}
	releaseTemp = dir
	source := filepath.Join(dir, "vmctl")
	cmd := exec.Command("bash", "../../../../../ci/vmctl-artifacts/fetch-release.sh", source)
	if output, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("fetch vmctl release: %w\n%s", err, output)
	}
	return source, nil
})

func TestMain(m *testing.M) {
	code := m.Run()
	if releaseTemp != "" {
		if err := os.RemoveAll(releaseTemp); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
	}
	os.Exit(code)
}

func vmReleaseSource(t *testing.T) string {
	t.Helper()
	path, err := fetchVMRelease()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func readVMReleaseFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(vmReleaseSource(t), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func submatch(t *testing.T, pattern, text, name string) string {
	t.Helper()
	match := regexp.MustCompile(pattern).FindStringSubmatch(text)
	if match == nil {
		t.Fatalf("%s: pattern %q not found", name, pattern)
	}
	return match[1]
}

// vm doctor fails unless passt is at vm's pinned release path; DANTE runs
// vm host setup with --skip-deps, so DANTE must install that same release.
func TestPasstPinMatchesReleasedVMRequirement(t *testing.T) {
	hostcheck := readVMReleaseFile(t, "internal/hostcheck/live.go")
	if !strings.Contains(hostcheck, `{Name: "passt", Executable: passt.Executable, Required: true}`) {
		t.Fatal("pinned vmctl no longer requires passt at passt.Executable; update installPasstRemoteScript")
	}
	installer := readVMReleaseFile(t, "internal/clients/passt/install.go")
	version := submatch(t, `const Version = "([^"]+)"`, installer, "passt install.go")
	prefix := submatch(t, `const Executable = "([^"]+)" \+ Version \+ "/passt"`, installer, "passt install.go")
	script := readVMReleaseFile(t, "internal/clients/passt/install.sh")
	url := submatch(t, `(?m)^\s*(https://\S+\.tar\.xz)\s*$`, script, "passt install.sh")
	sha := submatch(t, `(?m)^expected=([0-9a-f]{64})$`, script, "passt install.sh")
	if passtVersion != version || passtExecutable != prefix+version+"/passt" || passtSourceURL != url || passtSourceSHA256 != sha {
		t.Fatalf("DANTE passt pin (%s, %s, %s, %s) differs from pinned vmctl (%s, %s, %s, %s)",
			passtVersion, passtExecutable, passtSourceURL, passtSourceSHA256, version, prefix+version+"/passt", url, sha)
	}
}

func TestHostPackagesRemoteScriptInstallsPasstForVMDoctor(t *testing.T) {
	script := hostPackagesRemoteScript("/home/devtech1/nico/vm", "1001")
	runtimeInstall := strings.Index(script, "apt-get install -y "+strings.ReplaceAll(shellJoin(runtimePackages), shellQuote("qemu-user-static"), "${qemu_user_packages}"))
	passt := strings.Index(script, installPasstRemoteScript())
	uid := strings.Index(script, "DANTE_NICO_VM_UID=")
	if runtimeInstall < 0 || passt < runtimeInstall || uid < passt {
		t.Fatalf("host package script must build passt after installing its build packages (apt=%d passt=%d uid=%d)", runtimeInstall, passt, uid)
	}
	for _, required := range []string{"build-essential", "curl", "xz-utils"} {
		if !strings.Contains(shellJoin(runtimePackages), required) {
			t.Fatalf("runtime packages must include %s to build passt", required)
		}
	}
}

func TestInstallPasstRemoteScriptInstallsPinnedRelease(t *testing.T) {
	log := filepath.Join(t.TempDir(), "calls")
	stubs := `set -euo pipefail
log=` + shellQuote(log) + `
curl() { printf 'curl %s\n' "${*: -1}" >>"$log"; touch "${@: -2:1}"; }
sha256sum() { printf 'sha256sum %s\n' "$(cat)" >>"$log"; }
tar() { :; }
make() { printf 'make %s\n' "$3" >>"$log"; touch "$2/passt"; }
sudo_cmd() { printf 'sudo %s\n' "$*" >>"$log"; }
`
	if output, err := exec.Command("bash", "-c", stubs+strings.Replace(installPasstRemoteScript(), shellQuote(passtExecutable), shellQuote(filepath.Join(t.TempDir(), "passt")), 1)).CombinedOutput(); err != nil {
		t.Fatalf("passt install script: %v\n%s", err, output)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	calls := string(data)
	for _, want := range []string{
		"curl " + passtSourceURL + "\n",
		"sha256sum " + passtSourceSHA256 + "  ",
		"make VERSION=" + passtVersion + "\n",
		"/source/passt ",
		"sudo install -D -m 0755 ",
	} {
		if !strings.Contains(calls, want) {
			t.Fatalf("calls missing %q:\n%s", want, calls)
		}
	}
}

// rshimLoaderToolPackages maps each tool the RShim EFI loader build checks for
// to the Ubuntu package that provides it on PATH.
var rshimLoaderToolPackages = map[string]string{
	"clang":    "clang",
	"lld-link": "lld",
}

// VM image builds compile the RShim EFI loader on the VM host, and vm host
// setup runs with --skip-deps, so DANTE's package list must provide its tools.
func TestRuntimePackagesProvideRShimLoaderBuildTools(t *testing.T) {
	const path = "assets/reference/devices/rshim/bootmedia/loader/build.sh"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tools := strings.Fields(submatch(t, `(?m)^for tool in ([^;]+); do$`, string(data), path))
	if len(tools) == 0 {
		t.Fatalf("%s: no required tools found", path)
	}
	for _, tool := range tools {
		pkg, known := rshimLoaderToolPackages[tool]
		if !known {
			t.Fatalf("%s requires %s; add its package to runtimePackages and rshimLoaderToolPackages", path, tool)
		}
		if !slices.Contains(runtimePackages, pkg) {
			t.Fatalf("%s requires %s, but runtimePackages lacks %s", path, tool, pkg)
		}
	}
}

// The stock BFB publisher converts a zstd host image export with the zstd
// program on the VM host, so DANTE's package list must provide it.
func TestRuntimePackagesProvideStockBFBPublisherTools(t *testing.T) {
	const publisher = "assets/adapter/stock_bfb.py"
	data, err := os.ReadFile(publisher)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "subprocess.Popen(['zstd',") {
		t.Fatalf("%s no longer runs zstd; update this test and runtimePackages", publisher)
	}
	if !slices.Contains(runtimePackages, "zstd") {
		t.Fatalf("%s runs zstd, but runtimePackages lacks zstd", publisher)
	}
}

// VM image builds compile native devices, which the pinned vmctl builds only
// with Go at least godevice's minimum: its managed toolchain or a new enough
// go on PATH. vm host setup runs with --skip-deps, so DANTE must request the
// managed toolchain with --device-builds.
func TestHostSetupRequestsReleasedVMDeviceBuildToolchain(t *testing.T) {
	commands := readVMReleaseFile(t, "internal/cli/command_tree.go")
	if !strings.Contains(commands, `boolOption("device-builds",`) {
		t.Fatal("pinned vmctl no longer offers host setup --device-builds; update configureHostPolicyRemoteScript")
	}
	setup := readVMReleaseFile(t, "internal/host/setup.go")
	if !regexp.MustCompile(`(?s)if options\.DeviceBuilds \{\s*if !options\.SkipDeps \{.*?\}\s*install := m\.InstallGo`).MatchString(setup) {
		t.Fatal("pinned vmctl no longer installs its Go toolchain with --device-builds --skip-deps; update configureHostPolicyRemoteScript")
	}
	script := configureHostPolicyRemoteScript("/home/devtech1/nico/vm/bin/vm", 1001)
	if !strings.Contains(script, "setup_options+=(--device-builds)") || !strings.Contains(script, `host setup "${setup_options[@]}" --skip-deps`) {
		t.Fatal("host setup must request --device-builds when vm supports it")
	}
}
