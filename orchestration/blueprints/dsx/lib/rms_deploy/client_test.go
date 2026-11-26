// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_deploy

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

type recordingRemote struct {
	runs []string
	fail bool
}

func (r *recordingRemote) Run(_ context.Context, script string, _ map[string]string) ([]byte, error) {
	r.runs = append(r.runs, script)
	if r.fail {
		return nil, errors.New("build failed")
	}
	if len(r.runs) == 1 {
		return []byte("DANTE_RMS_REVISION=" + strings.Repeat("a", 40) + "\n"), nil
	}
	return []byte("DANTE_RMS_IMAGE=localhost:32000/rms-api@sha256:" + strings.Repeat("b", 64) + "\n"), nil
}

func testRequest() Request {
	return Request{Repository: DefaultRepository, Revision: "9a8549cfb32297bbcfe2ade7a5bed5d9396acbdb", SourcePath: "/home/test/nv-rms", Namespace: "rack-manager", Release: "rack-manager", Insecure: true}
}

func TestSourceBuildFeedsPinnedDigestIntoSharedHelmInstaller(t *testing.T) {
	remote, cluster := &recordingRemote{}, newFake()
	wantImage := "localhost:32000/rms-api:" + strings.Repeat("a", 40) + "@sha256:" + strings.Repeat("b", 64)
	cluster.manifest = strings.ReplaceAll(validManifest, "registry.example/rms:v1.2.3", wantImage)
	result, err := (Client{remote: remote, Kube: cluster}).Deploy(context.Background(), testRequest())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Executed || result.Revision != strings.Repeat("a", 40) || result.Image != "localhost:32000/rms-api@sha256:"+strings.Repeat("b", 64) || result.ChartPath != "/home/test/nv-rms/helm" {
		t.Fatalf("unexpected source deployment result: %+v", result)
	}
	if len(remote.runs) != 2 || remote.runs[0] != checkoutScript || remote.runs[1] != buildScript {
		t.Fatalf("unexpected source commands: %d", len(remote.runs))
	}
	installed := false
	for i, args := range cluster.commands {
		if args[0] != "upgrade" {
			continue
		}
		installed = true
		if args[3] != "/home/test/nv-rms/helm" {
			t.Fatalf("wrong source chart: %v", args)
		}
		var overrides map[string]any
		if err := yaml.Unmarshal(cluster.inputs[i], &overrides); err != nil {
			t.Fatal(err)
		}
		if field(overrides, "apiServer", "image", "repository") != "localhost:32000/rms-api" || field(overrides, "apiServer", "image", "tag") != strings.TrimPrefix(wantImage, "localhost:32000/rms-api:") {
			t.Fatalf("source digest was not passed through Helm: %v", overrides)
		}
	}
	if !installed {
		t.Fatal("source build did not use Helm")
	}
}

func TestSourceBuildFailureNeverInstallsHelm(t *testing.T) {
	remote, cluster := &recordingRemote{fail: true}, newFake()
	if _, err := (Client{remote: remote, Kube: cluster}).Deploy(context.Background(), testRequest()); err == nil {
		t.Fatal("expected build failure")
	}
	if cluster.mutations != 0 {
		t.Fatal("failed source build mutated cluster")
	}
}

type chartProbeKube struct {
	*fakeKube
	chart      string
	chartError error
}

func (f *chartProbeKube) Helm(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	if args[0] == "show" {
		f.chart = args[2]
		if f.chartError != nil {
			return nil, f.chartError
		}
	}
	return f.fakeKube.Helm(ctx, input, args...)
}

func TestSourceChartOverrideAndMissingChartFailBeforeBuild(t *testing.T) {
	for _, available := range []bool{false, true} {
		req := testRequest()
		req.ChartPath = "/operator/pinned-rms-chart.tgz"
		remote := &recordingRemote{}
		cluster := &chartProbeKube{fakeKube: newFake()}
		cluster.manifest = strings.ReplaceAll(validManifest, "registry.example/rms:v1.2.3", "localhost:32000/rms-api:"+strings.Repeat("a", 40)+"@sha256:"+strings.Repeat("b", 64))
		if !available {
			cluster.chartError = errors.New("chart is absent")
		}
		result, err := (Client{Kube: cluster, remote: remote}).Deploy(context.Background(), req)
		if cluster.chart != req.ChartPath {
			t.Fatalf("chart override ignored: %s", cluster.chart)
		}
		if available {
			if err != nil || result.ChartPath != req.ChartPath {
				t.Fatalf("override result=%+v err=%v", result, err)
			}
		} else {
			if err == nil || !strings.Contains(err.Error(), "before image build") || len(remote.runs) != 1 || cluster.mutations != 0 {
				t.Fatalf("missing chart built image or mutated cluster: runs=%d changes=%d err=%v", len(remote.runs), cluster.mutations, err)
			}
			if result.Validation == "dry-run" {
				t.Fatal("real failure reported as dry-run")
			}
		}
	}
}

func TestCanceledLifecycleRequestsPerformNoRemoteWork(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	remote, cluster := &recordingRemote{}, newFake()
	client := Client{remote: remote, Kube: cluster}
	if _, err := client.Deploy(ctx, testRequest()); !errors.Is(err, context.Canceled) {
		t.Fatalf("deploy error=%v", err)
	}
	if _, err := client.Destroy(ctx, DestroyRequest{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("destroy error=%v", err)
	}
	if len(remote.runs) != 0 || len(cluster.commands) != 0 || cluster.mutations != 0 {
		t.Fatal("canceled request performed remote work")
	}
}

func TestSourceDryRunValidatesFullPlanWithoutRemote(t *testing.T) {
	remote, cluster := &recordingRemote{}, newFake()
	result, err := (Client{DryRun: true, remote: remote, Kube: cluster}).Deploy(context.Background(), testRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result.Executed || result.Validation != "dry-run" || result.ChartPath != "/home/test/nv-rms/helm" || result.Endpoint != APIURL("rack-manager", true) {
		t.Fatalf("unexpected dry-run result: %+v", result)
	}
	if len(remote.runs) != 0 || len(cluster.commands) != 0 || cluster.mutations != 0 {
		t.Fatal("dry-run performed remote work")
	}
}

func TestDeployRejectsInvalidInputBeforeRemoteChanges(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*Request)
	}{
		{"relative source", func(r *Request) { r.SourcePath = "nv-rms" }},
		{"root source", func(r *Request) { r.SourcePath = "/" }},
		{"namespace", func(r *Request) { r.Namespace = "RMS" }},
		{"revision", func(r *Request) { r.Revision = "tag;exit" }},
		{"source and image", func(r *Request) { r.ImageRepository, r.ImageTag = "example/rms", "v1" }},
		{"chart", func(r *Request) { r.ChartPath = "relative" }},
		{"timeout", func(r *Request) { r.WaitTimeoutSeconds = 3601 }},
		{"secure config", func(r *Request) { r.Insecure = false }},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := testRequest()
			test.mutate(&req)
			remote, cluster := &recordingRemote{}, newFake()
			if _, err := (Client{remote: remote, Kube: cluster}).Deploy(context.Background(), req); err == nil {
				t.Fatal("expected validation error")
			}
			if len(remote.runs) != 0 || cluster.mutations != 0 {
				t.Fatal("changed remote before validation")
			}
		})
	}
}

type absentKube struct {
	*fakeKube
	absent bool
	err    error
	probes int
}

func (f *absentKube) MicroK8sAbsent(context.Context) (bool, error) {
	f.probes++
	return f.absent, f.err
}

func TestDestroyMicroK8sAbsenceShortcutIsExplicitAndFailsClosed(t *testing.T) {
	for _, test := range []struct {
		name     string
		absent   bool
		probeErr error
		skip     bool
		wantErr  bool
		wantSkip bool
	}{
		{name: "absent", absent: true, skip: true, wantSkip: true},
		{name: "present", skip: true},
		{name: "probe failure", skip: true, probeErr: errors.New("SSH unavailable"), wantErr: true},
		{name: "opt out", absent: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			cluster := &absentKube{fakeKube: ownedFake(), absent: test.absent, err: test.probeErr}
			result, err := (Client{Kube: cluster}).Destroy(context.Background(), DestroyRequest{Namespace: "rack-manager", Release: "rack-manager", SkipIfMicroK8sAbsent: test.skip})
			if (err != nil) != test.wantErr {
				t.Fatalf("error=%v", err)
			}
			if (result.SkipReason == "microk8s-absent") != test.wantSkip {
				t.Fatalf("result=%+v", result)
			}
			if (test.wantSkip || test.wantErr) && cluster.mutations != 0 {
				t.Fatal("mutated cluster despite absence/probe failure")
			}
			if !test.skip && cluster.probes != 0 {
				t.Fatal("probe was not opt-in")
			}
		})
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
		"timeout":  "#!/bin/sh\nwhile [ \"${1#--}\" != \"$1\" ]; do shift; done\nshift\nexec \"$@\"\n",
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

type cancelingSourceRemote struct {
	stage     string
	entered   chan struct{}
	deadlines map[string]time.Duration
}

func (r *cancelingSourceRemote) Run(ctx context.Context, script string, _ map[string]string) ([]byte, error) {
	name := "checkout"
	if script == buildScript {
		name = "build"
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return nil, errors.New("source operation has no deadline")
	}
	r.deadlines[name] = time.Until(deadline)
	if name == r.stage {
		close(r.entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return []byte("DANTE_RMS_REVISION=" + strings.Repeat("a", 40) + "\n"), nil
}

func TestCancellationInterruptsActiveSourceStagesBeforeHelmMutation(t *testing.T) {
	for _, stage := range []string{"checkout", "build"} {
		t.Run(stage, func(t *testing.T) {
			remote := &cancelingSourceRemote{stage: stage, entered: make(chan struct{}), deadlines: map[string]time.Duration{}}
			cluster := newFake()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { _, err := (Client{remote: remote, Kube: cluster}).Deploy(ctx, testRequest()); done <- err }()
			select {
			case <-remote.entered:
			case <-time.After(time.Second):
				t.Fatal("source stage never entered")
			}
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("source stage did not observe cancellation")
			}
			for name, remaining := range remote.deadlines {
				expected := 35 * time.Minute
				if name == "build" {
					expected = 5 * time.Hour
				}
				if remaining > expected || remaining < expected-time.Minute {
					t.Fatalf("%s deadline=%s", name, remaining)
				}
			}
			if cluster.mutations != 0 {
				t.Fatal("canceled source stage installed RMS")
			}
		})
	}
}
