// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_vmaas_tenant_resources

// Config controls apply-vmaas-tenant-resources.
type Config struct {
	Skip                 *bool  `yaml:"skip" default:"false" helptext:"If true, skip apply-vmaas-tenant-resources"`
	TenantNamespace      string `yaml:"tenant_namespace" default:"dsx-ll-tenant-0" helptext:"Host-side namespace that holds the tenant control plane (dsx-sbom secondaryClusters[].tcpNamespace)"`
	PullSecretName       string `yaml:"pull_secret_name" default:"ngc-launchlayer-vmaas-dev-registry-creds" helptext:"NGC dockerconfigjson Secret name created in the tenant namespace"`
	NGCLaunchlayerAPIKey string `yaml:"ngc_launchlayer_api_key" envconfig:"ngc_launchlayer_api_key" envalias:"NGC_LAUNCHLAYER_API_KEY" helptext:"NGC API key for the fcypcg1knhby/vmaas-dev org; leave empty if the pull secret already exists (e.g. materialized from Vault)" secret:"true"`
}

// Result records what apply-vmaas-tenant-resources produced.
type Result struct {
	Done            bool   `yaml:"done"`
	TenantNamespace string `yaml:"tenant_namespace"`
	PullSecretName  string `yaml:"pull_secret_name"`
}
