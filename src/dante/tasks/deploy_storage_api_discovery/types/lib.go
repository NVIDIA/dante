// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_storage_api_discovery

type Result struct{}

// Config defines configuration for deploying the Storage API Discovery Service helm chart
// into an existing Kubernetes cluster (BYOC EKS).
type Config struct {
	Name      string         `yaml:"name" default:"storage-api-discovery-service" helptext:"Name of the Helm release"`
	Namespace string         `yaml:"namespace" default:"storage-api" helptext:"Namespace to deploy into"`
	Chart     string         `yaml:"chart" default:"" helptext:"Full user-supplied chart reference"`
	Repo      string         `yaml:"repo" default:"" helptext:"Helm repository URL"`
	Version   string         `yaml:"version" helptext:"Chart version to pin (empty = latest)"`
	WorkDir   string         `yaml:"work_dir" default:"storage-api-discovery-workspace" path:"true" helptext:"Scratch directory where helm charts and values will be stored"`
	Values    map[string]any `yaml:"values" default:"" helptext:"Values to pass to helm as --set/--set-json (merged with generated defaults)"`

	RegistrySecret RegistrySecretConfig `yaml:"registry_secret" helptext:"Create a docker-registry secret for nvcr.io and pass it to Helm"`

	// NGC token for Helm repository authentication (optional - defaults to global NGC.APIKey)
	NGCRepoToken string `yaml:"ngc_repo_token" default:"" helptext:"NGC API token for authenticating with Helm repository. If empty, uses global NGC.APIKey"`

	// Notification services configuration
	Notifications NotificationsDiscoveryConfig `yaml:"notifications" helptext:"Configuration for notification services discovery entries"`

	Skip bool `yaml:"skip" default:"false" helptext:"If true, skip installing the chart"`
}

// NotificationsDiscoveryConfig configures notification service entries in discovery
type NotificationsDiscoveryConfig struct {
	Enabled *bool `yaml:"enabled" default:"false" helptext:"Include notification services in discovery (auto-enabled if deploy-notifications ran)"`

	AggregationService NotificationServiceEntry `yaml:"aggregation_service" helptext:"Notification Aggregation Service discovery entry"`
	ConsumerService    NotificationServiceEntry `yaml:"consumer_service" helptext:"Notification Consumer Service discovery entry"`
}

// NotificationServiceEntry defines a notification service's discovery entry
type NotificationServiceEntry struct {
	ID       string `yaml:"id" helptext:"Service ID for discovery"`
	Name     string `yaml:"name" helptext:"Human-readable service name"`
	Type     string `yaml:"type" helptext:"Service type"`
	GRPCHost string `yaml:"grpc_host" helptext:"gRPC host (auto-populated from deploy-notifications)"`
	GRPCPort int    `yaml:"grpc_port" helptext:"gRPC port (auto-populated from deploy-notifications)"`
	RESTHost string `yaml:"rest_host" helptext:"REST host (auto-populated from deploy-notifications)"`
	RESTPort int    `yaml:"rest_port" helptext:"REST port (auto-populated from deploy-notifications)"`
}

type RegistrySecretConfig struct {
	Enabled  bool   `yaml:"enabled" default:"true" helptext:"Enable creation of registry secret"`
	Name     string `yaml:"name" default:"regcred" helptext:"Name of the registry secret"`
	Server   string `yaml:"server" default:"nvcr.io" helptext:"Docker registry server URL"`
	Username string `yaml:"username" default:"$oauthtoken" helptext:"Username for docker registry authentication"`
}
