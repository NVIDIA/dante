// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package connect_nemoclaw_vm

import (
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/connect_nemoclaw_vm/types"
	provision_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/provision_nemoclaw_vm/types"
	"gotest.tools/v3/assert"
)

func TestTaskGetName(t *testing.T) {
	task := Task{}

	assert.Equal(t, task.GetName(), TaskName)
}

func TestApplyForwardDefaults(t *testing.T) {
	task := Task{
		conf: types.Config{
			Forwards: []types.ForwardConfig{{
				Name:   "agent-dashboard",
				Local:  "127.0.0.1:18789",
				Remote: "localhost:18790",
			}},
		},
	}

	task.applyForwardDefaults()

	assert.Equal(t, task.conf.Forwards[0].LocalHost, "127.0.0.1")
	assert.Equal(t, task.conf.Forwards[0].LocalPort, 18789)
	assert.Equal(t, task.conf.Forwards[0].RemoteHost, "localhost")
	assert.Equal(t, task.conf.Forwards[0].RemotePort, 18790)
}

func TestApplyForwardDefaultsSupportsLegacyFields(t *testing.T) {
	task := Task{
		conf: types.Config{
			Forwards: []types.ForwardConfig{{
				Name:       "agent-dashboard",
				LocalPort:  18789,
				RemotePort: 18789,
			}},
		},
	}

	task.applyForwardDefaults()

	assert.Equal(t, task.conf.Forwards[0].LocalHost, "127.0.0.1")
	assert.Equal(t, task.conf.Forwards[0].RemoteHost, "127.0.0.1")
}

func TestResolveHostnameUsesProvisionResult(t *testing.T) {
	task := Task{}

	hostname, err := task.resolveHostname(tasks.WorkflowResults{
		ProvisionNemoclawVm: &provision_types.Result{
			Hostname: "private-host",
			PublicIP: "public-host",
		},
	})

	assert.NilError(t, err)
	assert.Equal(t, hostname, "private-host")
}

func TestDefaultForwardSuggestionsIncludeDashboardAndInferencePorts(t *testing.T) {
	forwards := defaultForwardSuggestions()

	assert.Equal(t, len(forwards), 4)
	assert.Equal(t, forwards[0].Name, "agent-dashboard")
	assert.Equal(t, forwards[0].Remote, "127.0.0.1:18789")
	assert.Equal(t, forwards[1].Name, "nemohermes-dashboard")
	assert.Equal(t, forwards[1].Local, "127.0.0.1:19121")
	assert.Equal(t, forwards[1].Remote, "127.0.0.1:9119")
	assert.Equal(t, forwards[2].Name, "ollama-api")
	assert.Equal(t, forwards[2].Local, "127.0.0.1:11134")
	assert.Equal(t, forwards[2].Remote, "127.0.0.1:11434")
	assert.Equal(t, forwards[3].Name, "openai-runtime-api")
	assert.Equal(t, forwards[3].Local, "127.0.0.1:18000")
	assert.Equal(t, forwards[3].Remote, "127.0.0.1:8000")
}

func TestParseForwardEndpoint(t *testing.T) {
	host, port, ok := parseForwardEndpoint("127.0.0.1:18789")

	assert.Assert(t, ok)
	assert.Equal(t, host, "127.0.0.1")
	assert.Equal(t, port, 18789)

	host, port, ok = parseForwardEndpoint(":8000")
	assert.Assert(t, ok)
	assert.Equal(t, host, "127.0.0.1")
	assert.Equal(t, port, 8000)
}

func TestConnectRetryDefaults(t *testing.T) {
	task := Task{}

	assert.Equal(t, task.connectTimeout(), 5*time.Minute)
	assert.Equal(t, task.retryInterval(), 5*time.Second)
}

func TestConnectRetryConfigOverrides(t *testing.T) {
	task := Task{
		conf: types.Config{
			ConnectTimeoutSeconds: 120,
			RetryIntervalSeconds:  2,
		},
	}

	assert.Equal(t, task.connectTimeout(), 120*time.Second)
	assert.Equal(t, task.retryInterval(), 2*time.Second)
}
