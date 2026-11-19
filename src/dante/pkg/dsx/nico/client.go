// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
	"os"
	"path/filepath"
	"sort"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"gopkg.in/yaml.v3"
)

// Client owns all third-party tool usage for the DSX NICo tasks.
type Client struct {
	helperPodImage nicotypes.HelperPodImage
	chartRegistry  charttypes.Config
	kubeconfigPath string
	sshClient      dante_ssh.Client
	remote         bool
	adminSession   *adminSession
}

// NewClient creates a NICo client bound to one Kubernetes cluster.
func NewClient(kubeconfigPath string) Client {
	return Client{kubeconfigPath: kubeconfigPath}
}

// NewRemoteClient creates a NICo client whose filesystem, Helm, kubectl, and
// installer operations run through an existing SSH connection.
func NewRemoteClient(sshClient dante_ssh.Client, kubeconfigPath string) Client {
	return Client{kubeconfigPath: kubeconfigPath, sshClient: sshClient, remote: true}
}

// RunScript executes an arbitrary shell script against this client's target
// (over SSH when remote, locally otherwise), streaming its output into the
// active task report. Intended for callers outside this package (e.g.
// pkg/dsx/eventbus) that need to run bespoke, non-Helm shell logic using the
// same connection this client already owns, without duplicating SSH/local
// exec plumbing.
func (c Client) RunScript(script string, env map[string]string) error {
	return c.runBashWithEnv("", script, env)
}

// RunScriptCapture is RunScript's non-streaming counterpart: it returns the
// script's combined output instead of writing it into the active task
// report, for callers that need to parse a result (e.g. a token, a secret,
// a check's pass/fail body) rather than just observe success/failure.
func (c Client) RunScriptCapture(script string, env map[string]string) (string, error) {
	if c.remote {
		return c.remoteScriptCapture(c.withRemoteKubeconfig(script), env)
	}
	return c.runBashOutputWithEnv("", script, env)
}

// Configure validates the checkout and resolves the conventional site values files.
func (c Client) Configure(req ConfigureRequest) (ConfigureResult, error) {
	result := ConfigureResult{}
	if c.remote {
		return c.configureRemote(req)
	}
	root, err := filepath.Abs(strings.TrimSpace(req.SourcePath))
	if err != nil {
		return result, fmt.Errorf("resolve NICo source path: %w", err)
	}
	if info, statErr := os.Stat(root); statErr != nil || !info.IsDir() {
		return result, fmt.Errorf("NICo source path is not a directory: %s", root)
	}
	if _, err := os.Stat(filepath.Join(root, "helm", "Chart.yaml")); err != nil {
		return result, fmt.Errorf("NICo source path does not contain helm/Chart.yaml: %s", root)
	}

	configDir := strings.TrimSpace(req.ConfigDirectory)
	if configDir == "" {
		configDir = filepath.Join(root, "helm-prereqs", "values")
	} else if !filepath.IsAbs(configDir) {
		configDir = filepath.Join(root, configDir)
	}

	// Allow the selected source revision's Flow layout without relaxing file checks.
	flowValues := strings.TrimSpace(req.FlowValuesPath)
	if flowValues == "" {
		flowValues = filepath.Join(filepath.FromSlash(FlowChartPath), "values.yaml")
	}
	if !filepath.IsAbs(flowValues) {
		flowValues = filepath.Join(root, flowValues)
	}
	result = ConfigureResult{
		SourcePath: root,
		Paths: ConfigPaths{
			Prerequisites: filepath.Join(filepath.Dir(configDir), "values.yaml"),
			Core:          filepath.Join(configDir, "nico-core.yaml"),
			REST:          filepath.Join(configDir, "nico-rest.yaml"),
			Flow:          flowValues,
			SiteAgent:     filepath.Join(configDir, "nico-site-agent.yaml"),
			MetalLB:       filepath.Join(configDir, "metallb-config.yaml"),
		},
	}

	if _, err := os.Stat(result.Paths.Flow); strings.TrimSpace(req.FlowValuesPath) == "" && err != nil {
		legacy := filepath.Join(root, filepath.FromSlash(LegacyFlowChartPath), "values.yaml")
		if _, legacyErr := os.Stat(legacy); legacyErr == nil {
			result.Paths.Flow = legacy
		}
	}

	if req.RequireAll {
		for name, path := range map[string]string{
			"prerequisites": result.Paths.Prerequisites,
			"core":          result.Paths.Core,
			"rest":          result.Paths.REST,
			"flow":          result.Paths.Flow,
			"site-agent":    result.Paths.SiteAgent,
			"metallb":       result.Paths.MetalLB,
		} {
			if _, err := os.Stat(path); err != nil {
				return ConfigureResult{}, fmt.Errorf("NICo %s configuration not found: %s", name, path)
			}
		}
	}

	return result, nil
}

// DeployPrerequisites runs the upstream prerequisites-only installation path.
// The upstream script remains authoritative for PKI, Vault, PostgreSQL, and
// External Secrets ordering. DANTE's exec wrapper makes this operation a
// recorded no-op in dry-run mode.
func (c Client) DeployPrerequisites(req PrerequisitesRequest) (PhaseResult, error) {
	if err := normalizePrerequisiteDownloads(&req); err != nil {
		return PhaseResult{}, err
	}
	if c.remote {
		root := strings.TrimSpace(req.SourcePath)
		if root == "" {
			return PhaseResult{}, fmt.Errorf("NICo source path is required")
		}
		installer := filepath.ToSlash(filepath.Join(root, "helm-prereqs", "setup.sh"))
		args := []string{installer, "-y", "--skip-core", "--skip-rest"}
		args = append(args, req.ExtraArgs...)
		script := prerequisiteInstallerScript(installer, args, req)
		if err := c.runBashWithEnv("", script, req.Environment); err != nil {
			return PhaseResult{}, fmt.Errorf("deploy NICo prerequisites on remote host: %w", err)
		}
		return PhaseResult{Phase: "prerequisites", Managed: true}, nil
	}
	root, err := filepath.Abs(strings.TrimSpace(req.SourcePath))
	if err != nil {
		return PhaseResult{}, fmt.Errorf("resolve NICo source path: %w", err)
	}
	script := filepath.Join(root, "helm-prereqs", "setup.sh")
	if _, err := os.Stat(script); err != nil {
		return PhaseResult{}, fmt.Errorf("NICo prerequisites installer not found: %s", script)
	}

	args := []string{script, "-y", "--skip-core", "--skip-rest"}
	args = append(args, req.ExtraArgs...)
	wrapped, environment, err := c.wrapChartScript(prerequisiteInstallerScript(script, args, req), req.Environment)
	if err != nil {
		return PhaseResult{}, err
	}
	cmd := dante_exec.Command("bash", "-c", wrapped)
	cmd.Dir = filepath.Dir(script)
	cmd.Env = filteredEnvironment(true)
	if c.kubeconfigPath != "" {
		cmd.Env = append(cmd.Env, "KUBECONFIG="+c.kubeconfigPath)
	}
	keys := make([]string, 0, len(environment))
	for key := range environment {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := environment[key]
		if dante_exec.DefaultExecMode == "dry-run" && isSensitiveEnvironmentKey(key) {
			value = "DRY_RUN_REDACTED"
		}
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	cmd.Stdout = log.StdoutStream()
	cmd.Stderr = log.StderrStream()
	if err := cmd.Run(); err != nil {
		return PhaseResult{}, fmt.Errorf("deploy NICo prerequisites: %w", err)
	}

	return PhaseResult{Phase: "prerequisites", Managed: true}, nil
}

// DeployChart performs an idempotent Helm install-or-upgrade.
func (c Client) DeployChart(req ChartRequest) (PhaseResult, error) {
	if c.remote {
		return c.deployChartRemote(req)
	}
	chartPath, err := filepath.Abs(strings.TrimSpace(req.ChartPath))
	if err != nil {
		return PhaseResult{}, fmt.Errorf("resolve NICo chart path: %w", err)
	}
	if _, err := os.Stat(filepath.Join(chartPath, "Chart.yaml")); err != nil {
		return PhaseResult{}, fmt.Errorf("NICo chart does not contain Chart.yaml: %s", chartPath)
	}
	valuesPath := strings.TrimSpace(req.ValuesPath)
	if valuesPath != "" {
		valuesPath, err = filepath.Abs(valuesPath)
		if err != nil {
			return PhaseResult{}, fmt.Errorf("resolve NICo values path: %w", err)
		}
		if _, err := os.Stat(valuesPath); err != nil {
			return PhaseResult{}, fmt.Errorf("NICo values file not found: %s", valuesPath)
		}
	}
	defaultValuesPath, cleanupDefaultValues, err := writeTemporaryHelmValues(req.DefaultValues)
	if err != nil {
		return PhaseResult{}, err
	}
	defer cleanupDefaultValues()
	k, err := kubectl.NewClient(kubectl.WithConfigPath(c.kubeconfigPath))
	if err != nil {
		return PhaseResult{}, err
	}
	for _, namespace := range req.RequiredNamespaces {
		namespace = strings.TrimSpace(namespace)
		if namespace == "" {
			continue
		}
		if err := k.CreateNamespace(kubectl.CreateNamespaceRequest{
			Namespace: namespace,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by": "Helm",
			},
			Annotations: map[string]string{
				"meta.helm.sh/release-name":      req.Name,
				"meta.helm.sh/release-namespace": req.Namespace,
			},
		}); err != nil {
			return PhaseResult{}, fmt.Errorf("create required NICo namespace %s: %w", namespace, err)
		}
	}

	h := helm.NewClient(helm.WithConfigPath(c.kubeconfigPath), helm.WithChartRegistry(c.chartRegistry))
	if err := h.Install(helm.InstallRequest{
		Name:              req.Name,
		RepoPath:          chartPath,
		Namespace:         req.Namespace,
		Version:           req.Version,
		DefaultValuesPath: defaultValuesPath,
		ValuesPath:        valuesPath,
		Values:            req.Values,
		Wait:              req.Wait,
		WaitJobs:          req.WaitJobs,
		TimeoutSeconds:    req.TimeoutSeconds,
	}); err != nil {
		return PhaseResult{}, err
	}

	return PhaseResult{
		Phase:      req.Name,
		Release:    req.Name,
		Namespace:  req.Namespace,
		ChartPath:  chartPath,
		ValuesPath: valuesPath,
		Managed:    true,
	}, nil
}

func writeTemporaryHelmValues(values map[string]any) (string, func(), error) {
	cleanup := func() {}
	if len(values) == 0 {
		return "", cleanup, nil
	}
	raw, err := yaml.Marshal(expandDottedValues(values))
	if err != nil {
		return "", cleanup, fmt.Errorf("encode NICo default Helm values: %w", err)
	}
	temp, err := os.CreateTemp("", "dante-nico-default-values-*.yaml")
	if err != nil {
		return "", cleanup, fmt.Errorf("create NICo default Helm values: %w", err)
	}
	path := temp.Name()
	cleanup = func() { _ = os.Remove(path) }
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		cleanup()
		return "", func() {}, fmt.Errorf("secure NICo default Helm values: %w", err)
	}
	if _, err := temp.Write(raw); err != nil {
		_ = temp.Close()
		cleanup()
		return "", func() {}, fmt.Errorf("write NICo default Helm values: %w", err)
	}
	if err := temp.Close(); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("close NICo default Helm values: %w", err)
	}
	return path, cleanup, nil
}

// Validate checks required NICo namespaces and exact workload and Service
// readiness gates. It returns structured namespace and per-resource evidence
// for task errors and lifecycle analysis reports.
func (c Client) Validate(req ValidationRequest) (ValidationResult, error) {
	if c.remote {
		return c.validateRemote(req)
	}
	k, err := kubectl.NewClient(kubectl.WithConfigPath(c.kubeconfigPath))
	if err != nil {
		return ValidationResult{}, err
	}
	result := ValidationResult{Passed: true, Namespaces: make([]NamespaceResult, 0, len(req.Namespaces))}
	for _, check := range req.Namespaces {
		pods, listErr := k.ListPods(check.Name)
		nsResult := NamespaceResult{Name: check.Name}
		switch {
		case listErr != nil:
			nsResult.Message = listErr.Error()
			nsResult.Passed = !check.Required
		case len(pods) == 0:
			nsResult.Message = "no pods found"
			nsResult.Passed = !check.Required
		default:
			for _, pod := range pods {
				status, statusErr := k.GetPodStatus(check.Name, pod.Metadata.Name)
				if statusErr != nil || status == "Succeeded" {
					continue
				}
				nsResult.PodCount++
				if status == "Running" {
					nsResult.ReadyPodCount++
				}
			}
			nsResult.Passed = (nsResult.PodCount > 0 && nsResult.ReadyPodCount == nsResult.PodCount) || !check.Required
			nsResult.Message = fmt.Sprintf("%d/%d pod(s) running", nsResult.ReadyPodCount, nsResult.PodCount)
		}
		if !nsResult.Passed {
			result.Passed = false
		}
		result.Namespaces = append(result.Namespaces, nsResult)
	}
	return result, nil
}

// RunHealthCheck executes NICo's authoritative cross-component health check.
// DANTE's exec wrapper records the operation without touching the cluster in dry-run.
func (c Client) RunHealthCheck(sourcePath string) error {
	if c.remote {
		root := strings.TrimSpace(sourcePath)
		script := filepath.ToSlash(filepath.Join(root, "helm-prereqs", "health-check.sh"))
		if err := c.runBash("", fmt.Sprintf("[ -f %s ] || { echo %s >&2; exit 1; }\ncd %s\nbash %s\n",
			shellQuote(script), shellQuote("NICo health check not found: "+script),
			shellQuote(filepath.ToSlash(filepath.Dir(script))), shellQuote(script))); err != nil {
			return fmt.Errorf("run NICo health check on remote host: %w", err)
		}
		return nil
	}
	root, err := filepath.Abs(strings.TrimSpace(sourcePath))
	if err != nil {
		return fmt.Errorf("resolve NICo source path: %w", err)
	}
	script := filepath.Join(root, "helm-prereqs", "health-check.sh")
	if _, err := os.Stat(script); err != nil {
		return fmt.Errorf("NICo health check not found: %s", script)
	}
	cmd := dante_exec.Command("bash", script)
	cmd.Dir = filepath.Dir(script)
	cmd.Env = filteredEnvironment(false)
	if c.kubeconfigPath != "" {
		cmd.Env = append(cmd.Env, "KUBECONFIG="+c.kubeconfigPath)
	}
	cmd.Stdout = log.StdoutStream()
	cmd.Stderr = log.StderrStream()
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("run NICo health check: %w", err)
	}
	return nil
}
