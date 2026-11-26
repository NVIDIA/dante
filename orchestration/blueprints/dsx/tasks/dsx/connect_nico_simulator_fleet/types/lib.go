// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package connect_nico_simulator_fleet

import nico_factory "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"

type Config struct {
	nico_factory.Request `yaml:",inline"`
	Skip                 *bool  `yaml:"skip" default:"false" helptext:"Skip simulator fleet connection"`
	VaultNamespace       string `yaml:"vault_namespace" default:"vault" helptext:"NICo PKI Vault namespace"`
	VaultPod             string `yaml:"vault_pod" default:"vault-0" helptext:"NICo PKI Vault Pod"`
	VaultTokenNamespace  string `yaml:"vault_token_namespace" default:"nico-system" helptext:"Namespace containing the operator's Vault token Secret"`
	VaultTokenSecret     string `yaml:"vault_token_secret" default:"nico-vault-token" helptext:"Operator-managed Vault token Secret with token key"`
	VaultPKIMount        string `yaml:"vault_pki_mount" default:"nicoca" helptext:"Vault PKI mount for temporary administrative certificates"`
	VaultRole            string `yaml:"vault_role" default:"nico-cli-client" helptext:"Vault role authorized for the dedicated Core"`
}
type Result = nico_factory.Result
