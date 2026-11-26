// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_memcached

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_yaml "github.com/nvidia/dante/src/dante/pkg/yaml"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_memcached/types"
)

const (
	TaskName    = "deploy-memcached"
	Description = "Deploys memcached via the bitnami Helm chart"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing deploy-memcached")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DeployMemcached,
	}
	return &t, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	cfg := t.conf
	if cfg.Skip {
		log.Notice("skipping memcached deploy step")
		return r, nil
	}

	if cfg.Name == "" {
		cfg.Name = "memcached-service-r3"
	}
	if cfg.Namespace == "" {
		cfg.Namespace = "omni-streaming"
	}
	if cfg.Chart == "" {
		cfg.Chart = "bitnami/memcached"
	}

	h := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	if err := k.CreateNamespace(kubectl.CreateNamespaceRequest{Namespace: cfg.Namespace}); err != nil {
		return r, fmt.Errorf("failed to create namespace %s: %w", cfg.Namespace, err)
	}
	log.Notice("OK: Create Namespace", "namespace", cfg.Namespace)

	if cfg.Repo != "" {
		if err := h.RepoAdd(helm.RepoAddRequest{
			Name: "bitnami",
			URL:  cfg.Repo,
		}); err != nil {
			return r, fmt.Errorf("failed to add helm repo %s: %w", cfg.Repo, err)
		}
	}

	if err := os.MkdirAll(cfg.WorkDir, 0755); err != nil {
		return r, fmt.Errorf("failed to create work directory %s: %w", cfg.WorkDir, err)
	}

	defaultValues := map[string]any{
		"args": []string{"/run.sh", "-m 10240m", "-I 1024m"},
		"image": map[string]any{
			"registry":   "docker.io",
			"repository": "bitnamilegacy/memcached",
			"tag":        "1.6.39-debian-12-r0",
		},
		"resources": map[string]any{
			"limits":   map[string]any{"memory": "20Gi", "cpu": "4"},
			"requests": map[string]any{"memory": "10Gi", "cpu": "2"},
		},
		"replicaCount": 1,
		"architecture": "high-availability",
		"service":      map[string]any{"clusterIP": "None"},
		"extraEnvVars": []map[string]any{
			{"name": "MEMCACHED_MAX_CONNECTIONS", "value": "2000"},
			{"name": "MEMCACHED_THREADS", "value": "8"},
		},
		"nodeSelector":   map[string]any{},
		"tolerations":    []any{},
		"affinity":       map[string]any{},
		"podAnnotations": map[string]any{},
	}
	values := deepMerge(defaultValues, cfg.Values)

	valuesPath := filepath.Join(cfg.WorkDir, "values.yaml")
	if err := dante_yaml.WriteYAMLFile(valuesPath, values); err != nil {
		return r, fmt.Errorf("failed to write values.yaml: %w", err)
	}
	log.Notice("Wrote values.yaml", "path", valuesPath)

	log.Notice("Installing Helm chart", "name", cfg.Name, "chart", cfg.Chart, "namespace", cfg.Namespace, "version", cfg.Version)
	if err := h.Install(helm.InstallRequest{
		Name:       cfg.Name,
		RepoPath:   cfg.Chart,
		Namespace:  cfg.Namespace,
		Version:    cfg.Version,
		ValuesPath: valuesPath,
		Wait:       true,
	}); err != nil {
		return r, fmt.Errorf("failed to install memcached chart: %w", err)
	}

	r.DeployMemcached = &types.Result{}
	return r, nil
}

func deepMerge(dst, src map[string]any) map[string]any {
	if dst == nil && src == nil {
		return nil
	}
	if dst == nil {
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
