// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico

// NamespaceCheck configures one NICo namespace health gate.
type NamespaceCheck struct {
	Name     string `yaml:"name" helptext:"Kubernetes namespace to inspect"`
	Required *bool  `yaml:"required" default:"true" helptext:"Fail validation when this namespace has no pods or cannot be queried"`
}

// Config controls post-deployment NICo validation.
type Config struct {
	Skip                   *bool            `yaml:"skip" default:"false" helptext:"If true, skip NICo validation"`
	FailOnError            *bool            `yaml:"fail_on_error" default:"true" helptext:"Return a task error when a required NICo health gate fails"`
	SourcePath             string           `yaml:"source_path" path:"true" helptext:"Unified NICo checkout; may come from configure-nico"`
	RunUpstreamHealthCheck *bool            `yaml:"run_upstream_health_check" default:"true" helptext:"Run helm-prereqs/health-check.sh when a NICo source path is available"`
	StabilitySeconds       int              `yaml:"stability_seconds" default:"30" helptext:"Seconds between readiness samples; pod counts and restart totals must remain unchanged"`
	Namespaces             []NamespaceCheck `yaml:"namespaces" helptext:"Namespace health gates; defaults to postgres, temporal, nico-system, nico-rest, and flow"`
}

// NamespaceResult summarizes one namespace health gate.
type NamespaceResult struct {
	Name          string `yaml:"name"`
	PodCount      int    `yaml:"pod_count"`
	ReadyPodCount int    `yaml:"ready_pod_count"`
	Passed        bool   `yaml:"passed"`
	Message       string `yaml:"message"`
}

// Result summarizes all configured NICo validation gates.
type Result struct {
	Passed                 bool              `yaml:"passed"`
	UpstreamHealthCheckRan bool              `yaml:"upstream_health_check_ran"`
	Namespaces             []NamespaceResult `yaml:"namespaces"`
}
