// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

import inventory "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/types"

type InventoryRequest struct {
	Authored                  *bool  `yaml:"authored" default:"false" helptext:"Keep the equipment file identities and addresses and derive expected inventory from them"`
	AdminNetwork              string `yaml:"admin_network" default:"10.224.0.0/20" helptext:"Admin source prefix for host PF links backed by attached DPUs"`
	DPUOSNetwork              string `yaml:"dpu_os_network" default:"198.20.0.0/20" helptext:"Underlay source prefix for the DPU OS, distinct from host PF Admin and BMC prefixes"`
	RESTInterfaceDeclarations *bool  `yaml:"rest_interface_declarations" default:"false" helptext:"Include interfaces in REST Expected Machine payloads only when the deployed REST contract supports them; the connector always verifies native Core declarations"`
	RackProfileID             string `yaml:"rack_profile_id" default:"VRNVL72_DS9" helptext:"NICo rack profile ID; must match the dedicated site's rack_profile_id"`

	Workspace       string   `yaml:"-"`
	DatasetFile     string   `yaml:"dataset_file" path:"true" helptext:"Operator-supplied Stratum equipment YAML inside the workspace"`
	OutputDataset   string   `yaml:"output_dataset" default:"factory-equipment.yaml" helptext:"Prepared workspace equipment file"`
	OutputInventory string   `yaml:"output_inventory" default:"factory-expected.json" helptext:"Prepared private expected-inventory file"`
	Racks           []string `yaml:"racks" helptext:"Rack labels to enroll; defaults to all racks"`
	BMCNetwork      string   `yaml:"bmc_network" default:"198.18.0.0/20" helptext:"Dedicated simulated BMC IPv4 prefix"`
	HostNetwork     string   `yaml:"host_network" default:"198.19.0.0/20" helptext:"HostInband source prefix for standalone host NICs"`
	BMCUsername     string   `yaml:"bmc_username" helptext:"Factory username supported by the selected Stratum image"`
	BMCPassword     string   `yaml:"bmc_password" secret:"true" helptext:"Factory password supported by the selected Stratum image"`
	NVOSUsername    string   `yaml:"nvos_username" helptext:"Switch OS factory username"`
	NVOSPassword    string   `yaml:"nvos_password" secret:"true" helptext:"Switch OS factory password"`
}
type PlannedRackMember struct {
	Kind    string         `json:"kind"`
	RackID  string         `json:"rack_id,omitempty"`
	Desired map[string]any `json:"desired"`
}

type InventoryResult struct {
	PlannedRecords []PlannedRackMember `yaml:"planned_records,omitempty" json:"planned_records,omitempty"`
	Equipment      *inventory.Result   `yaml:"equipment,omitempty" json:"equipment,omitempty"`
	DatasetFile    string              `yaml:"dataset_file"`
	InventoryFile  string              `yaml:"inventory_file"`
	Records        int                 `yaml:"records"`
	Planned        bool                `yaml:"planned"`
}
