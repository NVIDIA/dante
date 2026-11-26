// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package log

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func nestedFunc3() {
	Info("message from nested func 3")
	Error("error from nested func 3", "depth", 3)
}

func nestedFunc2() {
	Info("message from nested func 2")
	nestedFunc3()
	Info("another message from func 2")
}

func TestMergeReportRestoresPersistedEntriesBeforeCurrentEntries(t *testing.T) {
	resetActionLogsForTest()
	defer resetActionLogsForTest()

	SetTaskContext("resume-task", 0)
	Notice("current process initialized task")
	persisted := []byte(`{
	  "resume-task": {
	    "started_at": "2026-07-30T12:00:00Z",
	    "action_log": {
	      "core.executeTasks": [
	        {
	          "level": "NOTICE",
	          "message": "Task resume-task completed successfully in 1s",
	          "timestamp": "2026-07-30T12:00:01Z"
	        }
	      ]
	    },
	    "links": []
	  }
	}`)

	assert.NilError(t, MergeReport(persisted))
	var report map[string]TaskLog
	assert.NilError(t, json.Unmarshal([]byte(GetReport()), &report))
	task := report["resume-task"]
	assert.Equal(t, task.StartedAt.UTC().Format(time.RFC3339), "2026-07-30T12:00:00Z")

	entries := make([]ActionLog, 0)
	for _, activityEntries := range task.ActionLog {
		entries = append(entries, activityEntries...)
	}
	assert.Equal(t, len(entries), 2)
	messages := map[string]bool{}
	for _, entry := range entries {
		messages[entry.Message] = true
	}
	assert.Assert(t, messages["Task resume-task completed successfully in 1s"])
	assert.Assert(t, messages["current process initialized task"])
}

func TestReplaceReportDiscardsCurrentEntries(t *testing.T) {
	resetActionLogsForTest()
	defer resetActionLogsForTest()

	SetTaskContext("failed-task", 1)
	Error("failed attempt must be discarded")
	persisted := []byte(`{
	  "successful-task": {
	    "started_at": "2026-08-26T12:00:00Z",
	    "action_log": {"run": [{"level":"NOTICE","message":"durable success","timestamp":"2026-08-26T12:00:01Z"}]},
	    "links": []
	  }
	}`)

	assert.NilError(t, ReplaceReport(persisted))
	var report map[string]TaskLog
	assert.NilError(t, json.Unmarshal([]byte(GetReport()), &report))
	_, failedExists := report["failed-task"]
	assert.Assert(t, !failedExists)
	assert.Equal(t, report["successful-task"].ActionLog["run"][0].Message, "durable success")
	task, attempt := GetTaskContext()
	assert.Equal(t, task, "")
	assert.Equal(t, attempt, 0)
}

func nestedFunc1() {
	Info("message from nested func 1")
	nestedFunc2()
	Error("error from nested func 1", "depth", 1)
}

func TestLogging(t *testing.T) {
	f := false
	InitLogging(tasks.LogConfig{
		Level:      "debug",
		Structured: &f,
	})

	SetTaskContext("task-1", 0)
	nestedFunc1()

	report := GetReport()
	var logs map[string]TaskLog
	err := json.Unmarshal([]byte(report), &logs)
	assert.NilError(t, err)

	// Verify task exists
	state1Logs, ok := logs["task-1"]
	assert.Assert(t, ok)

	// Verify each function's logs
	func1Logs := state1Logs.ActionLog["nestedFunc1"]
	assert.Equal(t, len(func1Logs), 2)
	assert.Equal(t, func1Logs[0].Message, "message from nested func 1")
	assert.Equal(t, func1Logs[1].Message, "error from nested func 1 depth=1 attempt=0 task=task-1")

	func2Logs := state1Logs.ActionLog["nestedFunc2"]
	assert.Equal(t, len(func2Logs), 2)
	assert.Equal(t, func2Logs[0].Message, "message from nested func 2")
	assert.Equal(t, func2Logs[1].Message, "another message from func 2")

	func3Logs := state1Logs.ActionLog["nestedFunc3"]
	assert.Equal(t, len(func3Logs), 2)
	assert.Equal(t, func3Logs[0].Message, "message from nested func 3")
	assert.Equal(t, func3Logs[1].Message, "error from nested func 3 depth=3 attempt=0 task=task-1")
}

func TestSetTaskContextEmptyClearsCurrentTask(t *testing.T) {
	resetActionLogsForTest()
	defer resetActionLogsForTest()

	SetTaskContext("completed-task", 1)
	SetTaskContext("", 0)

	task, attempt := GetTaskContext()
	assert.Equal(t, task, "")
	assert.Equal(t, attempt, 0)

	Error("workflow-level failure")
	var report map[string]TaskLog
	assert.NilError(t, json.Unmarshal([]byte(GetReport()), &report))
	completedTask := report["completed-task"]
	assert.Equal(t, len(completedTask.ActionLog), 0)
}

func TestTaskLinksAreMirroredGlobally(t *testing.T) {
	resetActionLogsForTest()
	defer resetActionLogsForTest()

	taskLink := Link{
		Name:        "Task Link",
		URL:         "https://example.com/task",
		Description: "task scoped",
	}
	globalLink := Link{
		Name:        "Global Link",
		URL:         "https://example.com/global",
		Description: "workflow scoped",
	}

	SetTaskContext("deploy-nemoclaw", 0)
	LogLink(taskLink)
	LogLink(taskLink)
	LogGlobalLink(globalLink)

	report := GetReport()
	var logs map[string]TaskLog
	err := json.Unmarshal([]byte(report), &logs)
	assert.NilError(t, err)

	taskLogs, ok := logs["deploy-nemoclaw"]
	assert.Assert(t, ok)
	assert.Equal(t, len(taskLogs.Links), 1)
	assert.Equal(t, taskLogs.Links[0].URL, "https://example.com/task")

	globalLogs, ok := logs[globalLinksTask]
	assert.Assert(t, ok)
	assert.Equal(t, len(globalLogs.Links), 2)
	assert.DeepEqual(t, globalLogs.Links[0], taskLink)
	assert.DeepEqual(t, globalLogs.Links[1], globalLink)
}

func simpleLogFunc(id int) {
	Info("log from func", "id", id)
}

func TestConcurrentActivityLogging(t *testing.T) {
	f := false
	InitLogging(tasks.LogConfig{
		Level:      "debug",
		Structured: &f,
	})

	SetTaskContext("concurrent-task", 0)

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			simpleLogFunc(id)
		}(i)
	}
	wg.Wait()

	report := GetReport()
	var logs map[string]TaskLog
	err := json.Unmarshal([]byte(report), &logs)
	assert.NilError(t, err)

	// Verify all logs were captured correctly
	stateLogs, ok := logs["concurrent-task"]
	assert.Assert(t, ok)

	funcLogs := stateLogs.ActionLog["simpleLogFunc"]
	assert.Equal(t, len(funcLogs), 10, "Expected exactly 10 log entries")

	// Verify we have logs from all goroutines
	loggedIDs := make(map[int]bool)
	for _, log := range funcLogs {
		for i := 0; i < 10; i++ {
			if log.Message == fmt.Sprintf("log from func id=%d", i) {
				loggedIDs[i] = true
			}
		}
	}
	assert.Equal(t, len(loggedIDs), 10, "Missing logs from some goroutines")
}

func TestChunkStringByRunesKeepsUnicodeIntact(t *testing.T) {
	chunks := chunkStringByRunes("ab🙂cd", 2)

	assert.DeepEqual(t, chunks, []string{"ab", "🙂c", "d"})
}

func TestStdoutStreamCaptureCapsNoisyOutput(t *testing.T) {
	resetActionLogsForTest()
	defer resetActionLogsForTest()

	f := false
	InitLogging(tasks.LogConfig{
		Level:                 "info",
		Structured:            &f,
		StreamCaptureMaxBytes: 32,
	})

	SetTaskContext("noisy-stream-task", 1)
	w := stream(io.Discard)
	_, err := w.Write([]byte(strings.Repeat("a", 96) + "\n"))
	assert.NilError(t, err)
	_, err = w.Write([]byte("tail-that-should-not-be-captured\n"))
	assert.NilError(t, err)

	report := GetReport()
	var logs map[string]TaskLog
	err = json.Unmarshal([]byte(report), &logs)
	assert.NilError(t, err)

	taskLogs, ok := logs["noisy-stream-task"]
	assert.Assert(t, ok)
	var messages []string
	for _, entries := range taskLogs.ActionLog {
		for _, entry := range entries {
			messages = append(messages, entry.Message)
		}
	}
	combined := strings.Join(messages, "\n")
	assert.Assert(t, strings.Contains(combined, streamCaptureTruncatedMessage))
	assert.Assert(t, !strings.Contains(combined, strings.Repeat("a", 96)))
	assert.Assert(t, !strings.Contains(combined, "tail-that-should-not-be-captured"))
}

func TestStreamCaptureFlushesUnterminatedFragment(t *testing.T) {
	resetActionLogsForTest()
	defer resetActionLogsForTest()

	f := false
	InitLogging(tasks.LogConfig{
		Level:      "info",
		Structured: &f,
	})

	SetTaskContext("unterminated-stream-task", 1)
	w := stream(io.Discard)
	_, err := w.Write([]byte("fatal error without trailing newline"))
	assert.NilError(t, err)

	report := GetReport()
	assert.Assert(t, strings.Contains(report, "fatal error without trailing newline"))
}

func TestSanitizeErrorReasonRedactsSensitiveFragmentsWithSpaces(t *testing.T) {
	assert.Equal(t, sanitizeErrorReasonLine("token = secret-value"), "token = <redacted>")
	assert.Equal(t, sanitizeErrorReasonLine("password: secret-value"), "password: <redacted>")
	assert.Equal(t, sanitizeErrorReasonLine("api_key : secret-value"), "api_key : <redacted>")
}

func TestInferErrorReasonPrefersActionableTimeout(t *testing.T) {
	reason := InferErrorReason(
		errors.New("ssh script failed: Process exited with status 1"),
		[]byte(strings.Join([]string{
			"Still building sandbox image... (1170s elapsed)",
			"Step 69/69 : CMD [\"/bin/bash\"]",
			"Creating sandbox in gateway...",
			"install.sh timed out during NemoClaw deploy",
		}, "\n")),
	)

	assert.Equal(t, reason, "install.sh timed out during NemoClaw deploy")
}

func TestInferErrorReasonDoesNotTreatPackageNameAsTimeout(t *testing.T) {
	reason := InferErrorReason(
		errors.New("ssh script failed: Process exited with status 1"),
		[]byte("Downloaded wait-timeout v0.2.1\nNICo site config is missing the BMC underlay\n"),
	)
	assert.Equal(t, "NICo site config is missing the BMC underlay", reason)
}

func TestInferErrorReasonIgnoresKubectlLastAppliedWarning(t *testing.T) {
	reason := InferErrorReason(
		errors.New("ssh script failed: Process exited with status 1"),
		[]byte("Warning: resource configmaps/nico-dhcp-config is missing the kubectl.kubernetes.io/last-applied-configuration annotation which is required by kubectl apply.\nrequired deployment nico-api has no Ready pod after rollout\n"),
	)
	assert.Equal(t, "required deployment nico-api has no Ready pod after rollout", reason)
}

func TestInferErrorReasonPrefersTerminalValidationErrorOverEarlierBuildWarning(t *testing.T) {
	reason := InferErrorReason(
		errors.New("ssh script failed: Process exited with status 1"),
		[]byte(strings.Join([]string{
			"sed: can't read /etc/modules: No such file or directory",
			"Setting up kmod:arm64 complete",
			`network-attachment-definitions.k8s.cni.cncf.io "vm-fabric" is invalid: metadata.resourceVersion: Invalid value: 0`,
		}, "\n")),
	)

	assert.Equal(t, reason, `network-attachment-definitions.k8s.cni.cncf.io "vm-fabric" is invalid: metadata.resourceVersion: Invalid value: 0`)
}

func TestInferErrorReasonPrefersValidationGateOverNoisyGatewayTail(t *testing.T) {
	reason := InferErrorReason(
		errors.New("ssh script failed: Process exited with status 1"),
		[]byte(strings.Join([]string{
			"OpenClaw control port did not answer HTTP on http://127.0.0.1:18789/",
			"OpenClaw gateway log tail:",
			"2026-05-18T00:37:18.748+00:00 [model-pricing] OpenRouter pricing fetch failed: TypeError: fetch failed",
		}, "\n")),
	)

	assert.Equal(t, reason, "OpenClaw control port did not answer HTTP on http://127.0.0.1:18789/")
}

func TestInferErrorReasonIgnoresCurlVerboseHeaders(t *testing.T) {
	reason := InferErrorReason(
		errors.New("ssh script failed: Process exited with status 1"),
		[]byte(strings.Join([]string{
			"OpenClaw control port did not answer HTTP on http://127.0.0.1:18789/",
			"< HTTP/1.1 200 OK",
			"< Keep-Alive: timeout=5",
			"* Connection #0 to host 127.0.0.1 left intact",
		}, "\n")),
	)

	assert.Equal(t, reason, "OpenClaw control port did not answer HTTP on http://127.0.0.1:18789/")
}

func TestInferErrorReasonIgnoresConfiguredValidationTimeout(t *testing.T) {
	reason := InferErrorReason(
		errors.New("ssh script failed: Process exited with status 1"),
		[]byte(strings.Join([]string{
			" - validation timeout: 300s",
			"sudo: openshell: command not found",
		}, "\n")),
	)

	assert.Equal(t, reason, "sudo: openshell: command not found")
}

func TestInferErrorReasonRemovesDiagnosticPipePrefix(t *testing.T) {
	reason := InferErrorReason(
		errors.New("ssh script failed: Process exited with status 1"),
		[]byte("   | required command not found: openshell"),
	)

	assert.Equal(t, reason, "required command not found: openshell")
}

func TestErrorReasonUsesActionLogAndDedupesPerAttempt(t *testing.T) {
	resetActionLogsForTest()
	defer resetActionLogsForTest()

	f := false
	InitLogging(tasks.LogConfig{
		Level:      "debug",
		Structured: &f,
	})

	SetTaskContext("reason-task", 1)
	DebugStream("Remote stderr", "content", "install.sh timed out during NemoClaw deploy")
	ErrorReason(errors.New("ssh script failed: Process exited with status 1"))
	ErrorReason(errors.New("ssh script failed: Process exited with status 1"))

	report := GetReport()
	var logs map[string]TaskLog
	err := json.Unmarshal([]byte(report), &logs)
	assert.NilError(t, err)

	count := 0
	for _, entries := range logs["reason-task"].ActionLog {
		for _, entry := range entries {
			if strings.Contains(entry.Message, errorReasonPrefix) {
				count++
				assert.Assert(t, strings.Contains(entry.Message, "install.sh timed out during NemoClaw deploy"))
			}
		}
	}
	assert.Equal(t, count, 1)
}
