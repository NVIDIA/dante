// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_rms

import (
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	"time"
)

// Config selects the RMS source checkout, one rack, and an optional test group.
type Config struct {
	ImageRegistry  cachetypes.Config `yaml:"image_registry" helptext:"Shared image repository configuration used by the RMS test lifecycle"`
	Skip           *bool             `yaml:"skip" default:"false" helptext:"Skip RMS validation"`
	TestGroup      string            `yaml:"test_group" helptext:"Procedure-defined RMS test group ID; empty runs the complete grouped procedure"`
	RuntimeDir     string            `yaml:"runtime_dir" path:"true" default:"rms-test-runtime" helptext:"Directory where DANTE stages its embedded RMS test runtime"`
	RMSPath        string            `yaml:"rms_path" path:"true" helptext:"Clean nv-rms checkout used as the RMS build context"`
	RMSRevision    string            `yaml:"rms_revision" helptext:"Required nv-rms commit or ref; the checkout HEAD must resolve to this commit"`
	RackProfile    string            `yaml:"rack_profile" default:"vr_nvl72" helptext:"Rack profile exposed to the RMS test runtime"`
	RackIndex      int               `yaml:"rack_index" default:"1" helptext:"One-based rack selected from the bundled 42-rack test environment; rack identity fields must use the same index"`
	RackLabel      string            `yaml:"rack_label" default:"lab-vera-rubin-rack-01" helptext:"Equipment label lab-vera-rubin-rack-NN for the selected rack index"`
	RackName       string            `yaml:"rack_name" default:"rack-01" helptext:"Rack name rack-NN for the selected rack index"`
	RackID         string            `yaml:"rack_id" default:"00000000-0000-4000-8000-000000000001" helptext:"Persistent UUID with the selected rack index as a 12-digit decimal suffix"`
	ComposeProject string            `yaml:"compose_project" default:"dante-rms-test" helptext:"Docker Compose project name used to isolate resources and cleanup"`
	OutputDir      string            `yaml:"output_dir" report:"true" default:"rms-tests" helptext:"Shared lifecycle directory containing runtime metadata, test logs, and diagnostics"`
	Timeout        time.Duration     `yaml:"timeout" default:"4h" helptext:"Maximum duration for the selected RMS test procedure"`
	Namespace      string            `yaml:"namespace" default:"rms-tests" helptext:"MicroK8s namespace for the isolated RMS test Job"`
}

// Result identifies the exact sources, procedure, and retained report artifacts.
type Result struct {
	Executed               bool              `yaml:"executed" json:"executed"`
	Passed                 bool              `yaml:"passed" json:"passed"`
	TestGroup              string            `yaml:"test_group" json:"test_group"`
	TotalTestGroups        int               `yaml:"total_test_groups" json:"total_test_groups"`
	TotalProcedureSections int               `yaml:"total_procedure_sections" json:"total_procedure_sections"`
	TotalTestSteps         int               `yaml:"total_test_steps" json:"total_test_steps"`
	PassedTests            int               `yaml:"passed_tests" json:"passed_tests"`
	FailedTests            int               `yaml:"failed_tests" json:"failed_tests"`
	SkippedTests           int               `yaml:"skipped_tests" json:"skipped_tests"`
	NotRunTests            int               `yaml:"not_run_tests" json:"not_run_tests"`
	TestGroups             []TestGroupResult `yaml:"test_groups" json:"test_groups"`
	RuntimeSHA256          string            `yaml:"runtime_sha256" json:"runtime_sha256"`
	RMSRevision            string            `yaml:"rms_revision" json:"rms_revision"`
	DeviceRevision         string            `yaml:"device_revision,omitempty" json:"device_revision,omitempty"`
	RMSImage               string            `yaml:"rms_image,omitempty" json:"rms_image,omitempty"`
	DeviceImage            string            `yaml:"device_image,omitempty" json:"device_image,omitempty"`
	RunnerImage            string            `yaml:"runner_image,omitempty" json:"runner_image,omitempty"`
	ProcedurePath          string            `yaml:"procedure_path" json:"procedure_path"`
	ProcedureSHA256        string            `yaml:"procedure_sha256,omitempty" json:"procedure_sha256,omitempty"`
	ConfigPath             string            `yaml:"config_path" json:"config_path"`
	ConfigSHA256           string            `yaml:"config_sha256,omitempty" json:"config_sha256,omitempty"`
	ComposeLog             string            `yaml:"compose_log" json:"compose_log"`
	DiagnosticsLog         string            `yaml:"diagnostics_log" json:"diagnostics_log"`
}

// TestGroupResult groups procedure test steps by feature and target.
type TestGroupResult struct {
	ID             string           `yaml:"id" json:"id"`
	Label          string           `yaml:"label" json:"label"`
	Description    string           `yaml:"description" json:"description"`
	Scope          string           `yaml:"scope" json:"scope"`
	RMSInstance    string           `yaml:"rms_instance" json:"rms_instance"`
	Status         string           `yaml:"status" json:"status"`
	TotalTestSteps int              `yaml:"total_test_steps" json:"total_test_steps"`
	PassedTests    int              `yaml:"passed_tests" json:"passed_tests"`
	FailedTests    int              `yaml:"failed_tests" json:"failed_tests"`
	SkippedTests   int              `yaml:"skipped_tests" json:"skipped_tests"`
	NotRunTests    int              `yaml:"not_run_tests" json:"not_run_tests"`
	TestSteps      []TestStepResult `yaml:"test_steps" json:"test_steps"`
}

// TestStepResult records one executable procedure step and its runner outcome.
type TestStepResult struct {
	Number        int    `yaml:"number" json:"number"`
	SectionNumber int    `yaml:"section_number" json:"section_number"`
	SectionLabel  string `yaml:"section_label" json:"section_label"`
	Action        string `yaml:"action" json:"action"`
	Label         string `yaml:"label" json:"label"`
	Description   string `yaml:"description" json:"description"`
	RMSInstance   string `yaml:"rms_instance" json:"rms_instance"`
	Parallel      bool   `yaml:"parallel" json:"parallel"`
	Setup         bool   `yaml:"setup" json:"setup"`
	Status        string `yaml:"status" json:"status"`
	Passed        bool   `yaml:"passed" json:"passed"`
	Skipped       bool   `yaml:"skipped" json:"skipped"`
	DurationMS    int64  `yaml:"duration_ms" json:"duration_ms"`
	Message       string `yaml:"message,omitempty" json:"message,omitempty"`
}
