// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package qemu

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type transientStartRunner struct {
	calls           int
	retriedCPUModel string
}

func (r *transientStartRunner) Run(_ context.Context, _ string, _ []*os.File, args ...string) error {
	r.calls++
	if r.calls > 1 {
		for index, argument := range args {
			if argument == "-cpu" && index+1 < len(args) {
				r.retriedCPUModel = args[index+1]
			}
		}
		return nil
	}
	for index, argument := range args {
		if argument == "-D" && index+1 < len(args) {
			if err := os.WriteFile(args[index+1], []byte("qemu-system-aarch64: failed to create scratch VCPU with SVE enabled\n"), 0o600); err != nil {
				return err
			}
			return errors.New("qemu exited during host CPU probing")
		}
	}
	return errors.New("QEMU log argument is missing")
}

type stoppedProcess struct{}

func (stoppedProcess) Alive(string) (bool, error)         { return false, nil }
func (stoppedProcess) Wait(context.Context, string) error { return nil }

func TestStartRetriesTransientARMKVMProbeFailure(t *testing.T) {
	parent := t.TempDir()
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	runner := &transientStartRunner{}
	client := NewLive(filepath.Join(parent, "vm"))
	client.Runner = runner
	client.Process = stoppedProcess{}
	client.KVMProbe = func() error { return nil }

	_, err := client.Start(context.Background(), StartRequest{
		ID: "machine-1", Name: "dpu-1", Architecture: "aarch64", MachineType: "virt,accel=kvm", CPUs: 4, MemoryMiB: 4096,
	})
	if err != nil {
		t.Fatal(err)
	}
	if runner.calls != 2 {
		t.Fatalf("QEMU start attempts = %d, want 2", runner.calls)
	}
	if runner.retriedCPUModel != "host,sve=off" {
		t.Fatalf("retried QEMU CPU model = %q, want host,sve=off", runner.retriedCPUModel)
	}
}

func TestTransientARMKVMProbeFailureIsNarrow(t *testing.T) {
	directory := t.TempDir()
	logPath := filepath.Join(directory, "qemu.log")
	for _, test := range []struct {
		name    string
		content string
		want    bool
	}{
		{name: "SVE scratch VCPU", content: "failed to create scratch VCPU with SVE enabled", want: true},
		{name: "deterministic firmware error", content: "Could not load PC BIOS", want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := os.WriteFile(logPath, []byte(test.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := transientARMKVMProbeFailure(logPath); got != test.want {
				t.Fatalf("transientARMKVMProbeFailure() = %t, want %t", got, test.want)
			}
		})
	}
}

func TestDisableSVEInCPUArgumentIsNarrow(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
		want bool
		cpu  string
	}{
		{name: "automatic host", args: []string{"-machine", "virt,accel=kvm", "-cpu", "host"}, want: true, cpu: "host,sve=off"},
		{name: "explicit model", args: []string{"-cpu", "neoverse-v2"}, want: false, cpu: "neoverse-v2"},
		{name: "explicit SVE", args: []string{"-cpu", "host,sve=on"}, want: false, cpu: "host,sve=on"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := disableSVEInCPUArgument(test.args); got != test.want {
				t.Fatalf("disableSVEInCPUArgument() = %t, want %t", got, test.want)
			}
			if got := test.args[len(test.args)-1]; got != test.cpu {
				t.Fatalf("CPU model = %q, want %q", got, test.cpu)
			}
		})
	}
}
