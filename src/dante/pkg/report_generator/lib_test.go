// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_generator

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	types "github.com/nvidia/dante/src/dante/pkg/report_generator/types"
	"github.com/nvidia/dante/src/dante/tasks"
	deploy_k8s "github.com/nvidia/dante/src/dante/tasks/deploy_k8s/types"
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

func TestReportRedactsCredentialsWithoutChangingResults(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "report")
	conf := tasks.WorkflowConfig{Global: tasks.GlobalConfig{Reporter: types.Config{OutputMode: types.OutputModeFile, File: types.FileConfig{Directory: dir}}}}
	r := tasks.WorkflowResults{DeployK8s: &deploy_k8s.Result{ClusterName: "public-cluster"}}
	r.DeployK8s.AKS.ClientSecret = "synthetic-report-credential-sentinel"
	if _, err := GenerateReport(conf, r); err != nil {
		t.Fatal(err)
	}
	if r.DeployK8s.AKS.ClientSecret != "synthetic-report-credential-sentinel" {
		t.Fatal("live execution credential changed")
	}
	for _, name := range []string{"report.json", "log.json", "stats.json"} {
		path := filepath.Join(dir, name)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "synthetic-report-credential-sentinel") {
			t.Fatalf("credential in %s", name)
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("insecure report mode: %s", name)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "report.json"))
	if !strings.Contains(string(b), "public-cluster") {
		t.Fatal("public result lost")
	}
}
