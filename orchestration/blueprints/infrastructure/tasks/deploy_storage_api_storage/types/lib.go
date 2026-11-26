// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_storage_api_storage

type Result struct{}

// Config defines configuration for deploying the Storage API Storage Service helm chart
// into an existing Kubernetes cluster (BYOC EKS).
type Config struct {
	Name      string         `yaml:"name" default:"storage-api-storage-service" helptext:"Name of the Helm release"`
	Namespace string         `yaml:"namespace" default:"storage-api" helptext:"Namespace to deploy into"`
	Chart     string         `yaml:"chart" default:"" helptext:"Full user-supplied chart reference"`
	Repo      string         `yaml:"repo" default:"" helptext:"Helm repository URL"`
	Version   string         `yaml:"version" helptext:"Chart version to pin (empty = latest)"`
	WorkDir   string         `yaml:"work_dir" default:"storage-api-storage-workspace" path:"true" helptext:"Scratch directory where helm charts and values will be stored"`
	Values    map[string]any `yaml:"values" default:"" helptext:"Values to pass to helm as --set/--set-json (merged with generated defaults)"`

	// Local chart development - skip downloading and use LocalChartPath directly
	ForceUseLocalHelmChart *bool  `yaml:"force_use_local_helm_chart" default:"false" helptext:"If true, skip downloading the chart and use LocalChartPath directly for local development"`
	LocalChartPath         string `yaml:"local_chart_path" default:"storage-api-storage-workspace/storage-service" path:"true" helptext:"Path to local helm chart directory (used when ForceUseLocalHelmChart is true)"`

	RegistrySecret RegistrySecretConfig `yaml:"registry_secret" helptext:"Create a docker-registry secret for nvcr.io and pass it to Helm"`

	// S3 bucket configuration - replaces hardcoded bucket endpoints
	S3Buckets []S3BucketConfig `yaml:"s3_buckets" helptext:"List of S3 buckets to configure with their credentials and optional SNS ARN"`

	// IRSA (IAM Roles for Service Accounts) configuration
	IRSA IRSAConfig `yaml:"irsa" helptext:"IRSA configuration for role-based authentication"`

	// AWS credentials for storage service secrets
	AWSSecrets AWSSecretsConfig `yaml:"aws_secrets" helptext:"Configuration for creating the storage-service-secrets Kubernetes secret"`

	// NGC token for Helm repository authentication (optional - defaults to global NGC.APIKey)
	NGCRepoToken string `yaml:"ngc_repo_token" default:"" helptext:"NGC API token for authenticating with Helm repository. If empty, uses global NGC.APIKey"`

	// Notification integration config
	Notifications NotificationsConfig `yaml:"notifications" helptext:"Configuration for integrating with notification services (SQS events, aggregation service)"`

	Skip bool `yaml:"skip" default:"false" helptext:"If true, skip installing the chart"`
}

// S3BucketConfig defines configuration for an S3 bucket endpoint
type S3BucketConfig struct {
	Endpoint              string `yaml:"endpoint" helptext:"S3 bucket endpoint (e.g., mybucket.s3.us-west-2.amazonaws.com)"`
	AccessKeyIDEnvVar     string `yaml:"access_key_id_env_var" default:"AWS_ACCESS_KEY_ID" helptext:"Environment variable name containing the access key ID"`
	SecretAccessKeyEnvVar string `yaml:"secret_access_key_env_var" default:"AWS_SECRET_ACCESS_KEY" helptext:"Environment variable name containing the secret access key"`
	SNSArn                string `yaml:"sns_arn" helptext:"SNS topic ARN for event notifications. Only one bucket may specify this."`
}

// NotificationsConfig configures storage service integration with the notification stack
type NotificationsConfig struct {
	Enabled *bool `yaml:"enabled" default:"false" helptext:"Enable notification integration (auto-enabled if deploy-k8s has SQS queue URL)"`

	// SQS Configuration for polling storage events
	SQS SQSConfig `yaml:"sqs" helptext:"SQS event polling configuration"`

	// Notification Client Configuration for publishing to aggregation service
	NotificationClient NotificationClientConfig `yaml:"notification_client" helptext:"Notification client configuration for publishing events"`
}

// SQSConfig configures SQS event polling
type SQSConfig struct {
	Enabled  *bool  `yaml:"enabled" default:"false" helptext:"Enable SQS event polling (auto-enabled if queue_url is set)"`
	QueueURL string `yaml:"queue_url" default:"" helptext:"SQS queue URL to poll for events (auto-populated from deploy-k8s)"`
}

// NotificationClientConfig configures the client for publishing events to the aggregation service
type NotificationClientConfig struct {
	Enabled  *bool  `yaml:"enabled" default:"false" helptext:"Enable notification client (auto-enabled if notifications are deployed)"`
	Endpoint string `yaml:"endpoint" default:"" helptext:"Endpoint for event-aggregation-service (auto-populated from deploy-notifications)"`
}

// IRSAConfig configures IRSA-based role authentication for S3 access
type IRSAConfig struct {
	Enabled             *bool    `yaml:"enabled" default:"false" helptext:"Enable IRSA-based role authentication (auto-enabled if deploy-k8s has storage roles)"`
	BaseRoleARN         string   `yaml:"base_role_arn" default:"" helptext:"Base role ARN for IRSA service account annotation (auto-populated from deploy-k8s)"`
	AccessRoleARN       string   `yaml:"access_role_arn" default:"" helptext:"Access role ARN to assume for S3 access (auto-populated from deploy-k8s)"`
	RoleSessionName     string   `yaml:"role_session_name" default:"storage-service-session" helptext:"Session name for assumed role"`
	RoleSessionDuration string   `yaml:"role_session_duration" default:"" helptext:"Session duration for assumed role (e.g., '2h', auto-populated from deploy-k8s)"`
	ExternalID          string   `yaml:"external_id" default:"" helptext:"External ID for assuming the role (auto-populated from deploy-k8s)"`
	ServiceAccountName  string   `yaml:"service_account_name" default:"storage-service" helptext:"Name of the Kubernetes service account"`
	S3BucketHosts       []string `yaml:"s3_bucket_hosts" default:"[]" helptext:"List of S3 bucket hosts to configure with IRSA role-based auth (e.g., mybucket.s3.us-west-2.amazonaws.com)"`
}

type RegistrySecretConfig struct {
	Enabled  *bool  `yaml:"enabled" default:"true" helptext:"Enable creation of registry secret"`
	Name     string `yaml:"name" default:"regcred" helptext:"Name of the registry secret"`
	Server   string `yaml:"server" default:"nvcr.io" helptext:"Docker registry server URL"`
	Username string `yaml:"username" default:"$oauthtoken" helptext:"Username for docker registry authentication"`
}

type AWSSecretsConfig struct {
	Enabled *bool  `yaml:"enabled" default:"true" helptext:"Enable creation of AWS secrets"`
	Name    string `yaml:"name" default:"storage-service-secrets" helptext:"Name of the Kubernetes secret to create for AWS credentials"`
}
