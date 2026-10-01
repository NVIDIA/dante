// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exec

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dante_log "github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func TestConfiguredSecretMaskedInDryRunLogsAndRecords(t *testing.T) {
	const secret = "ngc-yaml-test-secret"
	var logs bytes.Buffer
	previousLogger, previousMask, previousTrim := dante_log.Logger, stringsToMask, stringsToTrimFromLog
	previousMode, previousFile := DefaultExecMode, DefaultRecordFile
	t.Cleanup(func() {
		dante_log.Logger, stringsToMask, stringsToTrimFromLog = previousLogger, previousMask, previousTrim
		DefaultExecMode, DefaultRecordFile = previousMode, previousFile
	})
	dante_log.Logger = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	recordPath := filepath.Join(t.TempDir(), "actions.jsonl")
	conf := tasks.WorkflowConfig{}
	conf.NGC.APIKey = secret
	conf.Global.ExecutionMode = "dry-run"
	conf.Global.ExecutionFile = recordPath
	ConfigureExec(conf)
	command := Command("missing-dry-run-command", "--test-key="+secret)
	command.Env = []string{"NGC_CLI_API_KEY=" + secret, "VISIBLE=value"}
	for _, name := range []string{"DSX_NVCR_KEY", "NGC_PERSONAL_API_KEY", "DANTE_NGC_API_KEY", "DANTE_DSX_NGC_KEY", "DANTE_CHART_NGC_KEY"} {
		command.Env = append(command.Env, name+"=ignored-environment-secret")
	}
	originalEnvironment := append([]string(nil), command.Env...)
	command.Dir = "/test/" + secret
	assert.NilError(t, command.Run())
	assert.NilError(t, command.Start())
	assert.NilError(t, command.Wait())
	recorded, err := os.ReadFile(recordPath)
	assert.NilError(t, err)
	for _, output := range []string{logs.String(), string(recorded)} {
		assert.Assert(t, !strings.Contains(output, secret), "configured secret leaked into dry-run output")
		assert.Assert(t, !strings.Contains(output, "ignored-environment-secret"), "unused credential alias leaked into dry-run output")
		assert.Assert(t, strings.Contains(output, "********"))
	}
	assert.Assert(t, strings.Contains(logs.String(), "VISIBLE=value"))
	assert.DeepEqual(t, command.Env, originalEnvironment)
}

func TestDryRunExecWritesJSONLActionLog(t *testing.T) {
	td, err := os.MkdirTemp("", "dante-*")
	assert.NilError(t, err)
	defer os.RemoveAll(td)
	rf := filepath.Join(td, "dante-actions.jsonl")

	withExecMode(t, "dry-run", rf)
	cmd := Command("touch", "a.txt")
	err = cmd.Run()
	assert.NilError(t, err)

	out, err := os.ReadFile(rf)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(out), `"kind":"exec"`))
	assert.Assert(t, strings.Contains(string(out), `"action":"touch"`))
}

func TestRecordEventTrimsWorkspacePath(t *testing.T) {
	td, err := os.MkdirTemp("", "dante-*")
	assert.NilError(t, err)
	defer os.RemoveAll(td)
	rf := filepath.Join(td, "dante-actions.jsonl")

	withExecMode(t, "dry-run", rf)
	prevTrim := stringsToTrimFromLog
	stringsToTrimFromLog = []string{td}
	t.Cleanup(func() {
		stringsToTrimFromLog = prevTrim
	})

	err = writeRecordEvent("exec", "terraform", []string{"apply", filepath.Join(td, "iac/main.tfvars")})
	assert.NilError(t, err)

	out, err := os.ReadFile(rf)
	assert.NilError(t, err)
	s := string(out)
	assert.Assert(t, !strings.Contains(s, td))
	assert.Assert(t, strings.Contains(s, `/iac/main.tfvars`))
}

func TestRecordEventIncludesCurrentTaskContext(t *testing.T) {
	td, err := os.MkdirTemp("", "dante-*")
	assert.NilError(t, err)
	defer os.RemoveAll(td)
	rf := filepath.Join(td, "dante-actions.jsonl")

	withExecMode(t, "dry-run", rf)
	dante_log.SetTaskContext("deploy-k8s", 2)

	err = RecordActionEvent("mock-action", map[string]string{"k": "v"})
	assert.NilError(t, err)

	out, err := os.ReadFile(rf)
	assert.NilError(t, err)
	s := string(out)
	assert.Assert(t, strings.Contains(s, `"task":"deploy-k8s"`))
	assert.Assert(t, strings.Contains(s, `"attempt":2`))
}
