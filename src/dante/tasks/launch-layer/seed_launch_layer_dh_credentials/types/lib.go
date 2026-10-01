// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package seed_launch_layer_dh_credentials

import charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"

// Config controls seeding launchlayer-dh's credentials.
type Config struct {
	ChartRegistry        charttypes.Config `yaml:"chart_registry" helptext:"Helm chart cache repository, enable flag, version and per-chart overrides; inherits global.chart_registry"`
	LocalImages          *bool             `yaml:"local_images" default:"false" helptext:"Use locally built images without requiring NGC registry credentials"`
	NicoSourcePath       string            `yaml:"nico_source_path" helptext:"NICo lab checkout on the target host used to configure the REST chart"`
	Skip                 *bool             `yaml:"skip" default:"false" helptext:"If true, skip seed-launch-layer-dh-credentials"`
	NGCLaunchlayerAPIKey string            `yaml:"ngc_launchlayer_api_key" envconfig:"ngc_launchlayer_api_key" envalias:"NGC_LAUNCHLAYER_API_KEY" helptext:"NGC API key for the fcypcg1knhby/vmaas-dev org (separate from ngc.api_key)" secret:"true"`
	KeycloakSecretsDir   string            `yaml:"keycloak_secrets_dir" helptext:"Overrides the directory read for launchlayer.secret; defaults to the configure-event-bus-keycloak-realm result's SecretsDir"`
	SSHSecretsDir        string            `yaml:"ssh_secrets_dir" helptext:"Overrides where the baremetalnode SSH keypair is generated/read on the target host"`
}

// Result records that the launchlayer-dh credentials were seeded.
type Result struct {
	Done bool `yaml:"done"`
}
