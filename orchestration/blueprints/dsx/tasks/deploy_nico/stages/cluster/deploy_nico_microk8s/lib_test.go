// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_microk8s

import (
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	"gotest.tools/v3/assert"
)

func TestDryRunIncludesCalicoWithoutWorkflowOptIn(t *testing.T) {
	original := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = original })
	task := stage{workflowConf: tasks.WorkflowConfig{}}
	prior := &stages.Results{}
	err := task.run(prior)
	assert.NilError(t, err)
	assert.Equal(t, prior.DeployNicoMicrok8s.Status, "dry-run")
	assert.Equal(t, prior.DeployNicoMicrok8s.CalicoAutodetectionMethod, "kubernetes-internal-ip")
	assert.Equal(t, prior.DeployNicoMicrok8s.CalicoNodeIP, "")
}
