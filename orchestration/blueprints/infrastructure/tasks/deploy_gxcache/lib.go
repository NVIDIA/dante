// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_gxcache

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
	types "github.com/nvidia/dante/src/dante/tasks/deploy_gxcache/types"
)

const (
	TaskName    = "deploy-gxcache"
	Description = "Deploys GXCache service via Helm chart"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing deploy-gxcache")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DeployGxcache,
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
		log.Notice("skipping gxcache deploy step")
		return r, nil
	}

	// Determine storage class with priority: task config > deploy-storage-classes > empty (helm default)
	storageClassName := cfg.StorageClass.Name
	if storageClassName == "" && r.DeployStorageClasses != nil && r.DeployStorageClasses.DefaultStorageClass != "" {
		storageClassName = r.DeployStorageClasses.DefaultStorageClass
		log.Info("Using storage class from deploy-storage-classes task", "storageClass", storageClassName)
	}
	// If still empty, leave it empty to use helm chart default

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

	secretName := cfg.RegistrySecret.Name
	server := cfg.RegistrySecret.Server
	username := cfg.RegistrySecret.Username
	args := map[string]string{
		"docker-server":   server,
		"docker-username": username,
		"docker-password": t.clients.NGC.APIKey,
	}
	if err := k.CreateSecret(kubectl.CreateSecretRequest{
		Name:       secretName,
		Namespace:  cfg.Namespace,
		SecretType: "docker-registry",
		Args:       args,
	}); err != nil {
		return r, fmt.Errorf("failed to create docker-registry secret %s: %w", secretName, err)
	}
	log.Notice("OK: Create Secret", "name", secretName, "namespace", cfg.Namespace, "type", "docker-registry")

	// Ensure repo is added and authenticated for NGC NVCF BYOC
	if err := h.RepoAdd(helm.RepoAddRequest{
		Name:     "",
		URL:      cfg.Repo,
		Username: "$oauthtoken",
		Password: t.clients.NGC.APIKey,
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

	// Build node selector from user-provided values
	// Note: Helm 3.x treats null as zero value, so we don't pre-set any defaults
	nodeSelector := map[string]any{}
	for k, v := range cfg.NodeSelector {
		nodeSelector[k] = v
	}
	// Helm merges maps with chart defaults; ensure node-type is explicit so we
	// don't inherit a default like node-type=compute when targeting gxcache.
	if _, hasNodeType := nodeSelector["node-type"]; !hasNodeType {
		if nodeGroup, ok := nodeSelector["node-group"].(string); ok && nodeGroup != "" {
			nodeSelector["node-type"] = nodeGroup
		}
	}

	// Pass registry secret to required values by default (can be overridden by cfg.Values)
	values := map[string]any{
		"webhook": map[string]any{
			"nodeSelector": nodeSelector,
			"deployment": map[string]any{
				"secret": cfg.RegistrySecret.Name,
			},
			"client": map[string]any{
				"config": map[string]any{
					"tls": map[string]any{
						"enabled": false,
					},
				},
			},
			"metrics": map[string]any{
				"enabled": false,
			},
		},
		"service": map[string]any{
			"nodeSelector": nodeSelector,
			"deployment": map[string]any{
				"imageSecret": cfg.RegistrySecret.Name,
			},
			"vault": map[string]any{
				"enabled": false,
			},
			"kns": map[string]any{
				"enabled": true,
				"keyset": map[string]any{
					"endpoint": "https://notary-service.nvcf.nvidia.com",
					"api":      "/.well-known/jwks.json",
				},
			},
			"persistence": buildPersistenceConfig(storageClassName),
			"metrics": map[string]any{
				"enabled": false,
			},
		},
	}
	// merge user overrides (user overrides win)
	values = tasks.DeepMerge(values, cfg.Values)

	// Write values.yaml to work directory
	valuesPath := filepath.Join(workDir, "values.yaml")
	if err := dante_yaml.WriteYAMLFile(valuesPath, values); err != nil {
		return r, fmt.Errorf("failed to write values.yaml: %w", err)
	}
	log.Notice("Wrote values.yaml", "path", valuesPath)

	log.Notice("Installing Helm chart", "name", cfg.Name, "chart", localChartPath, "namespace", cfg.Namespace, "version", cfg.Version)
	if err := h.Install(helm.InstallRequest{
		Name:       cfg.Name,
		RepoPath:   localChartPath,
		Namespace:  cfg.Namespace,
		Version:    "", // Version already pulled, don't specify again
		ValuesPath: valuesPath,
		Wait:       true,
	}); err != nil {
		return r, fmt.Errorf("failed to install gxcache chart: %w", err)
	}

	r.DeployGxcache = &types.Result{}
	return r, nil
}

// buildPersistenceConfig constructs the persistence configuration, only including storageClass if set.
func buildPersistenceConfig(storageClassName string) map[string]any {
	persistence := map[string]any{
		"enabled":    true,
		"accessMode": "ReadWriteOnce",
		"size":       "20Gi",
	}
	if storageClassName != "" {
		persistence["storageClass"] = storageClassName
	}
	return persistence
}
