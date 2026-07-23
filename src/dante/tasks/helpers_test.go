// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"testing"

	"gotest.tools/v3/assert"

	"github.com/nvidia/dante/src/dante/pkg/utils"
)

func TestYamlSnippetBasics(t *testing.T) {
	w := &WorkflowConfig{}
	snippet, err := w.GenerateExampleSnippet(&w.SSH.IPAddress, "127.0.0.1")
	assert.NilError(t, err)
	assert.Equal(t, snippet.YAML, `ssh:
    ip_address: 127.0.0.1
`)
}

func TestEnvVarBasics(t *testing.T) {
	w := &WorkflowConfig{}
	snippet, err := w.GenerateExampleSnippet(&w.SSH.IPAddress, "127.0.0.1")
	assert.NilError(t, err)
	assert.Equal(t, snippet.EnvVars[0], `DANTE_SSH_IPADDRESS`)
}

func TestMarshalWorkflowWithComments(t *testing.T) {
	t.Run("As a literal", func(t *testing.T) {
		w := WorkflowConfig{}
		full, err := utils.RenderWorkflowConfig(w)
		assert.NilError(t, err)
		assert.Assert(t, len(full) > 0)
	})
	t.Run("As a pointer", func(t *testing.T) {
		w := &WorkflowConfig{}
		full, err := utils.RenderWorkflowConfig(w)
		assert.NilError(t, err)
		assert.Assert(t, len(full) > 0)
	})
	t.Run("As an any", func(t *testing.T) {
		var w any = WorkflowConfig{}
		full, err := utils.RenderWorkflowConfig(w)
		assert.NilError(t, err)
		assert.Assert(t, len(full) > 0)
	})
	t.Run("As a double pointer", func(t *testing.T) {
		w := &WorkflowConfig{}
		full, err := utils.RenderWorkflowConfig(&w)
		assert.NilError(t, err)
		assert.Assert(t, len(full) > 0)
	})
}

func TestWithTaskInvocationConfigDoesNotLeakMapOverrides(t *testing.T) {
	conf := WorkflowConfig{}
	conf.Tasks.Aiperf.Tokenizers = map[string]string{
		"base": "base-tokenizer",
	}

	first, err := conf.WithTaskInvocationConfig(TaskInvocation{
		Name: "aiperf",
		Config: map[string]any{
			"tokenizers": map[string]string{
				"first": "first-tokenizer",
			},
		},
	})
	assert.NilError(t, err)

	second, err := conf.WithTaskInvocationConfig(TaskInvocation{
		Name: "aiperf",
		Config: map[string]any{
			"tokenizers": map[string]string{
				"second": "second-tokenizer",
			},
		},
	})
	assert.NilError(t, err)

	assert.DeepEqual(t, conf.Tasks.Aiperf.Tokenizers, map[string]string{
		"base": "base-tokenizer",
	})
	assert.DeepEqual(t, first.Tasks.Aiperf.Tokenizers, map[string]string{
		"base":  "base-tokenizer",
		"first": "first-tokenizer",
	})
	assert.DeepEqual(t, second.Tasks.Aiperf.Tokenizers, map[string]string{
		"base":   "base-tokenizer",
		"second": "second-tokenizer",
	})
}
