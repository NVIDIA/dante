// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package enable_vault_agent_injector

// Config controls enabling the Vault Agent Injector on the cluster's
// existing vault Helm release.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip enable-vault-agent-injector"`
}

// Result records that the Vault Agent Injector was enabled.
type Result struct {
	Done bool `yaml:"done"`
}
