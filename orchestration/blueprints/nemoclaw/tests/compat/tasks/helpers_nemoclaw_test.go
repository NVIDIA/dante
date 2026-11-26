// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"gotest.tools/v3/assert"
	"testing"
)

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
