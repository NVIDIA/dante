// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_ddcs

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
	types "github.com/nvidia/dante/src/dante/tasks/deploy_ddcs/types"
)

const (
	TaskName    = "deploy-ddcs"
	Description = "Deploys DDCS service via Helm chart"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing deploy-ddcs")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DeployDdcs,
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
		log.Notice("skipping ddcs deploy step")
		return r, nil
	}

	// Defaults
	if cfg.Name == "" {
		cfg.Name = "ddcs"
	}
	if cfg.Namespace == "" {
		cfg.Namespace = "ddcs"
	}
	if cfg.Chart == "" {
		cfg.Chart = "omniverse/ddcs"
	}

	// Determine NGC credential with fallback: prefer task NGCRegistryKey, else client APIKey
	ngcPassword := cfg.NGCRegistryKey
	if ngcPassword == "" {
		ngcPassword = t.clients.NGC.APIKey
	}

	// Determine storage class with priority: task config > deploy-storage-classes > empty (helm default)
	storageClassName := cfg.StorageClass.Name
	if storageClassName == "" && r.DeployStorageClasses != nil && r.DeployStorageClasses.DefaultStorageClass != "" {
		storageClassName = r.DeployStorageClasses.DefaultStorageClass
		log.Info("Using storage class from deploy-storage-classes task", "storageClass", storageClassName)
	}
	// If still empty, leave it empty to use helm chart default

	// Helm and kubectl clients with kubeconfig derived from prior tasks
	// Reduce retries to avoid very long waits on repeated timeouts
	h := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)), helm.WithRetries(1))
	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	// Ensure target namespace exists
	if err := k.CreateNamespace(kubectl.CreateNamespaceRequest{Namespace: cfg.Namespace}); err != nil {
		return r, fmt.Errorf("failed to create namespace %s: %w", cfg.Namespace, err)
	}
	log.Notice("OK: Create Namespace", "namespace", cfg.Namespace)

	// Optional: ensure nvcr.io docker-registry secret exists (idempotent)
	if cfg.RegistrySecret.Enabled {
		secretName := cfg.RegistrySecret.Name
		server := cfg.RegistrySecret.Server
		// Skip if secret already exists
		if _, _, err := k.Exec("get", "secret", secretName, "-n", cfg.Namespace); err == nil {
			log.Notice("OK: Reuse Secret", "name", secretName, "namespace", cfg.Namespace)
		} else {
			args := map[string]string{
				"docker-server":   server,
				"docker-username": "$oauthtoken",
				"docker-password": ngcPassword,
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

	// Ensure repo is added and authenticated for NGC
	if cfg.Repo != "" {
		if err := h.RepoAdd(helm.RepoAddRequest{
			Name:     "",
			URL:      cfg.Repo,
			Username: "$oauthtoken",
			Password: ngcPassword,
		}); err != nil {
			return r, fmt.Errorf("failed to add helm repo %s: %w", cfg.Repo, err)
		}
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

	// Pass registry secret to required values by default (can be overridden by cfg.Values)
	values := map[string]any{
		"replicas": 1,
		"image": map[string]any{
			"pullSecrets": []map[string]any{
				{
					"name": cfg.RegistrySecret.Name,
				},
			},
		},
		"cluster": map[string]any{
			"selfAntiAffinity": false,
			"affinity": map[string]any{
				"nodeAffinity": map[string]any{
					"preferredDuringSchedulingIgnoredDuringExecution": []map[string]any{
						{
							"weight": 100,
							"preference": map[string]any{
								"matchExpressions": []map[string]any{
									{
										"key":      "node-type",
										"operator": "In",
										"values": []string{
											"compute",
										},
									},
								},
							},
						},
					},
				},
				"podAntiAffinity": map[string]any{
					"preferredDuringSchedulingIgnoredDuringExecution": []map[string]any{
						{
							"weight": 5,
							"podAffinityTerm": map[string]any{
								"labelSelector": map[string]any{
									"matchExpressions": []map[string]any{
										{
											"key":      "ddcs",
											"operator": "In",
											"values": []string{
												"kvnode",
											},
										},
									},
								},
								"topologyKey": "kubernetes.io/hostname",
							},
						},
					},
				},
			},
			"container": map[string]any{
				"resources": map[string]any{
					"requests": map[string]any{
						"memory": "28Gi",
					},
				},
				"storage": map[string]any{
					"volume": buildVolumeConfig(storageClassName),
				},
				"settings": map[string]any{
					"storageLimit": "412G",
					"engine": map[string]any{
						"sys.cache_size":             "16G",
						"sys.block_cache_size":       "10G",
						"cf.max_write_buffer_number": 128,
					},
				},
			},
		},
		"monitoring": map[string]any{
			"enabled":          false,
			"prometheusAlerts": false,
		},
	}
	// deep-merge user overrides (user overrides win, recursively)
	values = deepMerge(values, cfg.Values)
	normalizeClusterScheduling(values)

	// Write values.yaml to work directory
	valuesPath := filepath.Join(workDir, "values.yaml")
	if err := dante_yaml.WriteYAMLFile(valuesPath, values); err != nil {
		return r, fmt.Errorf("failed to write values.yaml: %w", err)
	}
	log.Notice("Wrote values.yaml", "path", valuesPath)

	log.Notice("Installing Helm chart", "name", cfg.Name, "chart", localChartPath, "namespace", cfg.Namespace, "version", cfg.Version)
	if err := h.Install(helm.InstallRequest{
		Name:           cfg.Name,
		RepoPath:       localChartPath,
		Namespace:      cfg.Namespace,
		Version:        "", // Version already pulled, don't specify again
		ValuesPath:     valuesPath,
		Wait:           true,
		TimeoutSeconds: 600,
		Debug:          true,
	}); err != nil {
		// Emit diagnostics to help root-cause Helm timeouts
		emitDiagnostics(k, cfg.Namespace, cfg.Name)
		return r, fmt.Errorf("failed to install ddcs chart: %w", err)
	}

	r.DeployDdcs = &types.Result{}
	return r, nil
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

// emitDiagnostics attempts to print useful debug info when Helm install fails.
func emitDiagnostics(k kubectl.Client, namespace, release string) {
	// Pods overview
	if so, se, err := k.Exec("get", "pods", "-n", namespace, "-o", "wide"); err == nil {
		log.Debug(string(so))
	} else {
		log.Warn("kubectl get pods failed", "stderr", string(se))
	}

	// PVCs overview
	if so, se, err := k.Exec("get", "pvc", "-n", namespace); err == nil {
		log.Debug(string(so))
	} else {
		log.Warn("kubectl get pvc failed", "stderr", string(se))
	}

	// Events (may be noisy but valuable)
	if so, se, err := k.Exec("get", "events", "-n", namespace, "--sort-by=.metadata.creationTimestamp"); err == nil {
		log.Debug(string(so))
	} else {
		log.Warn("kubectl get events failed", "stderr", string(se))
	}

	// Describe up to 3 non-running pods
	pods, err := k.ListPods(namespace)
	if err == nil {
		shown := 0
		for _, p := range pods {
			if shown >= 3 {
				break
			}
			status, err := k.GetPodStatus(namespace, p.Metadata.Name)
			if err != nil {
				continue
			}
			if status != "Running" && status != "Succeeded" {
				if so, se, err := k.Exec("describe", "pod", p.Metadata.Name, "-n", namespace); err == nil {
					log.Debug(string(so))
					shown++
				} else {
					log.Warn("kubectl describe pod failed", "pod", p.Metadata.Name, "stderr", string(se))
				}
			}
		}
	}
}

// buildVolumeConfig constructs the volume configuration, only including storageClassName if set.
func buildVolumeConfig(storageClassName string) map[string]any {
	volume := map[string]any{
		"size": "500Gi",
	}
	if storageClassName != "" {
		volume["storageClassName"] = storageClassName
	}
	return volume
}

func normalizeClusterScheduling(values map[string]any) {
	cluster := ensureMap(values, "cluster")
	container := ensureMap(cluster, "container")

	selector := firstNonEmptyMap(
		asMap(container["nodeSelector"]),
		asMap(cluster["nodeSelector"]),
	)
	if len(selector) > 0 {
		cluster["nodeSelector"] = selector
		container["nodeSelector"] = selector
	}

	defaultTolerations := defaultNoScheduleToleration(selector)
	tolerations := firstNonEmptySlice(
		asSlice(container["tolerations"]),
		asSlice(cluster["tolerations"]),
		defaultTolerations,
	)
	if len(tolerations) > 0 {
		cluster["tolerations"] = tolerations
		container["tolerations"] = tolerations
	}
}

func ensureMap(root map[string]any, key string) map[string]any {
	if m, ok := root[key].(map[string]any); ok {
		return m
	}
	m := map[string]any{}
	root[key] = m
	return m
}

func asMap(v any) map[string]any {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	return m
}

func asSlice(v any) []any {
	switch vv := v.(type) {
	case []any:
		return vv
	case []map[string]any:
		out := make([]any, 0, len(vv))
		for _, item := range vv {
			out = append(out, item)
		}
		return out
	default:
		return nil
	}
}

func firstNonEmptyMap(candidates ...map[string]any) map[string]any {
	for _, c := range candidates {
		if len(c) > 0 {
			return c
		}
	}
	return nil
}

func firstNonEmptySlice(candidates ...[]any) []any {
	for _, c := range candidates {
		if len(c) > 0 {
			return c
		}
	}
	return nil
}

func defaultNoScheduleToleration(selector map[string]any) []any {
	if selector == nil {
		return nil
	}
	nodeGroup, ok := selector["node-group"].(string)
	if !ok || nodeGroup == "" {
		return nil
	}
	return []any{
		map[string]any{
			"key":      "node-group",
			"operator": "Equal",
			"value":    nodeGroup,
			"effect":   "NoSchedule",
		},
	}
}
