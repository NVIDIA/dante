// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gotest.tools/v3/assert"

	report_generator "github.com/nvidia/dante/src/dante/pkg/report_generator/types"
	"github.com/nvidia/dante/src/dante/tasks"
	export_nico_kubeconfig "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/cluster/export_nico_kubeconfig/types"
	deploy_nico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	dummy "github.com/nvidia/dante/src/dante/tasks/dummy/types"
)

// TestResolveReportPathsNoCompounding ensures that calling ResolveReportPaths multiple times
// with different timestamps doesn't compound the paths
func TestResolveReportPathsNoCompounding(t *testing.T) {
	workspaceDir, err := os.MkdirTemp("", "dante-test-*")
	assert.NilError(t, err)
	defer os.RemoveAll(workspaceDir)

	timestamp1, err := time.Parse(tasks.ReportDirTimeFormat, "2025-10-25_12-00-00")
	assert.NilError(t, err)

	timestamp2, err := time.Parse(tasks.ReportDirTimeFormat, "2025-10-25_14-00-00")
	assert.NilError(t, err)

	conf := tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{
			WorkspaceDir: workspaceDir,
		},
	}

	// First call - resolve with timestamp1
	conf1, err := conf.ResolveReportPaths(timestamp1)
	assert.NilError(t, err)

	// Simulate changing the timestamp (as would happen in a new workflow run)
	conf1.RunTimestamp = timestamp2.Format(tasks.ReportDirTimeFormat)

	// Second call - resolve with timestamp2
	conf2, err := conf1.ResolveReportPaths(timestamp2)
	assert.NilError(t, err)

	// Verify the workflow still completes successfully
	assert.Assert(t, strings.HasPrefix(conf2.RunTimestamp, timestamp2.Format(tasks.ReportDirTimeFormat)+"-"), "Timestamp should be updated")
}

// TestResolveReportPathsMultipleCalls tests that calling ResolveReportPaths multiple times
// with the same timestamp doesn't compound paths
func TestResolveReportPathsMultipleCalls(t *testing.T) {
	workspaceDir, err := os.MkdirTemp("", "dante-test-*")
	assert.NilError(t, err)
	defer os.RemoveAll(workspaceDir)

	timestamp, err := time.Parse(tasks.ReportDirTimeFormat, "2025-10-25_12-00-00")
	assert.NilError(t, err)

	relativePath := "output.log"

	// Create initial config with relative path
	conf := tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{
			WorkspaceDir: workspaceDir,
		},
		Tasks: tasks.TasksConfig{
			Dummy: dummy.Config{
				OutputFile: relativePath,
			},
		},
	}

	// First resolution
	conf1, err := conf.ResolveReportPaths(timestamp)
	assert.NilError(t, err)

	// Second resolution - should not compound the path
	conf2, err := conf1.ResolveReportPaths(timestamp)
	assert.NilError(t, err)
	t.Log("A: ", conf1.Tasks.Dummy.OutputFile)
	t.Log("B: ", conf2.Tasks.Dummy.OutputFile)
	assert.Equal(t, conf2.Tasks.Dummy.OutputFile, conf1.Tasks.Dummy.OutputFile, "Second resolution should not compound the path - return same value if already called")
}

func TestResolveReportPathsRandomSuffix(t *testing.T) {
	workspaceDir, err := os.MkdirTemp("", "dante-test-*")
	assert.NilError(t, err)
	defer os.RemoveAll(workspaceDir)

	timestamp := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)

	conf := tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{
			WorkspaceDir: workspaceDir,
		},
		Tasks: tasks.TasksConfig{
			Dummy: dummy.Config{
				OutputFile: "test.txt",
			},
		},
	}

	// First resolution
	conf1, err := conf.ResolveReportPaths(timestamp)
	assert.NilError(t, err)

	// Second resolution with same timestamp
	conf2, err := conf.ResolveReportPaths(timestamp)
	assert.NilError(t, err)

	// The directories should be different
	dir1 := filepath.Dir(conf1.Tasks.Dummy.OutputFile)
	dir2 := filepath.Dir(conf2.Tasks.Dummy.OutputFile)

	t.Log("A: ", dir1)
	t.Log("B: ", dir2)
	assert.Assert(t, dir1 != dir2, "Two calls with same timestamp should produce different directories")
}

func TestResolveReportPathsConfiguredSuffix(t *testing.T) {
	workspaceDir, err := os.MkdirTemp("", "dante-test-*")
	assert.NilError(t, err)
	defer os.RemoveAll(workspaceDir)

	timestamp := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	const suffix = "08tbk0oal269avs4"

	conf := tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{
			WorkspaceDir: workspaceDir,
			Reporter: report_generator.Config{
				Suffix: suffix,
			},
		},
		Tasks: tasks.TasksConfig{
			Dummy: dummy.Config{
				OutputFile: "test.txt",
			},
		},
	}

	conf1, err := conf.ResolveReportPaths(timestamp)
	assert.NilError(t, err)
	conf2, err := conf.ResolveReportPaths(timestamp)
	assert.NilError(t, err)

	dir1 := filepath.Dir(conf1.Tasks.Dummy.OutputFile)
	dir2 := filepath.Dir(conf2.Tasks.Dummy.OutputFile)
	assert.Equal(t, dir1, dir2, "Configured suffix should make report dir stable across runs")
	assert.Assert(t, strings.HasSuffix(dir1, "-"+suffix), "Report dir should end with configured suffix")
}

func TestResolveReportPathsPlacesNicoKubeconfigInRunDirectory(t *testing.T) {
	workspaceDir := t.TempDir()
	timestamp := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	conf := tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{
			WorkspaceDir: workspaceDir,
			Reporter: report_generator.Config{
				Suffix: "08tbk0oal269avs4",
			},
		},
		Tasks: tasks.TasksConfig{
			DeployNico: deploy_nico.Config{
				ExportNicoKubeconfig: export_nico_kubeconfig.Config{
					OutputPath: "kubeconfig/nico-microk8s.yaml",
				},
			},
		},
	}

	got, err := conf.ResolveReportPaths(timestamp)
	assert.NilError(t, err)
	assert.Equal(
		t,
		got.Tasks.DeployNico.ExportNicoKubeconfig.OutputPath,
		filepath.Join(workspaceDir, "reports", "2025-01-01_00-00-00-08tbk0oal269avs4", "kubeconfig", "nico-microk8s.yaml"),
	)
}

func TestResolveReportPathsRejectsNonCanonicalSuffix(t *testing.T) {
	workspaceDir := t.TempDir()
	conf := tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{
			WorkspaceDir: workspaceDir,
			Reporter: report_generator.Config{
				Suffix: "0000-arm64-regenerate",
			},
		},
	}

	_, err := conf.ResolveReportPaths(time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
	assert.ErrorContains(t, err, "exactly 16 lowercase ASCII letters or digits")
}

func TestResolveReportPathsResumeUsesLatestReportDirectory(t *testing.T) {
	workspaceDir, err := os.MkdirTemp("", "dante-test-*")
	assert.NilError(t, err)
	defer os.RemoveAll(workspaceDir)

	reportsDir := filepath.Join(workspaceDir, "reports")
	oldReport := filepath.Join(reportsDir, "2026-01-01_00-00-00-old")
	latestReport := filepath.Join(reportsDir, "2026-01-02_00-00-00-new")
	assert.NilError(t, os.MkdirAll(oldReport, 0755))
	assert.NilError(t, os.MkdirAll(latestReport, 0755))
	for _, reportDir := range []string{oldReport, latestReport} {
		assert.NilError(t, os.WriteFile(filepath.Join(reportDir, "workflow-cursor.json"), []byte(`{"workflow":"test-workflow","status":"failed"}`), 0644))
	}

	conf := tasks.WorkflowConfig{
		Resume:       true,
		WorkflowName: "test-workflow",
		Global: tasks.GlobalConfig{
			WorkspaceDir: workspaceDir,
		},
		Tasks: tasks.TasksConfig{
			Dummy: dummy.Config{
				OutputFile: "test.txt",
			},
		},
	}

	got, err := conf.ResolveReportPaths(time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC))
	assert.NilError(t, err)
	assert.Equal(t, got.ReportDir, latestReport)
	assert.Equal(t, got.RunTimestamp, filepath.Base(latestReport))
	assert.Equal(t, got.Tasks.Dummy.OutputFile, filepath.Join(latestReport, "test.txt"))
}

func TestResolveReportPathsResumeSkipsOtherWorkflowsAndCompletedRuns(t *testing.T) {
	workspaceDir := t.TempDir()
	reportsDir := filepath.Join(workspaceDir, "reports")
	matching := filepath.Join(reportsDir, "2026-01-01_00-00-00-matching")
	completed := filepath.Join(reportsDir, "2026-01-02_00-00-00-completed")
	other := filepath.Join(reportsDir, "2026-01-03_00-00-00-other")
	for directory, cursor := range map[string]string{
		matching:  `{"workflow":"deploy","status":"failed"}`,
		completed: `{"workflow":"deploy","status":"completed"}`,
		other:     `{"workflow":"destroy","status":"failed"}`,
	} {
		assert.NilError(t, os.MkdirAll(directory, 0755))
		assert.NilError(t, os.WriteFile(filepath.Join(directory, "workflow-cursor.json"), []byte(cursor), 0644))
	}

	conf := tasks.WorkflowConfig{
		Resume:       true,
		WorkflowName: "deploy",
		Global:       tasks.GlobalConfig{WorkspaceDir: workspaceDir},
	}
	got, err := conf.ResolveReportPaths(time.Now())
	assert.NilError(t, err)
	assert.Equal(t, got.ReportDir, matching)
}

func TestResolveReportPathsResumeSelectsExactReportID(t *testing.T) {
	workspaceDir := t.TempDir()
	reportID := "2026-01-01_00-00-00-selected"
	reportDir := filepath.Join(workspaceDir, "reports", reportID)
	assert.NilError(t, os.MkdirAll(reportDir, 0755))

	conf := tasks.WorkflowConfig{
		Resume:       true,
		ResumeReport: reportID,
		Global:       tasks.GlobalConfig{WorkspaceDir: workspaceDir},
	}
	got, err := conf.ResolveReportPaths(time.Now())
	assert.NilError(t, err)
	assert.Equal(t, got.ReportDir, reportDir)
	assert.Equal(t, got.RunTimestamp, reportID)
}

func TestResolveReportPathsResumeRejectsReportPathAndEscapingSymlink(t *testing.T) {
	workspaceDir := t.TempDir()
	reportsDir := filepath.Join(workspaceDir, "reports")
	assert.NilError(t, os.MkdirAll(reportsDir, 0755))

	conf := tasks.WorkflowConfig{
		Resume:       true,
		ResumeReport: "../outside",
		Global:       tasks.GlobalConfig{WorkspaceDir: workspaceDir},
	}
	_, err := conf.ResolveReportPaths(time.Now())
	assert.ErrorContains(t, err, "report ID, not a path")

	outside := t.TempDir()
	assert.NilError(t, os.Symlink(outside, filepath.Join(reportsDir, "escaping")))
	conf.ResumeReport = "escaping"
	_, err = conf.ResolveReportPaths(time.Now())
	assert.ErrorContains(t, err, "outside the current workspace")
}
