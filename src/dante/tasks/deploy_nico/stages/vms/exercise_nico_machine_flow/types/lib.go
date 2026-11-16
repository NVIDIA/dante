// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import "time"

// Config controls the live, VM-backed NICo Machine lifecycle exercise.
type Config struct {
	Skip                    *bool  `yaml:"skip" default:"false" helptext:"If true, skip the live NICo Machine flow"`
	WorkingDirectory        string `yaml:"working_directory" path:"true" helptext:"Remote NICo VM workspace; may come from deploy-nico-vms"`
	SourcePath              string `yaml:"source_path" path:"true" helptext:"Unified NICo checkout used to validate the deployed OpenAPI contract"`
	SiteName                string `yaml:"site_name" default:"nico-local-dns-lab" helptext:"Exact NICo Site name that owns the VM-backed machines"`
	APIBaseURL              string `yaml:"api_base_url" helptext:"Optional NICo REST base URL; defaults to the private Visualizer REST forward"`
	APITokenURL             string `yaml:"api_token_url" helptext:"Optional Keycloak token URL; defaults to the private Visualizer Keycloak forward"`
	APITokenHost            string `yaml:"api_token_host" helptext:"HTTP Host for the forwarded Keycloak token request; must match REST externalBaseURL. Defaults to the normalized Visualizer Keycloak tunnel host and port when NICo UI development auth is enabled, otherwise keycloak.nico-rest:8082"`
	APIClientID             string `yaml:"api_client_id" helptext:"Optional provider-admin service-account client ID; defaults to NICo UI development auth"`
	APIClientSecret         string `yaml:"api_client_secret" envalias:"NICO_MACHINE_FLOW_CLIENT_SECRET" secret:"true" helptext:"Optional provider-admin service-account secret; defaults to NICo UI development auth"`
	APIOrganization         string `yaml:"api_organization" helptext:"NICo organization used in REST paths; defaults to the NICo UI organization"`
	APIInsecureSkipVerify   *bool  `yaml:"api_insecure_skip_verify" default:"false" helptext:"Allow an explicitly trusted lab endpoint with a self-signed TLS certificate"`
	DefaultBMCUsername      string `yaml:"default_bmc_username" default:"root" helptext:"Factory BMC username registered on the disposable NICo VM Expected Machines"`
	SiteRootPassword        string `yaml:"site_root_password" secret:"true" default:"nico-local-rotated" helptext:"Site-wide BMC rotation target for the disposable VM lab"`
	UEFIPassword            string `yaml:"uefi_password" secret:"true" default:"nico-local-uefi" helptext:"Non-empty host and DPU UEFI defaults required by Site Explorer in the disposable VM lab"`
	DefaultBMCPassword      string `yaml:"default_bmc_password" envalias:"NICO_VM_BMC_FACTORY_PASSWORD" secret:"true" default:"factory_password" helptext:"Factory BMC password registered on the disposable NICo VM Expected Machines"`
	DPUFactoryBMCPassword   string `yaml:"dpu_factory_bmc_password" envalias:"NICO_VM_DPU_FACTORY_BMC_PASSWORD" secret:"true" default:"0penBmc" helptext:"Factory root password reconciled through Forge for DPU BMCs entering the full Site Explorer lifecycle"`
	RegisterOnly            *bool  `yaml:"register_only" default:"false" helptext:"Stop after Expected Machine creation or reuse and direct Core linkage without DPU rearming, REST association, power, or validation"`
	PollIntervalSeconds     int    `yaml:"poll_interval_seconds" default:"5" helptext:"Seconds between task-owned NICo and VM observations"`
	DiscoveryTimeoutSeconds int    `yaml:"discovery_timeout_seconds" default:"900" helptext:"Maximum seconds to wait for BMC DHCP inventory and credential reconciliation, session initialization, Site registration, direct Core linkage, REST Expected Machine association, and host readiness"`
}

// ExpectedMachineResult records one exact Expected Machine and its ownership.
type ExpectedMachineResult struct {
	Number                 int    `yaml:"number" json:"number"`
	Name                   string `yaml:"name" json:"name"`
	ID                     string `yaml:"id" json:"id"`
	MachineID              string `yaml:"machine_id" json:"machine_id"`
	CoreMachineCandidateID string `yaml:"core_machine_candidate_id" json:"core_machine_candidate_id"`
	BMCMACAddress          string `yaml:"bmc_mac_address" json:"bmc_mac_address"`
	ChassisSerial          string `yaml:"chassis_serial" json:"chassis_serial"`
	DPUSerial              string `yaml:"dpu_serial" json:"dpu_serial"`
	Created                bool   `yaml:"created" json:"created"`
	// ReconciliationAction says whether the Expected Machine was created,
	// unchanged, patched, or recovered.
	ReconciliationAction string `yaml:"reconciliation_action" json:"reconciliation_action"`
}

// PowerResult records both the NICo and concrete VM sides of a power action.
type PowerResult struct {
	MachineNumber int    `yaml:"machine_number" json:"machine_number"`
	MachineID     string `yaml:"machine_id" json:"machine_id"`
	Action        string `yaml:"action" json:"action"`
	BeforeBootID  string `yaml:"before_boot_id" json:"before_boot_id"`
	AfterBootID   string `yaml:"after_boot_id" json:"after_boot_id"`
	TerminalState string `yaml:"terminal_state" json:"terminal_state"`
	Passed        bool   `yaml:"passed" json:"passed"`
}

// ValidationResult records one task-owned asynchronous Machine validation.
type ValidationResult struct {
	ValidationID  string `yaml:"validation_id" json:"validation_id"`
	MachineID     string `yaml:"machine_id" json:"machine_id"`
	TerminalState string `yaml:"terminal_state" json:"terminal_state"`
	Passed        bool   `yaml:"passed" json:"passed"`
}

// DPUAgentObservation records one enrolled DPU VM without exposing client internals.
type DPUAgentObservation struct {
	Number    int    `yaml:"number" json:"number"`
	Name      string `yaml:"name" json:"name"`
	MachineID string `yaml:"machine_id" json:"machine_id"`
	Ready     bool   `yaml:"ready" json:"ready"`
}

// OperationResult records one authenticated API or concrete VM assertion.
type OperationResult struct {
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

// Transition records one deduplicated state observed by task-owned polling.
type Transition struct {
	ResourceType string    `json:"resource_type" yaml:"resource_type"`
	ResourceID   string    `json:"resource_id" yaml:"resource_id"`
	State        string    `json:"state" yaml:"state"`
	Message      string    `json:"message,omitempty" yaml:"message,omitempty"`
	ObservedAt   time.Time `json:"observed_at" yaml:"observed_at"`
}

// Result contains secret-free evidence from the complete task-owned flow.
type Result struct {
	DPF              *DPFResult              `yaml:"dpf,omitempty"`
	Passed           bool                    `yaml:"passed" json:"passed"`
	SiteID           string                  `yaml:"site_id" json:"site_id"`
	SiteName         string                  `yaml:"site_name" json:"site_name"`
	WorkingDirectory string                  `yaml:"working_directory" json:"working_directory"`
	ExpectedMachines []ExpectedMachineResult `yaml:"expected_machines" json:"expected_machines"`
	DPUAgents        []DPUAgentObservation   `yaml:"dpu_agents" json:"dpu_agents"`
	Power            *PowerResult            `yaml:"power,omitempty" json:"power,omitempty"`
	Validation       *ValidationResult       `yaml:"validation,omitempty" json:"validation,omitempty"`
	Operations       []OperationResult       `yaml:"operations" json:"operations"`
	Transitions      []Transition            `yaml:"transitions" json:"transitions"`
}

// DPFConfig contains the task-owned DPF options.

// DPFResult records the provisioning observed after Expected Machine registration.
type DPFResult struct {
	ReadyDPUs int  `yaml:"ready_dpus" json:"ready_dpus"`
	Verified  bool `yaml:"verified" json:"verified"`
}
