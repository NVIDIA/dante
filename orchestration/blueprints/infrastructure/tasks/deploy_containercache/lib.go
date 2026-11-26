// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_containercache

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
	types "github.com/nvidia/dante/src/dante/tasks/deploy_containercache/types"
)

const (
	TaskName    = "deploy-containercache"
	Description = "Deploys container cache service via Helm"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing deploy-containercache")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DeployContainercache,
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
		log.Notice("skipping containercache deploy step")
		return r, nil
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

	// Optional: create StorageClass (AWS EBS) before install
	if cfg.StorageClass.Enabled {
		manifest := fmt.Sprintf(`apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata:
  name: %s
provisioner: ebs.csi.aws.com
volumeBindingMode: WaitForFirstConsumer
parameters:
  type: %s
  encrypted: "true"`, cfg.StorageClass.Name, cfg.StorageClass.Type)
		_, se, err := k.ExecWithStdin(strings.NewReader(manifest), "apply", "-f", "-")
		if err != nil {
			return r, fmt.Errorf("failed to create StorageClass %s: %w\nstderr: %s", cfg.StorageClass.Name, err, se)
		}
		log.Notice("OK: Create StorageClass", "name", cfg.StorageClass.Name)
	}

	// Optional: ensure AWS EBS CSI driver is installed and running
	if cfg.CheckEBSCSIDriver {
		// 1) check if the driver components exist (deployment and daemonset)
		_, _, err := k.Exec("get", "deployment", "ebs-csi-controller", "-n", "kube-system")
		if err != nil {
			return r, fmt.Errorf("EBS CSI controller not found in kube-system; aborting containercache deploy")
		}
		_, _, err = k.Exec("get", "daemonset", "ebs-csi-node", "-n", "kube-system")
		if err != nil {
			return r, fmt.Errorf("EBS CSI node daemonset not found in kube-system; aborting containercache deploy")
		}

		// 2) wait for both to be ready
		rolloutTimeout := fmt.Sprintf("%ds", cfg.EBSCSIRolloutTimeoutSeconds)
		_, se, err := k.Exec("rollout", "status", "deployment/ebs-csi-controller", "-n", "kube-system", "--timeout", rolloutTimeout)
		if err != nil {
			return r, fmt.Errorf("EBS CSI controller not ready within timeout: %w\nstderr: %s", err, se)
		}
		_, se, err = k.Exec("rollout", "status", "daemonset/ebs-csi-node", "-n", "kube-system", "--timeout", rolloutTimeout)
		if err != nil {
			return r, fmt.Errorf("EBS CSI node daemonset not ready within timeout: %w\nstderr: %s", err, se)
		}
		log.Notice("EBS CSI driver is installed and ready")
	}

	// Always add helm repo (idempotent)
	if err := h.RepoAdd(helm.RepoAddRequest{
		Name:     "",
		URL:      cfg.Repo,
		Username: username,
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

	// Build default values mirroring provided values.yaml; allow overrides via cfg.Values
	values := map[string]any{
		"affinity": map[string]any{
			"nodeAffinity": map[string]any{
				"preferredDuringSchedulingIgnoredDuringExecution": []any{
					map[string]any{
						"weight": 100,
						"preference": map[string]any{
							"matchExpressions": []any{
								map[string]any{
									"key":      "node-type",
									"operator": "In",
									"values":   []any{"compute"},
								},
							},
						},
					},
				},
			},
		},
		"replicaCount": cfg.ReplicaCount,
		"images": map[string]any{
			"server":       "nvcr.io/nvidia/nvcf-byoc/nvcf-container-cache:v1.1.31",
			"exporter":     "nginx/nginx-prometheus-exporter:1.0",
			"certificates": "nvcr.io/nvidia/nvcf-byoc/nvcf-proxy-tls-certs:1.2.0",
			"secrets":      []any{cfg.RegistrySecret.Name},
		},
		"cache": map[string]any{
			"keyStorageSize": "50m",
			"maxSize":        "180g",
			"inactive":       "1d",
			"valid":          "1h",
		},
		"persistentVolumeClaim": map[string]any{
			"sizeGB":           100,
			"storageClassName": "gp2",
			"sizeProxyGB":      100,
		},
		"service": map[string]any{
			"type": "NodePort",
			"port": 30345,
		},
		"metrics": map[string]any{
			"enabled":                    false,
			"cacheMetricsStorageSize":    "300m",
			"throughputHistogramBuckets": "25000000, 30000000, 35000000, 40000000, 50000000, 60000000, 80000000, 100000000",
		},
		"traces": map[string]any{
			"enabled": false,
		},
		"nucleus": map[string]any{
			"enabled": false,
		},
		"podAnnotations": map[string]any{},
		"podLabels":      map[string]any{},
		"vault": map[string]any{
			"enabled": false,
		},
	}

	// If storage class name is provided in config, prefer it in values
	if cfg.StorageClass.Name != "" {
		if pvc, ok := values["persistentVolumeClaim"].(map[string]any); ok {
			pvc["storageClassName"] = cfg.StorageClass.Name
		}
	}

	// deep-merge user overrides (user overrides win, recursively)
	values = tasks.DeepMerge(values, cfg.Values)
	normalizeContainerCacheScheduling(values)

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
		return r, fmt.Errorf("failed to install containercache chart: %w", err)
	}

	// After a successful Helm install, validate that all pods in the namespace are running
	if err := waitForAllPodsRunning(k, cfg.Namespace, 600, 5); err != nil {
		emitDiagnostics(k, cfg.Namespace, cfg.Name)
		return r, err
	}

	r.DeployContainercache = &types.Result{}
	return r, nil
}

// deepMerge merges src into dst recursively. When both sides contain maps,
// keys are merged; non-map values in src replace dst.
// (local deepMerge removed in favor of shared tasks.DeepMerge)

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

func normalizeContainerCacheScheduling(values map[string]any) {
	selector := asMap(values["nodeSelector"])
	if len(selector) == 0 {
		selector = selectorFromNodeAffinity(values)
	}

	if len(selector) > 0 {
		values["nodeSelector"] = selector
	}
}

func selectorFromNodeAffinity(values map[string]any) map[string]any {
	affinity := asMap(values["affinity"])
	nodeAffinity := asMap(affinity["nodeAffinity"])
	required := asMap(nodeAffinity["requiredDuringSchedulingIgnoredDuringExecution"])
	terms := asSlice(required["nodeSelectorTerms"])
	for _, term := range terms {
		termMap := asMap(term)
		expressions := asSlice(termMap["matchExpressions"])
		for _, exp := range expressions {
			expMap := asMap(exp)
			key, _ := expMap["key"].(string)
			operator, _ := expMap["operator"].(string)
			if key != "node-group" || operator != "In" {
				continue
			}
			valuesAny := asSlice(expMap["values"])
			if len(valuesAny) == 0 {
				continue
			}
			if nodeGroup, ok := valuesAny[0].(string); ok && nodeGroup != "" {
				return map[string]any{"node-group": nodeGroup}
			}
		}
	}
	return nil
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
	case []string:
		out := make([]any, 0, len(vv))
		for _, item := range vv {
			out = append(out, item)
		}
		return out
	default:
		return nil
	}
}
