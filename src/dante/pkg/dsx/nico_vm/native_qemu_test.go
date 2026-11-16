// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestNativeQEMUDropInMatchesVendoredVM checks the vm contracts that the
// native QEMU drop-in relies on: the daemon environment overrides, the native
// QEMU installation path, and the QEMU 8.0 minimum for managed passt egress.
func TestNativeQEMUDropInMatchesVendoredVM(t *testing.T) {
	version := readVendoredVMFile(t, "internal/clients/qemu/version.go")
	for _, declaration := range []string{`EnvQEMUSystemAArch64 = "VM_QEMU_SYSTEM_AARCH64"`, `EnvQEMUSystemX86_64  = "VM_QEMU_SYSTEM_X86_64"`} {
		if !strings.Contains(version, declaration) {
			t.Fatalf("vendored vm no longer declares %s; update configureVMDaemonNativeQEMURemoteScript", declaration)
		}
	}
	if !strings.Contains(version, "if major < 8 {") || !strings.Contains(version, "QEMU is too old for managed passt networking") {
		t.Fatal("vendored vm changed its managed passt QEMU minimum; update configureVMDaemonNativeQEMURemoteScript")
	}
	runtime := readVendoredVMFile(t, "internal/nativeqemu/runtime.go")
	if !strings.Contains(runtime, `const Root = "/usr/local/lib/vm/qemu"`) || !strings.Contains(runtime, `filepath.Join(current, "bin", filepath.Base(executable))`) {
		t.Fatal("vendored vm moved its native QEMU executables; update nativeQEMUBinDirectory")
	}
	if nativeQEMUBinDirectory != "/usr/local/lib/vm/qemu/current/bin" {
		t.Fatalf("nativeQEMUBinDirectory = %q", nativeQEMUBinDirectory)
	}
	vmaas, err := os.ReadFile("../vmaas/hostqemu.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(vmaas), `HostQEMUDropInName   = "60-dante-vmaas-qemu.conf"`) || !(nativeQEMUDropInName < "60-dante-vmaas-qemu.conf") {
		t.Fatal("the native QEMU drop-in must sort before the VMaaS host QEMU drop-in so install-vmaas-host-qemu wins")
	}
}

func TestInstallVMDaemonConfiguresNativeQEMUBeforeSetup(t *testing.T) {
	script := installVMDaemonRemoteScript("/home/devtech1/nico/vm/bin/vm")
	dropin := strings.Index(script, nativeQEMUDropInName)
	setup := strings.Index(script, `setup_output="$("${vm_binary}" setup 2>&1)"`)
	if dropin < 0 || setup < 0 || dropin > setup {
		t.Fatal("the native QEMU drop-in must be written before vm setup restarts vm-daemon.service")
	}
	if !strings.Contains(uninstallVMDaemonRemoteScript("/home/devtech1/nico/vm/bin/vm"), nativeQEMUDropInName) {
		t.Fatal("uninstall must remove the managed native QEMU drop-in")
	}
}

type nativeQEMUHost struct {
	configHome, nativeBin, pathBin, stubBin, vmBinary string
	// legacyRuntime makes the vm stub omit host setup --native-devices.
	legacyRuntime bool
	// daemonPath is the PATH that the systemctl stub reports for the user
	// manager. It defaults to pathBin.
	daemonPath string
}

func newNativeQEMUHost(t *testing.T) nativeQEMUHost {
	t.Helper()
	root := t.TempDir()
	h := nativeQEMUHost{configHome: filepath.Join(root, "config"), nativeBin: filepath.Join(root, "native", "bin"), pathBin: filepath.Join(root, "path"), stubBin: filepath.Join(root, "stub")}
	h.daemonPath = h.pathBin
	h.vmBinary = filepath.Join(root, "vm")
	for _, directory := range []string{h.nativeBin, h.pathBin, h.stubBin} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, architecture := range []string{"aarch64", "x86_64"} {
		writeExecutable(t, filepath.Join(h.nativeBin, "qemu-system-"+architecture), "#!/bin/sh\necho 'QEMU emulator version 10.2.4'\n")
	}
	return h
}

func (h nativeQEMUHost) systemQEMU(t *testing.T, architecture, version string) {
	t.Helper()
	writeExecutable(t, filepath.Join(h.pathBin, "qemu-system-"+architecture), "#!/bin/sh\necho 'QEMU emulator version "+version+" (Debian 1:"+version+"+dfsg)'\necho 'Copyright (c) 2003-2021 Fabrice Bellard and the QEMU Project developers'\n")
}

func (h nativeQEMUHost) dropin() string {
	return filepath.Join(h.configHome, "systemd", "user", "vm-daemon.service.d", nativeQEMUDropInName)
}

func (h nativeQEMUHost) run(t *testing.T) (string, error) {
	t.Helper()
	return h.runWith(t, "")
}

// runWith runs the native QEMU script followed by suffix. The systemctl stub
// reports the loaded vm-daemon.service Environment from stub/loaded-environment.
func (h nativeQEMUHost) runWith(t *testing.T, suffix string) (string, error) {
	t.Helper()
	writeExecutable(t, filepath.Join(h.stubBin, "systemctl"), "#!/bin/sh\ncase \"$*\" in\n  '--user show-environment') printf 'HOME=/home/devtech1\\nPATH=%s\\n' '"+h.daemonPath+"' ;;\n  '--user show vm-daemon.service -p Environment --value') cat '"+filepath.Join(h.stubBin, "loaded-environment")+"' ;;\n  *) exit 1 ;;\nesac\n")
	help := "echo 'Usage: vm host setup [--apply] [--native-devices]'"
	if h.legacyRuntime {
		help = "echo 'Usage: vm host setup [--apply]'"
	}
	writeExecutable(t, h.vmBinary, "#!/bin/sh\n[ \"$*\" = 'host setup --help' ] || exit 2\n"+help+"\n")
	command := exec.Command("bash", "-c", "set -euo pipefail\n"+configureVMDaemonNativeQEMURemoteScript(h.vmBinary, h.nativeBin)+suffix)
	command.Env = []string{"HOME=" + filepath.Dir(h.configHome), "XDG_CONFIG_HOME=" + h.configHome, "PATH=" + h.stubBin + ":" + h.pathBin + ":/usr/bin:/bin"}
	output, err := command.CombinedOutput()
	return string(output), err
}

func writeExecutable(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestNativeQEMUDropInSelectsVMQEMUForOldSystemQEMU(t *testing.T) {
	h := newNativeQEMUHost(t)
	// Ubuntu 22.04: QEMU 6.2 for both guest architectures.
	h.systemQEMU(t, "x86_64", "6.2.0")
	h.systemQEMU(t, "aarch64", "6.2.0")
	output, err := h.run(t)
	if err != nil {
		t.Fatalf("configure native QEMU: %v\n%s", err, output)
	}
	got, err := os.ReadFile(h.dropin())
	if err != nil {
		t.Fatal(err)
	}
	want := "# Managed by DANTE install-nico-vm-prereqs for managed passt networking.\n[Service]\n" +
		"Environment=VM_QEMU_SYSTEM_AARCH64=" + filepath.Join(h.nativeBin, "qemu-system-aarch64") + "\n" +
		"Environment=VM_QEMU_SYSTEM_X86_64=" + filepath.Join(h.nativeBin, "qemu-system-x86_64") + "\n"
	if string(got) != want {
		t.Fatalf("drop-in = %q, want %q", got, want)
	}
	info, err := os.Stat(h.dropin())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("drop-in mode = %v", info.Mode().Perm())
	}
	if !strings.Contains(output, "system QEMU 6.2.0 is older than 8.0") {
		t.Fatalf("output does not report the selection:\n%s", output)
	}
	// A rerun is idempotent.
	if output, err := h.run(t); err != nil {
		t.Fatalf("rerun: %v\n%s", err, output)
	}
	again, _ := os.ReadFile(h.dropin())
	if string(again) != want {
		t.Fatalf("rerun changed the drop-in: %q", again)
	}
	entries, err := os.ReadDir(filepath.Dir(h.dropin()))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("the drop-in directory holds more than the drop-in: %v", entries)
	}
}

func TestNativeQEMUDropInKeepsNewSystemQEMU(t *testing.T) {
	h := newNativeQEMUHost(t)
	// A synthetic mixed host: QEMU 8.2 for aarch64 and an old x86_64
	// emulator. (Ubuntu 24.04 ships 8.2.2 for both architectures.)
	h.systemQEMU(t, "aarch64", "8.2.2")
	h.systemQEMU(t, "x86_64", "7.2.0")
	if output, err := h.run(t); err != nil {
		t.Fatalf("configure native QEMU: %v\n%s", err, output)
	}
	got, err := os.ReadFile(h.dropin())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "VM_QEMU_SYSTEM_AARCH64") || !strings.Contains(string(got), "VM_QEMU_SYSTEM_X86_64=") {
		t.Fatalf("only the old x86_64 emulator must be replaced:\n%s", got)
	}
	// Once every system QEMU is new enough, the managed drop-in goes away.
	h.systemQEMU(t, "x86_64", "10.0.0")
	if output, err := h.run(t); err != nil {
		t.Fatalf("configure native QEMU: %v\n%s", err, output)
	}
	if _, err := os.Stat(h.dropin()); !os.IsNotExist(err) {
		t.Fatalf("stale managed drop-in remains: %v", err)
	}
}

func TestNativeQEMUDropInNeedsTheNativeInstallation(t *testing.T) {
	for _, tc := range []struct {
		name, nativeVersion string
	}{
		{name: "missing"},
		{name: "too-old", nativeVersion: "7.2.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newNativeQEMUHost(t)
			h.systemQEMU(t, "x86_64", "6.2.0")
			h.systemQEMU(t, "aarch64", "6.2.0")
			if tc.nativeVersion == "" {
				if err := os.RemoveAll(h.nativeBin); err != nil {
					t.Fatal(err)
				}
			} else {
				writeExecutable(t, filepath.Join(h.nativeBin, "qemu-system-aarch64"), "#!/bin/sh\necho 'QEMU emulator version "+tc.nativeVersion+"'\n")
			}
			output, err := h.run(t)
			if err == nil || !strings.Contains(output, "no QEMU 8.0 or newer for aarch64 guests") || !strings.Contains(output, "--native-devices") {
				t.Fatalf("Install must fail before any guest starts: %v\n%s", err, output)
			}
			if _, err := os.Stat(h.dropin()); !os.IsNotExist(err) {
				t.Fatalf("a failed Install must not write a drop-in: %v", err)
			}
		})
	}
	// A runtime without host setup --native-devices keeps the system QEMU.
	h := newNativeQEMUHost(t)
	h.legacyRuntime = true
	h.systemQEMU(t, "x86_64", "6.2.0")
	h.systemQEMU(t, "aarch64", "6.2.0")
	if err := os.RemoveAll(h.nativeBin); err != nil {
		t.Fatal(err)
	}
	output, err := h.run(t)
	if err != nil {
		t.Fatalf("a legacy runtime must keep the system QEMU: %v\n%s", err, output)
	}
	if !strings.Contains(output, "does not offer host setup --native-devices") {
		t.Fatalf("output does not explain the legacy case:\n%s", output)
	}
	if _, err := os.Stat(h.dropin()); !os.IsNotExist(err) {
		t.Fatalf("a drop-in must not name a QEMU that is not installed: %v", err)
	}
}

func TestNativeQEMUDropInRefusesUnmanagedFile(t *testing.T) {
	h := newNativeQEMUHost(t)
	h.systemQEMU(t, "x86_64", "6.2.0")
	h.systemQEMU(t, "aarch64", "6.2.0")
	if err := os.MkdirAll(filepath.Dir(h.dropin()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.dropin(), []byte("[Service]\nEnvironment=VM_QEMU_SYSTEM_X86_64=/opt/qemu/bin/qemu-system-x86_64\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	output, err := h.run(t)
	if err == nil || !strings.Contains(output, "refusing unmanaged native QEMU drop-in") {
		t.Fatalf("an unmanaged drop-in must be refused: %v\n%s", err, output)
	}
	got, _ := os.ReadFile(h.dropin())
	if !strings.Contains(string(got), "/opt/qemu/bin/qemu-system-x86_64") {
		t.Fatalf("the unmanaged drop-in was changed: %q", got)
	}
}

func TestNativeQEMUDropInTreatsUnparsedVersionsAsOld(t *testing.T) {
	for _, output := range []string{"QEMU emulator version 8.2", "QEMU emulator version 9", "qemu 9.0.0"} {
		t.Run(output, func(t *testing.T) {
			h := newNativeQEMUHost(t)
			h.systemQEMU(t, "aarch64", "10.0.0")
			writeExecutable(t, filepath.Join(h.pathBin, "qemu-system-x86_64"), "#!/bin/sh\necho '"+output+"'\n")
			if output, err := h.run(t); err != nil {
				t.Fatalf("configure native QEMU: %v\n%s", err, output)
			}
			got, err := os.ReadFile(h.dropin())
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(got), "VM_QEMU_SYSTEM_X86_64=") || strings.Contains(string(got), "VM_QEMU_SYSTEM_AARCH64") {
				t.Fatalf("version output vm cannot parse must select vm's QEMU:\n%s", got)
			}
		})
	}
}

// TestNativeQEMUDropInProbesTheDaemonPATH covers a newer QEMU on the install
// shell's PATH (for example ~/.local/bin) that the daemon does not see: the
// daemon resolves the old system QEMU, so the drop-in must still be written.
func TestNativeQEMUDropInProbesTheDaemonPATH(t *testing.T) {
	h := newNativeQEMUHost(t)
	daemonBin := filepath.Join(filepath.Dir(h.pathBin), "daemon")
	if err := os.MkdirAll(daemonBin, 0o755); err != nil {
		t.Fatal(err)
	}
	h.daemonPath = daemonBin
	for _, architecture := range []string{"aarch64", "x86_64"} {
		h.systemQEMU(t, architecture, "10.1.0")
		writeExecutable(t, filepath.Join(daemonBin, "qemu-system-"+architecture), "#!/bin/sh\necho 'QEMU emulator version 6.2.0 (Debian 1:6.2+dfsg-2ubuntu6.27)'\n")
	}
	if output, err := h.run(t); err != nil {
		t.Fatalf("configure native QEMU: %v\n%s", err, output)
	}
	got, err := os.ReadFile(h.dropin())
	if err != nil {
		t.Fatalf("the daemon's old QEMU must be replaced: %v", err)
	}
	if !strings.Contains(string(got), "VM_QEMU_SYSTEM_AARCH64=") || !strings.Contains(string(got), "VM_QEMU_SYSTEM_X86_64=") {
		t.Fatalf("drop-in = %q", got)
	}
}

func TestNativeQEMUDropInIsVerifiedOnTheRunningDaemon(t *testing.T) {
	const vmaasQEMU = "/opt/qemu/bin/qemu-system-aarch64"
	for _, tc := range []struct {
		name                   string
		vmaas, dropAArch64Live bool
		loaded                 func(h nativeQEMUHost) string
		wantError              string
	}{
		{name: "native-qemu-live"},
		{name: "vmaas-aarch64-wins", vmaas: true},
		{name: "daemon-lacks-override", dropAArch64Live: true, wantError: "does not run with VM_QEMU_SYSTEM_AARCH64="},
		{name: "unit-not-loaded", loaded: func(nativeQEMUHost) string { return "" }, wantError: "vm-daemon.service does not load VM_QEMU_SYSTEM_AARCH64="},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newNativeQEMUHost(t)
			h.systemQEMU(t, "x86_64", "6.2.0")
			h.systemQEMU(t, "aarch64", "6.2.0")
			aarch64 := filepath.Join(h.nativeBin, "qemu-system-aarch64")
			x86 := filepath.Join(h.nativeBin, "qemu-system-x86_64")
			if tc.vmaas {
				aarch64 = vmaasQEMU
				if err := os.MkdirAll(filepath.Dir(h.dropin()), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(filepath.Dir(h.dropin()), "60-dante-vmaas-qemu.conf"), []byte("# Managed by DANTE install-vmaas-host-qemu.\n[Service]\nEnvironment=VM_QEMU_SYSTEM_AARCH64="+vmaasQEMU+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			loaded := "VM_QEMU_SYSTEM_AARCH64=" + aarch64 + " VM_QEMU_SYSTEM_X86_64=" + x86 + "\n"
			if tc.loaded != nil {
				loaded = tc.loaded(h)
			}
			if err := os.WriteFile(filepath.Join(h.stubBin, "loaded-environment"), []byte(loaded), 0o644); err != nil {
				t.Fatal(err)
			}
			daemon := exec.Command("sleep", "60")
			daemon.Env = []string{"VM_QEMU_SYSTEM_X86_64=" + x86}
			if !tc.dropAArch64Live {
				daemon.Env = append(daemon.Env, "VM_QEMU_SYSTEM_AARCH64="+aarch64)
			}
			if err := daemon.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = daemon.Process.Kill(); _ = daemon.Wait() })
			output, err := h.runWith(t, fmt.Sprintf("\ndaemon_pid=%d\n%s", daemon.Process.Pid, verifyVMDaemonNativeQEMURemoteScript))
			if tc.wantError == "" {
				if err != nil {
					t.Fatalf("verify: %v\n%s", err, output)
				}
				if !strings.Contains(output, "vm-daemon runs with VM_QEMU_SYSTEM_AARCH64="+aarch64) || !strings.Contains(output, "vm-daemon runs with VM_QEMU_SYSTEM_X86_64="+x86) {
					t.Fatalf("output does not confirm the live overrides:\n%s", output)
				}
				return
			}
			if err == nil || !strings.Contains(output, tc.wantError) {
				t.Fatalf("want failure %q: %v\n%s", tc.wantError, err, output)
			}
		})
	}
}

func TestInstallVMDaemonVerifiesNativeQEMUAfterSetup(t *testing.T) {
	script := installVMDaemonRemoteScript("/home/devtech1/nico/vm/bin/vm")
	setup := strings.Index(script, `setup_output="$("${vm_binary}" setup 2>&1)"`)
	verify := strings.Index(script, verifyVMDaemonNativeQEMURemoteScript)
	if setup < 0 || verify < setup {
		t.Fatal("the running daemon's QEMU override must be verified after vm setup restarts it")
	}
}

// TestUninstallRefusesUnmanagedNativeQEMUDropInBeforeAnyChange runs the
// uninstall script with an unmanaged 55- drop-in next to managed 50- and 60-
// drop-ins. Uninstall must refuse before vm setup --uninstall or any removal.
func TestUninstallRefusesUnmanagedNativeQEMUDropInBeforeAnyChange(t *testing.T) {
	root := t.TempDir()
	configHome := filepath.Join(root, "config")
	unitDirectory := filepath.Join(configHome, "systemd", "user")
	dropinDirectory := filepath.Join(unitDirectory, "vm-daemon.service.d")
	binDirectory := filepath.Join(root, "bin")
	for _, directory := range []string{dropinDirectory, binDirectory} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	calls := filepath.Join(root, "calls")
	files := map[string]string{
		filepath.Join(unitDirectory, "vm-daemon.service"):            "# Managed by vm setup.\n",
		filepath.Join(dropinDirectory, "50-dante-kvm-affinity.conf"): "# Managed by DANTE install-nico-vm-prereqs.\n[Service]\n",
		filepath.Join(dropinDirectory, "60-dante-vmaas-qemu.conf"):   "# Managed by DANTE install-vmaas-host-qemu.\n[Service]\n",
		filepath.Join(dropinDirectory, nativeQEMUDropInName):         "[Service]\nEnvironment=VM_QEMU_SYSTEM_X86_64=/opt/qemu/bin/qemu-system-x86_64\n",
	}
	for filename, contents := range files {
		if err := os.WriteFile(filename, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	vmBinary := filepath.Join(binDirectory, "vm")
	writeExecutable(t, vmBinary, "#!/usr/bin/env bash\necho \"vm $*\" >>"+shellQuote(calls)+"\nrm -f -- \"${XDG_CONFIG_HOME}/systemd/user/vm-daemon.service\"\n")
	writeExecutable(t, filepath.Join(binDirectory, "systemctl"), "#!/usr/bin/env bash\necho \"systemctl $*\" >>"+shellQuote(calls)+"\ncase \"$*\" in *is-active*) exit 3 ;; esac\nexit 0\n")
	command := exec.Command("bash", "-euo", "pipefail", "-c", uninstallVMDaemonRemoteScript(vmBinary))
	command.Env = append(os.Environ(), "XDG_CONFIG_HOME="+configHome, "PATH="+binDirectory+":"+os.Getenv("PATH"))
	output, err := command.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "refusing unmanaged native QEMU drop-in") {
		t.Fatalf("an unmanaged 55- drop-in must be refused: %v\n%s", err, output)
	}
	for filename, contents := range files {
		got, err := os.ReadFile(filename)
		if err != nil || string(got) != contents {
			t.Errorf("refused uninstall changed %s: %q, %v", filename, got, err)
		}
	}
	if recorded, err := os.ReadFile(calls); err == nil {
		t.Fatalf("refused uninstall ran commands:\n%s", recorded)
	}
}

// TestUninstallRemovesOnlyTheManagedNativeQEMUDropIn covers a host where the
// 55- drop-in is the only DANTE file left: uninstall removes it and reloads
// the user manager.
func TestUninstallRemovesOnlyTheManagedNativeQEMUDropIn(t *testing.T) {
	root := t.TempDir()
	configHome := filepath.Join(root, "config")
	dropinDirectory := filepath.Join(configHome, "systemd", "user", "vm-daemon.service.d")
	binDirectory := filepath.Join(root, "bin")
	for _, directory := range []string{dropinDirectory, binDirectory} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	calls := filepath.Join(root, "calls")
	dropin := filepath.Join(dropinDirectory, nativeQEMUDropInName)
	if err := os.WriteFile(dropin, []byte("# Managed by DANTE install-nico-vm-prereqs for managed passt networking.\n[Service]\nEnvironment=VM_QEMU_SYSTEM_X86_64=/usr/local/lib/vm/qemu/current/bin/qemu-system-x86_64\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeExecutable(t, filepath.Join(binDirectory, "systemctl"), "#!/usr/bin/env bash\necho \"$*\" >>"+shellQuote(calls)+"\ncase \"$*\" in *is-active*) exit 3 ;; esac\nexit 0\n")
	command := exec.Command("bash", "-euo", "pipefail", "-c", uninstallVMDaemonRemoteScript(filepath.Join(binDirectory, "vm")))
	command.Env = append(os.Environ(), "XDG_CONFIG_HOME="+configHome, "PATH="+binDirectory+":"+os.Getenv("PATH"))
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("uninstall: %v\n%s", err, output)
	}
	for _, removed := range []string{dropin, dropinDirectory} {
		if _, err := os.Lstat(removed); !os.IsNotExist(err) {
			t.Errorf("uninstall left %s: %v", removed, err)
		}
	}
	recorded, _ := os.ReadFile(calls)
	if !strings.Contains(string(recorded), "--user daemon-reload\n") {
		t.Fatalf("uninstall must reload the user manager:\n%s", recorded)
	}
}
