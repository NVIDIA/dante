// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

import (
	charttypes "github.com/nvidia/dante/src/dante/pkg/chartcache/types"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
)

type SiteConfig struct {
	ProviderIPv4CIDR         string            `yaml:"provider_ipv4_cidr,omitempty" helptext:"Site-owned IPv4 address pool for workshop tenant allocations; empty disables provider IP block reconciliation"`
	RackGroupTopology        string            `yaml:"rack_group_topology" helptext:"Optional expected-rack-group topology for current Core APIs; derives NVIDIA member declarations from prepared inventory before rack import"`
	AutoRegisterExpectedRack *bool             `yaml:"auto_register_expected_rack,omitempty" default:"true" helptext:"Automatically declare the expected rack on an existing site; disable when learners will declare it through NICo REST"`
	RackGroupProtocol        string            `yaml:"rack_group_protocol" default:"NVLINK_V5" helptext:"Expected rack-group protocol; currently NVLINK_V5 for the NVIDIA GB200 simulator profile"`
	InventoryFile            string            `yaml:"inventory_file" helptext:"Prepared inventory for optional rack-group registration; defaults to set-equipment-inventory output"`
	VaultNamespace           string            `yaml:"vault_namespace" default:"vault" helptext:"NICo PKI Vault namespace"`
	VaultPod                 string            `yaml:"vault_pod" default:"vault-0" helptext:"NICo PKI Vault Pod"`
	VaultTokenNamespace      string            `yaml:"vault_token_namespace" default:"nico-system" helptext:"Namespace containing the operator Vault token Secret"`
	VaultTokenSecret         string            `yaml:"vault_token_secret" default:"nico-vault-token" helptext:"Operator Vault token Secret with token key"`
	VaultPKIMount            string            `yaml:"vault_pki_mount" default:"nicoca" helptext:"Vault PKI mount for temporary administrative certificates"`
	VaultRole                string            `yaml:"vault_role" default:"nico-cli-client" helptext:"Vault role authorized for the dedicated Core"`
	ChartRegistry            charttypes.Config `yaml:"chart_registry" helptext:"Published Helm chart cache for remote references; explicit local chart paths remain source overrides"`
	factorytypes.SiteRequest `yaml:",inline"`
	Skip                     *bool `yaml:"skip" default:"false" helptext:"Skip isolated simulator site preparation"`
}
