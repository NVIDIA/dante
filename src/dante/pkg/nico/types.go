// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nico provides typed, dry-run-aware operations for installing and
// validating NVIDIA Infrastructure Controller components.
package nico

// ConfigPaths contains the site-specific files consumed by the NICo tasks.
type ConfigPaths struct {
	Prerequisites string `yaml:"prerequisites"`
	Core          string `yaml:"core"`
	REST          string `yaml:"rest"`
	Flow          string `yaml:"flow"`
	SiteAgent     string `yaml:"site_agent"`
	MetalLB       string `yaml:"metallb"`
}

// ConfigureRequest describes the NICo source checkout and configuration directory.
type ConfigureRequest struct {
	SourcePath      string
	ConfigDirectory string
	RequireAll      bool
}

// ConfigureResult is the normalized output of Configure.
type ConfigureResult struct {
	SourcePath string      `yaml:"source_path"`
	Paths      ConfigPaths `yaml:"paths"`
}

// PrerequisitesRequest runs the upstream, ordered prerequisites installer.
type PrerequisitesRequest struct {
	SourcePath  string
	Environment map[string]string
	ExtraArgs   []string
}

// RESTBootstrapRequest installs the platform services required by NICo REST.
type RESTBootstrapRequest struct {
	SourcePath      string
	KeycloakEnabled bool
}

// FlowPreparationRequest prepares resources that must exist before the Flow pod.
type FlowPreparationRequest struct {
	SourcePath string
	ChartPath  string
	ValuesPath string
}

// SiteAgentPreparationRequest prepares stable site identity and certificates.
type SiteAgentPreparationRequest struct {
	SourcePath        string
	ChartPath         string
	ValuesPath        string
	PrerequisitesPath string
	SiteUUID          string
	SiteName          string
	Organization      string
}

// SiteAgentPreparationResult contains the stable site UUID used by the chart.
type SiteAgentPreparationResult struct {
	SiteUUID string
}

// ChartRequest installs or upgrades one independently packaged NICo component.
type ChartRequest struct {
	Name           string
	ChartPath      string
	Namespace      string
	Version        string
	ValuesPath     string
	Values         map[string]any
	Wait           bool
	WaitJobs       bool
	TimeoutSeconds int
}

// RESTRequest installs REST while sourcing its database credentials securely.
type RESTRequest struct {
	ChartRequest
}

// PhaseResult records stable deployment information for downstream tasks.
type PhaseResult struct {
	Phase      string `yaml:"phase"`
	Release    string `yaml:"release"`
	Namespace  string `yaml:"namespace"`
	ChartPath  string `yaml:"chart_path"`
	ValuesPath string `yaml:"values_path"`
	Managed    bool   `yaml:"managed"`
}

// NamespaceCheck declares a namespace that must contain running NICo pods.
type NamespaceCheck struct {
	Name     string
	Required bool
}

// ValidationRequest describes the cluster-level NICo health gates.
type ValidationRequest struct {
	Namespaces []NamespaceCheck
}

// NamespaceResult is a stable validation summary for one namespace.
type NamespaceResult struct {
	Name          string `yaml:"name"`
	PodCount      int    `yaml:"pod_count"`
	ReadyPodCount int    `yaml:"ready_pod_count"`
	Passed        bool   `yaml:"passed"`
	Message       string `yaml:"message"`
}

// ValidationResult summarizes all requested NICo validation gates.
type ValidationResult struct {
	Passed     bool              `yaml:"passed"`
	Namespaces []NamespaceResult `yaml:"namespaces"`
}
