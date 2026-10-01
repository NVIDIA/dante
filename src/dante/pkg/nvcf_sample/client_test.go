// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf_sample

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"io"
	"os"
	"testing"
)

type fakeRemote struct {
	calls int
	req   Request
	err   error
}

func (f *fakeRemote) Stage(input io.Reader) (string, error) {
	_, err := io.Copy(io.Discard, input)
	return "/tmp/dante-nvcf-source.test.tar.gz", err
}
func (f *fakeRemote) RemoveArchive(string) error { return nil }
func (f *fakeRemote) Run(_ string, env map[string]string) ([]byte, error) {
	f.calls++
	raw, err := base64.StdEncoding.DecodeString(env["DANTE_NVCF_REQUEST"])
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &f.req); err != nil {
		return nil, err
	}
	return nil, f.err
}
func request(operation string) Request {
	return Request{Operation: operation, StateDir: "/var/tmp/sample", Instance: "demo", SourcePath: "/opt/nvcf", TimeoutSeconds: 600, BackendPort: 8000, Confirm: true}
}
func TestRejectUnsafeRequestsBeforeRemoteExecution(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Request)
	}{
		{"unconfirmed destroy", func(r *Request) { r.Confirm = false }},
		{"namespace injection", func(r *Request) { r.Instance = "demo;reset" }},
		{"root state", func(r *Request) { r.StateDir = "/" }},
		{"relative state", func(r *Request) { r.StateDir = "relative" }},
		{"invalid timeout", func(r *Request) { r.TimeoutSeconds = 0 }},
		{"loopback backend", func(r *Request) { r.Operation = "deploy"; r.BackendAddress = "127.0.0.1" }},
		{"missing model", func(r *Request) { r.Operation = "deploy"; r.BackendAddress = "10.0.0.10" }},
		{"wrong sample model", func(r *Request) { r.Operation = "deploy"; r.ModelName = "qwen" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := request("destroy")
			tc.change(&r)
			remote := &fakeRemote{}
			_, err := (Client{remote: remote}).Run(r)
			if err == nil || remote.calls != 0 {
				t.Fatalf("err=%v calls=%d", err, remote.calls)
			}
		})
	}
}
func TestDryRunNeverExecutesOrClaimsDeployment(t *testing.T) {
	old := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = old })
	for _, op := range []string{"build", "deploy", "destroy"} {
		remote := &fakeRemote{}
		result, err := (Client{remote: remote}).Run(request(op))
		if err != nil {
			t.Fatal(err)
		}
		if remote.calls != 0 || result.Executed {
			t.Fatalf("dry-run executed: %+v", result)
		}
	}
}
func TestRemoteFailurePreservesCause(t *testing.T) {
	sentinel := errors.New("remote failure")
	remote := &fakeRemote{err: sentinel}
	result, err := (Client{remote: remote}).Run(request("build"))
	if !errors.Is(err, sentinel) || result.Executed {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
func TestExternalBackendAndPathsSurviveTransport(t *testing.T) {
	r := request("deploy")
	r.BackendAddress = "10.0.0.10"
	r.ModelName = "qwen3.8-27b"
	r.StateDir = "/tmp/sample with spaces"
	remote := &fakeRemote{}
	result, err := (Client{remote: remote}).Run(r)
	if err != nil {
		t.Fatal(err)
	}
	if remote.req != r || !result.Executed || result.ModelName != r.ModelName {
		t.Fatalf("request=%+v result=%+v", remote.req, result)
	}
}

func TestAutomaticSourceStagedWithPinnedRevision(t *testing.T) {
	r := request("build")
	r.SourcePath = ""
	r.SourceRepository = "NVIDIA/nvcf"
	r.SourceRevision = "feat/new-llm-stack"
	file, err := os.CreateTemp(t.TempDir(), "archive")
	if err != nil {
		t.Fatal(err)
	}
	remote := &fakeRemote{}
	client := Client{remote: remote, acquire: func(Request) (*sourceArchive, error) {
		return &sourceArchive{file: file, commit: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", sha256: "digest"}, nil
	}}
	if _, err := client.Run(r); err != nil {
		t.Fatal(err)
	}
	if remote.req.SourceCommit != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" || remote.req.SourceArchive == "" {
		t.Fatalf("missing source provenance: %+v", remote.req)
	}
	if _, err := os.Stat(file.Name()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source archive retained: %v", err)
	}
}
func TestAutomaticSourceDryRunDoesNotDownload(t *testing.T) {
	old := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = old })
	r := request("build")
	r.SourcePath = ""
	r.SourceRepository = "NVIDIA/nvcf"
	r.SourceRevision = "feat/new-llm-stack"
	client := Client{remote: &fakeRemote{}, acquire: func(Request) (*sourceArchive, error) { t.Fatal("dry run downloaded source"); return nil, nil }}
	if _, err := client.Run(r); err != nil {
		t.Fatal(err)
	}
}
