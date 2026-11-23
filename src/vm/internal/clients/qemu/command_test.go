// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package qemu

import (
	"slices"
	"testing"
)

func argumentAfter(t *testing.T, arguments []string, flag string) string {
	t.Helper()
	index := slices.Index(arguments, flag)
	if index < 0 || index+1 >= len(arguments) {
		t.Fatalf("%s missing from %v", flag, arguments)
	}
	return arguments[index+1]
}

func stubEnvironment(t *testing.T, values map[string]string) {
	t.Helper()
	previous := lookupEnv
	lookupEnv = func(name string) (string, bool) {
		value, ok := values[name]
		return value, ok
	}
	t.Cleanup(func() { lookupEnv = previous })
}

func TestCommandForHostKVMPassesMachineTypeThroughWithAcceleration(t *testing.T) {
	stubEnvironment(t, nil)
	request := StartRequest{Name: "host-1", Architecture: "aarch64", MachineType: "virt,virtualization=on", CPUs: 4, MemoryMiB: 16384, DiskPath: "/tmp/disk.qcow2"}
	executable, arguments, err := commandForHostKVM(request, Runtime{}, "arm64", true)
	if err != nil {
		t.Fatal(err)
	}
	if executable != "qemu-system-aarch64" {
		t.Errorf("executable = %q, want qemu-system-aarch64", executable)
	}
	if machine := argumentAfter(t, arguments, "-machine"); machine != "virt,virtualization=on,accel=kvm" {
		t.Errorf("-machine = %q, want virt,virtualization=on,accel=kvm", machine)
	}
	if cpu := argumentAfter(t, arguments, "-cpu"); cpu != "host" {
		t.Errorf("-cpu = %q, want host under KVM", cpu)
	}
}

func TestCommandForHostKVMDefaultsMachineTypePerArchitecture(t *testing.T) {
	stubEnvironment(t, nil)
	for _, test := range []struct{ architecture, host, executable, machine string }{
		{"aarch64", "arm64", "qemu-system-aarch64", "virt,accel=kvm"},
		{"x86_64", "amd64", "qemu-system-x86_64", "q35,accel=kvm"},
	} {
		request := StartRequest{Name: "m", Architecture: test.architecture, CPUs: 1, MemoryMiB: 512, DiskPath: "/tmp/disk.qcow2"}
		executable, arguments, err := commandForHostKVM(request, Runtime{}, test.host, true)
		if err != nil {
			t.Fatal(err)
		}
		if executable != test.executable {
			t.Errorf("%s executable = %q, want %q", test.architecture, executable, test.executable)
		}
		if machine := argumentAfter(t, arguments, "-machine"); machine != test.machine {
			t.Errorf("%s -machine = %q, want %q", test.architecture, machine, test.machine)
		}
	}
}

func TestCommandForHostKVMHonorsSystemEmulatorOverride(t *testing.T) {
	stubEnvironment(t, map[string]string{EnvQEMUSystemAArch64: " /opt/qemu/bin/qemu-system-aarch64 ", EnvQEMUSystemX86_64: ""})
	request := StartRequest{Name: "m", Architecture: "aarch64", CPUs: 1, MemoryMiB: 512, DiskPath: "/tmp/disk.qcow2"}
	executable, _, err := commandForHostKVM(request, Runtime{}, "arm64", true)
	if err != nil {
		t.Fatal(err)
	}
	if executable != "/opt/qemu/bin/qemu-system-aarch64" {
		t.Errorf("aarch64 executable = %q, want the trimmed override", executable)
	}
	// An empty override keeps the PATH lookup, and each architecture only
	// honors its own variable.
	request.Architecture = "x86_64"
	executable, _, err = commandForHostKVM(request, Runtime{}, "amd64", true)
	if err != nil {
		t.Fatal(err)
	}
	if executable != "qemu-system-x86_64" {
		t.Errorf("x86_64 executable = %q, want qemu-system-x86_64", executable)
	}
}

func TestCommandForHostKVMNetworkBootHTTPDisablesFirmwarePXE(t *testing.T) {
	stubEnvironment(t, nil)
	pxeOff := []string{
		"-fw_cfg", "name=opt/org.tianocore/IPv4PXESupport,string=n",
		"-fw_cfg", "name=opt/org.tianocore/IPv6PXESupport,string=n",
	}
	request := StartRequest{Name: "host-1", Architecture: "aarch64", Firmware: "/firmware/QEMU_EFI.fd", NetworkBoot: "http", CPUs: 1, MemoryMiB: 512, DiskPath: "/tmp/disk.qcow2"}
	_, arguments, err := commandForHostKVM(request, Runtime{}, "arm64", true)
	if err != nil {
		t.Fatal(err)
	}
	index := slices.Index(arguments, "-fw_cfg")
	if index < 0 || !slices.Equal(arguments[index:min(index+len(pxeOff), len(arguments))], pxeOff) {
		t.Errorf("network_boot http arguments = %v, want %v", arguments, pxeOff)
	}
	request.NetworkBoot = ""
	_, arguments, err = commandForHostKVM(request, Runtime{}, "arm64", true)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(arguments, "-fw_cfg") {
		t.Errorf("unset network_boot added -fw_cfg: %v", arguments)
	}
}
