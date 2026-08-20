// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_api

import validate_types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico/types"

type LifecycleCapabilities struct {
	Discovery    *bool `yaml:"discovery" default:"true" helptext:"Exercise discovery and ingestion convergence"`
	Allocation   *bool `yaml:"allocation" default:"true" helptext:"Create, validate, and delete a NICo allocation"`
	Instance     *bool `yaml:"instance" default:"true" helptext:"Create, validate, and delete a NICo instance"`
	Provisioning *bool `yaml:"provisioning" default:"true" helptext:"Wait for the created instance to reach a provisioned terminal state"`
	Power        *bool `yaml:"power" default:"false" helptext:"Exercise a machine power action when the selected environment supports it"`
}

type Config struct {
	Skip                    *bool                 `yaml:"skip" default:"false" helptext:"If true, skip NICo API validation"`
	ValidationMode          string                `yaml:"validation_mode" default:"probe" helptext:"Validation mode: probe checks one HTTP status; lifecycle runs authenticated resource lifecycle validation"`
	URL                     string                `yaml:"url" helptext:"Complete NICo readiness or API URL to request"`
	ExpectedStatus          int                   `yaml:"expected_status" default:"200" helptext:"Required HTTP response status"`
	TimeoutSeconds          int                   `yaml:"timeout_seconds" default:"15" helptext:"HTTP request timeout"`
	InsecureSkipVerify      *bool                 `yaml:"insecure_skip_verify" default:"false" helptext:"Allow an explicitly trusted lab endpoint with a self-signed TLS certificate"`
	BaseURL                 string                `yaml:"base_url" helptext:"Optional NICo REST base URL; lifecycle mode defaults to the configured private Visualizer REST forward"`
	TokenURL                string                `yaml:"token_url" helptext:"Optional Keycloak token URL; lifecycle mode defaults to the configured private Visualizer Keycloak forward"`
	ClientID                string                `yaml:"client_id" helptext:"Optional lifecycle service-account client ID; defaults to global.visualizer.nico_ui.development_auth.client_id"`
	ClientSecret            string                `yaml:"client_secret" envalias:"NICO_LIFECYCLE_CLIENT_SECRET" secret:"true" helptext:"Optional lifecycle service-account secret; defaults to the server-only NICo UI development secret"`
	Organization            string                `yaml:"organization" helptext:"NICo organization used in authenticated lifecycle API paths; defaults to the embedded NICo UI organization"`
	EnvironmentType         string                `yaml:"environment_type" default:"simulator" helptext:"Validation environment classification: simulator, physical, or mock"`
	ExpectedMachineCount    int                   `yaml:"expected_machine_count" default:"1" helptext:"Minimum machine inventory required after discovery and ingestion"`
	LifecycleTimeoutSeconds int                   `yaml:"lifecycle_timeout_seconds" default:"600" helptext:"Maximum wait for each lifecycle resource to converge"`
	PollIntervalSeconds     int                   `yaml:"poll_interval_seconds" default:"5" helptext:"Interval between lifecycle state observations"`
	PowerAction             string                `yaml:"power_action" default:"On" helptext:"Machine power action used when power capability is enabled"`
	RequireTaskIdentifiers  *bool                 `yaml:"require_task_identifiers" default:"false" helptext:"Fail mutating operations that do not return a NICo task or task-run identifier"`
	Capabilities            LifecycleCapabilities `yaml:"capabilities" helptext:"Lifecycle operations supported by the selected environment"`
	AllocationRequest       map[string]any        `yaml:"allocation_request" helptext:"Optional fields merged onto the allocation request discovered from live NICo resources"`
	InstanceRequest         map[string]any        `yaml:"instance_request" helptext:"Optional fields merged onto the instance request discovered from live NICo resources"`
	SourcePath              string                `yaml:"source_path" path:"true" helptext:"Optional deployed NICo checkout path; defaults to configure-nico or checkout-nico-source results"`
	OpenAPISpecPath         string                `yaml:"openapi_spec_path" default:"rest-api/openapi/spec.yaml" path:"true" helptext:"OpenAPI specification path in the deployed NICo checkout"`
}

type Result struct {
	URL        string                 `yaml:"url" json:"url"`
	StatusCode int                    `yaml:"status_code" json:"status_code"`
	DurationMS int64                  `yaml:"duration_ms" json:"duration_ms"`
	Readiness  *validate_types.Result `yaml:"readiness,omitempty" json:"readiness,omitempty"`
	Deployment *DeploymentIdentity    `yaml:"deployment,omitempty" json:"deployment,omitempty"`
	Lifecycle  *LifecycleResult       `yaml:"lifecycle,omitempty" json:"lifecycle,omitempty"`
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

type LifecycleTransition struct {
	State      string `yaml:"state" json:"state"`
	ObservedAt string `yaml:"observed_at" json:"observed_at"`
}

type LifecycleOperationResult struct {
	Name             string                `yaml:"name" json:"name"`
	Method           string                `yaml:"method" json:"method"`
	Path             string                `yaml:"path" json:"path"`
	StatusCode       int                   `yaml:"status_code" json:"status_code"`
	DurationMS       int64                 `yaml:"duration_ms" json:"duration_ms"`
	ResourceType     string                `yaml:"resource_type,omitempty" json:"resource_type,omitempty"`
	ResourceID       string                `yaml:"resource_id,omitempty" json:"resource_id,omitempty"`
	TaskID           string                `yaml:"task_id,omitempty" json:"task_id,omitempty"`
	TaskRunID        string                `yaml:"task_run_id,omitempty" json:"task_run_id,omitempty"`
	ExpectedTerminal []string              `yaml:"expected_terminal,omitempty" json:"expected_terminal,omitempty"`
	ActualTerminal   string                `yaml:"actual_terminal,omitempty" json:"actual_terminal,omitempty"`
	Transitions      []LifecycleTransition `yaml:"transitions,omitempty" json:"transitions,omitempty"`
	Passed           bool                  `yaml:"passed" json:"passed"`
	Message          string                `yaml:"message,omitempty" json:"message,omitempty"`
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
