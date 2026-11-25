// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_rms_tests

import "time"

// Config selects the RMS test Compose project to remove.
type Config struct {
	Skip           *bool         `yaml:"skip" default:"false" helptext:"Skip RMS test stack cleanup"`
	RuntimeDir     string        `yaml:"runtime_dir" path:"true" default:"rms-test-runtime" helptext:"Directory containing the DANTE-staged RMS test runtime"`
	RMSPath        string        `yaml:"rms_path" path:"true" helptext:"nv-rms source checkout used by the lifecycle"`
	RMSRevision    string        `yaml:"rms_revision" helptext:"Expected nv-rms revision used by the lifecycle"`
	RackProfile    string        `yaml:"rack_profile" default:"vr_nvl72" helptext:"Rack profile exposed to Compose interpolation"`
	RackIndex      int           `yaml:"rack_index" default:"1" helptext:"One-based rack selected from the bundled 42-rack test environment; rack identity fields must use the same index"`
	RackLabel      string        `yaml:"rack_label" default:"lab-vera-rubin-rack-01" helptext:"Equipment label lab-vera-rubin-rack-NN for the selected rack index"`
	RackName       string        `yaml:"rack_name" default:"rack-01" helptext:"Rack name rack-NN for the selected rack index"`
	RackID         string        `yaml:"rack_id" default:"00000000-0000-4000-8000-000000000001" helptext:"Persistent UUID with the selected rack index as a 12-digit decimal suffix"`
	ComposeProject string        `yaml:"compose_project" default:"dante-rms-test" helptext:"Docker Compose project name to remove"`
	OutputDir      string        `yaml:"output_dir" report:"true" default:"rms-tests" helptext:"Shared lifecycle directory containing runtime metadata"`
	Timeout        time.Duration `yaml:"timeout" default:"10m" helptext:"Maximum cleanup duration"`
	Namespace      string        `yaml:"namespace" default:"rms-tests" helptext:"MicroK8s namespace containing the isolated RMS test Job"`
}

// Result records Compose stack cleanup.
type Result struct {
	Executed        bool   `yaml:"executed" json:"executed"`
	Destroyed       bool   `yaml:"destroyed" json:"destroyed"`
	ProjectName     string `yaml:"project_name" json:"project_name"`
	RuntimeManifest string `yaml:"runtime_manifest" json:"runtime_manifest"`
	DestroyLog      string `yaml:"destroy_log" json:"destroy_log"`
}
