// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_storage_api_discovery

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_yaml "github.com/nvidia/dante/src/dante/pkg/yaml"
	"github.com/nvidia/dante/src/dante/tasks"
	notify_types "github.com/nvidia/dante/src/dante/tasks/deploy_notifications/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_storage_api_discovery/types"
)

const (
	TaskName    = "deploy-storage-api-discovery"
	Description = "Deploys storage API discovery service"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing deploy-storage-api-discovery")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DeployStorageApiDiscovery,
		clients:      c.Clients(),
	}
	return &t, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	cfg := t.conf
	if cfg.Skip {
		log.Notice("skipping storage-api-discovery deploy step")
		return r, nil
	}

	// Defaults
	if cfg.Name == "" {
		cfg.Name = "storage-api-discovery-service"
	}
	if cfg.Namespace == "" {
		cfg.Namespace = "storage-api"
	}
	if cfg.Chart == "" {
		return r, fmt.Errorf("chart is required")
	}
	if cfg.Repo == "" {
		return r, fmt.Errorf("repo is required")
	}

	cfg = autoConfigureNotifications(cfg, r.DeployNotifications)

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
	if cfg.RegistrySecret.Enabled {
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

	// Create work directory for helm chart and values
	workDir := cfg.WorkDir
	if err := os.MkdirAll(workDir, 0755); err != nil {
		return r, fmt.Errorf("failed to create work directory %s: %w", workDir, err)
	}
	log.Notice("Created work directory", "path", workDir)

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
	localChartPath := filepath.Join(workDir, chartName)

	// Build values.yaml matching nvcf-base/core-apps/storage/discovery-api/values.yaml
	pullSecrets := []map[string]any{}
	if cfg.RegistrySecret.Enabled && cfg.RegistrySecret.Name != "" {
		pullSecrets = append(pullSecrets, map[string]any{"name": cfg.RegistrySecret.Name})
	}
	discoveryServices := buildDiscoveryServices(cfg)

	values := map[string]any{
		"image": map[string]any{
			"pullSecrets": pullSecrets,
		},
		"discovery": map[string]any{
			"services": discoveryServices,
		},
		"fullnameOverride": "discovery-service",
	}

	// deep-merge user overrides (user overrides win, recursively)
	values = deepMerge(values, cfg.Values)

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
		return r, fmt.Errorf("failed to install storage-api-discovery chart: %w", err)
	}

	r.DeployStorageApiDiscovery = &types.Result{}
	return r, nil
}

// autoConfigureNotifications populates cfg.Notifications from deploy-notifications
// results when present. It unconditionally enables notifications because if
// deploy-notifications ran and produced results, discovery must include them.
func autoConfigureNotifications(cfg types.Config, nr *notify_types.Result) types.Config {
	if nr == nil || nr.EventAggregationServiceGRPCHost == "" {
		return cfg
	}

	log.Info("Found notification services from deploy-notifications, adding to discovery")

	// Enable notifications — deploy-notifications ran and produced results,
	// so discovery must include the notification services.
	// Note: we unconditionally set this because envconfig may have already
	// initialized the *bool to &false via the default:"false" struct tag,
	// which would prevent a nil-check from triggering.
	enabled := true
	cfg.Notifications.Enabled = &enabled

	if cfg.Notifications.AggregationService.ID == "" {
		cfg.Notifications.AggregationService.ID = "notification-aggregation-service"
	}
	if cfg.Notifications.AggregationService.Name == "" {
		cfg.Notifications.AggregationService.Name = "Notification Aggregation Service"
	}
	if cfg.Notifications.AggregationService.Type == "" {
		cfg.Notifications.AggregationService.Type = "notification-aggregation"
	}
	if cfg.Notifications.AggregationService.GRPCHost == "" {
		cfg.Notifications.AggregationService.GRPCHost = nr.EventAggregationServiceGRPCHost
	}
	if cfg.Notifications.AggregationService.GRPCPort == 0 {
		cfg.Notifications.AggregationService.GRPCPort = nr.EventAggregationServiceGRPCPort
	}
	if cfg.Notifications.AggregationService.RESTHost == "" {
		cfg.Notifications.AggregationService.RESTHost = nr.EventAggregationServiceRESTHost
	}
	if cfg.Notifications.AggregationService.RESTPort == 0 {
		cfg.Notifications.AggregationService.RESTPort = nr.EventAggregationServiceRESTPort
	}

	if cfg.Notifications.ConsumerService.ID == "" {
		cfg.Notifications.ConsumerService.ID = "notification-consumer-service"
	}
	if cfg.Notifications.ConsumerService.Name == "" {
		cfg.Notifications.ConsumerService.Name = "Notification Consumer Service"
	}
	if cfg.Notifications.ConsumerService.Type == "" {
		cfg.Notifications.ConsumerService.Type = "notification-consumer"
	}
	if cfg.Notifications.ConsumerService.GRPCHost == "" {
		cfg.Notifications.ConsumerService.GRPCHost = nr.EventConsumerServiceGRPCHost
	}
	if cfg.Notifications.ConsumerService.GRPCPort == 0 {
		cfg.Notifications.ConsumerService.GRPCPort = nr.EventConsumerServiceGRPCPort
	}
	if cfg.Notifications.ConsumerService.RESTHost == "" {
		cfg.Notifications.ConsumerService.RESTHost = nr.EventConsumerServiceRESTHost
	}
	if cfg.Notifications.ConsumerService.RESTPort == 0 {
		cfg.Notifications.ConsumerService.RESTPort = nr.EventConsumerServiceRESTPort
	}

	log.Info("Configured notification aggregation service",
		"id", cfg.Notifications.AggregationService.ID,
		"grpc_host", cfg.Notifications.AggregationService.GRPCHost,
		"grpc_port", cfg.Notifications.AggregationService.GRPCPort)
	log.Info("Configured notification consumer service",
		"id", cfg.Notifications.ConsumerService.ID,
		"grpc_host", cfg.Notifications.ConsumerService.GRPCHost,
		"grpc_port", cfg.Notifications.ConsumerService.GRPCPort)

	return cfg
}

// buildDiscoveryServices constructs the discovery services list from config.
// Exported for testing.
func buildDiscoveryServices(cfg types.Config) []map[string]any {
	discoveryServices := []map[string]any{
		{
			"id":   "storage-service",
			"name": "Storage Service",
			"type": "storage",
			"endpoints": map[string]any{
				"grpc": map[string]any{
					"host": "",
					"port": 8011,
					"path": "/",
					"tls":  false,
				},
				"rest": map[string]any{
					"host": "",
					"port": 8012,
					"path": "/",
					"tls":  false,
				},
			},
		},
	}

	if cfg.Notifications.Enabled != nil && *cfg.Notifications.Enabled {
		if cfg.Notifications.AggregationService.GRPCHost != "" {
			aggService := map[string]any{
				"id":   cfg.Notifications.AggregationService.ID,
				"name": cfg.Notifications.AggregationService.Name,
				"type": cfg.Notifications.AggregationService.Type,
				"endpoints": map[string]any{
					"grpc": map[string]any{
						"host": cfg.Notifications.AggregationService.GRPCHost,
						"port": cfg.Notifications.AggregationService.GRPCPort,
						"path": "/",
						"tls":  false,
					},
					"rest": map[string]any{
						"host": cfg.Notifications.AggregationService.RESTHost,
						"port": cfg.Notifications.AggregationService.RESTPort,
						"path": "/",
						"tls":  false,
					},
				},
			}
			discoveryServices = append(discoveryServices, aggService)
			log.Info("Added notification aggregation service to discovery", "id", cfg.Notifications.AggregationService.ID)
		}

		if cfg.Notifications.ConsumerService.GRPCHost != "" {
			consService := map[string]any{
				"id":   cfg.Notifications.ConsumerService.ID,
				"name": cfg.Notifications.ConsumerService.Name,
				"type": cfg.Notifications.ConsumerService.Type,
				"endpoints": map[string]any{
					"grpc": map[string]any{
						"host": cfg.Notifications.ConsumerService.GRPCHost,
						"port": cfg.Notifications.ConsumerService.GRPCPort,
						"path": "/",
						"tls":  false,
					},
					"rest": map[string]any{
						"host": cfg.Notifications.ConsumerService.RESTHost,
						"port": cfg.Notifications.ConsumerService.RESTPort,
						"path": "/",
						"tls":  false,
					},
				},
			}
			discoveryServices = append(discoveryServices, consService)
			log.Info("Added notification consumer service to discovery", "id", cfg.Notifications.ConsumerService.ID)
		}
	}

	return discoveryServices
}

// deepMerge merges src into dst recursively. When both sides contain maps,
// keys are merged; non-map values in src replace dst.
func deepMerge(dst, src map[string]any) map[string]any {
	if dst == nil && src == nil {
		return nil
	}
	if dst == nil {
		// shallow copy src
		out := map[string]any{}
		for k, v := range src {
			out[k] = v
		}
		return out
	}
	if src == nil {
		return dst
	}
	for k, v := range src {
		if dv, ok := dst[k]; ok {
			dm, dok := dv.(map[string]any)
			sm, sok := v.(map[string]any)
			if dok && sok {
				dst[k] = deepMerge(dm, sm)
				continue
			}
		}
		dst[k] = v
	}
	return dst
}
