// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

type Config struct {
	Skip                      *bool  `yaml:"skip" default:"false" helptext:"If true, skip populating mock AI factory data"`
	Confirm                   *bool  `yaml:"confirm" default:"false" helptext:"Required acknowledgement that the target is an isolated demo environment and may be modified"`
	RequireAllDatabases       *bool  `yaml:"require_all_databases" default:"true" helptext:"Fail when any expected NICo domain database is absent instead of reporting it as skipped"`
	Scenario                  string `yaml:"scenario" default:"large-ai-factory" helptext:"Single-segment identifier used to label the deterministic mock dataset"`
	Organization              string `yaml:"organization" default:"test-org" helptext:"NICo organization that owns and can list the REST fixtures"`
	Seed                      int    `yaml:"seed" default:"20260812" helptext:"Stable integer seed used to derive deterministic UUIDs"`
	Sites                     int    `yaml:"sites" default:"2" helptext:"Number of geographically distinct NICo sites"`
	Tenants                   int    `yaml:"tenants" default:"12" helptext:"Number of tenant organizations"`
	RacksPerSite              int    `yaml:"racks_per_site" default:"8" helptext:"Number of GB200-class racks per site"`
	ComputeTraysPerRack       int    `yaml:"compute_trays_per_rack" default:"18" helptext:"Number of compute trays represented in each rack"`
	SwitchesPerRack           int    `yaml:"switches_per_rack" default:"2" helptext:"Number of NVSwitch trays represented in each rack"`
	PowerShelvesPerRack       int    `yaml:"power_shelves_per_rack" default:"4" helptext:"Number of power shelves represented in each rack"`
	VPCsPerTenantPerSite      int    `yaml:"vpcs_per_tenant_per_site" default:"2" helptext:"Number of VPCs created for every tenant and site pair"`
	SubnetsPerVPC             int    `yaml:"subnets_per_vpc" default:"4" helptext:"Number of IPv4 subnets created in every VPC"`
	MachineUtilizationPercent int    `yaml:"machine_utilization_percent" default:"70" helptext:"Percentage of mock machines with a corresponding ready instance"`
	HistoricalTasks           int    `yaml:"historical_tasks" default:"250" helptext:"Number of terminal Flow task records distributed across racks"`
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
	Sites        int              `yaml:"sites"`
	Tenants      int              `yaml:"tenants"`
	Racks        int              `yaml:"racks"`
	Machines     int              `yaml:"machines"`
	Instances    int              `yaml:"instances"`
	VPCs         int              `yaml:"vpcs"`
	Subnets      int              `yaml:"subnets"`
	Allocations  int              `yaml:"allocations"`
	Tasks        int              `yaml:"tasks"`
}
