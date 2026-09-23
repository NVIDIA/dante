// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"path/filepath"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestLoadDockerArchiveDryRunDoesNotOpenFileOrConnect(t *testing.T) {
	mode, record := dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile
	t.Cleanup(func() { dante_exec.DefaultExecMode, dante_exec.DefaultRecordFile = mode, record })
	dante_exec.DefaultExecMode = "dry-run"
	dante_exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	for _, client := range []Client{NewClient(""), NewRemoteClient(nil, "")} {
		if err := client.LoadDockerArchive("/does/not/exist.tar"); err != nil {
			t.Fatal(err)
		}
	}
}
