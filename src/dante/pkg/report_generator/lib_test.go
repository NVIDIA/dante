// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_generator

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	types "github.com/nvidia/dante/src/dante/pkg/report_generator/types"
	"github.com/nvidia/dante/src/dante/tasks"
	deploy_k8s "github.com/nvidia/dante/src/dante/tasks/deploy_k8s/types"

	"github.com/google/uuid"
	"gotest.tools/v3/assert"
)

func TestFileReportModeBasics(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "dante-*")
	assert.NilError(t, err)
	defer os.RemoveAll(tmp)

	conf := tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{
			WorkspaceDir: tmp,
			Reporter: types.Config{
				OutputMode: types.OutputModeFile,
				File: types.FileConfig{
					Directory: "reports/",
				},
			},
		},
		Tasks: tasks.TasksConfig{},
	}
	now := time.Now()
	conf, err = conf.ResolveReportPaths(now)
	assert.NilError(t, err)

	r := tasks.WorkflowResults{}
	r.DeployK8s = &deploy_k8s.Result{ClusterName: uuid.NewString()}

	_, err = GenerateReport(conf, r)
	assert.NilError(t, err)

	raw, err := os.ReadFile(filepath.Join(conf.Global.Reporter.File.Directory, "report.json"))
	assert.NilError(t, err)

	comp := tasks.WorkflowResults{}
	err = json.Unmarshal(raw, &comp)
	assert.NilError(t, err)

	assert.DeepEqual(t, r, comp)
}
