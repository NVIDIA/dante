// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types defines the test specification and result types for Kit web exerciser tests.
// It lives in a separate package so that config consumers (e.g. validate-kas) can
// reference spec types without importing the full kitwebexerciser runner.
package types

import (
	"time"
)

// TestSpec defines a complete test case for a WebRTC streaming application.
type TestSpec struct {
	TestCase TestCase `yaml:"test_case" helptext:"The test case definition including name, steps, and configuration"`
}

// TestCase contains the test configuration and steps to execute.
type TestCase struct {
	Name             string     `yaml:"name" helptext:"Name of the test case"`
	Description      string     `yaml:"description" helptext:"Description of what this test validates"`
	GenerateBaseline bool       `yaml:"generate_baseline" default:"false" helptext:"Generate new baseline screenshots instead of comparing"`
	Steps            []TestStep `yaml:"steps" helptext:"Ordered list of test steps to execute"`
}

// TestStep represents a single action in a test sequence.
type TestStep struct {
	ID           string                 `yaml:"id,omitempty" helptext:"Optional unique identifier for referencing step results"`
	Name         string                 `yaml:"name" helptext:"Human-readable name for this step"`
	Action       string                 `yaml:"action" helptext:"Action type: sendJson, waitForJson, sleep, or screenshot"`
	Payload      map[string]interface{} `yaml:"payload,omitempty" helptext:"JSON payload to send (for sendJson action)"`
	Rules        []ValidationRule       `yaml:"rules,omitempty" helptext:"Validation rules for response (for waitForJson action)"`
	Timeout      int                    `yaml:"timeout,omitempty" default:"10000" helptext:"Timeout in milliseconds (for waitForJson action)"`
	PollInterval int                    `yaml:"poll_interval,omitempty" default:"1000" helptext:"Poll interval in milliseconds (for waitForJson action)"`
	OutputFile   string                 `yaml:"output_file,omitempty" helptext:"Write response to file (for waitForJson action)"`
	Duration     int                    `yaml:"duration,omitempty" helptext:"Sleep duration in milliseconds (for sleep action)"`
	Filepath     string                 `yaml:"filepath,omitempty" helptext:"Screenshot file path (for screenshot action)"`
	Description  string                 `yaml:"description,omitempty" helptext:"Screenshot description (for screenshot action)"`
	MaxThreshold float64                `yaml:"max_threshold,omitempty" default:"5.0" helptext:"Maximum pixel difference threshold percentage (for screenshot action)"`
}

// ValidationRule defines a rule for validating JSON responses.
type ValidationRule struct {
	Field    string      `yaml:"field" helptext:"JSON field path using dot notation (e.g., 'result.status')"`
	Operator string      `yaml:"operator" helptext:"Comparison operator: equals, notNull, isArray, greaterThan, lessThan"`
	Value    interface{} `yaml:"value,omitempty" helptext:"Expected value (for operators that require comparison)"`
}

// TestReport contains the results of a test execution.
type TestReport struct {
	TestName    string            `json:"testName" helptext:"Name of the executed test"`
	Success     bool              `json:"success" helptext:"Overall test success status"`
	Error       string            `json:"error,omitempty" helptext:"Error message if test failed"`
	StartTime   time.Time         `json:"startTime" helptext:"Test start timestamp"`
	EndTime     time.Time         `json:"endTime" helptext:"Test end timestamp"`
	Duration    time.Duration     `json:"duration" helptext:"Total test duration"`
	StepResults []StepResult      `json:"stepResults" helptext:"Results for each test step"`
	Timings     map[string]Timing `json:"timings" helptext:"Detailed timing information for each stage"`
}

// StepResult contains the result of a single test step execution.
type StepResult struct {
	StepNumber int                    `json:"stepNumber" helptext:"Sequential step number (1-indexed)"`
	StepID     string                 `json:"stepId,omitempty" helptext:"Step identifier if specified"`
	Name       string                 `json:"name" helptext:"Step name"`
	Action     string                 `json:"action" helptext:"Action type executed"`
	Success    bool                   `json:"success" helptext:"Step success status"`
	Error      string                 `json:"error,omitempty" helptext:"Error message if step failed"`
	Duration   time.Duration          `json:"duration" helptext:"Step execution duration"`
	Result     map[string]interface{} `json:"result,omitempty" helptext:"Step-specific result data"`
}

// Timing stores timing information for a test stage.
type Timing struct {
	Start    time.Time     `json:"start" helptext:"Stage start time"`
	End      time.Time     `json:"end" helptext:"Stage end time"`
	Duration time.Duration `json:"duration" helptext:"Stage duration"`
}
