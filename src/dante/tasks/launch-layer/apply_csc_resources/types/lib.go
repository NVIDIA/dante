// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_csc_resources

import nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"

// Config controls applying launchlayer-csc's prerequisite resources.
type Config struct {
	HelperPod            nicotypes.HelperPodImage `yaml:"helper_pod" helptext:"Image and existing namespace-local pull secret for this task’s temporary setup or validation Pods"`
	Skip                 *bool                    `yaml:"skip" default:"false" helptext:"If true, skip apply-csc-resources"`
	KeycloakSecretsDir   string                   `yaml:"keycloak_secrets_dir" helptext:"Overrides the directory read for launchlayer.secret; defaults to the configure-event-bus-keycloak-realm result's SecretsDir"`
	NGCLaunchlayerAPIKey string                   `yaml:"ngc_launchlayer_api_key" envconfig:"ngc_launchlayer_api_key" envalias:"NGC_LAUNCHLAYER_API_KEY" helptext:"NGC API key for the fcypcg1knhby/vmaas-dev org (separate from ngc.api_key); leave empty if kv/ngc/dsx/api-key/launchlayer-vmaas-dev is already seeded" secret:"true"`
}

// Result records that the launchlayer-csc resources were applied.
type Result struct {
	Done bool `yaml:"done"`
}
