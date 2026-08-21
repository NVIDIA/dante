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
	APIValidationMode      string           `yaml:"api_validation_mode" default:"disabled" helptext:"API validation mode: disabled, probe, or lifecycle; lifecycle runs the authenticated read-only NICo API suite after readiness passes"`
	APIURL                 string           `yaml:"api_url" helptext:"Complete NICo readiness or API URL requested in probe mode"`
	APIExpectedStatus      int              `yaml:"api_expected_status" default:"200" helptext:"Required HTTP response status in probe mode"`
	APITimeoutSeconds      int              `yaml:"api_timeout_seconds" default:"15" helptext:"HTTP request timeout for API validation"`
	APIInsecureSkipVerify  *bool            `yaml:"api_insecure_skip_verify" default:"false" helptext:"Allow an explicitly trusted lab endpoint with a self-signed TLS certificate"`
	APIBaseURL             string           `yaml:"api_base_url" helptext:"Optional NICo REST base URL; lifecycle mode defaults to the configured private Visualizer REST forward"`
	APITokenURL            string           `yaml:"api_token_url" helptext:"Optional Keycloak token URL; lifecycle mode defaults to the configured private Visualizer Keycloak forward"`
	APIClientID            string           `yaml:"api_client_id" helptext:"Optional read-only validation service-account client ID; defaults to global.visualizer.nico_ui.development_auth.client_id"`
	APIClientSecret        string           `yaml:"api_client_secret" envalias:"NICO_LIFECYCLE_CLIENT_SECRET" secret:"true" helptext:"Optional read-only validation service-account secret; defaults to the server-only NICo UI development secret"`
	APIOrganization        string           `yaml:"api_organization" helptext:"NICo organization used in authenticated read-only API paths; defaults to the embedded NICo UI organization"`
	EnvironmentType        string           `yaml:"environment_type" default:"simulator" helptext:"Validation environment classification: simulator, physical, or mock"`
	ExpectedMachineCount   int              `yaml:"expected_machine_count" default:"1" helptext:"Minimum discovered-machine collection size required by the read-only API suite"`
	OpenAPISpecPath        string           `yaml:"openapi_spec_path" default:"rest-api/openapi/spec.yaml" path:"true" helptext:"OpenAPI specification path in the deployed NICo checkout"`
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
	Passed                     bool                `yaml:"passed" json:"passed"`
	ValidationMessage          string              `yaml:"validation_message,omitempty" json:"validation_message,omitempty"`
	UpstreamHealthCheckRan     bool                `yaml:"upstream_health_check_ran" json:"upstream_health_check_ran"`
	UpstreamHealthCheckPassed  bool                `yaml:"upstream_health_check_passed" json:"upstream_health_check_passed"`
	UpstreamHealthCheckMessage string              `yaml:"upstream_health_check_message,omitempty" json:"upstream_health_check_message,omitempty"`
	Namespaces                 []NamespaceResult   `yaml:"namespaces" json:"namespaces"`
	Resources                  []ResourceResult    `yaml:"resources" json:"resources"`
	APIURL                     string              `yaml:"api_url,omitempty" json:"api_url,omitempty"`
	APIStatusCode              int                 `yaml:"api_status_code,omitempty" json:"api_status_code,omitempty"`
	APIDurationMS              int64               `yaml:"api_duration_ms,omitempty" json:"api_duration_ms,omitempty"`
	Deployment                 *DeploymentIdentity `yaml:"deployment,omitempty" json:"deployment,omitempty"`
	Lifecycle                  *LifecycleResult    `yaml:"lifecycle,omitempty" json:"lifecycle,omitempty"`
}

type RuntimeImageIdentity struct {
	Namespace string `yaml:"namespace" json:"namespace"`
	Pod       string `yaml:"pod" json:"pod"`
	Container string `yaml:"container" json:"container"`
	Image     string `yaml:"image" json:"image"`
	ImageID   string `yaml:"image_id" json:"image_id"`
}

type DeploymentIdentity struct {
	SourceRevision        string                 `yaml:"source_revision" json:"source_revision"`
	OpenAPIRevision       string                 `yaml:"openapi_revision,omitempty" json:"openapi_revision,omitempty"`
	SourceRevisionMatches *bool                  `yaml:"source_revision_matches,omitempty" json:"source_revision_matches,omitempty"`
	RuntimeImages         []RuntimeImageIdentity `yaml:"runtime_images" json:"runtime_images"`
}

type LifecycleOperationResult struct {
	Name             string   `yaml:"name" json:"name"`
	Method           string   `yaml:"method" json:"method"`
	Path             string   `yaml:"path" json:"path"`
	StatusCode       int      `yaml:"status_code" json:"status_code"`
	DurationMS       int64    `yaml:"duration_ms" json:"duration_ms"`
	ResourceType     string   `yaml:"resource_type,omitempty" json:"resource_type,omitempty"`
	ResourceID       string   `yaml:"resource_id,omitempty" json:"resource_id,omitempty"`
	ExpectedTerminal []string `yaml:"expected_terminal,omitempty" json:"expected_terminal,omitempty"`
	ActualTerminal   string   `yaml:"actual_terminal,omitempty" json:"actual_terminal,omitempty"`
	Passed           bool     `yaml:"passed" json:"passed"`
	Message          string   `yaml:"message,omitempty" json:"message,omitempty"`
}

type LifecycleSkip struct {
	Operation string `yaml:"operation" json:"operation"`
	Reason    string `yaml:"reason" json:"reason"`
}

type LifecycleResult struct {
	EnvironmentType string                     `yaml:"environment_type" json:"environment_type"`
	Authenticated   bool                       `yaml:"authenticated" json:"authenticated"`
	Certification   string                     `yaml:"certification" json:"certification"`
	Passed          bool                       `yaml:"passed" json:"passed"`
	MachineCount    int                        `yaml:"machine_count" json:"machine_count"`
	Operations      []LifecycleOperationResult `yaml:"operations" json:"operations"`
	Skipped         []LifecycleSkip            `yaml:"skipped,omitempty" json:"skipped,omitempty"`
}
