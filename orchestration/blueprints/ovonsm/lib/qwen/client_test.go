// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package qwen

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

type fakeRemote struct {
	calls   int
	request Request
	err     error
}

func (f *fakeRemote) Run(_ string, env map[string]string) ([]byte, error) {
	f.calls++
	data, err := base64.StdEncoding.DecodeString(env["DANTE_QWEN_REQUEST"])
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &f.request); err != nil {
		return nil, err
	}
	return nil, f.err
}
func validRequest(op string) Request {
	return Request{
		Operation: op, StateDir: "/var/tmp/qwen", Instance: "dante-qwen", TimeoutSeconds: 1200,
		Image: "vllm/vllm-openai@sha256:" + strings.Repeat("a", 64), Model: "Qwen/Qwen3.8-27B-FP8", Revision: strings.Repeat("b", 40),
		Namespace: "dante-nvcf-models", BackendAddress: "10.0.0.2", BackendPort: 8000, ModelName: "qwen3.8-27b",
		GPUUUID: "GPU-abcd-1234", GPUDevice: "/dev/nvidia0", MaxModelLen: 1000000, Confirm: true,
	}
}
func TestDryRunDoesNotExecute(t *testing.T) {
	old := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = old })
	for _, op := range []string{"build", "deploy", "destroy"} {
		remote := &fakeRemote{}
		result, err := (Client{remote: remote}).Run(validRequest(op))
		if err != nil || remote.calls != 0 || result.Executed {
			t.Fatalf("%s: %+v %v", op, result, err)
		}
	}
}
func TestRejectInvalidRequestBeforeSSH(t *testing.T) {
	cases := []struct {
		name, op string
		change   func(*Request)
	}{
		{"unconfirmed", "destroy", func(r *Request) { r.Confirm = false }},
		{"unbound GPU", "deploy", func(r *Request) { r.GPUUUID = "" }},
		{"loopback", "deploy", func(r *Request) { r.BackendAddress = "127.0.0.1" }},
		{"context too large", "deploy", func(r *Request) { r.MaxModelLen = 1000001 }},
		{"mutable image", "build", func(r *Request) { r.Image = "vllm/vllm-openai:latest" }},
		{"mutable model", "build", func(r *Request) { r.Revision = "main" }},
		{"root state", "deploy", func(r *Request) { r.StateDir = "/" }},
		{"invalid namespace", "destroy", func(r *Request) { r.Namespace = "*" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := validRequest(tc.op)
			tc.change(&r)
			remote := &fakeRemote{}
			if _, err := (Client{remote: remote}).Run(r); err == nil || remote.calls != 0 {
				t.Fatalf("err=%v calls=%d", err, remote.calls)
			}
		})
	}
}
func TestRequestAndFailureCauseSurviveTransport(t *testing.T) {
	r := validRequest("deploy")
	r.StateDir = "/var/tmp/qwen with spaces"
	cause := errors.New("remote error")
	remote := &fakeRemote{err: cause}
	result, err := (Client{remote: remote}).Run(r)
	if !errors.Is(err, cause) || result.Executed || remote.request != r {
		t.Fatalf("result=%+v err=%v request=%+v", result, err, remote.request)
	}
}
