// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types contains dependency-free configuration shared by independently
// runnable NICo Helm release tasks.
package types

import charttypes "github.com/nvidia/dante/src/dante/pkg/chartcache/types"

// Config defines one idempotent NICo Helm release.
type Config struct {
	ChartRegistry  charttypes.Config `yaml:"chart_registry" helptext:"Published Helm chart cache; inherits global chart_registry"`
	Skip           *bool             `yaml:"skip" default:"false" helptext:"If true, skip this NICo component deployment"`
	Manage         *bool             `yaml:"manage" default:"true" helptext:"If false, reuse a DSX-managed release without changing it"`
	SourcePath     string            `yaml:"source_path" path:"true" helptext:"Path to the unified NVIDIA infra-controller checkout; may come from configure-nico"`
	ChartPath      string            `yaml:"chart_path" path:"true" helptext:"Optional chart path override"`
	ValuesPath     string            `yaml:"values_path" path:"true" helptext:"Optional site-specific Helm values path; may come from configure-nico"`
	ReleaseName    string            `yaml:"release_name" helptext:"Optional Helm release name override"`
	Namespace      string            `yaml:"namespace" helptext:"Optional Kubernetes namespace override"`
	Version        string            `yaml:"version" helptext:"Optional Helm chart version constraint"`
	Values         map[string]any    `yaml:"values" helptext:"Additional non-secret Helm values"`
	Wait           *bool             `yaml:"wait" default:"true" helptext:"Wait for Kubernetes resources to become ready"`
	WaitJobs       *bool             `yaml:"wait_jobs" default:"true" helptext:"Wait for Helm hook jobs to complete"`
	TimeoutSeconds int               `yaml:"timeout_seconds" default:"600" helptext:"Maximum release readiness wait time in seconds"`
}

// Result records stable release ownership and configuration.
type Result struct {
	Release    string `yaml:"release"`
	Namespace  string `yaml:"namespace"`
	ChartPath  string `yaml:"chart_path"`
	ValuesPath string `yaml:"values_path"`
	Managed    bool   `yaml:"managed"`
}
