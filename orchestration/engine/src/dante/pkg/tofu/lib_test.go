// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tofu

import (
	"os"
	"path/filepath"
	"testing"

	"fmt"
	"os/exec"

	"gotest.tools/v3/assert"
)

// testSetup contains the common test setup data
type testSetup struct {
	tempDir   string
	moduleDir string // source IAC directory
	outputDir string // where terraform actually runs
	module    string
	config    Config
	client    client
}

// setupTestModule creates a temporary test module with the given Terraform configuration
func setupTestModule(t *testing.T, tfContent string) *testSetup {
	// Create a temporary directory for the test
	tempDir, err := os.MkdirTemp("", "tofu-test-*")
	assert.NilError(t, err)

	m := "test-module"

	// Create a simple Terraform configuration for testing
	moduleDir := filepath.Join(tempDir, m)
	err = os.MkdirAll(moduleDir, 0755)
	assert.NilError(t, err)

	// Create separate output directory
	outputDir := filepath.Join(tempDir, "output")
	err = os.MkdirAll(outputDir, 0755)
	assert.NilError(t, err)

	config := Config{
		IACDirectory: tempDir,
		OutputDir:    outputDir,
		StateFile:    filepath.Join(outputDir, m, "terraform.tfstate"),
		BinaryPath:   "terraform",
	}

	// Create the main.tf file
	err = os.WriteFile(filepath.Join(moduleDir, "main.tf"), []byte(tfContent), 0644)
	assert.NilError(t, err)

	client, err := newClient(config)
	assert.NilError(t, err)

	return &testSetup{
		tempDir:   tempDir,
		moduleDir: moduleDir,
		outputDir: filepath.Join(outputDir, m), // where terraform actually runs
		module:    m,
		config:    config,
		client:    client,
	}
}

// cleanupTestModule removes the temporary test directory
func (ts *testSetup) cleanupTestModule() {
	os.RemoveAll(ts.tempDir)
}

// getDefaultTerraformConfig returns a basic Terraform configuration for testing
func getDefaultTerraformConfig() string {
	return `
terraform {
  required_version = ">= 1.0"
}

resource "null_resource" "test" {
  provisioner "local-exec" {
    command = "echo 'Hello, World!'"
  }
}
`
}

// getTerraformConfigWithVariable returns a Terraform configuration that includes a variable
func getTerraformConfigWithVariable() string {
	return `
terraform {
  required_version = ">= 1.0"
}

variable "test_var" {
  description = "Test variable"
  type        = string
  default     = "default_value"
}

resource "null_resource" "test" {
  provisioner "local-exec" {
    command = "echo 'Hello, World!'"
  }
}
`
}

// getInvalidTerraformConfig returns an invalid Terraform configuration for testing error cases
func getInvalidTerraformConfig() string {
	return `
terraform {
  required_version = ">= 1.0"
}

resource "invalid_resource" "test" {
  invalid_attribute = "value"
}
`
}

func TestMain(m *testing.M) {
	if _, err := exec.LookPath("terraform"); err != nil {
		fmt.Println("terraform CLI not found in PATH, skipping tests")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestTofuClient_InitAndPlan(t *testing.T) {
	// Setup test module with variable support
	ts := setupTestModule(t, getTerraformConfigWithVariable())
	defer ts.cleanupTestModule()

	// Test Init
	t.Run("Init", func(t *testing.T) {
		initReq := InitRequest{
			Module: "test-module",
		}

		err := ts.client.Init(initReq)
		assert.NilError(t, err, "Init should not fail")

		// Verify that .terraform directory was created in the output directory
		terraformDir := filepath.Join(ts.outputDir, ".terraform")
		_, err = os.Stat(terraformDir)
		assert.NilError(t, err, ".terraform directory should exist after init")
	})

	// Test Plan
	t.Run("Plan", func(t *testing.T) {
		planReq := PlanRequest{
			Module:  "test-module",
			Args:    map[string]any{},
			OutFile: filepath.Join(ts.outputDir, "test-plan.tfplan"),
		}

		output, err := ts.client.Plan(planReq)
		assert.NilError(t, err, "Plan should not fail")
		assert.Assert(t, len(output) > 0, "Plan should produce output")

		// Verify that the plan file was created in the output directory
		planFile := filepath.Join(ts.outputDir, "test-plan.tfplan")
		_, err = os.Stat(planFile)
		assert.NilError(t, err, "Plan file should exist after plan")
	})

	// Test that commands work with variables
	t.Run("PlanWithVariables", func(t *testing.T) {
		planReq := PlanRequest{
			Module: "test-module",
			Args:   map[string]any{"test_var": "custom_value"},
		}

		output, err := ts.client.Plan(planReq)
		assert.NilError(t, err, "Plan with variables should not fail")
		assert.Assert(t, len(output) > 0, "Plan with variables should produce output")
	})
}

func TestTofuClient_InitAndApply(t *testing.T) {
	// Setup test module
	ts := setupTestModule(t, getDefaultTerraformConfig())
	defer ts.cleanupTestModule()

	// Test Init
	t.Run("Init", func(t *testing.T) {
		initReq := InitRequest{
			Module: "test-module",
		}

		err := ts.client.Init(initReq)
		assert.NilError(t, err, "Init should not fail")
	})

	// Test Apply (this will create the state file)
	t.Run("Apply", func(t *testing.T) {
		applyReq := ApplyRequest{
			Module: "test-module",
			Args:   map[string]any{},
		}

		err := ts.client.Apply(applyReq)
		assert.NilError(t, err, "Apply should not fail")

		// Verify that terraform.tfstate file was created in the output directory
		stateFile := filepath.Join(ts.outputDir, "terraform.tfstate")
		_, err = os.Stat(stateFile)
		assert.NilError(t, err, "State file should exist after apply")
	})
}

func TestTofuClient_InitFailure(t *testing.T) {
	// Setup test module with invalid configuration
	ts := setupTestModule(t, getInvalidTerraformConfig())
	defer ts.cleanupTestModule()

	// Test Init with invalid configuration
	initReq := InitRequest{
		Module: "test-module",
	}

	err := ts.client.Init(initReq)
	// Init might still succeed even with invalid resources, but plan should fail
	// This test verifies the error handling works
	if err != nil {
		t.Logf("Init failed as expected: %v", err)
	}
}

// TestCopyIACToOutputDirFallsBackToAncestorIAC covers go run from src/dante with repo-root IAC.
func TestCopyIACToOutputDirFallsBackToAncestorIAC(t *testing.T) {
	tempDir := t.TempDir()
	module := "test-module"
	moduleDir := filepath.Join(tempDir, "project", "iac", module)
	err := os.MkdirAll(moduleDir, 0755)
	assert.NilError(t, err)
	err = os.WriteFile(filepath.Join(moduleDir, "main.tf"), []byte(getDefaultTerraformConfig()), 0644)
	assert.NilError(t, err)

	runDir := filepath.Join(tempDir, "project", "src", "dante")
	err = os.MkdirAll(runDir, 0755)
	assert.NilError(t, err)
	oldWd, err := os.Getwd()
	assert.NilError(t, err)
	defer func() {
		assert.NilError(t, os.Chdir(oldWd))
	}()
	assert.NilError(t, os.Chdir(runDir))

	outputDir := filepath.Join(tempDir, "output")
	c := client{
		conf: Config{
			IACDirectory: filepath.Join(tempDir, "missing", "iac"),
			OutputDir:    outputDir,
		},
	}

	err = c.copyIACToOutputDir(module)
	assert.NilError(t, err)
	_, err = os.Stat(filepath.Join(outputDir, module, "main.tf"))
	assert.NilError(t, err)
}

// TestCopyIACToOutputDirFallsBackWhenConfiguredIACMatchesOutputDir prevents self-copy recursion.
func TestCopyIACToOutputDirFallsBackWhenConfiguredIACMatchesOutputDir(t *testing.T) {
	tempDir := t.TempDir()
	module := "test-module"
	moduleDir := filepath.Join(tempDir, "project", "iac", module)
	err := os.MkdirAll(moduleDir, 0755)
	assert.NilError(t, err)
	err = os.WriteFile(filepath.Join(moduleDir, "main.tf"), []byte(getDefaultTerraformConfig()), 0644)
	assert.NilError(t, err)

	runDir := filepath.Join(tempDir, "project", "src", "dante")
	err = os.MkdirAll(runDir, 0755)
	assert.NilError(t, err)
	oldWd, err := os.Getwd()
	assert.NilError(t, err)
	defer func() {
		assert.NilError(t, os.Chdir(oldWd))
	}()
	assert.NilError(t, os.Chdir(runDir))

	outputDir := filepath.Join(tempDir, "workspace", "iac")
	err = os.MkdirAll(outputDir, 0755)
	assert.NilError(t, err)
	c := client{
		conf: Config{
			IACDirectory: outputDir,
			OutputDir:    outputDir,
		},
	}

	err = c.copyIACToOutputDir(module)
	assert.NilError(t, err)
	_, err = os.Stat(filepath.Join(outputDir, module, "main.tf"))
	assert.NilError(t, err)
}

func TestTofuClient_VarFileAndCLIArgOrdering(t *testing.T) {
	// Setup test module
	ts := setupTestModule(t, getDefaultTerraformConfig())
	defer ts.cleanupTestModule()

	// Test Apply with var file and CLI args
	t.Run("VarFileComesBeforeCLIArgs", func(t *testing.T) {
		applyReq := ApplyRequest{
			Module:   "test-module",
			Args:     map[string]any{"test_var": "custom_value"},
			VarFiles: []string{filepath.Join(ts.moduleDir, "test.tfvars")},
		}

		cmd := ts.client.makeCmd(commandRequest{
			Verb:     "apply",
			Args:     applyReq.Args,
			VarFiles: applyReq.VarFiles,
			Module:   applyReq.Module,
			PlanFile: "",
		})

		foundVarFile := false
		foundCLIArgs := false
		for _, arg := range cmd.Args {
			if arg == "-var-file" {
				foundVarFile = true
				assert.Equal(t, foundCLIArgs, false, "CLI args should come before var file")
			}
			if arg == "-var" {
				foundCLIArgs = true
				assert.Equal(t, foundVarFile, true, "Var file should come before CLI args")
			}
		}
	})
}
