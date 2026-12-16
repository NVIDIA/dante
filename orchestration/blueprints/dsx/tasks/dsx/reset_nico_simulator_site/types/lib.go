// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

type Config struct {
	FleetName                string   `yaml:"fleet_name" helptext:"Optional connector fleet owner; requires all RMS and simulator cleanup identities"`
	RMSNamespace             string   `yaml:"rms_namespace" helptext:"Dedicated RMS namespace containing the fleet route ConfigMap"`
	SimulatorNamespace       string   `yaml:"simulator_namespace" helptext:"Dedicated StratumSIM namespace containing the fleet runtime Service"`
	SimulatorName            string   `yaml:"simulator_name" helptext:"Owned StratumSIM instance name"`
	CleanupWorkshopResources *bool    `yaml:"cleanup_workshop_resources" default:"false" helptext:"Delete owned lesson resources and wait for disappearance before retiring the site"`
	Skip                     *bool    `yaml:"skip" default:"false" helptext:"Skip simulator site reset"`
	Confirm                  *bool    `yaml:"confirm" default:"false" helptext:"Retire the exact owned simulator site and its dedicated Core/Flow database"`
	Name                     string   `yaml:"name" helptext:"Dedicated Core namespace and PrepareSite owner"`
	SiteID                   string   `yaml:"site_id" helptext:"Exact registered UUID being retired; empty resolves the current UUID from the owned Core namespace"`
	SiteName                 string   `yaml:"site_name" helptext:"Exact REST site name"`
	DeploymentID             string   `yaml:"deployment_id" helptext:"DANTE simulator deployment marker on the REST site"`
	ProtectedSiteIDs         []string `yaml:"protected_site_ids" helptext:"Site UUIDs which must never be reset"`
	ProtectedNamespaces      []string `yaml:"protected_namespaces" helptext:"Additional namespaces which must never be reset"`
	DatabaseNamespace        string   `yaml:"database_namespace" default:"postgres" helptext:"Namespace of the owned PostgreSQL cluster; shared databases are preserved"`
	SourcePath               string   `yaml:"source_path" path:"true" helptext:"NICo source checkout containing the deployed REST OpenAPI contract"`
	APIBaseURL               string   `yaml:"api_base_url" helptext:"NICo REST origin"`
	APITokenURL              string   `yaml:"api_token_url" helptext:"OAuth client credentials token endpoint"`
	APIClientID              string   `yaml:"api_client_id" helptext:"Provider service account client ID"`
	APIClientSecret          string   `yaml:"api_client_secret" secret:"true" helptext:"Provider service account secret"`
	Organization             string   `yaml:"organization" helptext:"NICo organization"`
	TimeoutSeconds           int      `yaml:"timeout_seconds" default:"900" helptext:"Bounded retirement and infrastructure removal deadline, 1 to 3600 seconds"`
}
type Result struct {
	SiteID  string `yaml:"site_id"`
	Planned bool   `yaml:"planned"`
	Retired bool   `yaml:"retired"`
}
