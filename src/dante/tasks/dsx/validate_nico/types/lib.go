// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico

// NamespaceCheck configures one NICo namespace health gate.
type NamespaceCheck struct {
	Name     string `yaml:"name" helptext:"Kubernetes namespace to inspect"`
	Required *bool  `yaml:"required" default:"true" helptext:"Fail validation when this namespace has no pods or cannot be queried"`
}

// ResourceCheck configures an exact unified-runtime readiness gate.
type ResourceCheck struct {
	Component        string `yaml:"component" helptext:"NICo component reported when this resource fails"`
	Kind             string `yaml:"kind" helptext:"Kubernetes resource kind: Deployment, StatefulSet, DaemonSet, or Service"`
	Namespace        string `yaml:"namespace" helptext:"Kubernetes namespace containing the resource"`
	Name             string `yaml:"name" helptext:"Kubernetes resource name"`
	Required         *bool  `yaml:"required" default:"true" helptext:"Fail validation when the resource is absent or unready"`
	RequireEndpoints *bool  `yaml:"require_endpoints" default:"true" helptext:"For Services, require at least one ready EndpointSlice or Endpoints address"`
}

// Config controls post-deployment NICo validation.
type Config struct {
	Skip                   *bool            `yaml:"skip" default:"false" helptext:"If true, skip NICo validation"`
	FailOnError            *bool            `yaml:"fail_on_error" default:"true" helptext:"Return a task error when a required NICo health gate fails"`
	SourcePath             string           `yaml:"source_path" path:"true" helptext:"Unified NICo checkout; may come from configure-nico"`
	RunUpstreamHealthCheck *bool            `yaml:"run_upstream_health_check" default:"true" helptext:"Run helm-prereqs/health-check.sh when a NICo source path is available"`
	StabilitySeconds       int              `yaml:"stability_seconds" default:"30" helptext:"Seconds between readiness samples; pod counts and restart totals must remain unchanged"`
	Namespaces             []NamespaceCheck `yaml:"namespaces" helptext:"Namespace health gates; specifying any entries replaces the complete default namespace list"`
	Resources              []ResourceCheck  `yaml:"resources" helptext:"Exact unified-runtime workload and Service readiness gates; specifying any entries replaces the complete default resource list"`
}

// NamespaceResult summarizes one namespace health gate.
type NamespaceResult struct {
	Name          string `yaml:"name" json:"name"`
	PodCount      int    `yaml:"pod_count" json:"pod_count"`
	ReadyPodCount int    `yaml:"ready_pod_count" json:"ready_pod_count"`
	Passed        bool   `yaml:"passed" json:"passed"`
	Message       string `yaml:"message" json:"message"`
}

// ResourceResult identifies the exact component resource that passed or failed.
type ResourceResult struct {
	Component string `yaml:"component" json:"component"`
	Kind      string `yaml:"kind" json:"kind"`
	Namespace string `yaml:"namespace" json:"namespace"`
	Name      string `yaml:"name" json:"name"`
	Desired   int    `yaml:"desired" json:"desired"`
	Ready     int    `yaml:"ready" json:"ready"`
	Passed    bool   `yaml:"passed" json:"passed"`
	Message   string `yaml:"message" json:"message"`
}

// Result summarizes all configured NICo validation gates.
type Result struct {
	Passed                     bool              `yaml:"passed" json:"passed"`
	ValidationMessage          string            `yaml:"validation_message,omitempty" json:"validation_message,omitempty"`
	UpstreamHealthCheckRan     bool              `yaml:"upstream_health_check_ran" json:"upstream_health_check_ran"`
	UpstreamHealthCheckPassed  bool              `yaml:"upstream_health_check_passed" json:"upstream_health_check_passed"`
	UpstreamHealthCheckMessage string            `yaml:"upstream_health_check_message,omitempty" json:"upstream_health_check_message,omitempty"`
	Namespaces                 []NamespaceResult `yaml:"namespaces" json:"namespaces"`
	Resources                  []ResourceResult  `yaml:"resources" json:"resources"`
}
