// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	report_generator "github.com/nvidia/dante/src/dante/pkg/report_generator/types"
	"github.com/nvidia/dante/src/dante/tasks"
	export_nico_kubeconfig "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/cluster/export_nico_kubeconfig/types"
	deploy_nico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	"gotest.tools/v3/assert"
	"path/filepath"
	"testing"
	"time"
)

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
