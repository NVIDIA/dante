// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package register_nico_simulator_site

type Config struct {
	EnableFlowCapability *bool    `yaml:"enable_flow_capability" default:"false" helptext:"Explicitly enable Flow on older REST contracts that allow provider capability updates"`
	Skip                 *bool    `yaml:"skip" default:"false" helptext:"Skip simulator site registration"`
	SourcePath           string   `yaml:"source_path" path:"true" helptext:"Local NICo source checkout containing the deployed REST OpenAPI contract"`
	SiteName             string   `yaml:"site_name" helptext:"Exact name of the separate simulator site"`
	DeploymentID         string   `yaml:"deployment_id" helptext:"Stable deployment ownership identifier retained across reruns"`
	ProtectedSiteIDs     []string `yaml:"protected_site_ids" helptext:"Existing site UUIDs that this workflow must never adopt"`
	APIBaseURL           string   `yaml:"api_base_url" helptext:"NICo REST origin, without the API route"`
	APITokenURL          string   `yaml:"api_token_url" helptext:"OAuth2 client-credentials token endpoint"`
	APIClientID          string   `yaml:"api_client_id" helptext:"Provider service-account client ID"`
	APIClientSecret      string   `yaml:"api_client_secret" secret:"true" helptext:"Provider service-account client secret"`
	Organization         string   `yaml:"organization" helptext:"NICo organization"`
	TimeoutSeconds       int      `yaml:"timeout_seconds" default:"120" helptext:"Overall registration deadline"`
}

type Result struct {
	SiteID       string `yaml:"site_id" json:"site_id"`
	SiteName     string `yaml:"site_name" json:"site_name"`
	Status       string `yaml:"status" json:"status"`
	DeploymentID string `yaml:"deployment_id" json:"deployment_id"`
	Planned      bool   `yaml:"planned" json:"planned"`
}
