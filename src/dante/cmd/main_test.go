// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"gotest.tools/v3/assert"
)

func TestWorkspaceWorkflowConfigPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		workspacePath  string
		configFileName string
		want           string
		wantErr        bool
	}{
		{
			name:           "default config",
			workspacePath:  "/workspace",
			configFileName: "dante.yaml",
			want:           filepath.Join("/workspace", "dante.yaml"),
		},
		{
			name:           "provider config",
			workspacePath:  "/workspace",
			configFileName: "dante-vllm.yaml",
			want:           filepath.Join("/workspace", "dante-vllm.yaml"),
		},
		{
			name:           "trims whitespace",
			workspacePath:  "/workspace",
			configFileName: " dante-nim.yaml ",
			want:           filepath.Join("/workspace", "dante-nim.yaml"),
		},
		{
			name:           "empty config",
			workspacePath:  "/workspace",
			configFileName: "",
			wantErr:        true,
		},
		{
			name:           "absolute path rejected",
			workspacePath:  "/workspace",
			configFileName: "/tmp/dante.yaml",
			wantErr:        true,
		},
		{
			name:           "nested path rejected",
			workspacePath:  "/workspace",
			configFileName: "configs/dante.yaml",
			wantErr:        true,
		},
		{
			name:           "windows nested path rejected",
			workspacePath:  "/workspace",
			configFileName: `configs\dante.yaml`,
			wantErr:        true,
		},
		{
			name:           "parent path rejected",
			workspacePath:  "/workspace",
			configFileName: "..",
			wantErr:        true,
		},
		{
			name:           "dot path rejected",
			workspacePath:  "/workspace",
			configFileName: ".",
			wantErr:        true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := workspaceWorkflowConfigPath(tt.workspacePath, tt.configFileName)
			if tt.wantErr {
				assert.Assert(t, err != nil, "workspaceWorkflowConfigPath() error = nil, want error")
				return
			}
			assert.NilError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestSkillsExportDestinationUsesWorkspaceSkillsDirectory(t *testing.T) {
	t.Parallel()

	workspacePath := "/etc/dante"
	cmd := &cobra.Command{Use: "dante"}
	cmd.PersistentFlags().StringVar(&workspacePath, "workspace", "/etc/dante", "Path to the workspace")
	assert.NilError(t, cmd.PersistentFlags().Set("workspace", "/out/workspace"))

	got, err := skillsExportDestination(cmd, &workspacePath, "")

	assert.NilError(t, err)
	assert.Equal(t, filepath.Join("/out/workspace", "skills"), got)
}
