// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

import nico_factory "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"

type FleetConfig struct {
	nico_factory.Request `yaml:",inline"`
	NVOSUsername         string `yaml:"nvos_username,omitempty" helptext:"Factory NVOS username from the selected expected switch inventory"`
	NVOSPassword         string `yaml:"nvos_password,omitempty" secret:"true" helptext:"Factory NVOS password from the selected expected switch inventory"`
	Skip                 *bool  `yaml:"skip" default:"false" helptext:"Skip simulator fleet connection"`
	VaultNamespace       string `yaml:"vault_namespace" default:"vault" helptext:"NICo PKI Vault namespace"`
	VaultPod             string `yaml:"vault_pod" default:"vault-0" helptext:"NICo PKI Vault Pod"`
	VaultTokenNamespace  string `yaml:"vault_token_namespace" default:"nico-system" helptext:"Namespace containing the operator's Vault token Secret"`
	VaultTokenSecret     string `yaml:"vault_token_secret" default:"nico-vault-token" helptext:"Operator-managed Vault token Secret with token key"`
	VaultPKIMount        string `yaml:"vault_pki_mount" default:"nicoca" helptext:"Vault PKI mount for temporary administrative certificates"`
	VaultRole            string `yaml:"vault_role" default:"nico-cli-client" helptext:"Vault role authorized for the dedicated Core"`
}
