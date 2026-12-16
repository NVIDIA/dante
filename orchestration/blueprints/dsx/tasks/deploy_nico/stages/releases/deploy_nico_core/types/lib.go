// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_core

import (
	devlab "github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
	shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release/types"
)

type DevlabCredentials struct {
	Enabled             *bool  `yaml:"enabled,omitempty" default:"false" helptext:"Prepare NVL72 DevLab credentials before launching NICo Core"`
	VaultNamespace      string `yaml:"vault_namespace" helptext:"Namespace of the DevLab Vault Pod"`
	VaultPod            string `yaml:"vault_pod" helptext:"DevLab Vault Pod name"`
	VaultTokenNamespace string `yaml:"vault_token_namespace" helptext:"Namespace of the operator Vault token Secret"`
	VaultTokenSecret    string `yaml:"vault_token_secret" helptext:"Operator Vault token Secret name"`
	InitialUEFISecret   string `yaml:"initial_uefi_secret,omitempty" helptext:"Optional Secret containing the configured initial UEFI password"`
	UEFISecretNamespace string `yaml:"uefi_secret_namespace,omitempty" helptext:"Namespace of the initial UEFI Secret"`
}

type Config struct {
	DevlabDPFAccess     *devlab.DPFAccess `yaml:"devlab_dpf_access,omitempty" helptext:"Prepare DevLab tenant API and private OCI chart access before NICo Core installs DPF resources"`
	DevlabCredentials   DevlabCredentials `yaml:"devlab_credentials,omitempty" helptext:"NVL72 DevLab site credential initialization"`
	shared.Config       `yaml:",inline"`
	PostgreSQLNamespace string `yaml:"postgresql_namespace" default:"postgres" helptext:"Namespace of the Core PostgreSQL cluster"`
	PostgreSQLCluster   string `yaml:"postgresql_cluster" helptext:"PostgreSQL cluster to check; required for a separate Core namespace"`
	PostgreSQLDatabase  string `yaml:"postgresql_database" helptext:"Core database to check; required for a separate Core namespace"`
}
type Result = shared.Result
