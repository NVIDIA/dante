// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	dante_log "github.com/nvidia/dante/src/dante/pkg/log"
	"gotest.tools/v3/assert"
)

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
