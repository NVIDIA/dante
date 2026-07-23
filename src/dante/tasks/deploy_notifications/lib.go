// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_notifications

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_yaml "github.com/nvidia/dante/src/dante/pkg/yaml"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_notifications/types"
)

const (
	TaskName = "deploy-notifications"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing deploy-notifications")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DeployNotifications,
		clients:      c.Clients(),
	}
	return &t, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	cfg := t.conf
	if cfg.Enabled == nil || !*cfg.Enabled {
		log.Notice("skipping notifications deploy step (opt-in required, set enabled: true to deploy)")
		return r, nil
	}
	if cfg.Repo == "" {
		return r, fmt.Errorf("repo is required for notification services deployment")
	}
	if cfg.RabbitMQ.Chart == "" {
		return r, fmt.Errorf("rabbitmq.chart is required for notification services deployment")
	}
	if cfg.EventAggregation.Chart == "" {
		return r, fmt.Errorf("event_aggregation.chart is required for notification services deployment")
	}
	if cfg.EventConsumer.Chart == "" {
		return r, fmt.Errorf("event_consumer.chart is required for notification services deployment")
	}
	if cfg.RabbitMQ.ImageRepositoryPrefix == "" {
		return r, fmt.Errorf("rabbitmq.image_repository_prefix is required for notification services deployment")
	}
	if cfg.RabbitMQ.Password == "" {
		return r, fmt.Errorf("rabbitmq.password is required for notification services deployment")
	}
	if cfg.RabbitMQ.ErlangCookie == "" {
		return r, fmt.Errorf("rabbitmq.erlang_cookie is required for notification services deployment")
	}

	// Create helm and kubectl clients
	h := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	// Get NGC API key for authentication
	apiKey := cfg.NGCRepoToken
	if apiKey == "" {
		apiKey = t.clients.NGC.APIKey
	}
	if apiKey == "" {
		return r, fmt.Errorf("NGC.APIKey or NGCRepoToken is required for notification services deployment")
	}

	// Ensure namespace exists
	if err := k.CreateNamespace(kubectl.CreateNamespaceRequest{Namespace: cfg.Namespace}); err != nil {
		return r, fmt.Errorf("failed to create namespace %s: %w", cfg.Namespace, err)
	}
	log.Notice("OK: Create Namespace", "namespace", cfg.Namespace)

	// Create registry secret if enabled
	if cfg.RegistrySecret.Enabled {
		if err := t.ensureRegistrySecret(k, cfg, apiKey); err != nil {
			return r, err
		}
	}

	// Create work directory
	if err := os.MkdirAll(cfg.WorkDir, 0755); err != nil {
		return r, fmt.Errorf("failed to create work directory %s: %w", cfg.WorkDir, err)
	}
	log.Notice("Created work directory", "path", cfg.WorkDir)

	// Add helm repo
	if err := h.RepoAdd(helm.RepoAddRequest{
		Name:     "ngc",
		URL:      cfg.Repo,
		Username: "$oauthtoken",
		Password: apiKey,
	}); err != nil {
		return r, fmt.Errorf("failed to add helm repo %s: %w", cfg.Repo, err)
	}

	// Deploy RabbitMQ
	if err := t.deployRabbitMQ(h, k, cfg); err != nil {
		return r, fmt.Errorf("failed to deploy RabbitMQ: %w", err)
	}

	// Wait for RabbitMQ to be ready
	if err := t.waitForRabbitMQ(k, cfg); err != nil {
		return r, fmt.Errorf("RabbitMQ not ready: %w", err)
	}

	// Create secrets for event services
	rabbitmqURI := fmt.Sprintf("amqp://%s:%s@rabbitmq.%s.svc.cluster.local:5672/",
		cfg.RabbitMQ.Username, cfg.RabbitMQ.Password, cfg.Namespace)

	if err := t.createEventServiceSecret(k, cfg.Namespace, "event-aggregation-env", rabbitmqURI); err != nil {
		return r, fmt.Errorf("failed to create event-aggregation-env secret: %w", err)
	}

	if err := t.createEventServiceSecret(k, cfg.Namespace, "event-consumer-env", rabbitmqURI); err != nil {
		return r, fmt.Errorf("failed to create event-consumer-env secret: %w", err)
	}

	// Deploy event-aggregation-service
	if err := t.deployEventAggregation(h, cfg); err != nil {
		return r, fmt.Errorf("failed to deploy event-aggregation-service: %w", err)
	}

	// Deploy event-consumer-service
	if err := t.deployEventConsumer(h, cfg); err != nil {
		return r, fmt.Errorf("failed to deploy event-consumer-service: %w", err)
	}

	// Build result
	result := &types.Result{
		RabbitMQHost:                    fmt.Sprintf("rabbitmq.%s.svc.cluster.local", cfg.Namespace),
		RabbitMQPort:                    5672,
		EventAggregationServiceGRPCHost: fmt.Sprintf("event-aggregation-service.%s.svc.cluster.local", cfg.Namespace),
		EventAggregationServiceGRPCPort: cfg.EventAggregation.GRPCPort,
		EventAggregationServiceRESTHost: fmt.Sprintf("event-aggregation-service.%s.svc.cluster.local", cfg.Namespace),
		EventAggregationServiceRESTPort: cfg.EventAggregation.RESTPort,
		EventConsumerServiceGRPCHost:    fmt.Sprintf("event-consumer-service.%s.svc.cluster.local", cfg.Namespace),
		EventConsumerServiceGRPCPort:    cfg.EventConsumer.GRPCPort,
		EventConsumerServiceRESTHost:    fmt.Sprintf("event-consumer-service.%s.svc.cluster.local", cfg.Namespace),
		EventConsumerServiceRESTPort:    cfg.EventConsumer.RESTPort,
	}

	log.Notice("OK: Notification services deployed successfully")
	r.DeployNotifications = result
	return r, nil
}

func (t Task) ensureRegistrySecret(k kubectl.Client, cfg types.Config, apiKey string) error {
	secretName := cfg.RegistrySecret.Name

	// Check if secret already exists
	_, stderr, err := k.Exec("get", "secret", secretName, "-n", cfg.Namespace)
	if err == nil {
		log.Notice("OK: Reuse Secret", "name", secretName, "namespace", cfg.Namespace)
		return nil
	}
	// Distinguish NotFound from other errors (e.g., RBAC, network)
	if !strings.Contains(strings.ToLower(string(stderr)), "not found") {
		return fmt.Errorf("failed to check for existing secret %s: %w (stderr: %s)", secretName, err, string(stderr))
	}

	// Secret not found — create it
	args := map[string]string{
		"docker-server":   cfg.RegistrySecret.Server,
		"docker-username": cfg.RegistrySecret.Username,
		"docker-password": apiKey,
	}
	if err := k.CreateSecret(kubectl.CreateSecretRequest{
		Name:       secretName,
		Namespace:  cfg.Namespace,
		SecretType: "docker-registry",
		Args:       args,
	}); err != nil {
		return fmt.Errorf("failed to create docker-registry secret %s: %w", secretName, err)
	}
	log.Notice("OK: Create Secret", "name", secretName, "namespace", cfg.Namespace, "type", "docker-registry")
	return nil
}

func (t Task) deployRabbitMQ(h helm.Client, k kubectl.Client, cfg types.Config) error {
	log.Notice("Deploying RabbitMQ", "version", cfg.RabbitMQ.ChartVersion)

	// Pull the chart
	if err := h.Pull(helm.PullRequest{
		Chart:       cfg.RabbitMQ.Chart,
		Version:     cfg.RabbitMQ.ChartVersion,
		Destination: cfg.WorkDir,
		Untar:       true,
	}); err != nil {
		return fmt.Errorf("failed to pull rabbitmq chart: %w", err)
	}

	// Extract chart name for local path
	chartName := cfg.RabbitMQ.Chart
	if i := strings.LastIndex(chartName, "/"); i >= 0 {
		chartName = chartName[i+1:]
	}
	localChartPath := filepath.Join(cfg.WorkDir, chartName)

	// Build values
	pullSecrets := []map[string]any{}
	if cfg.RegistrySecret.Enabled && cfg.RegistrySecret.Name != "" {
		pullSecrets = append(pullSecrets, map[string]any{"name": cfg.RegistrySecret.Name})
	}

	values := map[string]any{
		"image": map[string]any{
			"registry":         "nvcr.io",
			"repositoryPrefix": cfg.RabbitMQ.ImageRepositoryPrefix,
			"repository":       "rabbitmq",
			"tag":              cfg.RabbitMQ.ImageTag,
		},
		"global": map[string]any{
			"imagePullSecrets": pullSecrets,
		},
		"auth": map[string]any{
			"username":     cfg.RabbitMQ.Username,
			"password":     cfg.RabbitMQ.Password,
			"erlangCookie": cfg.RabbitMQ.ErlangCookie,
		},
		"persistence": map[string]any{
			"enabled": false,
		},
	}

	// Merge user overrides
	values = tasks.DeepMerge(values, cfg.RabbitMQ.Values)

	// Write values file
	valuesPath := filepath.Join(cfg.WorkDir, "rabbitmq-values.yaml")
	if err := dante_yaml.WriteYAMLFile(valuesPath, values); err != nil {
		return fmt.Errorf("failed to write rabbitmq values: %w", err)
	}

	// Install chart
	if err := h.Install(helm.InstallRequest{
		Name:           cfg.RabbitMQ.ReleaseName,
		RepoPath:       localChartPath,
		Namespace:      cfg.Namespace,
		ValuesPath:     valuesPath,
		Wait:           true,
		TimeoutSeconds: 600,
		Debug:          true,
	}); err != nil {
		return fmt.Errorf("failed to install rabbitmq chart: %w", err)
	}

	log.Notice("OK: RabbitMQ deployed", "release", cfg.RabbitMQ.ReleaseName)
	return nil
}

func (t Task) waitForRabbitMQ(k kubectl.Client, cfg types.Config) error {
	log.Notice("Waiting for RabbitMQ to be ready...")

	// Wait for the statefulset to be ready
	maxAttempts := 60
	for i := 0; i < maxAttempts; i++ {
		stdout, _, err := k.Exec("get", "statefulset", "rabbitmq", "-n", cfg.Namespace, "-o", "jsonpath={.status.readyReplicas}")
		stdoutStr := strings.TrimSpace(string(stdout))
		if err == nil && stdoutStr != "0" {
			log.Notice("OK: RabbitMQ is ready", "readyReplicas", stdoutStr)
			return nil
		}
		time.Sleep(5 * time.Second)
	}

	return fmt.Errorf("timeout waiting for RabbitMQ to become ready")
}

func (t Task) createEventServiceSecret(k kubectl.Client, namespace, secretName, rabbitmqURI string) error {
	// Check if secret already exists
	_, stderr, err := k.Exec("get", "secret", secretName, "-n", namespace)
	if err == nil {
		log.Notice("OK: Reuse Secret", "name", secretName, "namespace", namespace)
		return nil
	}
	// Distinguish NotFound from other errors (e.g., RBAC, network)
	if !strings.Contains(strings.ToLower(string(stderr)), "not found") {
		return fmt.Errorf("failed to check for existing secret %s: %w (stderr: %s)", secretName, err, string(stderr))
	}

	// Secret not found — create it
	args := map[string]string{
		"rabbitmq_uri": rabbitmqURI,
	}
	if err := k.CreateSecret(kubectl.CreateSecretRequest{
		Name:       secretName,
		Namespace:  namespace,
		SecretType: "generic",
		Args:       args,
	}); err != nil {
		return fmt.Errorf("failed to create secret %s: %w", secretName, err)
	}
	log.Notice("OK: Create Secret", "name", secretName, "namespace", namespace)
	return nil
}

func (t Task) deployEventAggregation(h helm.Client, cfg types.Config) error {
	log.Notice("Deploying event-aggregation-service", "version", cfg.EventAggregation.ChartVersion)

	// Pull the chart
	if err := h.Pull(helm.PullRequest{
		Chart:       cfg.EventAggregation.Chart,
		Version:     cfg.EventAggregation.ChartVersion,
		Destination: cfg.WorkDir,
		Untar:       true,
	}); err != nil {
		return fmt.Errorf("failed to pull event-aggregation-service chart: %w", err)
	}

	// Extract chart name for local path
	chartName := cfg.EventAggregation.Chart
	if i := strings.LastIndex(chartName, "/"); i >= 0 {
		chartName = chartName[i+1:]
	}
	localChartPath := filepath.Join(cfg.WorkDir, chartName)

	// Build values
	pullSecrets := []map[string]any{}
	if cfg.RegistrySecret.Enabled && cfg.RegistrySecret.Name != "" {
		pullSecrets = append(pullSecrets, map[string]any{"name": cfg.RegistrySecret.Name})
	}

	values := map[string]any{
		"image": map[string]any{
			"pullSecrets": pullSecrets,
		},
		"fullnameOverride": "event-aggregation-service",
		// Disable CloudWatch/OTel auto-instrumentation for Python services.
		// These services have built-in OTel libraries that conflict with CloudWatch's
		// injected instrumentation (protobuf version mismatch and missing xray propagator).
		"podAnnotations": map[string]any{
			"instrumentation.opentelemetry.io/inject-python": "false",
			"instrumentation.opentelemetry.io/inject-java":   "false",
			"instrumentation.opentelemetry.io/inject-nodejs": "false",
			"instrumentation.opentelemetry.io/inject-dotnet": "false",
			"cloudwatch.aws.amazon.com/auto-annotate-python": "false",
			"cloudwatch.aws.amazon.com/auto-annotate-java":   "false",
			"cloudwatch.aws.amazon.com/auto-annotate-nodejs": "false",
			"cloudwatch.aws.amazon.com/auto-annotate-dotnet": "false",
		},
		"service": map[string]any{
			"type": "ClusterIP",
			"port": cfg.EventAggregation.GRPCPort,
		},
		"logging": map[string]any{
			"level": "INFO",
		},
		"rest": map[string]any{
			"enabled": true,
			"port":    cfg.EventAggregation.RESTPort,
		},
		"telemetry": map[string]any{
			"enabled": false,
		},
		"envSecretName": "event-aggregation-env",
		"rabbitmq": map[string]any{
			"channel_pool_size":     25,
			"channel_pool_min_size": 5,
			"channel_client_limit":  1,
		},
	}

	// Merge user overrides
	values = tasks.DeepMerge(values, cfg.EventAggregation.Values)

	// Write values file
	valuesPath := filepath.Join(cfg.WorkDir, "event-aggregation-values.yaml")
	if err := dante_yaml.WriteYAMLFile(valuesPath, values); err != nil {
		return fmt.Errorf("failed to write event-aggregation values: %w", err)
	}

	// Install chart
	if err := h.Install(helm.InstallRequest{
		Name:           cfg.EventAggregation.ReleaseName,
		RepoPath:       localChartPath,
		Namespace:      cfg.Namespace,
		ValuesPath:     valuesPath,
		Wait:           true,
		TimeoutSeconds: 600,
		Debug:          true,
	}); err != nil {
		return fmt.Errorf("failed to install event-aggregation-service chart: %w", err)
	}

	log.Notice("OK: event-aggregation-service deployed", "release", cfg.EventAggregation.ReleaseName)
	return nil
}

func (t Task) deployEventConsumer(h helm.Client, cfg types.Config) error {
	log.Notice("Deploying event-consumer-service", "version", cfg.EventConsumer.ChartVersion)

	// Pull the chart
	if err := h.Pull(helm.PullRequest{
		Chart:       cfg.EventConsumer.Chart,
		Version:     cfg.EventConsumer.ChartVersion,
		Destination: cfg.WorkDir,
		Untar:       true,
	}); err != nil {
		return fmt.Errorf("failed to pull event-consumer-service chart: %w", err)
	}

	// Extract chart name for local path
	chartName := cfg.EventConsumer.Chart
	if i := strings.LastIndex(chartName, "/"); i >= 0 {
		chartName = chartName[i+1:]
	}
	localChartPath := filepath.Join(cfg.WorkDir, chartName)

	// Build values
	pullSecrets := []map[string]any{}
	if cfg.RegistrySecret.Enabled && cfg.RegistrySecret.Name != "" {
		pullSecrets = append(pullSecrets, map[string]any{"name": cfg.RegistrySecret.Name})
	}

	values := map[string]any{
		"image": map[string]any{
			"pullSecrets": pullSecrets,
		},
		"fullnameOverride": "event-consumer-service",
		// Disable CloudWatch/OTel auto-instrumentation for Python services.
		// These services have built-in OTel libraries that conflict with CloudWatch's
		// injected instrumentation (protobuf version mismatch and missing xray propagator).
		"podAnnotations": map[string]any{
			"instrumentation.opentelemetry.io/inject-python": "false",
			"instrumentation.opentelemetry.io/inject-java":   "false",
			"instrumentation.opentelemetry.io/inject-nodejs": "false",
			"instrumentation.opentelemetry.io/inject-dotnet": "false",
			"cloudwatch.aws.amazon.com/auto-annotate-python": "false",
			"cloudwatch.aws.amazon.com/auto-annotate-java":   "false",
			"cloudwatch.aws.amazon.com/auto-annotate-nodejs": "false",
			"cloudwatch.aws.amazon.com/auto-annotate-dotnet": "false",
		},
		"service": map[string]any{
			"type": "ClusterIP",
			"grpc": map[string]any{
				"port": cfg.EventConsumer.GRPCPort,
			},
			"rest": map[string]any{
				"enabled": true,
				"port":    cfg.EventConsumer.RESTPort,
			},
		},
		"logging": map[string]any{
			"level": "INFO",
		},
		"telemetry": map[string]any{
			"enabled": false,
		},
		"redis": map[string]any{
			"enabled": false,
		},
		"envSecretName": "event-consumer-env",
	}

	// Merge user overrides
	values = tasks.DeepMerge(values, cfg.EventConsumer.Values)

	// Write values file
	valuesPath := filepath.Join(cfg.WorkDir, "event-consumer-values.yaml")
	if err := dante_yaml.WriteYAMLFile(valuesPath, values); err != nil {
		return fmt.Errorf("failed to write event-consumer values: %w", err)
	}

	// Install chart
	if err := h.Install(helm.InstallRequest{
		Name:           cfg.EventConsumer.ReleaseName,
		RepoPath:       localChartPath,
		Namespace:      cfg.Namespace,
		ValuesPath:     valuesPath,
		Wait:           true,
		TimeoutSeconds: 600,
		Debug:          true,
	}); err != nil {
		return fmt.Errorf("failed to install event-consumer-service chart: %w", err)
	}

	log.Notice("OK: event-consumer-service deployed", "release", cfg.EventConsumer.ReleaseName)
	return nil
}
