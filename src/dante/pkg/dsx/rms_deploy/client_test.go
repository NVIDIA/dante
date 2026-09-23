// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_deploy

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

type recordingRemote struct {
	runs     []string
	commands []string
	payload  []byte
}

func (r *recordingRemote) Run(script string, _ map[string]string) ([]byte, error) {
	r.runs = append(r.runs, script)
	if len(r.runs) == 1 {
		return []byte("DANTE_RMS_REVISION=" + strings.Repeat("a", 40) + "\n"), nil
	}
	if len(r.runs) == 2 {
		return []byte("DANTE_RMS_IMAGE=localhost:32000/rms@sha256:" + strings.Repeat("b", 64) + "\n"), nil
	}
	return nil, nil
}

func (r *recordingRemote) Input(command string, payload []byte) ([]byte, error) {
	r.commands = append(r.commands, command)
	r.payload = payload
	return nil, nil
}

func testRequest() Request {
	return Request{
		Repository: "https://github.com/dsx-ai-factory/nv-rms.git",
		Revision:   "9a8549cfb32297bbcfe2ade7a5bed5d9396acbdb", SourcePath: "/home/test/nv-rms",
		Namespace: "rms", DeploymentName: "rms",
	}
}

func TestDeployUsesPinnedRegistryDigest(t *testing.T) {
	remote := &recordingRemote{}
	client := Client{remote: remote}
	result, err := client.Deploy(context.Background(), testRequest())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Executed || result.Revision != strings.Repeat("a", 40) {
		t.Fatalf("unexpected result: %+v", result)
	}
	if len(remote.runs) != 3 || len(remote.commands) != 1 || remote.commands[0] != "microk8s kubectl apply -f -" {
		t.Fatalf("unexpected remote calls: runs=%d commands=%v", len(remote.runs), remote.commands)
	}
	var manifest struct {
		Items []struct {
			Kind string `json:"kind"`
			Spec struct {
				Template struct {
					Spec struct {
						HostNetwork bool `json:"hostNetwork"`
						Containers  []struct {
							Image string `json:"image"`
						} `json:"containers"`
					} `json:"spec"`
				} `json:"template"`
			} `json:"spec"`
		} `json:"items"`
	}
	if err := json.Unmarshal(remote.payload, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Items) != 4 || manifest.Items[2].Kind != "Deployment" {
		t.Fatalf("unexpected Kubernetes resources: %+v", manifest.Items)
	}
	if !manifest.Items[2].Spec.Template.Spec.HostNetwork || manifest.Items[2].Spec.Template.Spec.Containers[0].Image != result.Image {
		t.Fatalf("deployment does not use host networking and pinned image: %+v", manifest.Items[2])
	}
}

func TestDeployRejectsInvalidInputBeforeRemoteChanges(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*Request)
	}{
		{"relative source", func(req *Request) { req.SourcePath = "nv-rms" }},
		{"root source", func(req *Request) { req.SourcePath = "/" }},
		{"invalid namespace", func(req *Request) { req.Namespace = "RMS" }},
		{"invalid revision", func(req *Request) { req.Revision = "tag;exit" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := testRequest()
			test.mutate(&req)
			remote := &recordingRemote{}
			if _, err := (Client{remote: remote}).Deploy(context.Background(), req); err == nil {
				t.Fatal("expected validation error")
			}
			if len(remote.runs) != 0 {
				t.Fatal("remote changed before validation")
			}
		})
	}
}

func TestDestroyRemovesOnlyNamedRMSResources(t *testing.T) {
	remote := &recordingRemote{}
	result, err := (Client{remote: remote}).Destroy(context.Background(), DestroyRequest{
		Namespace: "rms", DeploymentName: "rms",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Executed || !result.Destroyed || result.Namespace != "rms" || result.DeploymentName != "rms" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if len(remote.runs) != 1 || remote.runs[0] != destroyScript || len(remote.commands) != 0 {
		t.Fatalf("unexpected remote calls: runs=%d commands=%v", len(remote.runs), remote.commands)
	}
	if strings.Contains(destroyScript, "delete namespace") || strings.Contains(destroyScript, "docker") || strings.Contains(destroyScript, "rm -") {
		t.Fatal("destroy script removes resources outside the RMS deployment")
	}
}

func TestDestroyRejectsInvalidNamesBeforeRemoteChanges(t *testing.T) {
	for _, test := range []struct {
		name string
		req  DestroyRequest
	}{
		{name: "invalid namespace", req: DestroyRequest{Namespace: "RMS", DeploymentName: "rms"}},
		{name: "invalid deployment", req: DestroyRequest{Namespace: "rms", DeploymentName: "rms;exit"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			remote := &recordingRemote{}
			if _, err := (Client{remote: remote}).Destroy(context.Background(), test.req); err == nil {
				t.Fatal("expected validation error")
			}
			if len(remote.runs) != 0 {
				t.Fatal("remote changed before validation")
			}
		})
	}
}

func TestDestroyDryRunDoesNotDelete(t *testing.T) {
	previousMode, previousRecord := dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
		dante_exec.DefaultRecordFile = previousRecord
	})
	dante_exec.DefaultExecMode = "dry-run"
	dante_exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	remote := &recordingRemote{}
	result, err := (Client{remote: remote}).Destroy(context.Background(), DestroyRequest{
		Namespace: "rms", DeploymentName: "rms",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Executed || result.Destroyed || len(remote.runs) != 0 {
		t.Fatalf("dry-run performed remote cleanup: result=%+v runs=%d", result, len(remote.runs))
	}
}

func TestCheckoutScriptClonesAndChecksOutCleanRevision(t *testing.T) {
	root := t.TempDir()
	origin := filepath.Join(root, "origin")
	checkout := filepath.Join(root, "checkout")
	bin := filepath.Join(root, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string]string{
		"microk8s": "#!/bin/sh\nexit 0\n",
		"docker":   "#!/bin/sh\nexit 0\n",
		"curl":     "#!/bin/sh\nexit 0\n",
		"timeout":  "#!/bin/sh\nshift\nexec \"$@\"\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
		return strings.TrimSpace(string(output))
	}
	runGit("init", "-b", "main", origin)
	if err := os.WriteFile(filepath.Join(origin, "README"), []byte("RMS release\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(origin, "Dockerfile"), []byte("FROM scratch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("-C", origin, "add", "README", "Dockerfile")
	runGit("-C", origin, "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-m", "release")
	revision := runGit("-C", origin, "rev-parse", "HEAD")

	cmd := exec.Command("bash", "-c", checkoutScript)
	cmd.Env = append(os.Environ(),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"RMS_REPOSITORY="+origin,
		"RMS_REVISION="+revision,
		"RMS_SOURCE="+checkout,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("checkout script: %v: %s", err, output)
	}
	if got := runGit("-C", checkout, "rev-parse", "HEAD"); got != revision {
		t.Fatalf("checkout revision = %s, want %s", got, revision)
	}
	if status := runGit("-C", checkout, "status", "--porcelain", "--untracked-files=all"); status != "" {
		t.Fatalf("checkout is dirty: %s", status)
	}
}
