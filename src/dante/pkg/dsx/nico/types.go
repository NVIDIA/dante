// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nico provides typed, dry-run-aware operations for installing and
// validating NVIDIA Infrastructure Controller components.
package nico

import "time"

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

// MachineATronRequest describes one idempotent simulated-host deployment.
type MachineATronRequest struct {
	SourcePath           string
	Instances            int
	ImageRegistry        string
	ImageTag             string
	Namespace            string
	RegistryPullUsername string
	RegistryPullSecret   string
}

// MachineATronResult records the requested machine-a-tron fleet.
type MachineATronResult struct {
	SourcePath    string
	Instances     int
	ImageRegistry string
	ImageTag      string
	Release       string
	Namespace     string
}

// PrerequisitesRequest runs the upstream, ordered prerequisites installer.
type PrerequisitesRequest struct {
	SourcePath  string
	Environment map[string]string
	ExtraArgs   []string
}

// PostgreSQLReadinessRequest describes the primary database gate used before
// NICo Core starts.
type PostgreSQLReadinessRequest struct {
	Namespace           string
	ClusterName         string
	ServiceName         string
	Database            string
	Container           string
	TimeoutSeconds      int
	PollIntervalSeconds int
}

// RESTBootstrapRequest installs the platform services required by NICo REST.
type RESTBootstrapRequest struct {
	SourcePath      string
	KeycloakEnabled bool
}

// DevelopmentAuthRequest configures a development Keycloak service account
// through Keycloak's supported administration interface.
type DevelopmentAuthRequest struct {
	Organization  string
	ClientID      string
	AdminUser     string
	AdminPassword string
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
	Name               string
	ChartPath          string
	Namespace          string
	Version            string
	DefaultValues      map[string]any
	ValuesPath         string
	Values             map[string]any
	RequiredNamespaces []string
	Wait               bool
	WaitJobs           bool
	TimeoutSeconds     int
}

// RESTRequest installs REST while sourcing its database credentials securely.
type RESTRequest struct {
	ChartRequest
}

// RESTEndpointForwardRequest describes loopback-only Kubernetes service
// forwards created on the remote NICo host for DANTE's Visualizer proxy.
type RESTEndpointForwardRequest struct {
	RESTPort            int
	RESTNamespace       string
	RESTService         string
	RESTServicePort     int
	TemporalPort        int
	TemporalNamespace   string
	TemporalService     string
	TemporalServicePort int
	KeycloakPort        int
	KeycloakNamespace   string
	KeycloakService     string
	KeycloakServicePort int
	KeycloakEnabled     bool
}

// KubernetesStatusProxyRequest describes the Spark-loopback-only Kubernetes
// API proxy used by the NICo UI for workload status.
type KubernetesStatusProxyRequest struct {
	Port int
}

// FlowRequest installs Flow with absolute Kubernetes service DNS names.
type FlowRequest struct {
	ChartRequest
}

// OpenAPIRequest serves the checked-in NICo REST OpenAPI specification through Swagger UI.
type OpenAPIRequest struct {
	SourcePath    string
	SpecPath      string
	ContainerName string
	Image         string
	BindHost      string
	Port          int
}

// OpenAPIResult describes the remote Swagger UI container and endpoint.
type OpenAPIResult struct {
	ContainerName string `yaml:"container_name"`
	Endpoint      string `yaml:"endpoint"`
	SpecPath      string `yaml:"spec_path"`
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

// DestroyReleaseRequest removes one independently packaged NICo component.
type DestroyReleaseRequest struct {
	Phase              string
	Release            string
	Namespace          string
	DeleteNamespace    bool
	WaitTimeoutSeconds int
	Confirm            bool
}

// DestroyMachineATronRequest runs the upstream simulation-only cleanup contract.
type DestroyMachineATronRequest struct {
	SourcePath                 string
	Namespace                  string
	ForceCleanupWithoutRelease bool
	DeleteNamespace            bool
	WaitTimeoutSeconds         int
	KeepDatabase               bool
	KeepNicoCoreConfig         bool
	KeepVaultCredential        bool
	KeepDPFCustomResources     bool
	Confirm                    bool
}

// DestroyRESTRequest removes the REST, Temporal, and Keycloak application layer.
type DestroyRESTRequest struct {
	SourcePath         string
	WaitTimeoutSeconds int
	Confirm            bool
}

// DestroyPrerequisitesRequest runs the authoritative NICo prerequisite cleanup.
type DestroyPrerequisitesRequest struct {
	SourcePath string
	Confirm    bool
}

// DestroyPhaseResult records a completed destructive lifecycle phase.
type DestroyPhaseResult struct {
	Phase            string `yaml:"phase"`
	Release          string `yaml:"release"`
	Namespace        string `yaml:"namespace"`
	Removed          bool   `yaml:"removed"`
	NamespaceRemoved bool   `yaml:"namespace_removed"`
}

// NamespaceCheck declares a namespace that must contain running NICo pods.
type NamespaceCheck struct {
	Name     string
	Required bool
}

// ValidationRequest describes the cluster-level NICo health gates.
type ValidationRequest struct {
	Namespaces       []NamespaceCheck
	Resources        []ResourceCheck
	StabilitySeconds int
}

// ResourceCheck declares one required workload or Service and its owning component.
type ResourceCheck struct {
	Component        string
	Kind             string
	Namespace        string
	Name             string
	Required         bool
	RequireEndpoints bool
}

// NamespaceResult is a stable validation summary for one namespace.
type NamespaceResult struct {
	Name          string `yaml:"name"`
	PodCount      int    `yaml:"pod_count"`
	ReadyPodCount int    `yaml:"ready_pod_count"`
	Passed        bool   `yaml:"passed"`
	Message       string `yaml:"message"`
}

// ResourceResult records readiness for one required workload or Service.
type ResourceResult struct {
	Component string `yaml:"component"`
	Kind      string `yaml:"kind"`
	Namespace string `yaml:"namespace"`
	Name      string `yaml:"name"`
	Desired   int    `yaml:"desired"`
	Ready     int    `yaml:"ready"`
	Passed    bool   `yaml:"passed"`
	Message   string `yaml:"message"`
}

// ValidationResult summarizes all requested NICo validation gates.
type ValidationResult struct {
	Passed     bool              `yaml:"passed"`
	Namespaces []NamespaceResult `yaml:"namespaces"`
	Resources  []ResourceResult  `yaml:"resources"`
}

// LifecycleCapabilities declares which lifecycle operations the selected
// environment can safely exercise.
type LifecycleCapabilities struct {
	Discovery    bool `yaml:"discovery"`
	Allocation   bool `yaml:"allocation"`
	Instance     bool `yaml:"instance"`
	Provisioning bool `yaml:"provisioning"`
	Power        bool `yaml:"power"`
}

// LifecycleRequest describes an authenticated NICo REST lifecycle validation.
// Request overrides are merged onto values discovered from the live API.
type LifecycleRequest struct {
	BaseURL                string
	TokenURL               string
	ClientID               string
	ClientSecret           string
	Organization           string
	EnvironmentType        string
	ExpectedMachineCount   int
	Timeout                time.Duration
	PollInterval           time.Duration
	Capabilities           LifecycleCapabilities
	AllocationRequest      map[string]any
	InstanceRequest        map[string]any
	PowerAction            string
	RequireTaskIdentifiers bool
	OpenAPISpec            []byte
	OpenAPISource          string
	OpenAPIRevision        string
}

// LifecycleTransition records one distinct resource or task state observed
// while waiting for convergence.
type LifecycleTransition struct {
	State      string `yaml:"state" json:"state"`
	ObservedAt string `yaml:"observed_at" json:"observed_at"`
}

// LifecycleOperationResult records one authenticated operation and the state
// convergence assertions associated with it.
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

// LifecycleSkip records an operation that the selected environment does not
// support. A skip is evidence and must always carry a reason.
type LifecycleSkip struct {
	Operation string `yaml:"operation" json:"operation"`
	Reason    string `yaml:"reason" json:"reason"`
}

// LifecycleResult is the archived, secret-free result of a NICo REST lifecycle.
type LifecycleResult struct {
	EnvironmentType string                     `yaml:"environment_type" json:"environment_type"`
	Authenticated   bool                       `yaml:"authenticated" json:"authenticated"`
	Certification   string                     `yaml:"certification" json:"certification"`
	Passed          bool                       `yaml:"passed" json:"passed"`
	MachineCount    int                        `yaml:"machine_count" json:"machine_count"`
	Operations      []LifecycleOperationResult `yaml:"operations" json:"operations"`
	Skipped         []LifecycleSkip            `yaml:"skipped,omitempty" json:"skipped,omitempty"`
}
