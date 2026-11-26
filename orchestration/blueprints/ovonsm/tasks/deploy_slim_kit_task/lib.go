// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_slim_kit_task

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"embed"
	"encoding/json"
	"encoding/pem"
	"io/fs"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	"github.com/nvidia/dante/src/dante/pkg/streamer"
	dante_yaml "github.com/nvidia/dante/src/dante/pkg/yaml"
	"github.com/nvidia/dante/src/dante/tasks"
	deploy_gpu_operator "github.com/nvidia/dante/src/dante/tasks/deploy_gpu_operator/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_slim_kit_task/types"
)

const (
	TaskName           = "deploy-slim-kit-task"
	Description        = "Deploys one or more slim Kit pod Helm manifests to an existing Kubernetes cluster"
	valuesFileName     = "values.yaml"
	helmRenderFileName = "helm-rendered.yaml"
)

//go:embed all:chart
var embeddedChart embed.FS

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing deploy-slim-kit-task")

	// Copy the task-specific workflow config once during initialization.
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DeploySlimKitTask,
	}
	return &t, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	cfg := t.conf
	if cfg.Skip {
		log.Notice("skipping deploy-slim-kit-task")
		return r, nil
	}

	ctx := stats.StartTrace("deploy_slim_kit_task_execution",
		stats.WithDescription("Duration of deploy-slim-kit-task execution"),
		stats.WithTraceUnit("s"))
	success := false
	defer func() {
		stats.StopTrace(ctx,
			stats.Attribute{Key: "task", Value: TaskName},
			stats.Attribute{Key: "namespace", Value: cfg.Namespace},
			stats.Attribute{Key: "success", Value: success})
	}()

	runCounter := stats.NewCounter("deploy_slim_kit_task_runs",
		stats.WithDescription("Number of deploy-slim-kit-task executions"))
	runCounter.Record(ctx, 1,
		stats.Attribute{Key: "task", Value: TaskName},
		stats.Attribute{Key: "namespace", Value: cfg.Namespace})

	replicasGauge := stats.NewGauge("deploy_slim_kit_task_requested_replicas",
		stats.WithDescription("Requested replica count for deploy-slim-kit-task"),
		stats.WithUnits("pods"))
	replicasGauge.Record(ctx, float64(cfg.Replicas),
		stats.Attribute{Key: "task", Value: TaskName},
		stats.Attribute{Key: "namespace", Value: cfg.Namespace})

	startIndexGauge := stats.NewGauge("deploy_slim_kit_task_start_index",
		stats.WithDescription("Configured start index for deploy-slim-kit-task"))
	startIndexGauge.Record(ctx, float64(cfg.StartIndex),
		stats.Attribute{Key: "task", Value: TaskName},
		stats.Attribute{Key: "namespace", Value: cfg.Namespace})

	cfg = applySlimKitDefaults(cfg)
	cfg = applySlimKitMIGSchedulingDefaults(cfg, r)
	// Normalize required inputs and task-local defaults before any filesystem or cluster work starts.
	if err := cfg.Validate(); err != nil {
		log.Error("deploy-slim-kit-task validation failed", "error", err)
		recordSlimKitFailure(ctx, "deploy_slim_kit_task_failures", cfg.Namespace, "validation")
		return r, err
	}
	logRunCommands(t.workflowConf, TaskName)
	if cfg.HelmReleaseName == "" {
		cfg.HelmReleaseName = "slim-kit"
	}

	// Resolve TLS material once so the chart values and rendered chart use identical inputs.
	tlsCert, tlsKey, err := resolveTLSMaterial(cfg)
	if err != nil {
		recordSlimKitFailure(ctx, "deploy_slim_kit_task_failures", cfg.Namespace, "prepare_tls")
		return r, wrapError("failed to prepare envoy tls material", err)
	}

	if err := os.MkdirAll(cfg.WorkDir, 0o755); err != nil {
		recordSlimKitFailure(ctx, "deploy_slim_kit_task_failures", cfg.Namespace, "create_workdir")
		return r, wrapError("failed to create work dir "+cfg.WorkDir, err)
	}

	// Use the workflow-resolved kubeconfig so this task behaves like the rest of Dante.
	// Build the shared kubectl client up front because the post-install inspection uses the same kubeconfig path.
	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		recordSlimKitFailure(ctx, "deploy_slim_kit_task_failures", cfg.Namespace, "create_kubectl_client")
		return r, wrapError("failed to create kubectl client", err)
	}

	// Stage the chart in the workspace, render it for inspection, and install the resulting release.
	manifestPath, err := installViaHelm(t.workflowConf.GetKubeConfig(r), cfg, tlsCert, tlsKey)
	if err != nil {
		recordSlimKitFailure(ctx, "deploy_slim_kit_task_failures", cfg.Namespace, "install_helm_release")
		return r, err
	}

	// Post-apply inspection is best-effort and should not make a successful deploy fail.
	nodePorts, nodeIP, err := collectRuntimeInfo(k, cfg.Namespace)
	if err != nil {
		log.Warn("Failed to collect slim kit runtime info", "error", err)
	}
	if err := printRuntimeInfo(t.workflowConf, k, cfg.Namespace); err != nil {
		log.Warn("Failed to print slim kit runtime info", "error", err)
	}

	r.DeploySlimKitTask = &types.Result{
		Namespace:    cfg.Namespace,
		ManifestPath: manifestPath,
		NodeIP:       nodeIP,
		NodePorts:    nodePorts,
	}
	successCounter := stats.NewCounter("deploy_slim_kit_task_successes",
		stats.WithDescription("Number of successful deploy-slim-kit-task executions"))
	successCounter.Record(ctx, 1,
		stats.Attribute{Key: "task", Value: TaskName},
		stats.Attribute{Key: "namespace", Value: cfg.Namespace})
	success = true
	return r, nil
}

func applySlimKitDefaults(cfg types.Config) types.Config {
	if strings.TrimSpace(cfg.KitMemory) == "" {
		cfg.KitMemory = "24Gi"
	}
	if strings.TrimSpace(cfg.GPUResourceName) == "" {
		cfg.GPUResourceName = "nvidia.com/gpu"
	}
	if strings.TrimSpace(cfg.GPUResourceQuantity) == "" {
		cfg.GPUResourceQuantity = "1"
	}
	return cfg
}

func applySlimKitMIGSchedulingDefaults(cfg types.Config, r tasks.WorkflowResults) types.Config {
	if len(cfg.NodeSelector) > 0 || r.DeployK8s == nil {
		return cfg
	}
	switch {
	case r.DeployK8s.EKS.MIGEnabledValue():
		cfg.NodeSelector = map[string]string{
			"workload-type": "mig",
		}
		if r.DeployK8s.EKS.MIGPoolName != "" {
			cfg.NodeSelector["node-group"] = r.DeployK8s.EKS.MIGPoolName
		}
	case r.DeployK8s.AKS.MIGEnabledValue():
		cfg.NodeSelector = map[string]string{
			"workload-type": "mig",
		}
	}
	if cfg.NodeSelector != nil {
		log.Notice("deploy-slim-kit-task configured MIG node selector",
			"node_selector", cfg.NodeSelector,
			"gpu_resource_name", cfg.GPUResourceName,
			"gpu_resource_quantity", cfg.GPUResourceQuantity)
	}
	if r.DeployGpuOperator != nil && cfg.GPUResourceName == "nvidia.com/gpu" {
		if resources := distinctMIGResourceNames(r.DeployGpuOperator.MIGInventory); len(resources) > 0 {
			log.Warn("MIG resources are available but deploy-slim-kit-task is still requesting nvidia.com/gpu; set gpu_resource_name to one of the nvidia.com/mig-* resources for mixed MIG strategy",
				"available_mig_resources", strings.Join(resources, ","))
		}
	}
	return cfg
}

func distinctMIGResourceNames(inventory []deploy_gpu_operator.MIGInventory) []string {
	seen := map[string]bool{}
	for _, inv := range inventory {
		for _, r := range inv.Resources {
			if strings.HasPrefix(r.Name, "nvidia.com/mig-") {
				seen[r.Name] = true
			}
		}
	}
	resources := make([]string, 0, len(seen))
	for r := range seen {
		resources = append(resources, r)
	}
	sort.Strings(resources)
	return resources
}

func recordSlimKitFailure(ctx context.Context, metricName, namespace, phase string) {
	failureCounter := stats.NewCounter(metricName,
		stats.WithDescription("Number of failed slim-kit task executions"))
	failureCounter.Record(ctx, 1,
		stats.Attribute{Key: "task", Value: TaskName},
		stats.Attribute{Key: "namespace", Value: namespace},
		stats.Attribute{Key: "phase", Value: phase})
}

func resolveTLSMaterial(cfg types.Config) (string, string, error) {
	if !cfg.EnableEnvoyTLS {
		return "", "", nil
	}
	// Generate the cert material once and pass it through Helm values so the Secret and rendered output match.
	return generateSelfSignedTLS(cfg.DomainNames, cfg.IPAddresses)
}

func installViaHelm(kubeconfigPath string, cfg types.Config, tlsCert, tlsKey string) (string, error) {
	workspaceChartPath := filepath.Join(cfg.WorkDir, "chart")
	// Materialize the embedded chart into the workspace so local and containerized execution use the same Helm input path.
	if err := extractEmbeddedChart(embeddedChart, "chart", workspaceChartPath); err != nil {
		return "", wrapError("failed to copy slim kit helm chart into workspace", err)
	}
	log.Notice("Copied slim kit Helm chart into workspace", "path", workspaceChartPath)

	// Write the fully resolved values into both the workspace root and the copied chart.
	values := buildHelmValues(cfg, tlsCert, tlsKey)
	valuesPath := filepath.Join(cfg.WorkDir, valuesFileName)
	if err := dante_yaml.WriteYAMLFile(valuesPath, values); err != nil {
		return "", wrapError("failed to write slim kit helm values "+valuesPath, err)
	}
	chartValuesPath := filepath.Join(workspaceChartPath, valuesFileName)
	if err := dante_yaml.WriteYAMLFile(chartValuesPath, values); err != nil {
		return "", wrapError("failed to write slim kit workspace chart values "+chartValuesPath, err)
	}
	log.Notice("Wrote slim kit helm values", "path", valuesPath)
	log.Notice("Wrote slim kit workspace chart values", "path", chartValuesPath)

	renderedPath := filepath.Join(cfg.WorkDir, helmRenderFileName)
	if err := renderHelmChart(cfg.HelmReleaseName, workspaceChartPath, cfg.Namespace, chartValuesPath, renderedPath); err != nil {
		return "", err
	}
	log.Notice("Rendered slim kit Helm chart", "path", renderedPath)

	// Install from the staged chart rather than the repo copy so the workspace contents match the actual Helm input.
	h := helm.NewClient(helm.WithConfigPath(kubeconfigPath))
	log.Notice("Installing slim kit via Helm", "release", cfg.HelmReleaseName, "chart", workspaceChartPath, "namespace", cfg.Namespace)
	if err := h.Install(helm.InstallRequest{
		Name:       cfg.HelmReleaseName,
		RepoPath:   workspaceChartPath,
		Namespace:  cfg.Namespace,
		ValuesPath: chartValuesPath,
		Wait:       true,
		Debug:      true,
	}); err != nil {
		return "", wrapError("failed to install slim kit helm release", err)
	}
	log.Notice("Installed slim kit Helm release", "release", cfg.HelmReleaseName, "namespace", cfg.Namespace)
	return renderedPath, nil
}

func buildHelmValues(cfg types.Config, tlsCert, tlsKey string) map[string]any {
	// Keep the Helm values payload flat and explicit so the generated values.yaml mirrors the task config closely.
	return map[string]any{
		"namespace":              cfg.Namespace,
		"image":                  cfg.Image,
		"replicas":               cfg.Replicas,
		"startIndex":             cfg.StartIndex,
		"kitMemory":              cfg.KitMemory,
		"gpuResourceName":        cfg.GPUResourceName,
		"gpuResourceQuantity":    cfg.GPUResourceQuantity,
		"nodeSelector":           cfg.NodeSelector,
		"enableClusterIPService": cfg.EnableClusterIPService,
		"enableNodePortService":  cfg.EnableNodePortService,
		"enableEnvoyTLS":         cfg.EnableEnvoyTLS,
		"tlsCert":                tlsCert,
		"tlsKey":                 tlsKey,
		"extraEnv":               cfg.ExtraEnv,
	}
}

func renderHelmChart(releaseName, chartPath, namespace, valuesPath, outputPath string) error {
	// Always render the Helm chart into the workspace so users can inspect the exact manifest.
	args := []string{"template", releaseName, chartPath}
	if namespace != "" {
		args = append(args, "--namespace", namespace)
	}
	if valuesPath != "" {
		args = append(args, "-f", valuesPath)
	}

	if dante_exec.DefaultExecMode == "dry-run" {
		_ = dante_exec.RecordActionEvent("helm Template", map[string]any{
			"release_name": releaseName,
			"chart_path":   chartPath,
			"namespace":    namespace,
			"values_path":  valuesPath,
			"output_path":  outputPath,
		})
	}

	cmd := dante_exec.Command("helm", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if stderrText := strings.TrimSpace(stderr.String()); stderrText != "" {
			return wrapError("failed to render slim kit helm chart (stderr: "+stderrText+")", err)
		}
		return wrapError("failed to render slim kit helm chart", err)
	}
	if err := os.WriteFile(outputPath, out, 0o644); err != nil {
		return wrapError("failed to write rendered helm chart "+outputPath, err)
	}
	return nil
}

func extractEmbeddedChart(embedFS embed.FS, srcDir, dstDir string) error {
	// Rebuild the workspace chart directory on each run to avoid stale templates from previous executions.
	if err := os.RemoveAll(dstDir); err != nil {
		return err
	}
	return fs.WalkDir(embedFS, srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relPath, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if relPath == "." {
			return nil
		}
		targetPath := filepath.Join(dstDir, relPath)
		if d.IsDir() {
			return os.MkdirAll(targetPath, 0o755)
		}
		data, err := embedFS.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return err
		}
		return os.WriteFile(targetPath, data, 0o644)
	})
}

type serviceList struct {
	Items []service `json:"items"`
}

type service struct {
	Metadata struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"metadata"`
	Spec struct {
		Type  string        `json:"type"`
		Ports []servicePort `json:"ports"`
	} `json:"spec"`
}

type servicePort struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Port     int    `json:"port"`
	NodePort int    `json:"nodePort"`
}

type nodeList struct {
	Items []nodeInfo `json:"items"`
}

type nodeInfo struct {
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
	Status struct {
		Addresses []nodeAddress `json:"addresses"`
	} `json:"status"`
}

type nodeAddress struct {
	Type    string `json:"type"`
	Address string `json:"address"`
}

func collectRuntimeInfo(k kubectl.Client, namespace string) ([]types.InstancePorts, string, error) {
	services, err := getServices(k, namespace)
	if err != nil {
		return nil, "", wrapError("get services", err)
	}
	nodeIP, err := getNodeIP(k)
	if err != nil {
		log.Warn("Failed to resolve Kubernetes node IP", "error", err)
	}

	var nodePorts []types.InstancePorts
	for _, svc := range services {
		if !strings.HasPrefix(svc.Metadata.Name, "kit-nodeport-") {
			continue
		}
		mediaPort, signalingPort, err := extractKitDebugPorts(svc)
		if err != nil {
			log.Warn("Failed to extract kit-nodeport ports", "service", svc.Metadata.Name, "error", err)
			continue
		}
		nodePorts = append(nodePorts, types.InstancePorts{
			Name:          svc.Metadata.Name,
			MediaPort:     mediaPort,
			SignalingPort: signalingPort,
		})
	}
	return nodePorts, nodeIP, nil
}

func printRuntimeInfo(workflowConf tasks.WorkflowConfig, k kubectl.Client, namespace string) error {
	if err := printKubectlGetOutputs(k, namespace); err != nil {
		return err
	}

	pods, err := k.ListPodsByLabel(namespace, "app.kubernetes.io/name=kit-app")
	if err != nil {
		return wrapError("list pods", err)
	}
	for _, pod := range pods {
		containerNames := make([]string, 0, len(pod.Spec.Containers))
		for _, container := range pod.Spec.Containers {
			containerNames = append(containerNames, container.Name)
		}
		log.Notice("Slim kit pod", "name", pod.Metadata.Name, "namespace", pod.Metadata.Namespace, "containers", strings.Join(containerNames, ","))
	}

	nodePorts, nodeIP, err := collectRuntimeInfo(k, namespace)
	if err != nil {
		return err
	}

	for _, instance := range nodePorts {
		log.Notice("kit-nodeport media mapping", "service", instance.Name, "mapping", "80:"+strconv.Itoa(instance.MediaPort)+"/UDP")
		log.Notice("kit-nodeport signaling mapping", "service", instance.Name, "mapping", "443:"+strconv.Itoa(instance.SignalingPort)+"/TCP")
		if nodeIP == "" {
			continue
		}
		url := buildKitURL(workflowConf, nodeIP, instance.SignalingPort, instance.MediaPort)
		log.Notice("Slim kit launcher URL", "service", instance.Name, "url", url)
	}

	return nil
}

func printKubectlGetOutputs(k kubectl.Client, namespace string) error {
	// Record the raw pod listing exactly as kubectl returns it for later debugging.
	podStdout, podStderr, err := k.Exec("get", "pods", "-n", namespace, "-l", "app.kubernetes.io/name=kit-app", "-o", "wide")
	if err != nil {
		return wrapError("failed to get pods output; stderr: "+string(podStderr), err)
	}
	podsOutput := strings.TrimSpace(string(podStdout))
	log.Info("kubectl get pods output", "namespace", namespace, "selector", "app.kubernetes.io/name=kit-app", "format", "wide", "output", podsOutput)

	// Record the raw service listing so the chosen nodeports are visible in the run logs.
	serviceStdout, serviceStderr, err := k.Exec("get", "services", "-n", namespace, "-l", "app.kubernetes.io/name=kit-app", "-o", "wide")
	if err != nil {
		return wrapError("failed to get services output; stderr: "+string(serviceStderr), err)
	}
	servicesOutput := strings.TrimSpace(string(serviceStdout))
	log.Info("kubectl get services output", "namespace", namespace, "selector", "app.kubernetes.io/name=kit-app", "format", "wide", "output", servicesOutput)
	return nil
}

func getServices(k kubectl.Client, namespace string) ([]service, error) {
	// Use JSON output here because the task needs the typed port fields, not just human-readable text.
	stdout, stderr, err := k.Exec("get", "services", "-n", namespace, "-l", "app.kubernetes.io/name=kit-app", "-o", "json")
	if err != nil {
		return nil, wrapError("failed to get services; stderr: "+string(stderr), err)
	}
	out := serviceList{}
	if err := json.Unmarshal(stdout, &out); err != nil {
		return nil, wrapError("failed to parse services", err)
	}
	return out.Items, nil
}

func getNodeIP(k kubectl.Client) (string, error) {
	// Query nodes once and then prefer InternalIP before falling back to ExternalIP.
	stdout, stderr, err := k.Exec("get", "nodes", "-o", "json")
	if err != nil {
		return "", wrapError("failed to get nodes; stderr: "+string(stderr), err)
	}
	out := nodeList{}
	if err := json.Unmarshal(stdout, &out); err != nil {
		return "", wrapError("failed to parse nodes", err)
	}
	for _, node := range out.Items {
		for _, address := range node.Status.Addresses {
			if address.Type == "InternalIP" && address.Address != "" {
				return address.Address, nil
			}
		}
	}
	for _, node := range out.Items {
		for _, address := range node.Status.Addresses {
			if address.Type == "ExternalIP" && address.Address != "" {
				return address.Address, nil
			}
		}
	}
	if len(out.Items) == 0 {
		return "", newError("no nodes returned")
	}
	return "", newError("no node IP found")
}

func extractKitDebugPorts(svc service) (mediaPort, signalingPort int, err error) {
	// Match the public service ports, then read back the nodeports assigned by Kubernetes.
	for _, port := range svc.Spec.Ports {
		switch port.Port {
		case 80:
			mediaPort = port.NodePort
		case 443:
			signalingPort = port.NodePort
		}
	}
	if mediaPort == 0 || signalingPort == 0 {
		return 0, 0, newError("missing required nodeports for service " + svc.Metadata.Name)
	}
	return mediaPort, signalingPort, nil
}

func buildKitURL(workflowConf tasks.WorkflowConfig, nodeIP string, signalingPort, mediaPort int) string {
	// Reuse the shared streamer URL builder so host/port defaults stay aligned with the rest of Dante.
	if workflowConf.Global.Streamer.Host == "" {
		workflowConf.Global.Streamer.Host = "127.0.0.1"
	}
	if workflowConf.Global.Streamer.Port == 0 {
		workflowConf.Global.Streamer.Port = 8080
	}
	workflowConf.Global.Streamer.ShowControls = true
	if workflowConf.Global.Streamer.Width == 0 {
		workflowConf.Global.Streamer.Width = 1920
	}
	if workflowConf.Global.Streamer.Height == 0 {
		workflowConf.Global.Streamer.Height = 1080
	}

	return streamer.GetLink(workflowConf, streamer.GetLinkRequest{
		AdditionalParams: map[string]string{
			"authenticate":        "false",
			"autoconnect":         "true",
			"connectivityTimeout": "10000",
			"fps":                 "60",
			"mediaport":           strconv.Itoa(mediaPort),
			"mediaserver":         "",
			"nativeTouchEvents":   "true",
			"server":              "",
			"signalingport":       strconv.Itoa(signalingPort),
			"signalingserver":     nodeIP,
			"useNVCF":             "false",
		},
	})
}

func logRunCommands(workflowConf tasks.WorkflowConfig, taskName string) {
	workspaceDir := strings.TrimSpace(workflowConf.Global.WorkspaceDir)
	if workspaceDir == "" {
		workspaceDir = "/tmp/slim_kit_workspace"
	}
	hostKubeconfig := os.Getenv("KUBECONFIG")
	if strings.TrimSpace(hostKubeconfig) == "" {
		homeDir, err := os.UserHomeDir()
		if err == nil {
			hostKubeconfig = filepath.Join(homeDir, ".kube", "config")
		} else {
			hostKubeconfig = "$HOME/.kube/config"
		}
	}

	goRunCmd := "export DANTE_GLOBAL_BLOCKONEXIT=never\n" +
		"cd src/dante\n" +
		"go run . execute --workspace " + shellQuote(workspaceDir) + " --task " + taskName
	dockerRunCmd := "docker run -d --rm \\\n" +
		"  --name dante-local-run \\\n" +
		"  --network=host \\\n" +
		"  -v " + shellQuote(workspaceDir) + ":" + shellQuote(workspaceDir) + " \\\n" +
		"  -v " + shellQuote(hostKubeconfig) + ":/root/.kube/config:ro \\\n" +
		"  dante-local-run \\\n" +
		"  execute --workspace " + shellQuote(workspaceDir) + " --task " + taskName

	log.Notice("Run this slim kit task locally", "command", goRunCmd)
	log.Notice("Run this slim kit task in Docker", "command", dockerRunCmd)
}

func shellQuote(value string) string {
	if value == "" {
		return "''"
	}
	if runtime.GOOS == "windows" {
		return strconv.Quote(value)
	}
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

func generateSelfSignedTLS(domainNames, ipAddresses []string) (certPEM string, keyPEM string, err error) {
	// TLS is optional, but when enabled we require at least one DNS SAN and one IP SAN.
	sanitizedDomains := make([]string, 0, len(domainNames))
	for _, domainName := range domainNames {
		domainName = strings.TrimSpace(domainName)
		if domainName != "" {
			sanitizedDomains = append(sanitizedDomains, domainName)
		}
	}
	if len(sanitizedDomains) == 0 {
		return "", "", newError("at least one domain_names entry is required when enable_envoy_tls is true")
	}

	sanitizedIPs := make([]net.IP, 0, len(ipAddresses))
	for _, ipAddress := range ipAddresses {
		ip := net.ParseIP(strings.TrimSpace(ipAddress))
		if ip == nil {
			return "", "", newError("invalid ip_addresses entry " + strconv.Quote(ipAddress) + " when enable_envoy_tls is true")
		}
		sanitizedIPs = append(sanitizedIPs, ip)
	}
	if len(sanitizedIPs) == 0 {
		return "", "", newError("at least one ip_addresses entry is required when enable_envoy_tls is true")
	}

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", wrapError("generate private key", err)
	}

	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serialNumber, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return "", "", wrapError("generate serial number", err)
	}

	template := &x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			CommonName: sanitizedDomains[0],
		},
		NotBefore:             time.Now().Add(-5 * time.Minute),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              sanitizedDomains,
		IPAddresses:           sanitizedIPs,
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &privateKey.PublicKey, privateKey)
	if err != nil {
		return "", "", wrapError("create certificate", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return "", "", wrapError("marshal private key", err)
	}

	certPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}))
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	return certPEM, keyPEM, nil
}

func wrapError(message string, err error) error {
	if err == nil {
		return nil
	}
	return newError(message + ": " + err.Error())
}

type simpleError string

func newError(message string) error {
	return simpleError(message)
}

func (e simpleError) Error() string {
	return string(e)
}
