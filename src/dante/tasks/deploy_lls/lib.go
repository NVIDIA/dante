// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_lls

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_yaml "github.com/nvidia/dante/src/dante/pkg/yaml"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_lls/types"
)

const (
	TaskName    = "deploy-lls"
	Description = "Deploys LLS to Kubernetes cluster"
)

// the all directive is import to include files that start with . or _!
// like _helper.tpl

//go:embed all:chart
var embeddedChart embed.FS

//go:embed all:streaming-proxy-chart
var embeddedStreamingProxyChart embed.FS

type Task struct {
	conf         types.Config
	clients      tasks.ClientConfig
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DeployLls,
		clients:      conf.Clients(),
		workflowConf: conf,
	}

	return t, nil
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	cfg := t.conf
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

	// Ensure target namespace exists (idempotent)
	if err := k.CreateNamespace(kubectl.CreateNamespaceRequest{Namespace: cfg.Helm.Namespace}); err != nil {
		return r, fmt.Errorf("failed to create namespace %s: %w", cfg.Helm.Namespace, err)
	}

	// Create nvcf-backend namespace to prevent race
	if err := k.CreateNamespace(kubectl.CreateNamespaceRequest{Namespace: "nvcf-backend"}); err != nil {
		return r, fmt.Errorf("failed to create namespace %s: %w", "nvcf-backend", err)
	}

	// Always create docker-registry secret in namespace (idempotent)
	if err := k.CreateSecret(kubectl.CreateSecretRequest{
		Name:       "ngc-container-pull",
		Namespace:  cfg.Helm.Namespace,
		SecretType: "docker-registry",
		Args: map[string]string{
			"docker-server":   "nvcr.io",
			"docker-username": "$oauthtoken",
			"docker-password": ngcPassword,
		},
	}); err != nil {
		return r, fmt.Errorf("failed to create docker-registry secret ngc-container-pull: %w", err)
	}

	if err := h.RepoAdd(helm.RepoAddRequest{
		Name:     "",
		URL:      cfg.Helm.Repo,
		Username: "$oauthtoken",
		Password: ngcPassword,
	}); err != nil {
		return r, fmt.Errorf("failed to add helm repo %s: %w", cfg.Helm.Repo, err)
	}

	// Validate self-hosted requirements
	if cfg.SelfHosted.Enabled && cfg.SelfHosted.RPCRegistryName == "" {
		log.Suggestion("RPC registry name is required when self-hosted is enabled", &t.workflowConf, &t.workflowConf.Tasks.DeployLls.SelfHosted.RPCRegistryName, "123456789012.dkr.ecr.us-west-2.amazonaws.com")
		return r, fmt.Errorf("self_hosted.rpc_registry_name is required when self_hosted.enabled is true")
	}

	// Resolve role ARN: prefer explicit config; else fall back to DeployK8s result
	roleArn := cfg.IAMRoleARN
	if roleArn == "" && r.DeployK8s != nil {
		roleArn = r.DeployK8s.EKS.GVORoleARN
	}
	log.Debug("Using role ARN for GVO - if empty, will use node instance profile", "arn", roleArn)

	// Collect NLB ARNs: merge config NLBArns with the one from deploy_k8s results
	nlbArns := make([]string, 0)
	if len(cfg.SelfHosted.NLBArns) > 0 {
		nlbArns = append(nlbArns, cfg.SelfHosted.NLBArns...)
	}
	// Add NLB ARN from deploy_k8s if present and not empty
	if r.DeployK8s != nil && r.DeployK8s.EKS.LLSNLBArn != "" {
		nlbArns = append(nlbArns, r.DeployK8s.EKS.LLSNLBArn)
	}
	if len(nlbArns) > 0 {
		log.Info("Using Network Load Balancer ARNs for LLS", "arns", nlbArns)
	}

	// Create work directory and pull/copy chart locally
	workDir := cfg.WorkDir
	if err := os.MkdirAll(workDir, 0755); err != nil {
		return r, fmt.Errorf("failed to create work directory %s: %w", workDir, err)
	}
	log.Notice("Created work directory", "path", workDir)

	var localChartPath string

	// Determine chart source
	if *cfg.UseRPContainer {
		// Use embedded RP container chart
		log.Notice("Using embedded RP container chart")
		localChartPath = filepath.Join(workDir, "rproxy")

		// Remove existing chart directory if it exists
		if _, err := os.Stat(localChartPath); err == nil {
			log.Debug("Removing existing chart directory", "path", localChartPath)
			if err := os.RemoveAll(localChartPath); err != nil {
				return r, fmt.Errorf("failed to remove existing chart directory: %w", err)
			}
		}

		log.Notice("Extracting embedded RP container chart", "destination", localChartPath)
		if err := extractEmbeddedChart(embeddedChart, "chart", localChartPath); err != nil {
			return r, fmt.Errorf("failed to extract embedded RP container chart: %w", err)
		}

		// List extracted files for debugging
		if entries, err := os.ReadDir(filepath.Join(localChartPath, "templates")); err == nil && len(entries) > 0 {
			fileNames := make([]string, 0, len(entries))
			for _, e := range entries {
				fileNames = append(fileNames, e.Name())
			}
			log.Debug("Extracted template files", "files", fileNames)
		}

		log.Notice("Successfully extracted embedded RP container chart")
	} else {
		// Streaming proxy path
		localChartPath = filepath.Join(workDir, "gdn-streaming")

		// Remove existing chart directory if it exists
		if _, err := os.Stat(localChartPath); err == nil {
			log.Debug("Removing existing chart directory", "path", localChartPath)
			if err := os.RemoveAll(localChartPath); err != nil {
				return r, fmt.Errorf("failed to remove existing chart directory: %w", err)
			}
		}

		if cfg.HACK_LocalHelmChart != "" {
			// HACK: Copy local chart instead of pulling
			log.Notice("HACK: Copying local Helm chart", "source", cfg.HACK_LocalHelmChart, "destination", localChartPath)
			if err := copyDirHACK(cfg.HACK_LocalHelmChart, localChartPath); err != nil {
				return r, fmt.Errorf("failed to copy local helm chart: %w", err)
			}
			log.Notice("Successfully copied local Helm chart")
		} else if cfg.StreamingProxy.UseRemoteChart != nil && *cfg.StreamingProxy.UseRemoteChart {
			// Pull chart from NGC registry via helm
			chartRef := "lls-repo/" + cfg.Helm.Chart
			log.Warn("Pulling remote streaming proxy chart from NGC - this may lack Dante-specific features (imagePullSecrets, tolerations)", "chart", chartRef)
			if err := h.Pull(helm.PullRequest{
				Chart:       chartRef,
				Version:     cfg.Helm.Version,
				Destination: workDir,
				Untar:       true,
			}); err != nil {
				return r, fmt.Errorf("failed to pull helm chart: %w", err)
			}
			log.Notice("Successfully pulled remote Helm chart")
		} else {
			// Default: use embedded streaming proxy chart (with Dante modifications)
			log.Notice("Using embedded streaming proxy chart")
			if err := extractEmbeddedChart(embeddedStreamingProxyChart, "streaming-proxy-chart", localChartPath); err != nil {
				return r, fmt.Errorf("failed to extract embedded streaming proxy chart: %w", err)
			}

			// List extracted files for debugging
			if entries, err := os.ReadDir(filepath.Join(localChartPath, "templates")); err == nil && len(entries) > 0 {
				fileNames := make([]string, 0, len(entries))
				for _, e := range entries {
					fileNames = append(fileNames, e.Name())
				}
				log.Debug("Extracted template files", "files", fileNames)
			}
			log.Notice("Successfully extracted embedded streaming proxy chart")
		}
	}

	// Initialize node selector (user values take precedence)
	nodeSelector := map[string]string{}
	maps.Copy(nodeSelector, cfg.NodeSelector)

	var values map[string]any

	// Build values based on chart type
	if *cfg.UseRPContainer {
		// RP Container chart values - build in layers:
		// 1. Common/general values (image, command, args)
		// 2. Environment-specific values (AWS or on-prem)
		// 3. User-provided overrides
		log.Notice("Building RP container values", "environment", t.workflowConf.Global.Environment)

		// Layer 1: Build common values (applied to all environments)
		values = t.buildRPContainerValuesCommon(cfg)

		// Layer 2: Merge environment-specific values on top
		var envValues map[string]any
		var err error
		switch t.workflowConf.Global.Environment {
		case tasks.EnvironmentEKS, tasks.EnvironmentNVCFBYOC:
			// AWS environments - use EIPs, subnets, VPC configuration
			envValues, err = t.buildRPContainerValuesAWS(cfg, r)
			if err != nil {
				return r, err
			}
		case tasks.EnvironmentGenericK8s, tasks.EnvironmentMicrok8s:
			// On-prem environments - simpler configuration without AWS-specific resources
			envValues = t.buildRPContainerValuesOnPrem(cfg)
		default:
			return r, fmt.Errorf("RP container deployment not supported for environment: %s", t.workflowConf.Global.Environment)
		}
		values = tasks.DeepMerge(values, envValues)

		// Layer 3: Deep merge user-provided values overrides (user values win)
		if len(cfg.RPContainer.ValuesOverride) > 0 {
			values = tasks.DeepMerge(values, cfg.RPContainer.ValuesOverride)
			log.Notice("Applied values override", "keys", len(cfg.RPContainer.ValuesOverride))
		}
	} else {
		// Streaming proxy (gdn-streaming) chart values
		log.Notice("Building streaming proxy values")

		// Create LoadBalancer service externally and wait for its DNS hostname
		lbSvcName := cfg.StreamingProxy.LBServiceName
		if lbSvcName == "" {
			lbSvcName = cfg.Helm.Name + "-lb"
		}

		lbHostname, err := t.createAndWaitForLB(k, cfg.Helm.Namespace, lbSvcName, cfg.Helm.Name)
		if err != nil {
			return r, fmt.Errorf("failed to create/wait for LoadBalancer service: %w", err)
		}
		log.Notice("LoadBalancer DNS hostname discovered", "hostname", lbHostname)

		// Build node selector for values (convert string map to any map)
		nodeSelectorAny := map[string]any{}
		for k, v := range nodeSelector {
			nodeSelectorAny[k] = v
		}

		values = map[string]any{
			"image": map[string]any{
				"repository": cfg.StreamingProxy.ImageRepository,
				"tag":        cfg.StreamingProxy.ImageTag,
			},
			"imagePullSecrets": []map[string]any{
				{"name": "ngc-container-pull"},
			},
			"env": map[string]any{
				"lbDns":  lbHostname,
				"lbPort": cfg.StreamingProxy.LBPort,
			},
			"tolerations": []map[string]any{
				{"key": "node-group", "operator": "Equal", "value": "rpvm", "effect": "NoSchedule"},
			},
			"nodeSelector": nodeSelectorAny,
		}
	}

	values = tasks.DeepMerge(values, cfg.Helm.Values)

	// Write values.yaml to work directory
	valuesPath := filepath.Join(workDir, "values.yaml")
	if err := dante_yaml.WriteYAMLFile(valuesPath, values); err != nil {
		return r, fmt.Errorf("failed to write values.yaml: %w", err)
	}
	log.Notice("Wrote values.yaml", "path", valuesPath)

	if err := h.Install(helm.InstallRequest{
		Name:           cfg.Helm.Name,
		RepoPath:       localChartPath,
		Namespace:      cfg.Helm.Namespace,
		Version:        "", // already pulled locally
		ValuesPath:     valuesPath,
		Wait:           true,
		TimeoutSeconds: 600,
		Debug:          true,
	}); err != nil {
		return r, fmt.Errorf("failed to install helm chart %s: %w", cfg.Helm.Name, err)
	}

	// Post-install wait logic
	if *cfg.UseRPContainer {
		log.Notice("Using RP container mode - waiting for LoadBalancer services to be ready")

		// Wait for LoadBalancer services created by the RP container chart
		expectedLBCount := len(values["publicIPs"].([]map[string]any))
		labelKey := cfg.RPContainer.LoadBalancerLabelKey
		labelValue := cfg.RPContainer.LoadBalancerLabelValue
		if labelKey == "" {
			labelKey = "component"
		}
		if labelValue == "" {
			labelValue = "rproxy-public"
		}
		if err := waitForLoadBalancers(k, cfg.Helm.Namespace, expectedLBCount, labelKey, labelValue, 10*time.Minute); err != nil {
			return r, fmt.Errorf("failed waiting for LoadBalancer services: %w", err)
		}

		log.Notice("All LoadBalancer services are ready")
	} else {
		// Streaming proxy path: LB was already created and waited on before helm install
		log.Notice("Streaming proxy deployment complete (LoadBalancer was created pre-install)")
	}

	return r, nil
}

// buildRPContainerValuesCommon builds common Helm values for RP container deployment (all environments)
func (t Task) buildRPContainerValuesCommon(cfg types.Config) map[string]any {
	log.Notice("Building common RP container values")

	values := map[string]any{}

	// Add image configuration if provided
	if cfg.RPContainer.Image != "" || cfg.RPContainer.Tag != "" {
		imageConfig := map[string]any{}
		if cfg.RPContainer.Image != "" {
			imageConfig["repository"] = cfg.RPContainer.Image
		}
		if cfg.RPContainer.Tag != "" {
			imageConfig["tag"] = cfg.RPContainer.Tag
		}
		values["image"] = imageConfig
		log.Notice("Using container image", "repository", cfg.RPContainer.Image, "tag", cfg.RPContainer.Tag)
	}

	// Add custom command/entrypoint if configured (e.g., for using dante container with embedded udprouter)
	if len(cfg.RPContainer.Command) > 0 {
		values["command"] = cfg.RPContainer.Command
		log.Debug("Added custom command", "command", cfg.RPContainer.Command)
	}
	if len(cfg.RPContainer.Args) > 0 {
		values["args"] = cfg.RPContainer.Args
		log.Debug("Added custom args", "args", cfg.RPContainer.Args)
	}

	return values
}

// buildRPContainerValuesAWS builds Helm values for RP container deployment on AWS (EKS, NVCF-BYOC)
func (t Task) buildRPContainerValuesAWS(cfg types.Config, r tasks.WorkflowResults) (map[string]any, error) {
	log.Notice("Building RP container values for AWS environment")

	// Determine the source of RP Container configuration
	var vpcID string
	var publicSubnetIDs []string
	var publicSubnetsWithAZs []map[string]any
	var rpvmEIPDetails []map[string]any

	// Prefer config values, fall back to deploy-k8s results
	if cfg.RPContainer.VpcID != "" {
		// Use values from config
		log.Notice("Using RP container configuration from config file")
		vpcID = cfg.RPContainer.VpcID
		publicSubnetIDs = cfg.RPContainer.PublicSubnetIDs

		// Convert config types to map format
		for _, subnet := range cfg.RPContainer.PublicSubnetsWithAZs {
			publicSubnetsWithAZs = append(publicSubnetsWithAZs, map[string]any{
				"subnet_id":         subnet.SubnetID,
				"availability_zone": subnet.AvailabilityZone,
			})
		}

		for _, eip := range cfg.RPContainer.RPVMEIPDetails {
			rpvmEIPDetails = append(rpvmEIPDetails, map[string]any{
				"public_ip":     eip.PublicIP,
				"allocation_id": eip.AllocationID,
			})
		}
	} else if r.DeployK8s != nil {
		// Fall back to deploy-k8s results
		log.Notice("Using RP container configuration from deploy-k8s results")
		vpcID = r.DeployK8s.EKS.VpcID
		publicSubnetIDs = r.DeployK8s.EKS.PublicSubnetIDs
		for _, subnet := range r.DeployK8s.EKS.PublicSubnetsWithAZs {
			publicSubnetsWithAZs = append(publicSubnetsWithAZs, map[string]any{
				"subnet_id":         subnet.SubnetID,
				"availability_zone": subnet.AvailabilityZone,
			})
		}

		for _, eip := range r.DeployK8s.EKS.RPVMEIPDetails {
			rpvmEIPDetails = append(rpvmEIPDetails, map[string]any{
				"public_ip":     eip.PublicIP,
				"allocation_id": eip.AllocationID,
			})
		}
	} else {
		return nil, fmt.Errorf("AWS RP container configuration required: either provide rp_container config or run deploy-k8s task first")
	}

	// Build publicIPs array from RPVM EIP details and subnet information
	publicIPs := []map[string]any{}
	if len(rpvmEIPDetails) > 0 {
		log.Debug("Processing RPVM EIP details", "count", len(rpvmEIPDetails))

		// Map subnets to their AZs
		subnetToAZ := make(map[string]string)
		for _, subnet := range publicSubnetsWithAZs {
			if subnetID, ok := subnet["subnet_id"].(string); ok {
				if az, ok := subnet["availability_zone"].(string); ok {
					subnetToAZ[subnetID] = az
				}
			}
		}

		for idx, eipDetail := range rpvmEIPDetails {
			publicIP, _ := eipDetail["public_ip"].(string)
			allocationID, _ := eipDetail["allocation_id"].(string)

			// Use public subnet for each EIP (round-robin across AZs)
			subnetIdx := idx % len(publicSubnetIDs)
			subnetID := publicSubnetIDs[subnetIdx]
			az := subnetToAZ[subnetID]

			// Build the aws sub-block for AWS-specific configuration
			awsConfig := map[string]string{
				"eipAllocationId": allocationID,
				"subnet":          subnetID,
			}
			if az != "" {
				awsConfig["az"] = az
			}

			pipEntry := map[string]any{
				"ip":  publicIP,
				"aws": awsConfig,
			}

			publicIPs = append(publicIPs, pipEntry)
			log.Debug("Added public IP to configuration", "ip", publicIP, "allocationId", allocationID, "subnet", subnetID, "az", az)
		}
	} else {
		log.Warn("No RPVM EIP details found")
	}

	values := map[string]any{
		"publicIPs": publicIPs,
		"nodeSelector": map[string]any{
			"node-group": "rpvm",
		},
		"imagePullSecretName": "ngc-container-pull",
		"env": map[string]any{
			"vpcId": vpcID,
		},
		"service": map[string]any{
			"createExternalName": true,
			"externalNamespace":  "nvcf-backend",
		},
	}

	log.Notice("Configured RP container for AWS", "publicIPs", len(publicIPs), "vpcId", vpcID)
	return values, nil
}

// buildRPContainerValuesOnPrem builds Helm values for RP container deployment on-prem (generic-k8s, microk8s)
func (t Task) buildRPContainerValuesOnPrem(cfg types.Config) map[string]any {
	log.Notice("Building RP container values for on-prem environment")

	// Build publicIPs array from configured public IPs (no AWS-specific config)
	publicIPs := []map[string]any{}
	for _, pip := range cfg.RPContainer.PublicIPs {
		pipEntry := map[string]any{
			"ip": pip,
		}
		// Add per-IP MetalLB annotation if service annotations are configured
		if len(cfg.RPContainer.ServiceAnnotations) > 0 {
			// For MetalLB, we typically want to specify the exact IP for each service
			pipEntry["annotations"] = map[string]string{
				"metallb.io/loadBalancerIPs": pip,
			}
		}
		publicIPs = append(publicIPs, pipEntry)
		log.Debug("Added public IP to configuration", "ip", pip)
	}

	// Use configured node selector or default to empty (schedule anywhere)
	nodeSelector := map[string]any{}
	if len(cfg.NodeSelector) > 0 {
		for k, v := range cfg.NodeSelector {
			nodeSelector[k] = v
		}
	}

	values := map[string]any{
		"publicIPs":           publicIPs,
		"nodeSelector":        nodeSelector,
		"imagePullSecretName": "ngc-container-pull",
		"service": map[string]any{
			"createExternalName": true,
			"externalNamespace":  "nvcf-backend",
		},
	}

	// Add global service annotations (e.g., for MetalLB address pool)
	if len(cfg.RPContainer.ServiceAnnotations) > 0 {
		values["serviceAnnotations"] = cfg.RPContainer.ServiceAnnotations
		log.Debug("Added service annotations", "annotations", cfg.RPContainer.ServiceAnnotations)
	}

	// Remove tolerations for on-prem (no rpvm taint)
	values["tolerations"] = []any{}

	log.Notice("Configured RP container for on-prem", "publicIPs", len(publicIPs))
	return values
}

// extractEmbeddedChart extracts files from an embedded filesystem to a destination directory
func extractEmbeddedChart(embedFS embed.FS, srcDir, dstDir string) error {
	return fs.WalkDir(embedFS, srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		// Calculate the relative path from srcDir
		relPath, err := filepath.Rel(srcDir, path)
		if err != nil {
			return fmt.Errorf("failed to calculate relative path: %w", err)
		}

		// Skip the root directory itself
		if relPath == "." {
			return nil
		}

		// Construct destination path
		dstPath := filepath.Join(dstDir, relPath)

		if d.IsDir() {
			// Create directory
			if err := os.MkdirAll(dstPath, 0755); err != nil {
				return fmt.Errorf("failed to create directory %s: %w", dstPath, err)
			}
		} else {
			// Ensure parent directory exists before writing file
			parentDir := filepath.Dir(dstPath)
			if err := os.MkdirAll(parentDir, 0755); err != nil {
				return fmt.Errorf("failed to create parent directory %s: %w", parentDir, err)
			}

			// Read file from embedded FS
			data, err := embedFS.ReadFile(path)
			if err != nil {
				return fmt.Errorf("failed to read embedded file %s: %w", path, err)
			}

			// Write file to destination
			if err := os.WriteFile(dstPath, data, 0644); err != nil {
				return fmt.Errorf("failed to write file %s: %w", dstPath, err)
			}
		}

		return nil
	})
}

// copyDirHACK recursively copies a directory tree
func copyDirHACK(src, dst string) error {
	// Get source directory info
	srcInfo, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("failed to stat source directory: %w", err)
	}

	// Create destination directory
	if err := os.MkdirAll(dst, srcInfo.Mode()); err != nil {
		return fmt.Errorf("failed to create destination directory: %w", err)
	}

	// Read source directory entries
	entries, err := os.ReadDir(src)
	if err != nil {
		return fmt.Errorf("failed to read source directory: %w", err)
	}

	// Copy each entry
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())

		if entry.IsDir() {
			// Recursively copy subdirectory
			if err := copyDirHACK(srcPath, dstPath); err != nil {
				return err
			}
		} else {
			// Copy file
			if err := copyFileHACK(srcPath, dstPath); err != nil {
				return err
			}
		}
	}

	return nil
}

// copyFileHACK copies a single file
func copyFileHACK(src, dst string) error {
	// Open source file
	srcFile, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("failed to open source file: %w", err)
	}
	defer srcFile.Close()

	// Get source file info for permissions
	srcInfo, err := srcFile.Stat()
	if err != nil {
		return fmt.Errorf("failed to stat source file: %w", err)
	}

	// Create destination file
	dstFile, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, srcInfo.Mode())
	if err != nil {
		return fmt.Errorf("failed to create destination file: %w", err)
	}
	defer dstFile.Close()

	// Copy file contents
	if _, err := io.Copy(dstFile, srcFile); err != nil {
		return fmt.Errorf("failed to copy file contents: %w", err)
	}

	return nil
}

func (t Task) GetName() string {
	return TaskName
}

// waitForLoadBalancers waits for all LoadBalancer services with the specified label to have external IPs/hostnames
func waitForLoadBalancers(k kubectl.Client, namespace string, expectedCount int, labelKey, labelValue string, timeout time.Duration) error {
	if expectedCount == 0 {
		log.Debug("No LoadBalancer services to wait for")
		return nil
	}

	labelSelector := fmt.Sprintf("%s=%s", labelKey, labelValue)
	log.Notice("Waiting for LoadBalancer services to be ready", "expectedCount", expectedCount, "timeout", timeout, "label", labelSelector)

	deadline := time.Now().Add(timeout)
	checkInterval := 10 * time.Second

	for time.Now().Before(deadline) {
		// Get all services with the specified label
		stdout, stderr, err := k.Exec("get", "services", "-n", namespace, "-l", labelSelector, "-o", "json")
		if err != nil {
			log.Debug("Failed to list services", "stderr", string(stderr), "error", err)
			time.Sleep(checkInterval)
			continue
		}

		var svcList map[string]any
		if err := json.Unmarshal(stdout, &svcList); err != nil {
			log.Debug("Failed to parse service list JSON", "error", err)
			time.Sleep(checkInterval)
			continue
		}

		items, ok := svcList["items"].([]any)
		if !ok {
			log.Debug("No items in service list")
			time.Sleep(checkInterval)
			continue
		}

		readyCount := 0
		for _, item := range items {
			svc, ok := item.(map[string]any)
			if !ok {
				continue
			}

			// Get service name for logging
			metadata, _ := svc["metadata"].(map[string]any)
			svcName, _ := metadata["name"].(string)

			// Check for external IP or hostname in status.loadBalancer.ingress
			status, ok := svc["status"].(map[string]any)
			if !ok {
				continue
			}

			lb, ok := status["loadBalancer"].(map[string]any)
			if !ok {
				continue
			}

			ingress, ok := lb["ingress"].([]any)
			if !ok || len(ingress) == 0 {
				log.Debug("LoadBalancer not ready yet", "service", svcName)
				continue
			}

			// Check first ingress entry for IP or hostname
			ingressEntry, ok := ingress[0].(map[string]any)
			if !ok {
				continue
			}

			ip, hasIP := ingressEntry["ip"].(string)
			hostname, hasHostname := ingressEntry["hostname"].(string)

			if hasIP && ip != "" {
				log.Debug("LoadBalancer has external IP", "service", svcName, "ip", ip)
				readyCount++
			} else if hasHostname && hostname != "" {
				log.Debug("LoadBalancer has hostname", "service", svcName, "hostname", hostname)
				readyCount++
			}
		}

		if readyCount >= expectedCount {
			log.Notice("All LoadBalancer services are ready", "ready", readyCount, "expected", expectedCount)
			return nil
		}

		log.Debug("Waiting for LoadBalancer services", "ready", readyCount, "expected", expectedCount, "found", len(items))
		time.Sleep(checkInterval)
	}

	return fmt.Errorf("timeout waiting for LoadBalancer services after %v", timeout)
}

// createAndWaitForLB creates an external LoadBalancer service via kubectl and polls
// until it receives an external hostname (or IP). Returns the discovered address.
func (t Task) createAndWaitForLB(k kubectl.Client, namespace, lbSvcName, releaseName string) (string, error) {
	chartName := "gdn-streaming"

	// Write LB service manifest to a temp file
	manifest := fmt.Sprintf(`apiVersion: v1
kind: Service
metadata:
  name: %s
  namespace: %s
  labels:
    app.kubernetes.io/name: %s
    app.kubernetes.io/instance: %s
    app.kubernetes.io/managed-by: dante
  annotations:
    service.beta.kubernetes.io/aws-load-balancer-scheme: internet-facing
    service.beta.kubernetes.io/aws-load-balancer-type: external
    service.beta.kubernetes.io/aws-load-balancer-nlb-target-type: instance
    service.beta.kubernetes.io/aws-load-balancer-cross-zone-load-balancing-enabled: "true"
spec:
  type: LoadBalancer
  externalTrafficPolicy: Local
  ports:
    - name: http
      port: 8000
      targetPort: 8000
      protocol: TCP
    - name: udp-5004
      port: 5004
      targetPort: 5004
      protocol: UDP
  selector:
    app.kubernetes.io/name: %s
    app.kubernetes.io/instance: %s
`, lbSvcName, namespace, chartName, releaseName, chartName, releaseName)

	manifestPath := filepath.Join(os.TempDir(), fmt.Sprintf("lls-lb-svc-%s.yaml", lbSvcName))
	if err := os.WriteFile(manifestPath, []byte(manifest), 0644); err != nil {
		return "", fmt.Errorf("failed to write LB service manifest: %w", err)
	}
	defer os.Remove(manifestPath)

	log.Notice("Creating LoadBalancer service", "name", lbSvcName, "namespace", namespace)
	if err := k.ApplyByManifest(kubectl.ApplyByManifestRequest{
		ManifestPath: manifestPath,
		Namespace:    namespace,
	}); err != nil {
		return "", fmt.Errorf("failed to apply LoadBalancer service manifest: %w", err)
	}

	// Poll for the external hostname/IP
	timeout := 5 * time.Minute
	checkInterval := 10 * time.Second
	deadline := time.Now().Add(timeout)

	log.Notice("Waiting for LoadBalancer hostname", "service", lbSvcName, "timeout", timeout)

	for time.Now().Before(deadline) {
		time.Sleep(checkInterval)

		// Check for hostname
		stdout, _, err := k.Exec("get", "svc", lbSvcName, "-n", namespace,
			"-o", "jsonpath={.status.loadBalancer.ingress[0].hostname}")
		if err == nil {
			hostname := strings.TrimSpace(string(stdout))
			if hostname != "" {
				return hostname, nil
			}
		}

		// Some providers assign an IP instead of a hostname
		stdout, _, err = k.Exec("get", "svc", lbSvcName, "-n", namespace,
			"-o", "jsonpath={.status.loadBalancer.ingress[0].ip}")
		if err == nil {
			ip := strings.TrimSpace(string(stdout))
			if ip != "" {
				return ip, nil
			}
		}

		elapsed := time.Since(deadline.Add(-timeout))
		log.Debug("Still waiting for LoadBalancer hostname", "service", lbSvcName, "elapsed", elapsed)
	}

	return "", fmt.Errorf("timed out after %v waiting for LoadBalancer hostname on service %s", timeout, lbSvcName)
}
