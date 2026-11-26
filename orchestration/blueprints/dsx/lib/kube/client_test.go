// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

type runnerFunc func(context.Context, []byte, ...string) ([]byte, error)

func (f runnerFunc) Run(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	return f(ctx, input, args...)
}

func TestGetDoesNotConfuseFailuresWithAbsence(t *testing.T) {
	for _, test := range []struct {
		name            string
		data            string
		err             error
		wantErr, absent bool
	}{
		{"absent", "", nil, false, true},
		{"present", `{"kind":"Service","spec":{"clusterIP":"10.0.0.1"}}`, nil, false, false},
		{"RBAC", "", errors.New("forbidden"), true, true},
		{"network", "", context.DeadlineExceeded, true, true},
		{"malformed", "not-json", nil, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := NewWithRunner(runnerFunc(func(_ context.Context, input []byte, args ...string) ([]byte, error) {
				if !reflect.DeepEqual(args, []string{"kubectl", "get", "service", "sim", "--ignore-not-found", "-o", "json", "--namespace", "lab", "--kubeconfig", "/tmp/config with spaces"}) {
					t.Fatalf("unexpected args %q", args)
				}
				return []byte(test.data), test.err
			}), "/tmp/config with spaces", false)
			object, err := client.Get(context.Background(), "lab", "service", "sim")
			if (err != nil) != test.wantErr {
				t.Fatalf("error = %v", err)
			}
			if (object == nil) != test.absent {
				t.Fatalf("object = %v", object)
			}
		})
	}
}

func TestExecDoesNotPassKubeconfigToContainer(t *testing.T) {
	command := []string{"sh", "-c", "cat", "literal argument"}
	client := NewWithRunner(runnerFunc(func(_ context.Context, input []byte, args ...string) ([]byte, error) {
		separator := -1
		for i, arg := range args {
			if arg == "--" {
				separator = i
				break
			}
		}
		if separator < 0 || !reflect.DeepEqual(args[separator+1:], command) {
			t.Fatalf("container command changed: %q", args)
		}
		if separator < 2 || !reflect.DeepEqual(args[separator-2:separator], []string{"--kubeconfig", "/tmp/config with spaces"}) {
			t.Fatalf("missing Kubernetes connection options: %q", args)
		}
		if string(input) != "opaque stdin" {
			t.Fatal("exec stdin changed")
		}
		return nil, nil
	}), "/tmp/config with spaces", false)
	args := append([]string{"-n", "lab", "exec", "-i", "pod", "--"}, command...)
	if _, err := client.Kubectl(context.Background(), []byte("opaque stdin"), args...); err != nil {
		t.Fatal(err)
	}
}

func TestDryRunAndCancellationNeverCallRunner(t *testing.T) {
	client := NewWithRunner(runnerFunc(func(context.Context, []byte, ...string) ([]byte, error) {
		t.Fatal("unexpected side effect")
		return nil, nil
	}), "", true)
	if err := client.Apply(context.Background(), map[string]any{"kind": "Secret", "data": map[string]any{"password": "sensitive"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.DialContext(context.Background(), "tcp", "10.0.0.1:443"); err == nil {
		t.Fatal("dry-run dial succeeded")
	}
	client.DryRun = false
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := client.Delete(ctx, "lab", "deployment", "sim"); !errors.Is(err, context.Canceled) {
		t.Fatalf("delete error = %v", err)
	}
}

func TestApplyStreamsSecretsWithoutCommandArguments(t *testing.T) {
	client := NewWithRunner(runnerFunc(func(_ context.Context, input []byte, args ...string) ([]byte, error) {
		if !strings.Contains(string(input), "sensitive") {
			t.Fatal("missing stdin payload")
		}
		if strings.Contains(strings.Join(args, " "), "sensitive") {
			t.Fatal("secret in process arguments")
		}
		if strings.Contains(strings.Join(args, " "), "force") {
			t.Fatal("apply must not force ownership conflicts")
		}
		return nil, nil
	}), "", false)
	if err := client.Apply(context.Background(), map[string]any{"kind": "Secret", "data": map[string]any{"password": "sensitive"}}); err != nil {
		t.Fatal(err)
	}
}

func TestExistingNamespaceIsNotModified(t *testing.T) {
	calls := 0
	client := NewWithRunner(runnerFunc(func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
		calls++
		if args[1] != "get" {
			t.Fatal("existing namespace was modified")
		}
		return []byte(`{"kind":"Namespace","metadata":{"name":"shared"}}`), nil
	}), "", false)
	if err := client.EnsureNamespace(context.Background(), "shared"); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestDiagnosticsExcludeCredentialsAndApplicationOutput(t *testing.T) {
	client := NewWithRunner(runnerFunc(func(context.Context, []byte, ...string) ([]byte, error) {
		return []byte(`{"items":[{"metadata":{"name":"sim-123"},"status":{"phase":"Pending","containerStatuses":[{"name":"sim","state":{"waiting":{"reason":"ImagePullBackOff","message":"sensitive-password"}}}]}}]}`), nil
	}), "", false)
	got := client.Diagnostics(context.Background(), "lab", "app=sim")
	if !strings.Contains(got, "ImagePullBackOff") || strings.Contains(got, "sensitive") {
		t.Fatalf("unsafe or unhelpful diagnostics: %s", got)
	}
}

func TestSSHArgumentsRemainLiteralThroughShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SSH target uses POSIX shell")
	}
	values := []string{"kubectl", "get", "quote'and\"double", "$(printf injected)", "`printf injected`", "a;b|c&d", "line\nbreak", ""}
	var quoted []string
	for _, value := range values {
		q, err := quoteArg(value)
		if err != nil {
			t.Fatal(err)
		}
		quoted = append(quoted, q)
	}
	output, err := exec.Command("sh", "-c", "set -- "+strings.Join(quoted, " ")+`; printf '%s\000' "$@"`).Output()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(output), "\x00"), "\x00")
	if !reflect.DeepEqual(got, values) {
		t.Fatalf("shell changed arguments: got %q want %q", got, values)
	}
	if _, err := quoteArg("bad\x00value"); err == nil {
		t.Fatal("accepted NUL")
	}
	if _, err := commandLine([]string{"rm", "-rf", "/"}); err == nil {
		t.Fatal("accepted unexpected executable")
	}
}

func TestOutputLimitDrainsWithoutUnboundedMemory(t *testing.T) {
	var buf limitedBuffer
	chunk := []byte(strings.Repeat("x", 1<<20))
	for i := 0; i < 33; i++ {
		if n, err := buf.Write(chunk); err != nil || n != len(chunk) {
			t.Fatalf("write = %d,%v", n, err)
		}
	}
	data, overflow := buf.result()
	if len(data) != maxCommandOutput || !overflow {
		t.Fatalf("length=%d overflow=%t", len(data), overflow)
	}
}
