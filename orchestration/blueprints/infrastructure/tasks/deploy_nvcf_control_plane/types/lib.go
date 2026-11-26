// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nvcf_control_plane

// Config contains configuration for deploying NVCF Control Plane components
type Config struct {
	WorkingDir   string         `yaml:"working_dir" default:"nvcf-control-plane-workspace" path:"true" helptext:"Working directory where helm charts and values will be stored"`
	Environment  string         `yaml:"environment" default:"" helptext:"Deployment environment (aws, microk8s, local) - enables environment-specific chart patches"`
	StorageClass string         `yaml:"storage_class" default:"" helptext:"Kubernetes StorageClass for persistent volumes (empty string uses cluster default)"`
	Registry     RegistryConfig `yaml:"registry" helptext:"Global registry configuration for all charts"`
	Secrets      SecretsConfig  `yaml:"secrets" helptext:"Global secrets configuration for image pull secrets"`
	Charts       ChartsConfig   `yaml:"charts" helptext:"Configuration for each Helm chart to deploy"`
	Skip         bool           `yaml:"skip" default:"false" helptext:"Skip this task entirely"`
}

// RegistryConfig contains global registry settings
type RegistryConfig struct {
	Host       string `yaml:"host" default:"nvcr.io" helptext:"Container registry hostname"`
	Repository string `yaml:"repository" default:"" helptext:"Base repository path"`
}

// SecretsConfig contains configuration for creating image pull secrets
type SecretsConfig struct {
	Create   bool   `yaml:"create" default:"true" helptext:"Whether to create the image pull secret"`
	Name     string `yaml:"name" default:"ngc-registry" helptext:"Name of the image pull secret"`
	Username string `yaml:"username" default:"$oauthtoken" helptext:"Registry username"`
	Password string `yaml:"password" helptext:"Registry password/token"`
}

// ChartsConfig contains configuration for all deployable charts
type ChartsConfig struct {
	Cassandra             CassandraChartConfig             `yaml:"cassandra" helptext:"Cassandra database chart configuration"`
	Openbao               OpenbaoChartConfig               `yaml:"openbao" helptext:"OpenBao secrets management chart configuration"`
	Nats                  NatsChartConfig                  `yaml:"nats" helptext:"NATS messaging chart configuration"`
	APIKeys               APIKeysChartConfig               `yaml:"apikeys" helptext:"API Keys service chart configuration"`
	API                   APIChartConfig                   `yaml:"api" helptext:"NVCF API service chart configuration"`
	Invocation            InvocationChartConfig            `yaml:"invocation" helptext:"Invocation service chart configuration"`
	GRPCProxy             GRPCProxyChartConfig             `yaml:"grpcproxy" helptext:"gRPC Proxy service chart configuration"`
	ESS                   ESSChartConfig                   `yaml:"ess" helptext:"ESS API service chart configuration"`
	Notary                NotaryChartConfig                `yaml:"notary" helptext:"Notary service chart configuration"`
	SIS                   SISChartConfig                   `yaml:"sis" helptext:"SIS service chart configuration"`
	AdminTokenIssuerProxy AdminTokenIssuerProxyChartConfig `yaml:"admin_token_issuer_proxy" helptext:"Admin Token Issuer Proxy service chart configuration"`
}

// ChartConfig contains configuration for a single Helm chart
type ChartConfig struct {
	Disabled        bool              `yaml:"disabled" default:"false" helptext:"Whether to deploy this chart"`
	Version         string            `yaml:"version" helptext:"Helm chart version to deploy"`
	Namespace       string            `yaml:"namespace" helptext:"Kubernetes namespace for deployment"`
	NodeSelector    map[string]string `yaml:"node_selector" helptext:"Node selector labels for pod scheduling"`
	ValuesOverrides map[string]any    `yaml:"values" helptext:"Additional Helm values to override"`
}

// CassandraChartConfig extends ChartConfig with Cassandra-specific configuration
type CassandraChartConfig struct {
	ChartConfig ChartConfig `yaml:"chart_config" helptext:"Base chart configuration"`
}

// OpenbaoChartConfig extends ChartConfig with OpenBao-specific configuration
type OpenbaoChartConfig struct {
	ChartConfig            ChartConfig            `yaml:"chart_config" helptext:"Base chart configuration"`
	SidecarImagePullSecret SidecarImagePullSecret `yaml:"sidecar_image_pull_secret" helptext:"Credentials for NVCF API sidecar image pulls (stored in OpenBao)"`
}

// NatsChartConfig extends ChartConfig with NATS-specific configuration
type NatsChartConfig struct {
	ChartConfig ChartConfig `yaml:"chart_config" helptext:"Base chart configuration"`
}

// APIKeysChartConfig extends ChartConfig with API Keys-specific configuration
type APIKeysChartConfig struct {
	ChartConfig ChartConfig `yaml:"chart_config" helptext:"Base chart configuration"`
}

// InvocationChartConfig extends ChartConfig with Invocation service-specific configuration
type InvocationChartConfig struct {
	ChartConfig ChartConfig `yaml:"chart_config" helptext:"Base chart configuration"`
}

// GRPCProxyChartConfig extends ChartConfig with gRPC Proxy-specific configuration
type GRPCProxyChartConfig struct {
	ChartConfig ChartConfig `yaml:"chart_config" helptext:"Base chart configuration"`
}

// ESSChartConfig extends ChartConfig with ESS API-specific configuration
type ESSChartConfig struct {
	ChartConfig ChartConfig `yaml:"chart_config" helptext:"Base chart configuration"`
}

// NotaryChartConfig extends ChartConfig with Notary service-specific configuration
type NotaryChartConfig struct {
	ChartConfig ChartConfig `yaml:"chart_config" helptext:"Base chart configuration"`
}

// SISChartConfig extends ChartConfig with SIS-specific configuration
type SISChartConfig struct {
	ChartConfig ChartConfig `yaml:"chart_config" helptext:"Base chart configuration"`
}

// AdminTokenIssuerProxyChartConfig extends ChartConfig with Admin Token Issuer Proxy-specific configuration
type AdminTokenIssuerProxyChartConfig struct {
	ChartConfig ChartConfig `yaml:"chart_config" helptext:"Base chart configuration"`
}

// SidecarImagePullSecret contains credentials for sidecar image pulls
type SidecarImagePullSecret struct {
	Username string `yaml:"username" default:"$oauthtoken" helptext:"Registry username for sidecar images"`
	Password string `yaml:"password" helptext:"Registry password/token for sidecar images (will be base64 encoded)"`
}

// AccountBootstrapLimits contains resource limits for the NVCF account
type AccountBootstrapLimits struct {
	MaxFunctions     int `yaml:"max_functions" default:"50" helptext:"Maximum number of functions allowed"`
	MaxTasks         int `yaml:"max_tasks" default:"50" helptext:"Maximum number of tasks allowed"`
	MaxTelemetries   int `yaml:"max_telemetries" default:"10" helptext:"Maximum number of telemetries allowed"`
	MaxRegistryCreds int `yaml:"max_registry_creds" default:"10" helptext:"Maximum number of registry credentials allowed"`
}

// AccountBootstrapEnv contains environment variables for account bootstrap
type AccountBootstrapEnv struct {
	NatsRegionPlacementTag string `yaml:"nats_region_placement_tag" default:"dc" helptext:"NATS region placement tag"`
	SidecarsHostname       string `yaml:"sidecars_hostname" default:"nvcr.io" helptext:"Hostname for sidecar images"`
	SidecarsRepository     string `yaml:"sidecars_repository" default:"" helptext:"Repository path for sidecar images"`
}

// APIChartConfig extends ChartConfig with additional asset secret configuration
type APIChartConfig struct {
	ChartConfig            ChartConfig            `yaml:"chart_config" helptext:"Base chart configuration"`
	InitialAssetSecrets    InitialAssetSecrets    `yaml:"initial_asset_secrets" helptext:"Asset registry credentials for bootstrapping the NVCF account"`
	AccountBootstrapLimits AccountBootstrapLimits `yaml:"account_bootstrap_limits" helptext:"Resource limits for the bootstrapped NVCF account"`
	AccountBootstrapEnv    AccountBootstrapEnv    `yaml:"account_bootstrap_env" helptext:"Environment variables for account bootstrap configuration"`
}

// InitialAssetSecrets contains registry credentials organized by asset type
type InitialAssetSecrets struct {
	Helm      AssetSecret `yaml:"helm" helptext:"Credentials for Helm chart registry access"`
	Container AssetSecret `yaml:"container" helptext:"Credentials for container image registry access"`
	Models    AssetSecret `yaml:"models" helptext:"Credentials for model/resource registry access"`
}

// AssetSecret contains configuration for a single asset registry credential
type AssetSecret struct {
	Hostname    string   `yaml:"hostname" helptext:"Registry hostname (e.g., nvcr.io, api.ngc.nvidia.com, helm.ngc.nvidia.com)"`
	Name        string   `yaml:"name" helptext:"Secret name for this credential"`
	Username    string   `yaml:"username" default:"$oauthtoken" helptext:"Registry username"`
	Password    string   `yaml:"password" helptext:"Registry password/token (will be base64 encoded by task)"`
	Description string   `yaml:"description" helptext:"Description for this registry credential"`
	Tags        []string `yaml:"tags" helptext:"Tags for this registry credential"`
}

// Result contains any outputs from the deploy_nvcf_control_plane task
type Result struct {
	// Tokens are now generated by the get-nvcf-api-key task
}
