// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

type testExitStatus int

func (e testExitStatus) Error() string   { return fmt.Sprintf("exit %d", e) }
func (e testExitStatus) ExitStatus() int { return int(e) }

type probeEntry struct{ exists, link, directory, searchable bool }

func TestMicroK8sAbsenceRequiresAccessibleEmptyInstallationPaths(t *testing.T) {
	for _, test := range []struct {
		name            string
		edit            func(map[string]probeEntry)
		failure         error
		absent, wantErr bool
	}{
		{name: "both installations absent", absent: true},
		{name: "snap parents absent", absent: true, edit: func(fs map[string]probeEntry) { delete(fs, "/snap"); delete(fs, "/var/snap") }},
		{name: "snap installation present", edit: func(fs map[string]probeEntry) { fs["/snap/microk8s"] = probeEntry{exists: true} }},
		{name: "snap data present", edit: func(fs map[string]probeEntry) { fs["/var/snap/microk8s"] = probeEntry{exists: true} }},
		{name: "dangling installation link", edit: func(fs map[string]probeEntry) { fs["/snap/microk8s"] = probeEntry{link: true} }},
		{name: "dangling data link", edit: func(fs map[string]probeEntry) { fs["/var/snap/microk8s"] = probeEntry{link: true} }},
		{name: "inaccessible ancestor", wantErr: true, edit: func(fs map[string]probeEntry) { fs["/var/snap"] = probeEntry{exists: true, directory: true} }},
		{name: "broken ancestor link", wantErr: true, edit: func(fs map[string]probeEntry) { fs["/snap"] = probeEntry{link: true} }},
		{name: "SSH failure", failure: errors.New("transport unavailable"), wantErr: true},
		{name: "test failure", failure: testExitStatus(2), wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fs := map[string]probeEntry{}
			for _, name := range []string{"/", "/snap", "/var", "/var/snap"} {
				fs[name] = probeEntry{exists: true, directory: true, searchable: true}
			}
			if test.edit != nil {
				test.edit(fs)
			}
			client := NewWithRunner(runnerFunc(func(ctx context.Context, input []byte, args ...string) ([]byte, error) {
				if len(input) != 0 || len(args) != 3 || args[0] != "test" {
					t.Fatalf("unexpected probe arguments: %q", args)
				}
				if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 16*time.Second {
					t.Fatal("probe has no bounded deadline")
				}
				if test.failure != nil {
					return nil, fmt.Errorf("wrapped: %w", test.failure)
				}
				entry := fs[args[2]]
				var yes bool
				switch args[1] {
				case "-e":
					yes = entry.exists
				case "-L":
					yes = entry.link
				case "-d":
					yes = entry.directory
				case "-x":
					yes = entry.searchable
				default:
					t.Fatalf("unexpected test predicate %s", args[1])
				}
				if yes {
					return nil, nil
				}
				return nil, &commandExitError{tool: "test", operation: args[1], status: 1, cause: testExitStatus(1)}
			}), "/kubeconfig/must-not-be-passed", false)
			absent, err := client.MicroK8sAbsent(context.Background())
			if absent != test.absent || (err != nil) != test.wantErr {
				t.Fatalf("absent=%v error=%v", absent, err)
			}
		})
	}
}

func TestMicroK8sProbeDryRunAndCancellation(t *testing.T) {
	client := NewWithRunner(runnerFunc(func(context.Context, []byte, ...string) ([]byte, error) {
		t.Fatal("unexpected remote probe")
		return nil, nil
	}), "", true)
	if absent, err := client.MicroK8sAbsent(context.Background()); absent || err != nil {
		t.Fatalf("dry-run absence=%v error=%v", absent, err)
	}
	client.DryRun = false
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if absent, err := client.MicroK8sAbsent(ctx); absent || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled absence=%v error=%v", absent, err)
	}
	client = NewWithRunner(runnerFunc(func(ctx context.Context, _ []byte, _ ...string) ([]byte, error) { <-ctx.Done(); return nil, ctx.Err() }), "", false)
	ctx, cancel = context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if absent, err := client.MicroK8sAbsent(ctx); absent || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timed out absence=%v error=%v", absent, err)
	}
}

func TestProbeExecutableAndExitStatusRemainSafe(t *testing.T) {
	command, err := commandLine([]string{"test", "-e", "/snap/microk8s"})
	if err != nil || !strings.Contains(command, "'test' '-e' '/snap/microk8s'") {
		t.Fatalf("command=%q error=%v", command, err)
	}
	cause := errors.New("remote sensitive output")
	err = &commandExitError{tool: "test", operation: "-e", status: 1, cause: cause}
	var status interface{ ExitStatus() int }
	if !errors.As(err, &status) || status.ExitStatus() != 1 || !errors.Is(err, cause) || strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("unsafe status wrapper: %v", err)
	}
}
