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
	calls int
}

func (r *transientStartRunner) Run(_ context.Context, _ string, _ []*os.File, args ...string) error {
	r.calls++
	if r.calls > 1 {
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
		ID: "machine-1", Name: "dpu-1", Architecture: "aarch64", CPUs: 4, MemoryMiB: 4096,
	})
	if err != nil {
		t.Fatal(err)
	}
	if runner.calls != 2 {
		t.Fatalf("QEMU start attempts = %d, want 2", runner.calls)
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
