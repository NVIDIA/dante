// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deregister_nico_machines

type Config struct {
	Skip                    *bool    `yaml:"skip" default:"false" helptext:"If true, skip NICo Expected Machine deregistration"`
	ExpectedMachineIDs      []string `yaml:"expected_machine_ids" helptext:"Explicit Expected Machine IDs to delete in addition to task-created IDs from exercise-nico-machine-flow"`
	DeregisterAll           *bool    `yaml:"deregister_all" default:"false" helptext:"Delete every Expected Machine registered to the exact configured Site instead of only explicit or task-created IDs"`
	SourcePath              string   `yaml:"source_path" path:"true" helptext:"Unified NICo checkout used to validate the deployed OpenAPI contract"`
	SiteName                string   `yaml:"site_name" default:"nico-local-dns-lab" helptext:"Exact NICo Site whose Expected Machines may be enumerated when deregister_all is true"`
	APIBaseURL              string   `yaml:"api_base_url" helptext:"Optional NICo REST base URL; defaults to the private Visualizer REST forward"`
	APITokenURL             string   `yaml:"api_token_url" helptext:"Optional Keycloak token URL; defaults to the private Visualizer Keycloak forward"`
	APIClientID             string   `yaml:"api_client_id" helptext:"Optional provider-admin service-account client ID; defaults to NICo UI development auth"`
	APIClientSecret         string   `yaml:"api_client_secret" envalias:"NICO_MACHINE_FLOW_CLIENT_SECRET" secret:"true" helptext:"Optional provider-admin service-account secret; defaults to NICo UI development auth"`
	APIOrganization         string   `yaml:"api_organization" helptext:"NICo organization used in REST paths; defaults to the NICo UI organization"`
	APIInsecureSkipVerify   *bool    `yaml:"api_insecure_skip_verify" default:"false" helptext:"Allow an explicitly trusted lab endpoint with a self-signed TLS certificate"`
	PollIntervalSeconds     int      `yaml:"poll_interval_seconds" default:"5" helptext:"Seconds between task-owned Site visibility observations"`
	DiscoveryTimeoutSeconds int      `yaml:"discovery_timeout_seconds" default:"900" helptext:"Maximum seconds to wait for the exact Site when deregister_all is true"`
}

type OperationResult struct {
	Name         string `yaml:"name" json:"name"`
	Method       string `yaml:"method" json:"method"`
	Path         string `yaml:"path" json:"path"`
	StatusCode   int    `yaml:"status_code" json:"status_code"`
	ResourceType string `yaml:"resource_type,omitempty" json:"resource_type,omitempty"`
	ResourceID   string `yaml:"resource_id,omitempty" json:"resource_id,omitempty"`
	Passed       bool   `yaml:"passed" json:"passed"`
	Message      string `yaml:"message,omitempty" json:"message,omitempty"`
}

type Result struct {
	Passed                      bool              `yaml:"passed" json:"passed"`
	DeregisterAll               bool              `yaml:"deregister_all" json:"deregister_all"`
	SiteID                      string            `yaml:"site_id,omitempty" json:"site_id,omitempty"`
	SiteName                    string            `yaml:"site_name,omitempty" json:"site_name,omitempty"`
	CandidateExpectedMachineIDs []string          `yaml:"candidate_expected_machine_ids" json:"candidate_expected_machine_ids"`
	RemovedExpectedMachineIDs   []string          `yaml:"removed_expected_machine_ids" json:"removed_expected_machine_ids"`
	Operations                  []OperationResult `yaml:"operations" json:"operations"`
}
