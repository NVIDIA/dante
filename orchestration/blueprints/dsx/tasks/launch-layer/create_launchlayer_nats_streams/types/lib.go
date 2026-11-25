// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_launchlayer_nats_streams

import nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"

// Config controls creating the CSC-side NATS streams shardAllocation and vpcShard depend on.
type Config struct {
	HelperPod          nicotypes.HelperPodImage `yaml:"helper_pod" helptext:"Image and existing namespace-local pull secret for this task’s temporary setup or validation Pods"`
	Skip               *bool                    `yaml:"skip" default:"false" helptext:"If true, skip create-launchlayer-nats-streams"`
	KeycloakSecretsDir string                   `yaml:"keycloak_secrets_dir" helptext:"Overrides the directory read for launchlayer.secret; defaults to the configure-event-bus-keycloak-realm result's SecretsDir"`
}

// Result records that the NATS streams were created.
type Result struct {
	Done bool `yaml:"done"`
}
