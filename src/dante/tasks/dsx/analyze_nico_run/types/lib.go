// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package analyze_nico_run

type Config struct {
	Skip                   *bool  `yaml:"skip" default:"false" helptext:"If true, skip NICo lifecycle analysis generation"`
	Title                  string `yaml:"title" default:"NICo Full Lifecycle Run Analysis" helptext:"Title displayed in the Visualizer Analysis tab"`
	OutputDir              string `yaml:"output_dir" report:"true" helptext:"Analysis output directory; defaults to the analysis directory beside the active engine report"`
	IncludeSystemSnapshot  *bool  `yaml:"include_system_snapshot" default:"true" helptext:"Capture a read-only system snapshot from the remote NICo host"`
	IncludeSystemArtifacts *bool  `yaml:"include_system_artifacts" default:"true" helptext:"Capture detailed host, Docker, GPU, network, and MicroK8s command output from the remote NICo host"`
	IncludeMetrics         *bool  `yaml:"include_metrics" default:"true" helptext:"Export the in-process DANTE metrics snapshot into the portable analysis bundle"`
	RegistryName           string `yaml:"registry_name" default:"nico-registry" helptext:"Registry container included in the system snapshot"`
}

type Result struct {
	AnalysisDirectory     string `yaml:"analysis_directory"`
	Manifest              string `yaml:"manifest"`
	SummaryJSON           string `yaml:"summary_json"`
	SummaryHTML           string `yaml:"summary_html"`
	LifecycleEvidenceJSON string `yaml:"lifecycle_evidence_json,omitempty"`
	BundleCheckJSON       string `yaml:"bundle_check_json,omitempty"`
	MetricsJSON           string `yaml:"metrics_json,omitempty"`
	SystemDirectory       string `yaml:"system_directory"`
	SystemArtifactCount   int    `yaml:"system_artifact_count"`
	TaskCount             int    `yaml:"task_count"`
	SuccessCount          int    `yaml:"success_count"`
	FailureCount          int    `yaml:"failure_count"`
	SkippedCount          int    `yaml:"skipped_count"`
	TotalDurationMS       int64  `yaml:"total_duration_ms"`
}
