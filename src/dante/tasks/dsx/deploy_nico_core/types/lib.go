// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_core

import shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release/types"

type Config struct {
	shared.Config       `yaml:",inline"`
	PostgreSQLNamespace string `yaml:"postgresql_namespace" default:"postgres" helptext:"Namespace of the Core PostgreSQL cluster"`
	PostgreSQLCluster   string `yaml:"postgresql_cluster" helptext:"PostgreSQL cluster to check; required for a separate Core namespace"`
	PostgreSQLDatabase  string `yaml:"postgresql_database" helptext:"Core database to check; required for a separate Core namespace"`
}
type Result = shared.Result
