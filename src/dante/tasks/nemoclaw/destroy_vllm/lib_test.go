// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_vllm

import (
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/destroy_vllm/types"
	"gotest.tools/v3/assert"
)

func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestRunSkipsWhenSkipPointerIsTrue(t *testing.T) {
	task := Task{
		conf: types.Config{
			Skip: boolPtr(true),
		},
	}

	results, err := task.Run(tasks.WorkflowResults{})

	assert.NilError(t, err)
	assert.Assert(t, results.DestroyVllm == nil)
}

func TestApplySSHDefaults(t *testing.T) {
	task := Task{
		conf: types.Config{},
		workflowConf: tasks.WorkflowConfig{
			SSH: tasks.ClientConfig{}.SSH,
		},
	}
	task.workflowConf.SSH.IPAddress = "spark-host"
	task.workflowConf.SSH.User = "ubuntu"
	task.workflowConf.SSH.Password = "ssh-password"

	task.applySSHDefaults()

	assert.Equal(t, task.conf.Hostname, "spark-host")
	assert.Equal(t, task.conf.User, "ubuntu")
	assert.Equal(t, task.conf.SudoPassword, "ssh-password")
	assert.Equal(t, task.conf.StateDir, "~/.dante/nemoclaw")
	assert.Equal(t, task.conf.ContainerName, "vllm")
	assert.Equal(t, task.conf.CacheVolumeName, "vllm-huggingface")
}

func TestBuildDestroyScriptRemovesContainerAndKeepsVolumeByDefault(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir: "~/state",
		},
	}

	script := task.buildDestroyScript()

	assert.Assert(t, strings.Contains(script, "Validating Docker"))
	assert.Assert(t, strings.Contains(script, "docker_cmd rm -f \"$CONTAINER_NAME\""))
	assert.Assert(t, strings.Contains(script, "REMOVE_CACHE_VOLUME=false"))
	assert.Assert(t, strings.Contains(script, "docker_cmd volume rm \"$CACHE_VOLUME_NAME\""))
}

func TestBuildDestroyScriptCanRemoveCacheVolume(t *testing.T) {
	task := Task{
		conf: types.Config{
			RemoveCacheVolume: boolPtr(true),
		},
	}

	script := task.buildDestroyScript()

	assert.Assert(t, strings.Contains(script, "REMOVE_CACHE_VOLUME=true"))
	assert.Assert(t, strings.Contains(script, "Removing vLLM Hugging Face cache volume"))
	assert.Assert(t, strings.Contains(script, "remove volume '$CACHE_VOLUME_NAME'"))
}

func boolPtr(value bool) *bool {
	return &value
}
