// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nvcf_control_plane

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"

	helm "github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_yaml "github.com/nvidia/dante/src/dante/pkg/yaml"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nvcf_control_plane/types"
	"github.com/nvidia/dante/src/dante/tasks/get_nvcf_api_key"
	get_nvcf_api_key_types "github.com/nvidia/dante/src/dante/tasks/get_nvcf_api_key/types"
)

const (
	TaskName    = "deploy-nvcf-control-plane"
	Description = "Deploys NVCF control plane services"
)

// defaultNamespaces matches the namespaces used in the root SelfHostedJustfile
var defaultNamespaces = map[string]string{
	"helm-nvcf-cassandra":           "cassandra-system",
	"helm-nvcf-openbao-server":      "vault-system",
	"helm-nvcf-nats":                "nats-system",
	"helm-nvcf-api-keys":            "api-keys",
	"helm-nvcf-sis":                 "sis",
	"helm-nvcf-ess-api":             "ess",
	"helm-nvcf-api":                 "nvcf",
	"helm-nvcf-invocation-service":  "nvcf",
	"helm-nvcf-grpc-proxy":          "nvcf",
	"helm-nvcf-notary-service":      "nvcf",
	"helm-admin-token-issuer-proxy": "api-keys",
}

type Task struct {
	conf         types.Config
	clients      tasks.ClientConfig
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DeployNvcfControlPlane,
		clients:      conf.Clients(),
		workflowConf: conf,
	}

	if t.conf.Skip {
		return t, nil
	}

	t.validateOptions()
	return t, nil
}

func (t *Task) validateOptions() {
	if t.conf.Registry.Host == "" {
		log.Suggestion("Registry host is required", &t.workflowConf, &t.workflowConf.Tasks.DeployNvcfControlPlane.Registry.Host, "nvcr.io")
	}
	if t.conf.Registry.Repository == "" {
		log.Suggestion("Registry repository is required", &t.workflowConf, &t.workflowConf.Tasks.DeployNvcfControlPlane.Registry.Repository, "your-ngc-org/your-repository")
	}
	if t.conf.Secrets.Create && t.conf.Secrets.Password == "" {
		log.Suggestion("Secret password is required when secrets.create is true", &t.workflowConf, &t.workflowConf.Tasks.DeployNvcfControlPlane.Secrets.Password, "nvapi-...")
	}

	// Suggest OpenBao sidecar image pull secret password if OpenBao is enabled
	if !t.conf.Charts.Openbao.ChartConfig.Disabled && t.conf.Charts.Openbao.SidecarImagePullSecret.Password == "" {
		log.Suggestion("OpenBao sidecar image pull secret password is required for NVCF API sidecars", &t.workflowConf, &t.workflowConf.Tasks.DeployNvcfControlPlane.Charts.Openbao.SidecarImagePullSecret.Password, "<your-ngc-api-key>")
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: DeployNvcfControlPlane skipped")
		return r, nil
	}

	// Use storage class from deploy-storage-classes task if available and not explicitly configured
	if t.conf.StorageClass == "" && r.DeployStorageClasses != nil && r.DeployStorageClasses.DefaultStorageClass != "" {
		t.conf.StorageClass = r.DeployStorageClasses.DefaultStorageClass
		log.Info("Using storage class from deploy-storage-classes task", "storageClass", t.conf.StorageClass)
	}

	// Fail fast if required configuration is missing
	if t.conf.Registry.Host == "" {
		return r, fmt.Errorf("registry host is required - please set tasks.deploy_nvcf_control_plane.registry.host in your workflow config")
	}
	if t.conf.Registry.Repository == "" {
		return r, fmt.Errorf("registry repository is required - please set tasks.deploy_nvcf_control_plane.registry.repository in your workflow config")
	}

	// Create working directory for helm values files
	if err := os.MkdirAll(t.conf.WorkingDir, 0755); err != nil {
		return r, fmt.Errorf("failed to create working directory %s: %w", t.conf.WorkingDir, err)
	}
	log.Debug("Created working directory", "path", t.conf.WorkingDir)

	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}
	helmClient := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)))

	// Login to the OCI registry
	if t.conf.Secrets.Username != "" && t.conf.Secrets.Password != "" {
		log.Info("Logging in to OCI registry", "registry", t.conf.Registry.Host)
		if err := helmClient.RegistryLogin(helm.RegistryLoginRequest{
			Registry: t.conf.Registry.Host,
			Username: t.conf.Secrets.Username,
			Password: t.conf.Secrets.Password,
		}); err != nil {
			return r, fmt.Errorf("failed to login to registry %s: %w", t.conf.Registry.Host, err)
		}
		log.Info("Successfully logged in to OCI registry")
	} else {
		log.Warn("Skipping registry login - credentials not provided")
	}

	// Define chart deployment order and configuration
	chartDeployments := []struct {
		name        string
		chartName   string
		releaseName string
		config      types.ChartConfig
	}{
		{"NATS", "helm-nvcf-nats", "nats", t.conf.Charts.Nats.ChartConfig},
		{"Cassandra", "helm-nvcf-cassandra", "cassandra", t.conf.Charts.Cassandra.ChartConfig},
		{"OpenBao", "helm-nvcf-openbao-server", "openbao-server", t.conf.Charts.Openbao.ChartConfig},
		{"API Keys", "helm-nvcf-api-keys", "", t.conf.Charts.APIKeys.ChartConfig},
		{"SIS", "helm-nvcf-sis", "", t.conf.Charts.SIS.ChartConfig},
		{"ESS", "helm-nvcf-ess-api", "", t.conf.Charts.ESS.ChartConfig},
		{"API", "helm-nvcf-api", "", t.conf.Charts.API.ChartConfig},
		{"Invocation", "helm-nvcf-invocation-service", "", t.conf.Charts.Invocation.ChartConfig},
		{"gRPC Proxy", "helm-nvcf-grpc-proxy", "", t.conf.Charts.GRPCProxy.ChartConfig},
		{"Notary", "helm-nvcf-notary-service", "notary-service", t.conf.Charts.Notary.ChartConfig},
		{"Admin Token Issuer Proxy", "helm-admin-token-issuer-proxy", "admin-token-issuer-proxy", t.conf.Charts.AdminTokenIssuerProxy.ChartConfig},
	}

	// Deploy each enabled chart
	for _, deployment := range chartDeployments {
		if deployment.config.Disabled {
			log.Info("Skipping disabled chart", "chart", deployment.name)
			continue
		}

		// Deploy the chart
		if err := t.deployChart(helmClient, k, deployment.chartName, deployment.releaseName, deployment.name, deployment.config); err != nil {
			return r, fmt.Errorf("failed to deploy %s: %w", deployment.name, err)
		}
	}

	log.Notice("OK: NVCF Control Plane deployed successfully")

	// Set up configuration for get-nvcf-api-key task
	openbaoNamespace := t.conf.Charts.Openbao.ChartConfig.Namespace
	if openbaoNamespace == "" {
		openbaoNamespace = defaultNamespaces["helm-nvcf-openbao-server"]
	}

	apiKeysNamespace := t.conf.Charts.APIKeys.ChartConfig.Namespace
	if apiKeysNamespace == "" {
		apiKeysNamespace = defaultNamespaces["helm-nvcf-api-keys"]
	}

	// Create a modified workflow config with get-nvcf-api-key configuration
	getAPIKeyConf := t.workflowConf
	baseKey := t.workflowConf.Tasks.GetNvcfApiKey
	duration := baseKey.Duration
	if duration == "" {
		duration = "168h"
	}
	scopes := baseKey.Scopes
	if len(scopes) == 0 {
		scopes = []string{"invoke_function", "list_functions", "queue_details", "list_functions_details"}
	}
	getAPIKeyConf.Tasks.GetNvcfApiKey = get_nvcf_api_key_types.Config{
		Skip:                false,
		RegistryHost:        t.conf.Registry.Host,
		RegistryRepository:  t.conf.Registry.Repository,
		Duration:            duration,
		ClearBeforeGenerate: baseKey.ClearBeforeGenerate,
		SkipGenerateKey:     baseKey.SkipGenerateKey,
		Secrets: get_nvcf_api_key_types.SecretsConfig{
			Create:   t.conf.Secrets.Create,
			Name:     t.conf.Secrets.Name,
			Username: t.conf.Secrets.Username,
			Password: t.conf.Secrets.Password,
		},
		OpenbaoNamespace: openbaoNamespace,
		APIKeysNamespace: apiKeysNamespace,
		Scopes:           scopes,
	}

	// Call get-nvcf-api-key task to generate tokens
	getAPIKeyTask, err := get_nvcf_api_key.InitTask(getAPIKeyConf)
	if err != nil {
		return r, fmt.Errorf("failed to initialize get-nvcf-api-key task: %w", err)
	}

	r, err = getAPIKeyTask.Run(r)
	if err != nil {
		return r, fmt.Errorf("failed to get NVCF API keys: %w", err)
	}

	r.DeployNvcfControlPlane = &types.Result{}
	return r, nil
}

func (t Task) createImagePullSecret(k kubectl.Client, namespace string) error {
	// Create namespace if it doesn't exist
	if err := k.CreateNamespace(kubectl.CreateNamespaceRequest{
		Namespace: namespace,
	}); err != nil {
		return fmt.Errorf("failed to create namespace %s: %w", namespace, err)
	}

	// Create docker registry secret
	if err := k.CreateSecret(kubectl.CreateSecretRequest{
		Name:       t.conf.Secrets.Name,
		Namespace:  namespace,
		SecretType: "docker-registry",
		Args: map[string]string{
			"docker-server":   t.conf.Registry.Host,
			"docker-username": t.conf.Secrets.Username,
			"docker-password": t.conf.Secrets.Password,
		},
	}); err != nil {
		return fmt.Errorf("failed to create secret in %s: %w", namespace, err)
	}

	log.Debug("Created image pull secret", "namespace", namespace, "secret", t.conf.Secrets.Name)
	return nil
}

func (t Task) buildHelmValues(config types.ChartConfig, chartName string) map[string]any {
	log.Debug("Building Helm values", "chart", chartName, "registry_host", t.conf.Registry.Host, "registry_repo", t.conf.Registry.Repository)

	// Start with chart-specific base values
	values, hasSpecificConfig := t.prepChartSpecificValues(chartName, config)
	if !hasSpecificConfig {
		// Inject node selector if configured
		values = map[string]any{}
		if len(config.NodeSelector) > 0 {
			values["nodeSelector"] = config.NodeSelector
		}

		// Inject registry configuration
		values["image"] = map[string]any{
			"registry":   t.conf.Registry.Host,
			"repository": t.conf.Registry.Repository,
		}
	}

	// Deep merge user-provided values overrides (user values win)
	values = deepMerge(values, config.ValuesOverrides)

	return values
}

func (t Task) deployChart(helmClient helm.Client, k kubectl.Client, chartName, releaseName, displayName string, config types.ChartConfig) error {
	if releaseName == "" {
		releaseName = chartName
	}

	// Apply default namespace if not set
	namespace := config.Namespace
	if namespace == "" {
		namespace = defaultNamespaces[chartName]
		log.Debug("Using default namespace for chart", "chart", displayName, "namespace", namespace)
	}

	log.Info("Deploying chart", "chart", displayName, "namespace", namespace)

	// Create namespace and image pull secret if needed
	if t.conf.Secrets.Create {
		if err := t.createImagePullSecret(k, namespace); err != nil {
			return fmt.Errorf("failed to create image pull secret: %w", err)
		}
	}

	// Build Helm values
	values := t.buildHelmValues(config, chartName)

	// Write values to a YAML file for more reliable passing to Helm
	// Using --set-json for complex nested structures can be unreliable.
	valuesFile := filepath.Join(t.conf.WorkingDir, fmt.Sprintf("%s-values.yaml", chartName))
	if err := dante_yaml.WriteYAMLFile(valuesFile, values); err != nil {
		return fmt.Errorf("failed to write values file: %w", err)
	}

	log.Debug("Wrote Helm values to file", "chart", chartName, "file", valuesFile)

	// Build chart reference (OCI format) and pull locally
	chartRef := fmt.Sprintf("oci://%s/%s/%s", t.conf.Registry.Host, t.conf.Registry.Repository, chartName)

	log.Info("Pulling Helm chart", "chart", displayName, "ref", chartRef, "version", config.Version, "destination", t.conf.WorkingDir)
	if err := helmClient.Pull(helm.PullRequest{
		Chart:       chartRef,
		Version:     config.Version,
		Destination: t.conf.WorkingDir,
		Untar:       true,
	}); err != nil {
		return fmt.Errorf("failed to pull helm chart: %w", err)
	}
	log.Info("Successfully pulled Helm chart", "chart", displayName)

	// Build local chart path
	localChartPath := filepath.Join(t.conf.WorkingDir, chartName)

	// Use helm upgrade --install from local chart
	log.Info("Installing/upgrading chart", "chart", displayName, "path", localChartPath)
	if err := helmClient.Install(helm.InstallRequest{
		Name:           releaseName,
		RepoPath:       localChartPath,
		Namespace:      namespace,
		Version:        "", // already pulled with specific version
		ValuesPath:     valuesFile,
		Wait:           true,
		WaitJobs:       true,
		TimeoutSeconds: 900, // 15 minutes
	}); err != nil {
		return fmt.Errorf("failed to install/upgrade chart: %w", err)
	}

	log.Info("Successfully deployed", "chart", displayName)
	return nil
}

func (t Task) GetName() string {
	return TaskName
}

// prepChartSpecificValues returns chart-specific base values configuration
func (t Task) prepChartSpecificValues(chartName string, config types.ChartConfig) (map[string]any, bool) {
	switch chartName {
	case "helm-nvcf-cassandra":
		cassandraGlobal := map[string]any{
			"imagePullSecrets": []map[string]string{{"name": t.conf.Secrets.Name}},
			"jobs": map[string]any{
				"imagePullSecrets": []map[string]string{
					{"name": t.conf.Secrets.Name},
				},
			},
			"security": map[string]any{
				"allowInsecureImages": true,
			},
		}
		// Only set storageClass if explicitly configured (empty string uses cluster default)
		if t.conf.StorageClass != "" {
			cassandraGlobal["defaultStorageClass"] = t.conf.StorageClass
		}
		values := map[string]any{
			"cassandra": map[string]any{
				"global":       cassandraGlobal,
				"replicaCount": 1,
				// When Cloudwatch is on, the OTEL injector hooks into startup probe in the container
				// This causes it to take longer than the default 5s for the JVM to start
				// Default it to 30 on our overrides
				"startupProbe": map[string]any{
					"periodSeconds":  30,
					"timeoutSeconds": 30,
				},
				"nodeSelector": config.NodeSelector,
				"persistence": map[string]any{
					"size": "10Gi",
				},
				"migrations": map[string]any{
					"image": map[string]string{
						"registry":   t.conf.Registry.Host,
						"repository": fmt.Sprintf("%s/nvcf-cassandra-migrations", t.conf.Registry.Repository),
					},
				},
				"initialization": map[string]any{
					"image": map[string]string{
						"registry":   t.conf.Registry.Host,
						"repository": fmt.Sprintf("%s/alpine-k8s", t.conf.Registry.Repository),
					},
				},
				"image": map[string]any{
					"registry":   t.conf.Registry.Host,
					"repository": fmt.Sprintf("%s/bitnami-cassandra", t.conf.Registry.Repository),
				},
				"dynamicSeedDiscovery": map[string]any{
					"image": map[string]string{
						"registry":   t.conf.Registry.Host,
						"repository": fmt.Sprintf("%s/bitnami-cassandra", t.conf.Registry.Repository),
					},
				},
			},
		}
		return values, true
	case "helm-nvcf-openbao-server":
		// Build sidecar image pull secret from config
		// Format: username:password, then base64 encode
		credString := fmt.Sprintf("%s:%s",
			t.conf.Charts.Openbao.SidecarImagePullSecret.Username,
			t.conf.Charts.Openbao.SidecarImagePullSecret.Password)
		sidecarSecretValue := base64.StdEncoding.EncodeToString([]byte(credString))

		migrationsEnv := []map[string]string{
			{
				"name":  "DEFAULT_CASSANDRA_PASSWORD",
				"value": "ch@ng3m3",
			},
			{
				"name":  "NVCF_API_SIDECARS_IMAGE_PULL_SECRET",
				"value": sidecarSecretValue,
			},
			{
				// Fix issue with admin issuer proxy admin tokens
				"name":  "ADMIN_CLIENT_ID",
				"value": "ncp",
			},
		}

		// Merge user-provided node selectors (user values take precedence)
		nodeSelector := map[string]string{}
		for k, v := range config.NodeSelector {
			nodeSelector[k] = v
		}

		values := map[string]any{
			"openbao": map[string]any{
				"global": map[string]any{
					"imagePullSecrets": []map[string]string{
						{"name": t.conf.Secrets.Name},
					},
				},
				"replicas": 1,
				"migrations": map[string]any{
					"env": migrationsEnv,
					"image": map[string]string{
						"registry":   t.conf.Registry.Host,
						"repository": fmt.Sprintf("%s/nvcf-openbao-migrations", t.conf.Registry.Repository),
					},
					"issuerDiscovery": map[string]bool{
						"enabled": true,
					},
				},
				"injector": map[string]any{
					"image": map[string]string{
						"registry":   t.conf.Registry.Host,
						"repository": fmt.Sprintf("%s/oss-vault-k8s", t.conf.Registry.Repository),
					},
					"agentImage": map[string]string{
						"registry":   t.conf.Registry.Host,
						"repository": fmt.Sprintf("%s/nvcf-openbao", t.conf.Registry.Repository),
					},
					"nodeSelector": nodeSelector,
				},
				"server": map[string]any{
					"image": map[string]string{
						"registry":   t.conf.Registry.Host,
						"repository": fmt.Sprintf("%s/nvcf-openbao", t.conf.Registry.Repository),
					},
					"nodeSelector": nodeSelector,
					"dataStorage": func() map[string]any {
						ds := map[string]any{"size": "10Gi"}
						// Only set storageClass if explicitly configured (empty/null uses cluster default)
						if t.conf.StorageClass != "" {
							ds["storageClass"] = t.conf.StorageClass
						}
						return ds
					}(),
					"extraContainers": []map[string]any{
						{
							"name":  "auto-unseal-sidecar",
							"image": fmt.Sprintf("%s/%s/nvcf-openbao:2.2.2-nv-1", t.conf.Registry.Host, t.conf.Registry.Repository),
							"volumeMounts": []map[string]any{
								{
									"name":      "openbao-server-unseal",
									"mountPath": "/vault/userconfig/unseal",
									"readOnly":  true,
								},
							},
							"command": []string{"/bin/sh", "-c"},
							"args": []string{
								`echo "Starting auto-unseal monitor..."
echo http://$HOSTNAME:8200
export BAO_ADDR=http://$HOSTNAME:8200
while true; do
  if [ -f /vault/userconfig/unseal/unseal_key ]; then
    UNSEAL_KEY=$(cat /vault/userconfig/unseal/unseal_key)
    if [ ! -z "$UNSEAL_KEY" ]; then
        bao operator unseal $UNSEAL_KEY
        sleep 60
        continue
    else
      echo "Unseal key is empty, waiting..."
    fi
  else
    echo "Unseal key file not found, waiting..."
  fi
  sleep 10
done`,
							},
						},
					},
				},
			},
		}
		return values, true
	case "helm-nvcf-nats":
		nodeSelector := map[string]string{}
		for k, v := range config.NodeSelector {
			nodeSelector[k] = v
		}

		values := map[string]any{
			"nats": map[string]any{
				"global": map[string]any{
					"image": map[string]any{
						"pullSecretNames": []string{t.conf.Secrets.Name},
					},
				},
				"config": func() map[string]any {
					cfg := map[string]any{
						"cluster": map[string]any{
							"replicas": 3,
						},
					}
					// Only set storageClassName if explicitly configured (empty uses chart default)
					if t.conf.StorageClass != "" {
						cfg["jetstream"] = map[string]any{
							"fileStore": map[string]any{
								"pvc": map[string]any{
									"storageClassName": t.conf.StorageClass,
								},
							},
						}
					}
					return cfg
				}(),
				"container": map[string]any{
					"image": map[string]string{
						"registry":   t.conf.Registry.Host,
						"repository": fmt.Sprintf("%s/nats-server", t.conf.Registry.Repository),
					},
				},
				"reloader": map[string]any{
					"image": map[string]string{
						"registry":   t.conf.Registry.Host,
						"repository": fmt.Sprintf("%s/nats-server-config-reloader", t.conf.Registry.Repository),
					},
				},
				"natsBox": map[string]any{
					"container": map[string]any{
						"image": map[string]string{
							"registry":   t.conf.Registry.Host,
							"repository": fmt.Sprintf("%s/nats-box", t.conf.Registry.Repository),
						},
					},
				},
				"nkeyJob": map[string]any{
					"image": map[string]string{
						"registry":   t.conf.Registry.Host,
						"repository": fmt.Sprintf("%s/alpine-k8s", t.conf.Registry.Repository),
					},
				},
				"podTemplate": map[string]any{
					"merge": map[string]any{
						"spec": map[string]any{
							"nodeSelector": nodeSelector,
						},
					},
				},
			},
		}
		return values, true
	case "helm-nvcf-api":
		var registryCredentials []map[string]any

		// Process each asset type and build credentials list
		assets := []struct {
			secret        types.AssetSecret
			artifactTypes []string
		}{
			{t.conf.Charts.API.InitialAssetSecrets.Container, []string{"CONTAINER"}},
			{t.conf.Charts.API.InitialAssetSecrets.Helm, []string{"HELM"}},
			{t.conf.Charts.API.InitialAssetSecrets.Models, []string{"MODEL", "RESOURCE"}},
		}

		for _, asset := range assets {
			// Skip if hostname is not configured
			if asset.secret.Hostname == "" {
				continue
			}

			// Base64 encode the password
			encodedPassword := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("%s:%s", asset.secret.Username, asset.secret.Password)))

			cred := map[string]any{
				"registryHostname": asset.secret.Hostname,
				"artifactTypes":    asset.artifactTypes,
				"secret": map[string]string{
					"name":  asset.secret.Name,
					"value": encodedPassword,
				},
			}

			// Add tags if provided
			if len(asset.secret.Tags) > 0 {
				cred["tags"] = asset.secret.Tags
			} else {
				cred["tags"] = []string{}
			}
			cred["description"] = asset.secret.Description

			registryCredentials = append(registryCredentials, cred)
		}

		// Build accountBootstrap configuration
		accountBootstrap := map[string]any{
			"accountName": "nvcf-default",
			"image": map[string]any{
				"registry":   "nvcr.io",
				"repository": fmt.Sprintf("%s/alpine-k8s", t.conf.Registry.Repository),
				"tag":        "1.30.12",
				"pullPolicy": "IfNotPresent",
			},
			"limits": map[string]any{
				"maxFunctions":     t.conf.Charts.API.AccountBootstrapLimits.MaxFunctions,
				"maxTasks":         t.conf.Charts.API.AccountBootstrapLimits.MaxTasks,
				"maxTelemetries":   t.conf.Charts.API.AccountBootstrapLimits.MaxTelemetries,
				"maxRegistryCreds": t.conf.Charts.API.AccountBootstrapLimits.MaxRegistryCreds,
			},
		}
		if len(registryCredentials) > 0 {
			accountBootstrap["registryCredentials"] = registryCredentials
		}
		values := map[string]any{
			"imagePullSecrets": []map[string]string{
				{"name": t.conf.Secrets.Name},
			},
			"accountBootstrap": accountBootstrap,
			"image": map[string]string{
				"registry":   t.conf.Registry.Host,
				"repository": fmt.Sprintf("%s/strap", t.conf.Registry.Repository),
			},
			"env": map[string]any{
				"NVCF_NATS_REGION_PLACEMENT_TAG": t.conf.Charts.API.AccountBootstrapEnv.NatsRegionPlacementTag,
				"NVCF_SIDECARS_HOSTNAME":         t.conf.Charts.API.AccountBootstrapEnv.SidecarsHostname,
				"NVCF_SIDECARS_REPOSITORY":       t.conf.Charts.API.AccountBootstrapEnv.SidecarsRepository,
			},
		}

		values = map[string]any{"api": values}

		return values, true
	case "helm-nvcf-api-keys":
		// API Keys expects values nested under apikeys
		values := map[string]any{
			"apikeys": map[string]any{
				"imagePullSecrets": []map[string]string{
					{"name": t.conf.Secrets.Name},
				},
				"image": map[string]string{
					"registry":   t.conf.Registry.Host,
					"repository": fmt.Sprintf("%s/nv-api-keys", t.conf.Registry.Repository),
				},
			},
		}
		// Apply user-provided node selector if configured
		if len(config.NodeSelector) > 0 {
			apikeys := values["apikeys"].(map[string]any)
			apikeys["nodeSelector"] = config.NodeSelector
		}
		return values, true
	case "helm-nvcf-sis":
		// SIS expects values nested under sis and uses singular imagePullSecret with name key
		nodeSelector := config.NodeSelector

		sisValues := map[string]any{
			"imagePullSecret": map[string]string{
				"name": t.conf.Secrets.Name,
			},
			"image": map[string]string{
				"registry":   t.conf.Registry.Host,
				"repository": fmt.Sprintf("%s/spot", t.conf.Registry.Repository),
			},
			"nodeSelector": nodeSelector,
		}
		values := map[string]any{
			"sis": sisValues,
		}
		return values, true
	case "helm-nvcf-ess-api":
		// ESS expects values nested under sis and uses singular imagePullSecret with name key
		nodeSelector := config.NodeSelector

		sisValues := map[string]any{
			"imagePullSecrets": []map[string]string{
				{"name": t.conf.Secrets.Name},
			},
			"image": map[string]string{
				"registry":   t.conf.Registry.Host,
				"repository": fmt.Sprintf("%s/ess-api", t.conf.Registry.Repository),
			},
			"nodeSelector": nodeSelector,
		}
		values := map[string]any{
			"ess": sisValues,
		}
		return values, true
	case "helm-nvcf-notary-service":
		nodeSelector := config.NodeSelector

		sisValues := map[string]any{
			"imagePullSecrets": []map[string]string{
				{"name": t.conf.Secrets.Name},
			},
			"image": map[string]string{
				"registry":   t.conf.Registry.Host,
				"repository": fmt.Sprintf("%s/notary-service", t.conf.Registry.Repository),
			},
			"nodeSelector": nodeSelector,
		}
		values := map[string]any{
			"notary": sisValues,
		}
		return values, true
	case "helm-nvcf-invocation-service":
		nodeSelector := config.NodeSelector

		invocationValues := map[string]any{
			"imagePullSecrets": []map[string]string{
				{"name": t.conf.Secrets.Name},
			},
			"image": map[string]string{
				"registry":   t.conf.Registry.Host,
				"repository": fmt.Sprintf("%s/nvcf-invocation-service", t.conf.Registry.Repository),
			},
			"nodeSelector": nodeSelector,
		}
		values := map[string]any{
			"invocation": invocationValues,
		}
		return values, true
	case "helm-nvcf-grpc-proxy":
		nodeSelector := config.NodeSelector

		grpcValues := map[string]any{
			"imagePullSecrets": []map[string]string{
				{"name": t.conf.Secrets.Name},
			},
			"image": map[string]string{
				"registry":   t.conf.Registry.Host,
				"repository": fmt.Sprintf("%s/nvcf-grpc-proxy", t.conf.Registry.Repository),
			},
			"nodeSelector": nodeSelector,
		}
		values := map[string]any{
			"grpcproxy": grpcValues,
		}
		return values, true
	case "helm-admin-token-issuer-proxy":
		nodeSelector := config.NodeSelector

		proxyValues := map[string]any{
			"fullnameOverride": "admin-token-issuer-proxy",
			"image": map[string]string{
				"registry":   t.conf.Registry.Host,
				"repository": fmt.Sprintf("%s/admin-token-issuer-proxy", t.conf.Registry.Repository),
			},
			"imagePullSecrets": []map[string]string{
				{"name": t.conf.Secrets.Name},
			},
			"nodeSelector": nodeSelector,
			// Disable Gateway API HTTPRoute - requires CRDs that may not be installed
			"gateway": map[string]any{
				"enabled": false,
			},
		}
		values := map[string]any{
			"adminIssuerProxy": proxyValues,
		}
		return values, true
	default:
		log.Debug("Chart not marked for specific value overrides, continuing with base config", "chart", chartName)
		return nil, false
	}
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
