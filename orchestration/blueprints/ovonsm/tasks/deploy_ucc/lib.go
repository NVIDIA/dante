// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_ucc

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
	types "github.com/nvidia/dante/src/dante/tasks/deploy_ucc/types"
)

const (
	TaskName    = "deploy-ucc"
	Description = "Deploys UCC to Kubernetes cluster"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing deploy-ucc")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DeployUcc,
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
		log.Notice("skipping ucc deploy step")
		return r, nil
	}

	// Determine storage class with priority: task config > deploy-storage-classes > empty (helm default)
	storageClassName := cfg.StorageClass.Name
	if storageClassName == "" && r.DeployStorageClasses != nil && r.DeployStorageClasses.DefaultStorageClass != "" {
		storageClassName = r.DeployStorageClasses.DefaultStorageClass
		log.Info("Using storage class from deploy-storage-classes task", "storageClass", storageClassName)
	}
	// If still empty, leave it empty to use helm chart default

	// Determine NGC credential with fallback: prefer task NGCRegistryKey, else client APIKey
	ngcPassword := cfg.NGCRegistryKey
	if ngcPassword == "" {
		ngcPassword = t.clients.NGC.APIKey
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

	// Always create docker-registry secret (idempotent)
	secretName := cfg.RegistrySecret.Name
	server := cfg.RegistrySecret.Server
	username := cfg.RegistrySecret.Username
	args := map[string]string{
		"docker-server":   server,
		"docker-username": username,
		"docker-password": ngcPassword,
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

	// Always add helm repo (idempotent)
	if err := h.RepoAdd(helm.RepoAddRequest{
		Name:     "",
		URL:      cfg.Repo,
		Username: username,
		Password: ngcPassword,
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

	// Build persistence config, only including storageClass if set
	persistence := map[string]any{
		"enabled":    true,
		"accessMode": "ReadWriteOnce",
		"size":       "20Gi",
	}
	if storageClassName != "" {
		persistence["storageClass"] = storageClassName
	}

	values := map[string]any{
		"webhook": map[string]any{
			"nodeSelector": map[string]any{
				"node-type": "compute",
			},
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
			"nodeSelector": map[string]any{
				"node-type": "compute",
			},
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
			"persistence": persistence,
			"metrics": map[string]any{
				"enabled": false,
			},
		},
	}
	// deep-merge user overrides (user overrides win, recursively)
	values = tasks.DeepMerge(values, cfg.Values)
	normalizeComponentScheduling(values, "webhook")
	normalizeComponentScheduling(values, "service")
	normalizeRootScheduling(values)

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
		return r, fmt.Errorf("failed to install ucc chart: %w", err)
	}

	// After a successful Helm install, validate that all pods in the namespace are running
	if err := waitForAllPodsRunning(k, cfg.Namespace, 600, 5); err != nil {
		emitDiagnostics(k, cfg.Namespace, cfg.Name)
		return r, err
	}

	r.DeployUcc = &types.Result{}
	return r, nil
}

// waitForAllPodsRunning waits until all pods in the given namespace are in Running or Succeeded state.
// timeoutSeconds defines the overall timeout, pollIntervalSeconds defines the polling cadence.
func waitForAllPodsRunning(k kubectl.Client, namespace string, timeoutSeconds int, pollIntervalSeconds int) error {
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	pollInterval := time.Duration(pollIntervalSeconds) * time.Second

	for {
		pods, err := k.ListPods(namespace)
		if err != nil {
			return fmt.Errorf("failed to list pods in namespace %s: %w", namespace, err)
		}

		if len(pods) == 0 {
			if time.Now().After(deadline) {
				return fmt.Errorf("no pods found in namespace %s within timeout", namespace)
			}
			log.Debug("No pods yet; waiting", "namespace", namespace)
			time.Sleep(pollInterval)
			continue
		}

		allReady := true
		notReady := []string{}
		for _, p := range pods {
			status, err := k.GetPodStatus(namespace, p.Metadata.Name)
			if err != nil {
				allReady = false
				notReady = append(notReady, fmt.Sprintf("%s:unknown", p.Metadata.Name))
				continue
			}
			if status != "Running" && status != "Succeeded" {
				allReady = false
				notReady = append(notReady, fmt.Sprintf("%s:%s", p.Metadata.Name, status))
			}
		}

		if allReady {
			log.Notice("All pods running", "namespace", namespace)
			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("pods not ready in namespace %s within timeout: %s", namespace, strings.Join(notReady, ", "))
		}

		log.Debug("Waiting for pods to be running", "namespace", namespace, "notReady", strings.Join(notReady, ", "))
		time.Sleep(pollInterval)
	}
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

func normalizeComponentScheduling(values map[string]any, componentName string) {
	component := ensureMap(values, componentName)
	deployment := ensureMap(component, "deployment")

	selector := firstNonEmptyMap(
		asMap(deployment["nodeSelector"]),
		asMap(component["nodeSelector"]),
	)
	if len(selector) > 0 {
		component["nodeSelector"] = selector
		deployment["nodeSelector"] = selector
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

func firstNonEmptyMap(candidates ...map[string]any) map[string]any {
	for _, c := range candidates {
		if len(c) > 0 {
			return c
		}
	}
	return nil
}

func normalizeRootScheduling(values map[string]any) {
	service := ensureMap(values, "service")
	selector := firstNonEmptyMap(asMap(values["nodeSelector"]), asMap(service["nodeSelector"]))
	if len(selector) > 0 {
		values["nodeSelector"] = selector
	}
}
