// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

type Config struct {
	Skip                      *bool  `yaml:"skip" default:"false" helptext:"If true, skip removing mock AI factory data"`
	Confirm                   *bool  `yaml:"confirm" default:"false" helptext:"Required acknowledgement that the deterministic mock dataset may be removed"`
	RequireAllDatabases       *bool  `yaml:"require_all_databases" default:"false" helptext:"Fail when any expected NICo domain database is absent instead of reporting it as skipped"`
	Scenario                  string `yaml:"scenario" default:"large-ai-factory" helptext:"Single-segment identifier identifying the deterministic mock dataset"`
	Organization              string `yaml:"organization" default:"test-org" helptext:"NICo organization used when the mock dataset was generated"`
	Seed                      int    `yaml:"seed" default:"20260812" helptext:"Stable integer seed used to derive deterministic UUIDs"`
	Sites                     int    `yaml:"sites" default:"2" helptext:"Number of sites used when the mock dataset was generated"`
	Tenants                   int    `yaml:"tenants" default:"12" helptext:"Number of tenants used when the mock dataset was generated"`
	RacksPerSite              int    `yaml:"racks_per_site" default:"8" helptext:"Number of racks per site used when the mock dataset was generated"`
	ComputeTraysPerRack       int    `yaml:"compute_trays_per_rack" default:"18" helptext:"Number of compute trays per rack used when the mock dataset was generated"`
	SwitchesPerRack           int    `yaml:"switches_per_rack" default:"2" helptext:"Number of switches per rack used when the mock dataset was generated"`
	PowerShelvesPerRack       int    `yaml:"power_shelves_per_rack" default:"4" helptext:"Number of power shelves per rack used when the mock dataset was generated"`
	VPCsPerTenantPerSite      int    `yaml:"vpcs_per_tenant_per_site" default:"2" helptext:"Number of VPCs per tenant and site used when the mock dataset was generated"`
	SubnetsPerVPC             int    `yaml:"subnets_per_vpc" default:"4" helptext:"Number of subnets per VPC used when the mock dataset was generated"`
	MachineUtilizationPercent int    `yaml:"machine_utilization_percent" default:"70" helptext:"Machine utilization percentage used when the mock dataset was generated"`
	HistoricalTasks           int    `yaml:"historical_tasks" default:"250" helptext:"Number of historical tasks used when the mock dataset was generated"`
}

type DatabaseResult struct {
	Name    string `yaml:"name"`
	Status  string `yaml:"status"`
	Rows    int    `yaml:"rows"`
	Message string `yaml:"message,omitempty"`
}

type Result struct {
	Scenario     string           `yaml:"scenario"`
	Organization string           `yaml:"organization"`
	Seed         int              `yaml:"seed"`
	Databases    []DatabaseResult `yaml:"databases"`
}
