// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_rest

import shared "github.com/nvidia/dante/src/dante/tasks/dsx/nico_types"

// Config installs the REST platform dependencies and REST umbrella release.
type Config struct {
	shared.Config         `yaml:",inline"`
	BootstrapDependencies *bool `yaml:"bootstrap_dependencies" default:"true" helptext:"Install the REST CA, issuer, reference PostgreSQL, optional Keycloak, and Temporal before the REST chart"`
	KeycloakEnabled       *bool `yaml:"keycloak_enabled" default:"true" helptext:"Deploy the bundled reference Keycloak identity provider during REST bootstrap"`
	DirectPodEndpoints    *bool `yaml:"direct_pod_endpoints" default:"false" helptext:"Resolve PostgreSQL and Temporal pod IPs for single-node labs whose Kubernetes Service dataplane cannot carry application traffic"`
}

type Result = shared.Result
