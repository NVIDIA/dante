// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

type InventoryRequest struct {
	Workspace       string   `yaml:"-"`
	DatasetFile     string   `yaml:"dataset_file" path:"true" helptext:"Operator-supplied Stratum equipment YAML inside the workspace"`
	OutputDataset   string   `yaml:"output_dataset" default:"factory-equipment.yaml" helptext:"Prepared workspace equipment file"`
	OutputInventory string   `yaml:"output_inventory" default:"factory-expected.json" helptext:"Prepared private expected-inventory file"`
	Racks           []string `yaml:"racks" helptext:"Rack labels to enroll; defaults to all racks"`
	BMCNetwork      string   `yaml:"bmc_network" default:"198.18.0.0/20" helptext:"Dedicated simulated BMC IPv4 prefix"`
	HostNetwork     string   `yaml:"host_network" default:"198.19.0.0/20" helptext:"Dedicated simulated Scout source prefix"`
	BMCUsername     string   `yaml:"bmc_username" helptext:"Factory username supported by the selected Stratum image"`
	BMCPassword     string   `yaml:"bmc_password" secret:"true" helptext:"Factory password supported by the selected Stratum image"`
	NVOSUsername    string   `yaml:"nvos_username" helptext:"Switch OS factory username"`
	NVOSPassword    string   `yaml:"nvos_password" secret:"true" helptext:"Switch OS factory password"`
}
type InventoryResult struct {
	DatasetFile   string `yaml:"dataset_file"`
	InventoryFile string `yaml:"inventory_file"`
	Records       int    `yaml:"records"`
	Planned       bool   `yaml:"planned"`
}
