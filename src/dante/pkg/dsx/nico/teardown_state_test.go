// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

type teardownStateRunner func(context.Context, []byte, ...string) ([]byte, error)

func (f teardownStateRunner) Run(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	return f(ctx, input, args...)
}

func TestRESTNamespaceAbsenceRequiresSuccessfulClusterRead(t *testing.T) {
	for _, test := range []struct {
		name, response string
		failure        error
		absent, fail   bool
	}{
		{name: "already removed", absent: true},
		{name: "present", response: `{"metadata":{"name":"nico-rest"}}`},
		{name: "still terminating", response: `{"metadata":{"name":"nico-rest","deletionTimestamp":"2026-09-29T00:00:00Z"}}`},
		{name: "unreachable", failure: errors.New("connection refused"), fail: true},
		{name: "unauthorized", failure: errors.New("forbidden"), fail: true},
		{name: "invalid response", response: "not JSON", fail: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := kube.NewWithRunner(teardownStateRunner(func(ctx context.Context, input []byte, args ...string) ([]byte, error) {
				want := []string{"kubectl", "get", "namespace", "nico-rest", "--ignore-not-found", "-o", "json", "--kubeconfig", "/remote/explicit-kubeconfig"}
				if len(input) != 0 || !reflect.DeepEqual(args, want) {
					t.Fatalf("unexpected command: %v", args)
				}
				if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 31*time.Second {
					t.Fatal("state read must be bounded")
				}
				return []byte(test.response), test.failure
			}), "/remote/explicit-kubeconfig", false)
			absent, err := restNamespaceAbsent(context.Background(), client, false)
			if absent != test.absent || (err != nil) != test.fail {
				t.Fatalf("absent=%v err=%v", absent, err)
			}
			if test.failure != nil && !errors.Is(err, test.failure) {
				t.Fatalf("cluster failure lost: %v", err)
			}
		})
	}
}

func TestRESTNamespaceAbsenceDryRunAndCancellation(t *testing.T) {
	mode := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = mode })
	for _, microk8s := range []bool{false, true} {
		absent, err := NewRemoteClient(nil, "").RESTNamespaceAbsent(context.Background(), microk8s)
		if absent || err != nil {
			t.Fatalf("dry-run must retain cleanup without SSH: absent=%v err=%v", absent, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	absent, err := restNamespaceAbsent(ctx, kube.NewWithRunner(nil, "", false), false)
	if absent || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read: absent=%v err=%v", absent, err)
	}
}

type teardownProbeExit int

func (e teardownProbeExit) Error() string   { return "filesystem probe returned false" }
func (e teardownProbeExit) ExitStatus() int { return int(e) }

func TestRESTNamespaceAbsentBeforeMicroK8sInstallationWithExplicitKubeconfig(t *testing.T) {
	client := kube.NewWithRunner(teardownStateRunner(func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
		if len(args) != 3 || args[0] != "test" {
			t.Fatalf("absent MicroK8s must not invoke kubectl or pass kubeconfig: %v", args)
		}
		switch args[2] {
		case "/snap/microk8s", "/var/snap/microk8s":
			return nil, teardownProbeExit(1)
		default:
			return nil, nil
		}
	}), "/home/user/.kube/config", false)
	absent, err := restNamespaceAbsent(context.Background(), client, true)
	if !absent || err != nil {
		t.Fatalf("fresh MicroK8s host: absent=%v error=%v", absent, err)
	}
}
