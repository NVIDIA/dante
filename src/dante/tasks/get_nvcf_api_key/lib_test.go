// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package get_nvcf_api_key

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gotest.tools/v3/assert"

	"github.com/nvidia/dante/src/dante/pkg/config"
	"github.com/nvidia/dante/src/dante/tasks"
)

func TestScopesDefaultValue(t *testing.T) {
	testYaml := `
tasks:
  get-nvcf-api-key: {}
`
	c := createConfig(t, testYaml)

	expectedScopes := []string{"invoke_function", "list_functions", "queue_details", "list_functions_details"}
	assert.DeepEqual(t, c.Tasks.GetNvcfApiKey.Scopes, expectedScopes)
}

func TestTask_Run_RequiresRegistryRepository(t *testing.T) {
	_, err := (Task{}).Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "registry_repository is required")
}

func TestScopesCustomValue(t *testing.T) {
	testYaml := `
tasks:
  get-nvcf-api-key:
    scopes:
      - custom_scope_1
      - custom_scope_2
`
	c := createConfig(t, testYaml)

	expectedScopes := []string{"custom_scope_1", "custom_scope_2"}
	assert.DeepEqual(t, c.Tasks.GetNvcfApiKey.Scopes, expectedScopes)
}

func TestScopesEmptyList(t *testing.T) {
	testYaml := `
tasks:
  get-nvcf-api-key:
    scopes: []
`
	c := createConfig(t, testYaml)

	// When explicitly set to empty list, defaults are still applied by the defaults library
	// This is expected behavior - to truly have no scopes, don't specify the field or use a different approach
	expectedScopes := []string{"invoke_function", "list_functions", "queue_details", "list_functions_details"}
	assert.DeepEqual(t, c.Tasks.GetNvcfApiKey.Scopes, expectedScopes)
}

func TestParseDuration(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected time.Duration
		hasError bool
	}{
		{
			name:     "standard seconds",
			input:    "30s",
			expected: 30 * time.Second,
			hasError: false,
		},
		{
			name:     "standard hours",
			input:    "24h",
			expected: 24 * time.Hour,
			hasError: false,
		},
		{
			name:     "days unit - 1d",
			input:    "1d",
			expected: 24 * time.Hour,
			hasError: false,
		},
		{
			name:     "days unit - 7d",
			input:    "7d",
			expected: 168 * time.Hour,
			hasError: false,
		},
		{
			name:     "days unit - 30d",
			input:    "30d",
			expected: 720 * time.Hour,
			hasError: false,
		},
		{
			name:     "mixed units - 1d1h",
			input:    "1d1h",
			expected: 25 * time.Hour,
			hasError: false,
		},
		{
			name:     "invalid format",
			input:    "invalid",
			expected: 0,
			hasError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := parseDuration(tt.input)
			if tt.hasError {
				assert.Assert(t, err != nil, "Expected error for input: %s", tt.input)
			} else {
				assert.NilError(t, err)
				assert.Equal(t, result, tt.expected)
			}
		})
	}
}

// Helper function to create a config from YAML string
func createConfig(t *testing.T, yamlContent string) tasks.WorkflowConfig {
	tmp, err := os.MkdirTemp("/tmp", "dante-test-*")
	assert.NilError(t, err)
	defer os.RemoveAll(tmp)

	fp := filepath.Join(tmp, "test.yaml")
	err = os.WriteFile(fp, []byte(yamlContent), 0600)
	assert.NilError(t, err)

	conf, err := config.LoadWorkflowConfig(fp)
	assert.NilError(t, err)

	return conf
}
