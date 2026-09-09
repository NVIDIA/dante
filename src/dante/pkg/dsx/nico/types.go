// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nico provides typed, dry-run-aware operations for installing and
// validating NVIDIA Infrastructure Controller components.
package nico

import "time"

// ClientCertificateRequest describes a short-lived certificate issued by the
// NICo prerequisite Vault for direct administrative API calls.
type ClientCertificateRequest struct {
	CommonName           string
	TTL                  time.Duration
	TokenSecretName      string
	TokenSecretNamespace string
	VaultNamespace       string
	VaultPod             string
	PKIMount             string
	Role                 string
}

// ClientCertificate holds an ephemeral client identity in memory. Its key and
// certificate material are deliberately private so callers cannot serialize
// them into task results or logs.
type ClientCertificate struct {
	certificatePEM []byte
	privateKeyPEM  []byte
	issuingCAPEM   []byte
	serialNumber   string
	request        ClientCertificateRequest
	dryRun         bool
	stratumSIMHost *stratumSIMScoutSession
}

// BMCRootCredential is one Forge root-BMC credential keyed by MAC address.
type BMCRootCredential struct {
	MACAddress string
	Username   string
	Password   string
}

// SiteExplorerCredentialsRequest contains the three site-wide credentials
// required before NICo Site Explorer will examine any BMC endpoint.
type SiteExplorerCredentialsRequest struct {
	TokenSecretName      string
	TokenSecretNamespace string
	VaultNamespace       string
	VaultPod             string
	KVMount              string
	SiteRootUsername     string
	SiteRootPassword     string
	UEFIUsername         string
	DPUUEFIPassword      string
	HostUEFIPassword     string
}

// ForgeAdminRequest describes direct access to NICo Core's Forge service.
type ForgeAdminRequest struct {
	Namespace   string
	ServiceName string
	ServicePort int
	ServerName  string
	Credentials []BMCRootCredential
}

// ForgeExpectedMachineRequest describes the static BMC identity used to make
// one simulator discoverable by NICo Site Explorer.
type ForgeExpectedMachineRequest struct {
	Namespace           string
	ServiceName         string
	ServicePort         int
	ServerName          string
	BMCMACAddress       string
	BMCIPAddress        string
	BMCUsername         string
	BMCPassword         string
	ChassisSerialNumber string
}

// ExpectedMachineLinkIdentity identifies one Expected Machine that a caller
// wants to observe in NICo Core's Site Explorer linkage table.
type ExpectedMachineLinkIdentity struct {
	ExpectedMachineID   string
	BMCMACAddress       string
	ChassisSerialNumber string
}

// ExpectedMachineLinksRequest describes a read-only Forge linkage
// observation. The identities scope the returned records and make dry-run
// observations deterministic.
type ExpectedMachineLinksRequest struct {
	Namespace        string
	ServiceName      string
	ServicePort      int
	ServerName       string
	ExpectedMachines []ExpectedMachineLinkIdentity
}

// LinkedExpectedMachine is the secret-free portion of NICo Core's linkage
// between an Expected Machine and its current Machine candidate.
type LinkedExpectedMachine struct {
	ExpectedMachineID       string `yaml:"expected_machine_id" json:"expected_machine_id"`
	MachineID               string `yaml:"machine_id" json:"machine_id"`
	BMCMACAddress           string `yaml:"bmc_mac_address" json:"bmc_mac_address"`
	ChassisSerialNumber     string `yaml:"chassis_serial_number" json:"chassis_serial_number"`
	MachineInterfaceID      string `yaml:"machine_interface_id" json:"machine_interface_id"`
	ExploredEndpointAddress string `yaml:"explored_endpoint_address" json:"explored_endpoint_address"`
}

// DPUMachineDiscovery is the hardware identity submitted for one DPU through
// Forge's direct discovery API.
type DPUMachineDiscovery struct {
	MachineInterfaceID string
	ProductSerial      string
	BoardSerial        string
	ChassisSerial      string
	FactoryMACAddress  string
}

// DPUMachineDiscoveryRequest describes direct DPU Machine creation through
// Forge. It uses the same service defaults as ForgeAdminRequest.
type DPUMachineDiscoveryRequest struct {
	Namespace   string
	ServiceName string
	ServicePort int
	ServerName  string
	Machines    []DPUMachineDiscovery
}

// DPUMachineDiscoveryResult identifies the Machine and interface returned by
// Forge without retaining the issued Machine certificate.
type DPUMachineDiscoveryResult struct {
	MachineInterfaceID string `yaml:"machine_interface_id" json:"machine_interface_id"`
	MachineID          string `yaml:"machine_id" json:"machine_id"`
}

// MachineBootOverrideRequest describes custom iPXE instructions for Machine
// interfaces selected by MAC address.
type MachineBootOverrideRequest struct {
	MACAddresses []string
	CustomPXE    string
}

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
	SourcePath              string
	Environment             map[string]string
	ExtraArgs               []string
	ChartDownloadAttempts   int
	ChartDownloadRetryDelay time.Duration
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

// LifecycleRequest describes an authenticated, read-only NICo REST validation.
type LifecycleRequest struct {
	BaseURL              string
	TokenURL             string
	ClientID             string
	ClientSecret         string
	Organization         string
	EnvironmentType      string
	ExpectedMachineCount int
	ExpectedMachineID    string
	OpenAPISpec          []byte
	OpenAPISource        string
	OpenAPIRevision      string
}

// LifecycleOperationResult records one authenticated read-only API operation
// and its response assertions.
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

// MachineFlowRequest configures an authenticated NICo machine-flow API session.
type MachineFlowRequest struct {
	BaseURL         string
	TokenURL        string
	ClientID        string
	ClientSecret    string
	Organization    string
	OpenAPISpec     []byte
	OpenAPISource   string
	OpenAPIRevision string
}

// MachineFlowSite is the site identity and registration state returned by REST.
type MachineFlowSite struct {
	ID     string `json:"id" yaml:"id"`
	Name   string `json:"name" yaml:"name"`
	Status string `json:"status" yaml:"status"`
}

// NICoUIDataSpec describes the API-owned logical inventory that complements a
// StratumSIM-discovered physical Machine.
type NICoUIDataSpec struct {
	SiteID              string
	MachineID           string
	ResourcePrefix      string
	IPBlockPrefix       string
	IPBlockPrefixLength int
	SubnetPrefixLength  int
	CreateInstance      bool
}

// NICoUIDataResult contains stable IDs for the cohesive API-created dataset.
type NICoUIDataResult struct {
	TenantID            string
	TenantAccountID     string
	InstanceTypeID      string
	ComputeAllocationID string
	IPBlockID           string
	IPAllocationID      string
	TenantIPBlockID     string
	VPCID               string
	SubnetID            string
	FlatVPCID           string
	OperatingSystemID   string
	SSHKeyGroupID       string
	InstanceID          string
	Created             map[string]bool
	Operations          []LifecycleOperationResult
}

// ExpectedMachineSpec contains the identity NICo uses to anticipate discovery.
type ExpectedMachineSpec struct {
	Name                     string            `json:"name"`
	SiteID                   string            `json:"siteId"`
	BMCMACAddress            string            `json:"bmcMacAddress"`
	BMCIPAddress             string            `json:"bmcIpAddress,omitempty"`
	DefaultBMCUsername       string            `json:"defaultBmcUsername"`
	DefaultBMCPassword       string            `json:"defaultBmcPassword"`
	ChassisSerialNumber      string            `json:"chassisSerialNumber"`
	FallbackDPUSerialNumbers []string          `json:"fallbackDPUSerialNumbers"`
	Description              string            `json:"description,omitempty"`
	IsDPFEnabled             bool              `json:"isDpfEnabled"`
	HostLifecycleProfile     map[string]any    `json:"hostLifecycleProfile,omitempty"`
	Labels                   map[string]string `json:"labels,omitempty"`
}

// ExpectedMachine is the secret-free portion of a NICo Expected Machine.
type ExpectedMachine struct {
	DPFEnabled               bool              `json:"isDpfEnabled" yaml:"dpf_enabled"`
	ID                       string            `json:"id" yaml:"id"`
	Name                     string            `json:"name" yaml:"name"`
	SiteID                   string            `json:"siteId" yaml:"site_id"`
	BMCMACAddress            string            `json:"bmcMacAddress" yaml:"bmc_mac_address"`
	BMCIPAddress             string            `json:"bmcIpAddress" yaml:"bmc_ip_address"`
	ChassisSerialNumber      string            `json:"chassisSerialNumber" yaml:"chassis_serial_number"`
	FallbackDPUSerialNumbers []string          `json:"fallbackDPUSerialNumbers" yaml:"fallback_dpu_serial_numbers"`
	MachineID                string            `json:"machineId" yaml:"machine_id"`
	Labels                   map[string]string `json:"labels" yaml:"labels"`
	HostLifecycleProfile     map[string]any    `json:"hostLifecycleProfile" yaml:"host_lifecycle_profile"`
	// ReconciliationAction says whether the machine was created, unchanged,
	// patched, or recovered.
	ReconciliationAction ExpectedResourceAction `json:"-" yaml:"-"`
}

// ExpectedResourceKind identifies a NICo Expected Resource collection.
type ExpectedResourceKind string

const (
	// ExpectedMachineResource selects NICo's Expected Machine collection.
	ExpectedMachineResource ExpectedResourceKind = "expected-machine"
	// ExpectedRackResource selects NICo's Expected Rack collection.
	ExpectedRackResource ExpectedResourceKind = "expected-rack"
	// ExpectedSwitchResource selects NICo's Expected Switch collection.
	ExpectedSwitchResource ExpectedResourceKind = "expected-switch"
	// ExpectedPowerShelfResource selects NICo's Expected Power Shelf collection.
	ExpectedPowerShelfResource ExpectedResourceKind = "expected-power-shelf"
)

// ExpectedResourceCredentials contains write-only credentials accepted by the
// Expected Resource REST API. They are never compared or returned in a result.
type ExpectedResourceCredentials struct {
	// DefaultBMCUsername is the BMC username NICo stores for the resource.
	DefaultBMCUsername string
	// DefaultBMCPassword is the BMC password NICo stores for the resource.
	DefaultBMCPassword string
	// NvOSUsername is the switch operating-system username.
	NvOSUsername string
	// NvOSPassword is the switch operating-system password.
	NvOSPassword string
}

// ExpectedResourceSpec describes one site-scoped Expected Resource to reconcile.
// Desired holds fields that NICo returns and allows callers to update. The
// lookup fields stay separate so they are never PATCHed. CreateCredentials are
// sent only on POST; RotateCredentials are sent only on an explicit PATCH.
type ExpectedResourceSpec struct {
	// Kind selects the NICo collection to reconcile.
	Kind ExpectedResourceKind
	// SiteID limits the lookup to one NICo site.
	SiteID string
	// ManagementMAC is the stable lookup for machines, switches, and power shelves.
	ManagementMAC string
	// RackID is the stable lookup for racks.
	RackID string
	// Desired contains the mutable fields the returned resource must match.
	Desired map[string]any
	// CreateCredentials are write-only values sent only when a resource is created.
	CreateCredentials *ExpectedResourceCredentials
	// RotateCredentials are write-only values sent only when rotation is requested.
	RotateCredentials *ExpectedResourceCredentials
}

// ExpectedResourceAction says what ReconcileExpectedResource did.
type ExpectedResourceAction string

const (
	// ExpectedResourceCreated means reconciliation created and verified a record.
	ExpectedResourceCreated ExpectedResourceAction = "created"
	// ExpectedResourceUnchanged means the existing record already matched spec.
	ExpectedResourceUnchanged ExpectedResourceAction = "unchanged"
	// ExpectedResourcePatched means reconciliation updated and verified a record.
	ExpectedResourcePatched ExpectedResourceAction = "patched"
	// ExpectedResourceRecovered means a create conflict resolved to one verified record.
	ExpectedResourceRecovered ExpectedResourceAction = "conflict-recovered"
)

// ExpectedResourceResult is the result of reconciling one resource. It never
// includes credentials.
type ExpectedResourceResult struct {
	// Kind is the NICo collection reconciled.
	Kind ExpectedResourceKind
	// ID is the NICo ID of the matching resource.
	ID string
	// SiteID is the site that owns the resource.
	SiteID string
	// Action says whether the resource was created, unchanged, patched, or recovered.
	Action ExpectedResourceAction
	// Resource is the returned resource with credentials removed.
	Resource map[string]any
}

// MachineFlowMachine is the stable subset of a live NICo Machine response.
type MachineFlowMachine struct {
	ID            string                 `json:"id" yaml:"id"`
	SiteID        string                 `json:"siteId" yaml:"site_id"`
	SerialNumber  string                 `json:"serialNumber" yaml:"serial_number"`
	Metadata      MachineFlowMetadata    `json:"metadata" yaml:"metadata"`
	Status        string                 `json:"status" yaml:"status"`
	Updated       string                 `json:"updated" yaml:"updated"`
	StatusHistory []MachineStatusHistory `json:"statusHistory" yaml:"status_history"`
}

// SiteExplorerEndpoint is the operator-visible state of one BMC endpoint.
type SiteExplorerEndpoint struct {
	Address              string                     `json:"address" yaml:"address"`
	Report               SiteExplorerEndpointReport `json:"report" yaml:"report"`
	ReportVersion        string                     `json:"reportVersion" yaml:"report_version"`
	ExplorationRequested bool                       `json:"explorationRequested" yaml:"exploration_requested"`
	PreingestionState    string                     `json:"preingestionState" yaml:"preingestion_state"`
}

// SiteExplorerEndpointReport contains the discovery outcome used to correlate
// an endpoint with a Core Machine without exposing any credential material.
type SiteExplorerEndpointReport struct {
	EndpointType           string `json:"endpointType" yaml:"endpoint_type"`
	LastExplorationError   string `json:"lastExplorationError" yaml:"last_exploration_error"`
	MachineID              string `json:"machineId" yaml:"machine_id"`
	LastExplorationLatency string `json:"lastExplorationLatency" yaml:"last_exploration_latency"`
	Vendor                 string `json:"vendor" yaml:"vendor"`
}

// MachineFlowMetadata is the hardware identity exposed by a Machine detail or
// collection response when includeMetadata is requested.
type MachineFlowMetadata struct {
	DMIData MachineFlowDMIData `json:"dmiData" yaml:"dmi_data"`
	BMCInfo MachineFlowBMCInfo `json:"bmcInfo" yaml:"bmc_info"`
}

// MachineFlowDMIData contains the serial identities used to match discovered
// Machines when an Expected Machine association has not reached REST yet.
type MachineFlowDMIData struct {
	ProductSerial string `json:"productSerial" yaml:"product_serial"`
	ChassisSerial string `json:"chassisSerial" yaml:"chassis_serial"`
}

// MachineFlowBMCInfo contains the BMC identity used as an independent Machine
// association match.
type MachineFlowBMCInfo struct {
	MACAddress string `json:"mac" yaml:"mac_address"`
}

// MachineStatusHistory records one NICo Machine state observation.
type MachineStatusHistory struct {
	Status  string `json:"status" yaml:"status"`
	Message string `json:"message" yaml:"message"`
	Created string `json:"created" yaml:"created"`
	Updated string `json:"updated" yaml:"updated"`
}

// MachineValidationStatus is the progress summary of one validation run.
type MachineValidationStatus struct {
	State     string `json:"state" yaml:"state"`
	Total     int    `json:"total" yaml:"total"`
	Completed int    `json:"completed" yaml:"completed"`
}

// MachineValidationRun is an asynchronous validation launched against one Machine.
type MachineValidationRun struct {
	ValidationID           string                  `json:"validationID" yaml:"validation_id"`
	MachineID              string                  `json:"machineID" yaml:"machine_id"`
	Name                   string                  `json:"name" yaml:"name"`
	Context                string                  `json:"context" yaml:"context"`
	StartTime              string                  `json:"startTime" yaml:"start_time"`
	EndTime                *string                 `json:"endTime" yaml:"end_time"`
	Status                 MachineValidationStatus `json:"status" yaml:"status"`
	DurationToCompleteSecs int                     `json:"durationToCompleteSecs" yaml:"duration_to_complete_seconds"`
}

// MachineFlowTask is the state returned by NICo's asynchronous Task API.
type MachineFlowTask struct {
	ID          string `json:"id" yaml:"id"`
	Status      string `json:"status" yaml:"status"`
	Description string `json:"description" yaml:"description"`
	Message     string `json:"message" yaml:"message"`
}

// MachineFlowTaskRun is the state returned by NICo's phased Task Run API.
type MachineFlowTaskRun struct {
	ID            string  `json:"id" yaml:"id"`
	Name          string  `json:"name" yaml:"name"`
	OperationType string  `json:"operationType" yaml:"operation_type"`
	OperationCode string  `json:"operationCode" yaml:"operation_code"`
	Status        string  `json:"status" yaml:"status"`
	StatusReason  string  `json:"statusReason" yaml:"status_reason"`
	StatusMessage string  `json:"statusMessage" yaml:"status_message"`
	TotalPhases   int     `json:"totalPhases" yaml:"total_phases"`
	Created       string  `json:"created" yaml:"created"`
	Updated       string  `json:"updated" yaml:"updated"`
	Started       *string `json:"started" yaml:"started"`
	Finished      *string `json:"finished" yaml:"finished"`
}

// MachineFlowTransition records a deduplicated state observed by task polling.
type MachineFlowTransition struct {
	ResourceType string    `json:"resource_type" yaml:"resource_type"`
	ResourceID   string    `json:"resource_id" yaml:"resource_id"`
	State        string    `json:"state" yaml:"state"`
	Message      string    `json:"message,omitempty" yaml:"message,omitempty"`
	ObservedAt   time.Time `json:"observed_at" yaml:"observed_at"`
}
