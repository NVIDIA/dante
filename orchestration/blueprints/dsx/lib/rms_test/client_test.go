// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_log "github.com/nvidia/dante/src/dante/pkg/log"
	"gotest.tools/v3/assert"
)

func TestRunDryRunRecordsFreshStackAndRunner(t *testing.T) {
	recordFile := filepath.Join(t.TempDir(), "actions.jsonl")
	previousMode, previousRecord := dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
		dante_exec.DefaultRecordFile = previousRecord
	})
	dante_exec.DefaultExecMode = "dry-run"
	dante_exec.DefaultRecordFile = recordFile

	result, err := NewClient().Run(context.Background(), validRequest("/reports/rms-tests"))
	assert.NilError(t, err)
	assert.Assert(t, !result.Executed)
	assert.Assert(t, !result.Passed)
	assert.Equal(t, result.TestGroup, "rack-state-reset")
	assert.Equal(t, result.TotalTestGroups, 1)
	assert.Equal(t, len(result.TestGroups), 1)
	assert.Equal(t, result.TestGroups[0].ID, "rack-state-reset")
	assert.Assert(t, strings.HasSuffix(result.ComposeLog, "test-rack-state-reset.log"))
	contents, err := os.ReadFile(recordFile)
	assert.NilError(t, err)
	actions := string(contents)
	assert.Assert(t, strings.Contains(actions, `"down"`))
	assert.Assert(t, strings.Contains(actions, `"--volumes"`))
	assert.Assert(t, strings.Contains(actions, `"up"`))
	assert.Assert(t, strings.Contains(actions, `"--no-build"`))
	assert.Assert(t, strings.Contains(actions, `"--wait"`))
	assert.Assert(t, strings.Contains(actions, `"run"`))
	assert.Assert(t, strings.Contains(actions, `"--no-deps"`))
	assert.Assert(t, strings.Contains(actions, `"rms-test-runner"`))
	assert.Assert(t, !strings.Contains(actions, `"--build"`))
}

func TestNewRunResultUsesAttemptSpecificLogs(t *testing.T) {
	dante_log.BeginWorkflow()
	dante_log.SetTaskContext("rack-power-device-firmware-apis", 2)
	t.Cleanup(func() {
		dante_log.SetTaskContext("", 0)
		dante_log.BeginWorkflow()
	})

	result := newRunResult(validRequest("/reports/rms-tests"))
	assert.Assert(t, strings.HasSuffix(result.ComposeLog, "-attempt-2.log"))
	assert.Assert(t, strings.HasSuffix(result.DiagnosticsLog, "-attempt-2.log"))
}

func TestValidateRequestRejectsOtherRackProfile(t *testing.T) {
	req := validRequest("/reports")
	req.RackProfile = "gb200"
	err := validateRequest(req)
	assert.ErrorContains(t, err, "rack_profile must be vr_nvl72")
}

func TestValidateRequestRejectsRackOutsideBundledConfiguration(t *testing.T) {
	req := validRequest("/reports")
	req.RackIndex = 43
	err := validateRequest(req)
	assert.ErrorContains(t, err, "rack_index must be between 1 and 42")
}

func TestValidateRequestRejectsRackIdentityFromAnotherIndex(t *testing.T) {
	req := validRequest("/reports")
	req.RackIndex = 2
	req.RackLabel = "lab-vera-rubin-rack-02"
	req.RackName = "rack-02"
	err := validateRequest(req)
	assert.ErrorContains(t, err, `rack_id must be "00000000-0000-4000-8000-000000000002" for rack_index 2`)
}

func TestValidateRequestAcceptsMatchingRackIdentity(t *testing.T) {
	req := validRequest("/reports")
	req.RackIndex = 42
	req.RackLabel, req.RackName, req.RackID = rackIdentity(req.RackIndex)
	assert.NilError(t, validateRequest(req))
}

func TestComposeEnvironmentDoesNotCopyUnrelatedHostVariables(t *testing.T) {
	t.Setenv("DANTE_TEST_SECRET", "must-not-be-forwarded")
	t.Setenv("DANTE_RMS_TEST_RUNNER_IMAGE", "dante-rms-test-runner:test")
	req := validRequest("/reports")
	environment := composeEnvironment(req, "/runtime")
	joined := strings.Join(environment, "\n")
	assert.Assert(t, !strings.Contains(joined, "DANTE_TEST_SECRET"))
	assert.Assert(t, strings.Contains(joined, "RMS_TEST_RACK_PROFILE=vr_nvl72"))
	assert.Assert(t, strings.Contains(joined, "RMS_TEST_RACK_INDEX=1"))
	assert.Assert(t, strings.Contains(joined, "RMS_TEST_RACK_LABEL=lab-vera-rubin-rack-01"))
	assert.Assert(t, strings.Contains(joined, "RMS_TEST_GROUP=rack-state-reset"))
	assert.Assert(t, strings.Contains(joined, "RMS_TEST_RUNTIME_DIR=/runtime"))
	assert.Assert(t, strings.Contains(joined, "DANTE_RMS_TEST_RUNNER_IMAGE=dante-rms-test-runner:test"))
}

func TestComposeEnvironmentUsesPinnedRunnerImage(t *testing.T) {
	t.Setenv("DANTE_RMS_TEST_RUNNER_IMAGE", "dante-rms-test-runner:test")
	t.Setenv("RMS_TEST_RMS_IMAGE", "rms-test-service:test")
	t.Setenv("RMS_TEST_DEVICE_ENVIRONMENT_IMAGE", "rms-device:test")
	environment := composeEnvironment(validRequest("/reports"), "/runtime", runtimeManifest{
		RunnerImageID:            "sha256:immutable-runner",
		RMSImageID:               "sha256:immutable-rms",
		DeviceEnvironmentImageID: "sha256:immutable-device",
	})
	joined := strings.Join(environment, "\n")
	assert.Assert(t, strings.Contains(joined, "DANTE_RMS_TEST_RUNNER_IMAGE=sha256:immutable-runner"))
	assert.Assert(t, strings.Contains(joined, "RMS_TEST_RMS_IMAGE=sha256:immutable-rms"))
	assert.Assert(t, strings.Contains(joined, "RMS_TEST_DEVICE_ENVIRONMENT_IMAGE=sha256:immutable-device"))
	assert.Assert(t, !strings.Contains(joined, "DANTE_RMS_TEST_RUNNER_IMAGE=dante-rms-test-runner:test"))
	assert.Assert(t, !strings.Contains(joined, "RMS_TEST_RMS_IMAGE=rms-test-service:test"))
	assert.Assert(t, !strings.Contains(joined, "RMS_TEST_DEVICE_ENVIRONMENT_IMAGE=rms-device:test"))
}

func TestComposeLogWritersRetainArtifactsAndStreamToTaskReport(t *testing.T) {
	dante_log.BeginWorkflow()
	dante_log.SetTaskContext("validate-rms", 0)
	t.Cleanup(func() {
		dante_log.SetTaskContext("", 0)
		dante_log.BeginWorkflow()
	})

	artifact := bytes.Buffer{}
	stdout, stderr := composeLogWriters(&artifact)
	_, err := stdout.Write([]byte("runner test 1 started\n"))
	assert.NilError(t, err)
	_, err = stderr.Write([]byte("runner test 1 passed\n"))
	assert.NilError(t, err)

	assert.Assert(t, strings.Contains(artifact.String(), "runner test 1 started"))
	assert.Assert(t, strings.Contains(artifact.String(), "runner test 1 passed"))

	report := map[string]dante_log.TaskLog{}
	assert.NilError(t, json.Unmarshal([]byte(dante_log.GetReport()), &report))
	messages := []string{}
	for _, actions := range report["validate-rms"].ActionLog {
		for _, action := range actions {
			messages = append(messages, action.Message)
		}
	}
	assert.Assert(t, slices.Contains(messages, "runner test 1 started"))
	assert.Assert(t, slices.Contains(messages, "runner test 1 passed"))
}

func validRequest(outputDir string) Request {
	return Request{
		RuntimeDir:  "/runtime",
		RMSPath:     "/source/nv-rms",
		RMSRevision: "rms-sha",
		RackProfile: "vr_nvl72",
		RackIndex:   1,
		RackLabel:   "lab-vera-rubin-rack-01",
		RackName:    "rack-01",
		RackID:      "00000000-0000-4000-8000-000000000001",
		ProjectName: "dante-rms-test",
		OutputDir:   outputDir,
		TestGroup:   "rack-state-reset",
	}
}
