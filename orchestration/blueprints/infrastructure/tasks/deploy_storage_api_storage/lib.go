// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_storage_api_storage

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_yaml "github.com/nvidia/dante/src/dante/pkg/yaml"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_storage_api_storage/types"
)

const (
	TaskName    = "deploy-storage-api-storage"
	Description = "Deploys storage API storage service"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing deploy-storage-api-storage")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DeployStorageApiStorage,
		clients:      c.Clients(),
	}

	// Skip validation if task is skipped
	if t.conf.Skip {
		return &t, nil
	}

	// Validate configuration upfront before any infrastructure changes
	if err := validateConfig(c); err != nil {
		return nil, err
	}

	return &t, nil
}

// validateConfig performs upfront validation of the storage-api-storage configuration
// and cross-task validation with deploy-k8s settings. This runs before any infrastructure
// changes to fail fast on configuration errors.
func validateConfig(c tasks.WorkflowConfig) error {
	cfg := c.Tasks.DeployStorageApiStorage
	deployK8sCfg := c.Tasks.DeployK8s

	if cfg.Repo == "" {
		return fmt.Errorf("repo is required")
	}
	if cfg.Chart == "" {
		return fmt.Errorf("chart is required")
	}

	// Check if auto_create_s3_bucket is enabled - if so, the bucket will be created dynamically
	autoCreateEnabled := deployK8sCfg.EKS.Notifications.AutoCreateS3Bucket.Enabled != nil &&
		*deployK8sCfg.EKS.Notifications.AutoCreateS3Bucket.Enabled

	// Validation 1: s3_buckets must be defined and non-empty, unless auto_create_s3_bucket is enabled
	if len(cfg.S3Buckets) == 0 && !autoCreateEnabled {
		return fmt.Errorf("at least one S3 bucket must be configured. Either add entries to s3_buckets with endpoint and credential env var names, or enable auto_create_s3_bucket in deploy-k8s.eks.notifications")
	}

	// Validation 2: Each bucket must have an endpoint
	for i, bucket := range cfg.S3Buckets {
		if bucket.Endpoint == "" {
			return fmt.Errorf("S3 bucket at index %d is missing endpoint. Each bucket must specify its S3 endpoint (e.g., mybucket.s3.us-west-2.amazonaws.com)", i)
		}
	}

	// Validation 3: At most one bucket may have sns_arn
	snsArnCount := 0
	snsArnEndpoints := []string{}
	for _, bucket := range cfg.S3Buckets {
		if bucket.SNSArn != "" {
			snsArnCount++
			snsArnEndpoints = append(snsArnEndpoints, bucket.Endpoint)
		}
	}
	if snsArnCount > 1 {
		return fmt.Errorf("multiple S3 buckets have sns_arn specified (%s). Only one bucket may have sns_arn because the storage service can only poll one SQS queue", strings.Join(snsArnEndpoints, ", "))
	}

	// Cross-task validation with deploy-k8s notification settings
	notificationsEnabled := deployK8sCfg.EKS.Notifications.NotificationsEnabled
	hasSNSArn := snsArnCount > 0

	// Validation 4: Cannot have both auto_create_s3_bucket and sns_arn when notifications enabled
	if notificationsEnabled && autoCreateEnabled && hasSNSArn {
		return fmt.Errorf("cannot use both auto_create_s3_bucket and sns_arn. The storage service can only poll one SQS queue. Choose either auto-created bucket (S3→SQS direct) or existing bucket with SNS (SNS→SQS subscription)")
	}

	// Validation 5: Must have either auto_create_s3_bucket or sns_arn when notifications enabled
	if notificationsEnabled && !autoCreateEnabled && !hasSNSArn {
		return fmt.Errorf("notifications are enabled but no SQS source is configured. Either set auto_create_s3_bucket.enabled=true in deploy-k8s, or specify sns_arn on one of your S3 buckets to subscribe an SQS queue to that SNS topic")
	}

	return nil
}

// getSNSArnFromConfig returns the SNS ARN from the s3_buckets configuration, if any bucket has one
func getSNSArnFromConfig(cfg types.Config) string {
	for _, bucket := range cfg.S3Buckets {
		if bucket.SNSArn != "" {
			return bucket.SNSArn
		}
	}
	return ""
}

// collectEnvVarNames returns all unique environment variable names from the s3_buckets configuration.
// When hasAutoCreatedBucket is true, the default AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY are
// included because the auto-created S3 bucket endpoint references these env vars.
func collectEnvVarNames(cfg types.Config, hasAutoCreatedBucket bool) map[string]bool {
	envVars := make(map[string]bool)
	for _, bucket := range cfg.S3Buckets {
		accessKeyEnv := bucket.AccessKeyIDEnvVar
		if accessKeyEnv == "" {
			accessKeyEnv = "AWS_ACCESS_KEY_ID"
		}
		secretKeyEnv := bucket.SecretAccessKeyEnvVar
		if secretKeyEnv == "" {
			secretKeyEnv = "AWS_SECRET_ACCESS_KEY"
		}
		envVars[accessKeyEnv] = true
		envVars[secretKeyEnv] = true
	}
	// Auto-created S3 bucket (from deploy-k8s auto_create_s3_bucket) uses default AWS credentials
	if hasAutoCreatedBucket {
		envVars["AWS_ACCESS_KEY_ID"] = true
		envVars["AWS_SECRET_ACCESS_KEY"] = true
	}
	return envVars
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	cfg := t.conf
	if cfg.Skip {
		log.Notice("skipping storage-api-storage deploy step")
		return r, nil
	}

	// Check for storage IAM roles from deploy-k8s results
	// These enable IRSA-based S3 access via role chaining
	if r.DeployK8s != nil && r.DeployK8s.EKS.StorageBaseRoleARN != "" {
		log.Info("Found storage IAM roles from deploy-k8s, enabling IRSA-based authentication",
			"base_role_arn", r.DeployK8s.EKS.StorageBaseRoleARN,
			"access_role_arn", r.DeployK8s.EKS.StorageAccessRoleARN,
			"max_session_duration", r.DeployK8s.EKS.StorageAccessRoleMaxSessionDuration)

		// Auto-enable IRSA if not explicitly set
		if cfg.IRSA.Enabled == nil {
			enabled := true
			cfg.IRSA.Enabled = &enabled
		}

		// Auto-populate IRSA fields from deploy-k8s if not already set
		if cfg.IRSA.BaseRoleARN == "" {
			cfg.IRSA.BaseRoleARN = r.DeployK8s.EKS.StorageBaseRoleARN
		}
		if cfg.IRSA.AccessRoleARN == "" {
			cfg.IRSA.AccessRoleARN = r.DeployK8s.EKS.StorageAccessRoleARN
		}
		if cfg.IRSA.RoleSessionDuration == "" && r.DeployK8s.EKS.StorageAccessRoleMaxSessionDuration > 0 {
			cfg.IRSA.RoleSessionDuration = formatDuration(r.DeployK8s.EKS.StorageAccessRoleMaxSessionDuration)
		}
		if cfg.IRSA.ExternalID == "" && r.DeployK8s.EKS.StorageExternalID != "" {
			cfg.IRSA.ExternalID = r.DeployK8s.EKS.StorageExternalID
		}
	}

	// Check for notification infrastructure from deploy-k8s results (SQS queue)
	if r.DeployK8s != nil && r.DeployK8s.EKS.NotificationsSQSQueueURL != "" {
		log.Info("Found notification SQS queue from deploy-k8s, enabling SQS event polling",
			"sqs_queue_url", r.DeployK8s.EKS.NotificationsSQSQueueURL)

		// Auto-enable notifications if not explicitly set
		if cfg.Notifications.Enabled == nil {
			enabled := true
			cfg.Notifications.Enabled = &enabled
		}
		if cfg.Notifications.SQS.Enabled == nil {
			enabled := true
			cfg.Notifications.SQS.Enabled = &enabled
		}

		// Auto-populate SQS queue URL from deploy-k8s if not already set
		if cfg.Notifications.SQS.QueueURL == "" {
			cfg.Notifications.SQS.QueueURL = r.DeployK8s.EKS.NotificationsSQSQueueURL
		}
	}

	// Check for notification services from deploy-notifications results (aggregation service endpoint)
	if r.DeployNotifications != nil && r.DeployNotifications.EventAggregationServiceGRPCHost != "" {
		endpoint := fmt.Sprintf("http://%s:%d",
			r.DeployNotifications.EventAggregationServiceGRPCHost,
			r.DeployNotifications.EventAggregationServiceGRPCPort)
		log.Info("Found notification aggregation service from deploy-notifications, enabling notification client",
			"endpoint", endpoint)

		// Auto-enable notification client if not explicitly set
		if cfg.Notifications.Enabled == nil {
			enabled := true
			cfg.Notifications.Enabled = &enabled
		}
		if cfg.Notifications.NotificationClient.Enabled == nil {
			enabled := true
			cfg.Notifications.NotificationClient.Enabled = &enabled
		}

		// Auto-populate endpoint from deploy-notifications if not already set
		if cfg.Notifications.NotificationClient.Endpoint == "" {
			cfg.Notifications.NotificationClient.Endpoint = endpoint
		}
	}

	// Helm and kubectl clients with kubeconfig derived from prior tasks
	h := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	// Ensure target namespace exists
	if err := k.CreateNamespace(kubectl.CreateNamespaceRequest{Namespace: cfg.Namespace}); err != nil {
		return r, fmt.Errorf("failed to create namespace %s: %w", cfg.Namespace, err)
	}
	log.Notice("OK: Create Namespace", "namespace", cfg.Namespace)

	// Create docker-registry secret for nvcr.io
	if *cfg.RegistrySecret.Enabled {
		// Up-front validation of registry secret configuration
		// Note: Defaults are applied by the defaults package, but we validate they're non-empty
		if cfg.RegistrySecret.Name == "" {
			return r, fmt.Errorf("registry_secret.name is required when registry_secret.enabled is true")
		}
		if cfg.RegistrySecret.Server == "" {
			return r, fmt.Errorf("registry_secret.server is required when registry_secret.enabled is true")
		}
		if cfg.RegistrySecret.Username == "" {
			return r, fmt.Errorf("registry_secret.username is required when registry_secret.enabled is true")
		}
		// Validate NGC token is available before attempting any operations
		var apiKey string
		if cfg.NGCRepoToken != "" {
			apiKey = cfg.NGCRepoToken
		} else if t.clients.NGC.APIKey != "" {
			apiKey = t.clients.NGC.APIKey
		} else {
			return r, fmt.Errorf("NGC.APIKey or NGCRepoToken is required when registry_secret.enabled is true")
		}

		secretName := cfg.RegistrySecret.Name
		server := cfg.RegistrySecret.Server
		username := cfg.RegistrySecret.Username

		// Skip if secret already exists
		if _, _, err := k.Exec("get", "secret", secretName, "-n", cfg.Namespace); err == nil {
			log.Notice("OK: Reuse Secret", "name", secretName, "namespace", cfg.Namespace)
		} else {
			args := map[string]string{
				"docker-server":   server,
				"docker-username": username,
				"docker-password": apiKey,
			}
			if err := k.CreateSecret(kubectl.CreateSecretRequest{
				Name:       secretName,
				Namespace:  cfg.Namespace,
				SecretType: "docker-registry",
				Args:       args,
			}); err != nil {
				return r, fmt.Errorf("failed to ensure docker-registry secret %s: %w", secretName, err)
			}
			log.Notice("OK: Ensure Secret", "name", secretName, "namespace", cfg.Namespace, "type", "docker-registry")
		}
	}

	// Determine if deploy-k8s auto-created an S3 bucket (for secret and extraEnvs generation)
	hasAutoCreatedBucket := r.DeployK8s != nil && r.DeployK8s.EKS.NotificationsS3BucketName != ""

	// Create AWS secrets for storage service from s3_buckets configuration
	if *cfg.AWSSecrets.Enabled {
		secretName := cfg.AWSSecrets.Name
		if secretName == "" {
			secretName = "storage-service-secrets"
		}
		// Update cfg.AWSSecrets.Name to ensure consistency with secret creation and extraEnvs references
		cfg.AWSSecrets.Name = secretName
		// Skip if secret already exists
		if _, _, err := k.Exec("get", "secret", secretName, "-n", cfg.Namespace); err == nil {
			log.Notice("OK: Reuse Secret", "name", secretName, "namespace", cfg.Namespace)
		} else {
			log.Notice("Creating secret", "name", secretName, "namespace", cfg.Namespace)

			// Collect unique env var names from s3_buckets (and auto-created bucket) and read their values from environment
			envVarNames := collectEnvVarNames(cfg, hasAutoCreatedBucket)
			args := map[string]string{}
			for envVarName := range envVarNames {
				value := os.Getenv(envVarName)
				if value == "" {
					log.Warn("Environment variable is empty - bucket access using this credential may fail",
						"env_var", envVarName)
				}
				args[envVarName] = value
			}

			// Note: Role-based authentication (IRSA) is configured via Helm values, not secrets
			// The base role is set on the service account, and access role config goes in S3 endpoint config

			if err := k.CreateSecret(kubectl.CreateSecretRequest{
				Name:       secretName,
				Namespace:  cfg.Namespace,
				SecretType: "generic",
				Args:       args,
			}); err != nil {
				return r, fmt.Errorf("failed to ensure AWS secrets %s: %w", secretName, err)
			}
			log.Notice("OK: Ensure Secret", "name", secretName, "namespace", cfg.Namespace, "type", "generic",
				"env_vars", len(args))
		}
	}

	// Create work directory for helm chart and values
	workDir := cfg.WorkDir
	if err := os.MkdirAll(workDir, 0755); err != nil {
		return r, fmt.Errorf("failed to create work directory %s: %w", workDir, err)
	}
	log.Notice("Created work directory", "path", workDir)

	var localChartPath string

	if *cfg.ForceUseLocalHelmChart {
		// Use local chart path directly - skip download for local development
		localChartPath = cfg.LocalChartPath
		log.Notice("Using local Helm chart (skipping download)", "path", localChartPath)
	} else {
		// Validate NGC token is available before attempting helm repo operations
		var repoToken string
		if cfg.NGCRepoToken != "" {
			repoToken = cfg.NGCRepoToken
		} else if t.clients.NGC.APIKey != "" {
			repoToken = t.clients.NGC.APIKey
		} else {
			return r, fmt.Errorf("NGC.APIKey or NGCRepoToken is required to add helm repo %s", cfg.Repo)
		}

		// Ensure repo is added and authenticated for NGC
		if err := h.RepoAdd(helm.RepoAddRequest{
			Name:     "ngc",
			URL:      cfg.Repo,
			Username: "$oauthtoken",
			Password: repoToken,
		}); err != nil {
			return r, fmt.Errorf("failed to add helm repo %s: %w", cfg.Repo, err)
		}

		// Pull the helm chart to work directory
		log.Notice("Pulling Helm chart", "chart", cfg.Chart, "version", cfg.Version, "destination", workDir)
		if err := h.Pull(helm.PullRequest{
			Chart:       cfg.Chart,
			Version:     cfg.Version,
			Destination: workDir,
			Untar:       true,
		}); err != nil {
			return r, fmt.Errorf("failed to pull helm chart: %w", err)
		}
		log.Notice("Successfully pulled Helm chart")

		// Extract chart name for local path
		chartName := cfg.Chart
		if i := strings.LastIndex(cfg.Chart, "/"); i >= 0 {
			chartName = cfg.Chart[i+1:]
		}
		localChartPath = filepath.Join(workDir, chartName)
	}

	// Build values.yaml matching nvcf-base/core-apps/storage/storage-api/my-values.yaml
	// Conditionally build pullSecrets only when registry secret is enabled and name is provided
	pullSecrets := []map[string]any{}
	if *cfg.RegistrySecret.Enabled && cfg.RegistrySecret.Name != "" {
		pullSecrets = append(pullSecrets, map[string]any{"name": cfg.RegistrySecret.Name})
	}

	// Build S3 endpoints configuration from s3_buckets
	s3Endpoints := buildS3Endpoints(cfg)

	// Add auto-created notifications S3 bucket if created by deploy-k8s (auto_create_s3_bucket.enabled=true)
	if r.DeployK8s != nil && r.DeployK8s.EKS.NotificationsS3BucketName != "" {
		// Construct the S3 endpoint host: {bucket_name}.s3.{region}.amazonaws.com
		notificationsBucketHost := fmt.Sprintf("%s.s3.%s.amazonaws.com",
			r.DeployK8s.EKS.NotificationsS3BucketName, r.DeployK8s.EKS.Region)

		s3Endpoints[notificationsBucketHost] = map[string]any{
			"accessKeyId":     "${AWS_ACCESS_KEY_ID}",
			"secretAccessKey": "${AWS_SECRET_ACCESS_KEY}",
		}
		log.Info("Added auto-created notifications S3 bucket to endpoints",
			"bucket_name", r.DeployK8s.EKS.NotificationsS3BucketName,
			"host", notificationsBucketHost)
	}

	// Add IRSA role-based endpoint if configured
	if cfg.IRSA.Enabled != nil && *cfg.IRSA.Enabled && cfg.IRSA.AccessRoleARN != "" {
		log.Info("Configuring IRSA role-based S3 endpoints",
			"access_role_arn", cfg.IRSA.AccessRoleARN,
			"session_name", cfg.IRSA.RoleSessionName,
			"session_duration", cfg.IRSA.RoleSessionDuration,
			"bucket_hosts", cfg.IRSA.S3BucketHosts)

		// Create endpoint config with role-based auth
		// New chart uses assumedRoleArn, assumedRoleSessionName, assumedRoleSessionLength
		irsaEndpoint := map[string]any{
			"assumedRoleArn": cfg.IRSA.AccessRoleARN,
		}
		if cfg.IRSA.RoleSessionName != "" {
			irsaEndpoint["assumedRoleSessionName"] = cfg.IRSA.RoleSessionName
		}
		if cfg.IRSA.RoleSessionDuration != "" {
			irsaEndpoint["assumedRoleSessionLength"] = cfg.IRSA.RoleSessionDuration
		}
		if cfg.IRSA.ExternalID != "" {
			irsaEndpoint["externalId"] = cfg.IRSA.ExternalID
		}

		// Add each configured bucket host with role-based auth
		// Skip buckets that are already configured (e.g., auto-added notifications bucket)
		for _, host := range cfg.IRSA.S3BucketHosts {
			// Skip empty or invalid hosts (e.g., "[]" from empty YAML array parsing)
			if host == "" || host == "[]" {
				continue
			}
			if _, exists := s3Endpoints[host]; exists {
				log.Warn("Skipping IRSA config for bucket host - already configured with static credentials",
					"host", host,
					"hint", "Remove this host from irsa.s3_bucket_hosts if it was auto-configured")
				continue
			}
			s3Endpoints[host] = irsaEndpoint
			log.Info("Added IRSA endpoint for bucket host", "host", host)
		}
	}

	// Build service account configuration
	serviceAccountConfig := map[string]any{
		"create":    false,
		"automount": false,
	}

	// Configure service account for IRSA if enabled
	if cfg.IRSA.Enabled != nil && *cfg.IRSA.Enabled && cfg.IRSA.BaseRoleARN != "" {
		log.Info("Enabling IRSA service account",
			"base_role_arn", cfg.IRSA.BaseRoleARN,
			"service_account_name", cfg.IRSA.ServiceAccountName)
		serviceAccountConfig = map[string]any{
			"create":    true,
			"automount": true,
			"name":      cfg.IRSA.ServiceAccountName,
			"annotations": map[string]any{
				"eks.amazonaws.com/role-arn": cfg.IRSA.BaseRoleARN,
			},
		}
	}

	values := map[string]any{
		"image": map[string]any{
			"pullSecrets": pullSecrets,
		},
		"fullnameOverride": "storage-service",
		"serviceAccount":   serviceAccountConfig,
		"config": map[string]any{
			"storage": map[string]any{
				"s3": map[string]any{
					"readRedirectSize": "1MiB",
					"endpoints":        s3Endpoints,
				},
				"smallObjectCache": map[string]any{
					"smallObjectSize": "1MiB",
				},
				"statCache": map[string]any{
					"enabled": true,
				},
				"listCache": map[string]any{
					"enabled": false,
				},
			},
			// storageEvents and notificationClient are at config level, not under config.storage
			"storageEvents": map[string]any{
				"sqs": buildSQSConfig(cfg, getRegionFromResults(r)),
			},
			"notificationClient": buildNotificationClientConfig(cfg),
		},
		"extraEnvs": buildExtraEnvs(cfg, hasAutoCreatedBucket),
	}

	// deep-merge user overrides (user overrides win, recursively)
	values = tasks.DeepMerge(values, cfg.Values)

	// Write values.yaml to work directory
	valuesPath := filepath.Join(workDir, "values.yaml")
	if err := dante_yaml.WriteYAMLFile(valuesPath, values); err != nil {
		return r, fmt.Errorf("failed to write values.yaml: %w", err)
	}
	log.Notice("Wrote values.yaml", "path", valuesPath)

	log.Notice("Installing Helm chart", "name", cfg.Name, "chart", localChartPath, "namespace", cfg.Namespace, "version", cfg.Version)
	if err := h.Install(helm.InstallRequest{
		Name:           cfg.Name,
		RepoPath:       localChartPath, // Use locally pulled chart
		Namespace:      cfg.Namespace,
		ValuesPath:     valuesPath,
		Wait:           true,
		TimeoutSeconds: 600,
		Debug:          true,
	}); err != nil {
		return r, fmt.Errorf("failed to install storage-api-storage chart: %w", err)
	}

	r.DeployStorageApiStorage = &types.Result{}
	return r, nil
}

// formatDuration converts seconds to a human-readable duration string (e.g., 7200 -> "2h")
func formatDuration(seconds int) string {
	if seconds <= 0 {
		return ""
	}
	hours := seconds / 3600
	minutes := (seconds % 3600) / 60
	if hours > 0 && minutes == 0 {
		return fmt.Sprintf("%dh", hours)
	} else if hours > 0 {
		return fmt.Sprintf("%dh%dm", hours, minutes)
	} else if minutes > 0 {
		return fmt.Sprintf("%dm", minutes)
	}
	return fmt.Sprintf("%ds", seconds)
}

// buildS3Endpoints builds the S3 endpoints configuration from s3_buckets
func buildS3Endpoints(cfg types.Config) map[string]any {
	endpoints := make(map[string]any)

	for _, bucket := range cfg.S3Buckets {
		// Apply defaults for env var names
		accessKeyEnv := bucket.AccessKeyIDEnvVar
		if accessKeyEnv == "" {
			accessKeyEnv = "AWS_ACCESS_KEY_ID"
		}
		secretKeyEnv := bucket.SecretAccessKeyEnvVar
		if secretKeyEnv == "" {
			secretKeyEnv = "AWS_SECRET_ACCESS_KEY"
		}

		endpoints[bucket.Endpoint] = map[string]any{
			"accessKeyId":     fmt.Sprintf("${%s}", accessKeyEnv),
			"secretAccessKey": fmt.Sprintf("${%s}", secretKeyEnv),
		}
		log.Info("Added S3 bucket endpoint", "endpoint", bucket.Endpoint,
			"access_key_env", accessKeyEnv, "has_sns_arn", bucket.SNSArn != "")
	}

	return endpoints
}

// buildExtraEnvs constructs the extraEnvs array for the Helm values
// It dynamically includes environment variables for all credentials configured in s3_buckets
// When hasAutoCreatedBucket is true, includes default AWS credential env vars for the auto-created bucket
// Note: Role-based authentication (IRSA) is configured via Helm values in the S3 endpoint config
func buildExtraEnvs(cfg types.Config, hasAutoCreatedBucket bool) []map[string]any {
	envVarNames := collectEnvVarNames(cfg, hasAutoCreatedBucket)
	sortedEnvVarNames := make([]string, 0, len(envVarNames))
	for envVarName := range envVarNames {
		sortedEnvVarNames = append(sortedEnvVarNames, envVarName)
	}
	sort.Strings(sortedEnvVarNames)

	envs := make([]map[string]any, 0, len(sortedEnvVarNames))
	for _, envVarName := range sortedEnvVarNames {
		envs = append(envs, map[string]any{
			"name": envVarName,
			"valueFrom": map[string]any{
				"secretKeyRef": map[string]any{
					"name": cfg.AWSSecrets.Name,
					"key":  envVarName,
				},
			},
		})
	}

	return envs
}

// getRegionFromResults extracts the AWS region from workflow results
func getRegionFromResults(r tasks.WorkflowResults) string {
	if r.DeployK8s != nil && r.DeployK8s.EKS.Region != "" {
		return r.DeployK8s.EKS.Region
	}
	return ""
}

// buildSQSConfig builds the SQS configuration for storage events
func buildSQSConfig(cfg types.Config, region string) map[string]any {
	sqsEnabled := cfg.Notifications.SQS.Enabled != nil && *cfg.Notifications.SQS.Enabled && cfg.Notifications.SQS.QueueURL != ""

	// Use provided region or fall back to default
	if region == "" {
		region = "us-west-2"
	}

	config := map[string]any{
		"enabled":             sqsEnabled,
		"queueUrl":            cfg.Notifications.SQS.QueueURL,
		"accessKeyId":         "${AWS_ACCESS_KEY_ID}",
		"secretAccessKey":     "${AWS_SECRET_ACCESS_KEY}",
		"region":              region,
		"maxNumberOfMessages": 10,
		"visibilityTimeout":   "30s",
		"waitTime":            "20s",
		"workers":             10,
	}

	if sqsEnabled {
		log.Info("SQS event polling enabled", "queue_url", cfg.Notifications.SQS.QueueURL, "region", region)
	}

	return config
}

// buildNotificationClientConfig builds the notification client configuration
func buildNotificationClientConfig(cfg types.Config) map[string]any {
	clientEnabled := cfg.Notifications.NotificationClient.Enabled != nil &&
		*cfg.Notifications.NotificationClient.Enabled &&
		cfg.Notifications.NotificationClient.Endpoint != ""

	config := map[string]any{
		"enabled":     clientEnabled,
		"endpointUrl": cfg.Notifications.NotificationClient.Endpoint,
		"secure":      false,
	}

	if clientEnabled {
		log.Info("Notification client enabled", "endpoint", cfg.Notifications.NotificationClient.Endpoint)
	}

	return config
}
