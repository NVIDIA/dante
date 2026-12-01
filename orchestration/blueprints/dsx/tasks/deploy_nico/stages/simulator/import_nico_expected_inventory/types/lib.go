// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package import_nico_expected_inventory

type Config struct {
	ResourceKinds         []string `yaml:"resource_kinds" helptext:"Optional Expected resource kinds to import; empty imports all, expected-rack bootstraps a workshop before its device declaration lessons"`
	MachineBatchSize      int      `yaml:"machine_batch_size" default:"100" helptext:"Use the Expected Machine batch API for new machines, 1 to 100; zero uses individual writes"`
	Concurrency           int      `yaml:"concurrency" default:"8" helptext:"Concurrent independent REST reconciliations, 1 to 32; racks finish before devices"`
	RequestTimeoutSeconds int      `yaml:"request_timeout_seconds" default:"120" helptext:"Per-request deadline for synchronous NICo workflows"`
	Skip                  *bool    `yaml:"skip" default:"false" helptext:"Skip expected inventory import"`
	SourcePath            string   `yaml:"source_path" path:"true" helptext:"Local NICo checkout containing the deployed REST OpenAPI contract"`
	InventoryFile         string   `yaml:"inventory_file" path:"true" helptext:"JSON inventory manifest containing site-scoped ExpectedResourceSpec records"`
	SiteID                string   `yaml:"site_id" helptext:"Target site UUID; defaults to register-nico-simulator-site result"`
	ProtectedSiteIDs      []string `yaml:"protected_site_ids" helptext:"Site UUIDs that must never receive this inventory"`
	APIBaseURL            string   `yaml:"api_base_url" helptext:"NICo REST origin, without the API route"`
	APITokenURL           string   `yaml:"api_token_url" helptext:"OAuth2 token endpoint"`
	APIClientID           string   `yaml:"api_client_id" helptext:"Provider service-account client ID"`
	APIClientSecret       string   `yaml:"api_client_secret" secret:"true" helptext:"Provider service-account client secret"`
	Organization          string   `yaml:"organization" helptext:"NICo organization"`
	TimeoutSeconds        int      `yaml:"timeout_seconds" default:"900" helptext:"Overall import deadline"`
}
type Result struct {
	SiteID    string         `yaml:"site_id" json:"site_id"`
	Completed int            `yaml:"completed" json:"completed"`
	Total     int            `yaml:"total" json:"total"`
	Actions   map[string]int `yaml:"actions" json:"actions"`
	Planned   bool           `yaml:"planned" json:"planned"`
}
