// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_launch_layer_csc

// Config controls the CSC-tier csc Helm release.
type Config struct {
	Skip                 *bool  `yaml:"skip" default:"false" helptext:"If true, skip deploy-launch-layer-csc"`
	KeycloakSecretsDir   string `yaml:"keycloak_secrets_dir" helptext:"Overrides the directory read for launchlayer.secret (used by the apply-csc-resources preflight this task retries); defaults to the configure-event-bus-keycloak-realm result's SecretsDir"`
	NGCLaunchlayerAPIKey string `yaml:"ngc_launchlayer_api_key" envconfig:"ngc_launchlayer_api_key" envalias:"NGC_LAUNCHLAYER_API_KEY" helptext:"NGC API key for the fcypcg1knhby/vmaas-dev org (used by the apply-csc-resources preflight this task retries); leave empty if already seeded" secret:"true"`
}

// Result records that the CSC-tier launch-layer release was deployed.
type Result struct {
	Done bool `yaml:"done"`
}
