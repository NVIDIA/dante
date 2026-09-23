// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestLifecycleDryRunRecordsSeparateCommands(t *testing.T) {
	recordFile := filepath.Join(t.TempDir(), "actions.jsonl")
	previousMode, previousRecord := dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
		dante_exec.DefaultRecordFile = previousRecord
	})
	dante_exec.DefaultExecMode = "dry-run"
	dante_exec.DefaultRecordFile = recordFile

	req := validRequest(t.TempDir())
	client := NewClient()
	buildResult, err := client.Build(context.Background(), req)
	assert.NilError(t, err)
	assert.Assert(t, !buildResult.Built)
	deployResult, err := client.Deploy(context.Background(), req)
	assert.NilError(t, err)
	assert.Assert(t, !deployResult.Deployed)
	destroyResult, err := client.Destroy(context.Background(), req)
	assert.NilError(t, err)
	assert.Assert(t, !destroyResult.Destroyed)

	contents, err := os.ReadFile(recordFile)
	assert.NilError(t, err)
	actions := string(contents)
	assert.Assert(t, strings.Contains(actions, `"build"`))
	assert.Assert(t, strings.Contains(actions, `"up"`))
	assert.Assert(t, strings.Contains(actions, `"--no-build"`))
	assert.Assert(t, strings.Contains(actions, `"--wait"`))
	assert.Assert(t, strings.Contains(actions, `"down"`))
	assert.Assert(t, strings.Contains(actions, `"--volumes"`))
}

func TestRuntimeManifestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.json")
	want := runtimeManifest{
		RuntimeSHA256:            "runtime-hash",
		RMSRevision:              "rms-sha",
		ProcedureSHA256:          "procedure-hash",
		ConfigSHA256:             "config-hash",
		RunnerImageID:            "sha256:runner-image",
		RMSImageID:               "sha256:rms-image",
		DeviceEnvironmentImageID: "sha256:device-image",
	}
	assert.NilError(t, writeRuntimeManifest(path, want))
	got, err := readRuntimeManifest(path)
	assert.NilError(t, err)
	assert.DeepEqual(t, got, want)
}

func TestDestroyPreservesRuntimeManifestForTaskRetries(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	assert.NilError(t, os.MkdirAll(binDir, 0o755))
	assert.NilError(t, os.WriteFile(filepath.Join(binDir, "docker"), []byte("#!/bin/sh\nexit 0\n"), 0o755))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	previousMode := dante_exec.DefaultExecMode
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
	})
	dante_exec.DefaultExecMode = "standard"

	req := validRequest(filepath.Join(root, "output"))
	req.RuntimeDir = filepath.Join(root, "runtime")
	_, digest, err := stageRuntime(req)
	assert.NilError(t, err)
	assert.NilError(t, os.MkdirAll(req.OutputDir, 0o755))

	want := runtimeManifest{
		RuntimeSHA256:            digest,
		RMSRevision:              "rms-sha",
		ProcedureSHA256:          "procedure-hash",
		ConfigSHA256:             "config-hash",
		RunnerImageID:            "sha256:runner-image",
		RMSImageID:               "sha256:rms-image",
		DeviceEnvironmentImageID: "sha256:device-image",
	}
	path := manifestPath(req)
	assert.NilError(t, writeRuntimeManifest(path, want))

	result, err := NewClient().Destroy(context.Background(), req)
	assert.NilError(t, err)
	assert.Assert(t, result.Destroyed)
	got, err := readRuntimeManifest(path)
	assert.NilError(t, err)
	assert.DeepEqual(t, got, want)
}

func TestCleanupRuntimeUsesManifestRuntimeAcrossDANTEUpdates(t *testing.T) {
	root := t.TempDir()
	req := validRequest(filepath.Join(root, "output"))
	req.RuntimeDir = filepath.Join(root, "runtime")
	assert.NilError(t, os.MkdirAll(req.OutputDir, 0o755))

	staged, digest, err := stageRuntime(req)
	assert.NilError(t, err)
	want := runtimeManifest{RuntimeSHA256: digest, RunnerImageID: "sha256:runner"}
	assert.NilError(t, writeRuntimeManifest(manifestPath(req), want))

	gotPath, gotManifest, err := cleanupRuntime(req)
	assert.NilError(t, err)
	assert.Equal(t, gotPath, staged)
	assert.DeepEqual(t, gotManifest, want)
}

func TestCleanupRuntimeRejectsModifiedManifestRuntime(t *testing.T) {
	root := t.TempDir()
	req := validRequest(filepath.Join(root, "output"))
	req.RuntimeDir = filepath.Join(root, "runtime")
	assert.NilError(t, os.MkdirAll(req.OutputDir, 0o755))

	staged, digest, err := stageRuntime(req)
	assert.NilError(t, err)
	assert.NilError(t, writeRuntimeManifest(manifestPath(req), runtimeManifest{RuntimeSHA256: digest}))
	assert.NilError(t, os.WriteFile(filepath.Join(staged, composeFileName), []byte("services: {}\n"), 0o644))

	_, _, err = cleanupRuntime(req)
	assert.ErrorContains(t, err, "contents do not match manifest SHA-256")
}

func TestCleanupRuntimeStagesCurrentRuntimeWhenManifestRuntimeIsMissing(t *testing.T) {
	root := t.TempDir()
	req := validRequest(filepath.Join(root, "output"))
	req.RuntimeDir = filepath.Join(root, "runtime")
	assert.NilError(t, os.MkdirAll(req.OutputDir, 0o755))
	missingDigest := strings.Repeat("b", 64)
	assert.NilError(t, writeRuntimeManifest(manifestPath(req), runtimeManifest{RuntimeSHA256: missingDigest}))

	gotPath, _, err := cleanupRuntime(req)
	assert.NilError(t, err)
	assert.Assert(t, gotPath != filepath.Join(req.RuntimeDir, missingDigest))
	_, err = os.Stat(filepath.Join(gotPath, composeFileName))
	assert.NilError(t, err)
}
