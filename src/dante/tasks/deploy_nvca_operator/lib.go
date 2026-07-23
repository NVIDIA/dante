// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nvca_operator

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nvcf"
	dante_yaml "github.com/nvidia/dante/src/dante/pkg/yaml"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nvca_operator/types"
)

const (
	TaskName    = "deploy-nvca-operator"
	Description = "Deploys NVCA operator to cluster"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing deploy-nvca-operator")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DeployNvcaOperator,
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
		log.Notice("skipping nvca-operator deploy step")
		return r, nil
	}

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

	// Create docker registry secret for image pulls
	if *cfg.Secrets.Create {
		if cfg.Secrets.Password == "" {
			return r, fmt.Errorf("secrets.password is required when secrets.create is true")
		}
		if err := k.CreateSecret(kubectl.CreateSecretRequest{
			Name:       cfg.Secrets.Name,
			Namespace:  cfg.Namespace,
			SecretType: "docker-registry",
			Args: map[string]string{
				"docker-server":   cfg.Secrets.RegistryHost,
				"docker-username": cfg.Secrets.Username,
				"docker-password": cfg.Secrets.Password,
			},
		}); err != nil {
			return r, fmt.Errorf("failed to create secret %s in namespace %s: %w", cfg.Secrets.Name, cfg.Namespace, err)
		}
		log.Notice("OK: Created image pull secret", "namespace", cfg.Namespace, "secret", cfg.Secrets.Name)
	}

	// Add helm repo with NGC auth
	if err := h.RepoAdd(helm.RepoAddRequest{
		Name:     "",
		URL:      cfg.Repo,
		Username: "$oauthtoken",
		Password: t.clients.NGC.APIKey,
	}); err != nil {
		return r, fmt.Errorf("failed to add helm repo %s: %w", cfg.Repo, err)
	}

	// Prepare workdir
	workDir := cfg.WorkDir
	if err := os.MkdirAll(workDir, 0755); err != nil {
		return r, fmt.Errorf("failed to create work directory %s: %w", workDir, err)
	}
	log.Notice("Created work directory", "path", workDir)

	// Pull chart locally (untar)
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

	// Resolve local chart path
	chartName := cfg.Chart
	if i := strings.LastIndex(cfg.Chart, "/"); i >= 0 {
		chartName = cfg.Chart[i+1:]
	}
	localChartPath := filepath.Join(workDir, chartName)

	// Build values.yaml: merge user-provided values with auto-populated BYOC fields (if provided)
	values := map[string]any{}

	// Check if self-managed mode
	if !*cfg.SelfManaged {
		if cfg.ClusterServiceKey == "" || cfg.ClusterID == "" {
			return r, fmt.Errorf("cluster service key and cluster id required to register with control plane")
		}

		var ncaID string
		if t.workflowConf.NGC.Org != "" {
			c := nvcf.NewClient(t.clients.NVCF, t.clients.NGC, r)
			if orgInfo, err := c.GetOrgInfo(nvcf.GetOrgInfoRequest{}); err == nil {
				ncaID = orgInfo.NCAId
			} else {
				log.Warn("Failed to fetch NCA ID from NGC org; continuing without ncaID", "error", err)
			}
		}

		// Add BYOC-related fields
		byocVals := map[string]any{
			"clusterID": cfg.ClusterID,
			"ngcConfig": map[string]any{
				"serviceKey": cfg.ClusterServiceKey,
				"username":   "$oauthtoken",
			},
		}
		if ncaID != "" {
			byocVals["ncaID"] = ncaID
		}
		values = tasks.DeepMerge(values, byocVals)
	}

	// Add imagePullSecrets if secret was created
	if *cfg.Secrets.Create {
		imagePullSecretsVals := map[string]any{
			"imagePullSecrets": []map[string]string{
				{"name": cfg.Secrets.Name},
			},
		}
		values = tasks.DeepMerge(values, imagePullSecretsVals)
	}

	// Merge user overrides last to ensure they win
	values = tasks.DeepMerge(values, cfg.Values)

	// Write values.yaml to work directory
	valuesPath := filepath.Join(workDir, "values.yaml")
	if err := dante_yaml.WriteYAMLFile(valuesPath, values); err != nil {
		return r, fmt.Errorf("failed to write values.yaml: %w", err)
	}
	log.Notice("Wrote values.yaml", "path", valuesPath)

	// Install nvca-operator
	log.Notice("Installing Helm chart", "name", cfg.Name, "chart", localChartPath, "namespace", cfg.Namespace, "version", cfg.Version)
	if err := h.Install(helm.InstallRequest{
		Name:           cfg.Name,
		RepoPath:       localChartPath,
		Namespace:      cfg.Namespace,
		Version:        "", // already pulled
		ValuesPath:     valuesPath,
		Wait:           true,
		TimeoutSeconds: 900,
		Debug:          true,
	}); err != nil {
		emitDiagnostics(k, cfg.Namespace)
		return r, fmt.Errorf("failed to install nvca-operator chart: %w", err)
	}

	// Wait for pods running
	if err := waitForAllPodsRunning(k, cfg.Namespace, 900, 5); err != nil {
		emitDiagnostics(k, cfg.Namespace)
		return r, err
	}

	// Wait for nvca-system namespace and service (unless skip_wait is true)
	if !*cfg.SkipWait {
		// Wait for nvca-system namespace to be created by the operator
		log.Notice("Waiting for nvca-system namespace to be created")
		if err := waitForNamespace(k, "nvca-system", 300, 5); err != nil {
			return r, fmt.Errorf("failed waiting for nvca-system namespace: %w", err)
		}
		log.Notice("nvca-system namespace is ready")

		// Wait for nvca service to be created in nvca-system namespace
		log.Notice("Waiting for nvca service to be created")
		if err := waitForService(k, "nvca-system", "nvca", 300, 5); err != nil {
			return r, fmt.Errorf("failed waiting for nvca service: %w", err)
		}
		log.Notice("nvca service exists")

		// Wait for nvca service to have endpoints (pod is ready to receive traffic)
		log.Notice("Waiting for nvca service to have endpoints (webhook ready)")
		if err := waitForServiceEndpoints(k, "nvca-system", "nvca", 300, 5); err != nil {
			return r, fmt.Errorf("failed waiting for nvca service endpoints: %w", err)
		}
		log.Notice("nvca service has endpoints, webhook is ready")

		// Wait after endpoints are ready to ensure stability
		log.Notice("Waiting after nvca endpoints ready", "duration", cfg.WaitAfter)
		time.Sleep(cfg.WaitAfter)
	} else {
		log.Notice("Skipping wait for nvca-system namespace and service (skip_wait=true)")
	}

	r.DeployNvcaOperator = &types.Result{}
	return r, nil
}

// waitForAllPodsRunning waits until all pods in the namespace are Running or Succeeded.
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
			time.Sleep(pollInterval)
			continue
		}
		allReady := true
		for _, p := range pods {
			status, err := k.GetPodStatus(namespace, p.Metadata.Name)
			if err != nil {
				allReady = false
				continue
			}
			if status != "Running" && status != "Succeeded" {
				allReady = false
				// Fast-fail if we detect image pull errors
				stdout, _, _ := k.Exec("get", "pod", p.Metadata.Name, "-n", namespace, "-o", "jsonpath={.status.containerStatuses[*].state.waiting.reason}")
				reason := strings.TrimSpace(string(stdout))
				if reason == "ImagePullBackOff" || reason == "ErrImagePull" {
					msgOut, _, _ := k.Exec("get", "pod", p.Metadata.Name, "-n", namespace, "-o", "jsonpath={.status.containerStatuses[*].state.waiting.message}")
					emitDiagnostics(k, namespace)
					return fmt.Errorf("pod %s stuck in %s: %s", p.Metadata.Name, reason, strings.TrimSpace(string(msgOut)))
				}
			}
		}
		if allReady {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("pods not ready in namespace %s within timeout", namespace)
		}
		time.Sleep(pollInterval)
	}
}

// waitForNamespace waits until a namespace exists
func waitForNamespace(k kubectl.Client, namespace string, timeoutSeconds int, pollIntervalSeconds int) error {
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	pollInterval := time.Duration(pollIntervalSeconds) * time.Second

	log.Debug("Waiting for namespace to exist", "namespace", namespace, "timeout_seconds", timeoutSeconds)

	for {
		// Check if namespace exists
		stdout, _, err := k.Exec("get", "namespace", namespace)
		if err == nil && len(stdout) > 0 {
			log.Debug("Namespace exists", "namespace", namespace)
			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("namespace %s did not appear within %d seconds", namespace, timeoutSeconds)
		}

		log.Debug("Namespace not found yet, waiting...", "namespace", namespace)
		time.Sleep(pollInterval)
	}
}

// waitForService waits until a service exists in a namespace
func waitForService(k kubectl.Client, namespace string, serviceName string, timeoutSeconds int, pollIntervalSeconds int) error {
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	pollInterval := time.Duration(pollIntervalSeconds) * time.Second

	log.Debug("Waiting for service to exist", "namespace", namespace, "service", serviceName, "timeout_seconds", timeoutSeconds)

	for {
		// Check if service exists
		stdout, _, err := k.Exec("get", "service", serviceName, "-n", namespace)
		if err == nil && len(stdout) > 0 {
			log.Debug("Service exists", "namespace", namespace, "service", serviceName)
			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("service %s in namespace %s did not appear within %d seconds", serviceName, namespace, timeoutSeconds)
		}

		log.Debug("Service not found yet, waiting...", "namespace", namespace, "service", serviceName)
		time.Sleep(pollInterval)
	}
}

// waitForServiceEndpoints waits until a service has at least one endpoint (pod ready to receive traffic)
func waitForServiceEndpoints(k kubectl.Client, namespace string, serviceName string, timeoutSeconds int, pollIntervalSeconds int) error {
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	pollInterval := time.Duration(pollIntervalSeconds) * time.Second

	log.Debug("Waiting for service endpoints", "namespace", namespace, "service", serviceName, "timeout_seconds", timeoutSeconds)

	for {
		// Get endpoints for the service using jsonpath to extract addresses
		stdout, _, err := k.Exec("get", "endpoints", serviceName, "-n", namespace, "-o", "jsonpath={.subsets[*].addresses[*].ip}")
		if err == nil && len(strings.TrimSpace(string(stdout))) > 0 {
			log.Debug("Service has endpoints", "namespace", namespace, "service", serviceName, "endpoints", strings.TrimSpace(string(stdout)))
			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("service %s in namespace %s has no endpoints within %d seconds", serviceName, namespace, timeoutSeconds)
		}

		log.Debug("Service has no endpoints yet, waiting...", "namespace", namespace, "service", serviceName)
		time.Sleep(pollInterval)
	}
}

// emitDiagnostics prints useful debug info when Helm install fails.
func emitDiagnostics(k kubectl.Client, namespace string) {
	if so, se, err := k.Exec("get", "pods", "-n", namespace, "-o", "wide"); err == nil {
		log.Debug(string(so))
	} else {
		log.Warn("kubectl get pods failed", "stderr", string(se))
	}
	if so, se, err := k.Exec("get", "events", "-n", namespace, "--sort-by=.metadata.creationTimestamp"); err == nil {
		log.Debug(string(so))
	} else {
		log.Warn("kubectl get events failed", "stderr", string(se))
	}
}
