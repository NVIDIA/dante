// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_gpu_operator

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_yaml "github.com/nvidia/dante/src/dante/pkg/yaml"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_gpu_operator/types"
)

// runGenericK8s handles GPU operator deployment for generic kubernetes environments
func (t Task) runGenericK8s(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	cfg := t.conf
	migApplies, err := configureEKSMIGValues(&cfg, r)
	if err != nil {
		return r, err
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

	// Optionally create registry secret for nvcr.io pulls
	if cfg.RegistrySecret.Enabled {
		args := map[string]string{
			"docker-server":   cfg.RegistrySecret.Server,
			"docker-username": cfg.RegistrySecret.Username,
			"docker-password": t.clients.NGC.APIKey,
		}
		if err := k.CreateSecret(kubectl.CreateSecretRequest{
			Name:       cfg.RegistrySecret.Name,
			Namespace:  cfg.Namespace,
			SecretType: "docker-registry",
			Args:       args,
		}); err != nil {
			return r, fmt.Errorf("failed to create docker-registry secret %s: %w", cfg.RegistrySecret.Name, err)
		}
		log.Notice("OK: Create Secret", "name", cfg.RegistrySecret.Name, "namespace", cfg.Namespace, "type", "docker-registry")
	}

	// Add helm repo with NGC auth (chart is hosted on NGC helm)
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

	// Merge and write values.yaml
	values := cfg.Values
	valuesPath := filepath.Join(workDir, "values.yaml")
	if err := dante_yaml.WriteYAMLFile(valuesPath, values); err != nil {
		return r, fmt.Errorf("failed to write values.yaml: %w", err)
	}
	log.Notice("Wrote values.yaml", "path", valuesPath)

	// Install gpu-operator
	log.Notice("Installing Helm chart", "name", cfg.Name, "chart", localChartPath, "namespace", cfg.Namespace, "version", cfg.Version)
	if err := h.Install(helm.InstallRequest{
		Name:           cfg.Name,
		RepoPath:       localChartPath,
		Namespace:      cfg.Namespace,
		Version:        "", // already pulled
		ValuesPath:     valuesPath,
		Wait:           true,
		WaitJobs:       true,
		TimeoutSeconds: 900,
		Debug:          true,
	}); err != nil {
		// Emit diagnostics for easier troubleshooting
		emitDiagnostics(k, cfg.Namespace)
		return r, fmt.Errorf("failed to install gpu-operator chart: %w", err)
	}

	// Wait for pods running
	if err := waitForAllPodsRunning(k, cfg.Namespace, 900, 5); err != nil {
		emitDiagnostics(k, cfg.Namespace)
		return r, err
	}
	for _, a := range migApplies {
		if err := applyEKSMIGProfileToNodes(k, a); err != nil {
			return r, err
		}
	}

	var migInventory []types.MIGInventory
	if cfg.MIG.EnabledValue() {
		if err := waitForMIGAllocatableResources(k, cfg.MIG, 600, 10); err != nil {
			log.Warn("Timed out waiting for MIG allocatable resources; reporting current inventory", "error", err)
		}
		migInventory, err = collectAndReportMIGInventory(k, cfg.Namespace)
		if err != nil {
			log.Warn("Failed to collect MIG inventory", "error", err)
		}
	}

	r.DeployGpuOperator = &types.Result{MIGInventory: migInventory}
	return r, nil
}

type eksMIGLabelApply struct {
	LabelSelector string
	ProfileLabel  string
	PoolName      string
}

// devicePluginConfigFileYAML returns a full v1 config for the NVIDIA k8s-device-plugin (GPU Operator).
// See: https://github.com/NVIDIA/k8s-device-plugin/blob/v0.17.4/api/config/v1/flags.go
func devicePluginConfigFileYAML(migStrategy string) string {
	return fmt.Sprintf(`version: v1
flags:
  migStrategy: %s
  failOnInitError: true
  nvidiaDriverRoot: "/run/nvidia/driver"
  plugin:
    passDeviceSpecs: true
    deviceListStrategy: envvar
    deviceIDStrategy: uuid
`, migStrategy)
}

// resolveEKSClusterMigStrategy maps tasks.deploy-gpu-operator.mig.cluster_mig_strategy and pool
// layout to ClusterPolicy .Values.mig.strategy. The GPU operator applies this once for the whole
// cluster: GFD sets nvidia.com/mig.strategy on all MIG nodes, and the device plugin coordinates
// with that, so per-node device-plugin ConfigMaps cannot make one node "single" and another
// "mixed" when the cluster policy is mixed.
func resolveEKSClusterMigStrategy(mode string, anyMixed bool) (string, error) {
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case "", "auto":
		if anyMixed {
			return "mixed", nil
		}
		return "single", nil
	case "single":
		if anyMixed {
			return "", fmt.Errorf("cluster_mig_strategy single is incompatible with a node pool of type: mixed; use auto or mixed, or remove mixed pools from this cluster")
		}
		return "single", nil
	case "mixed":
		return "mixed", nil
	default:
		return "", fmt.Errorf("cluster_mig_strategy %q is invalid (use auto, single, or mixed)", mode)
	}
}

func deployK8sHasMIGNodePools(r *tasks.WorkflowResults) bool {
	if r == nil || r.DeployK8s == nil {
		return false
	}
	return r.DeployK8s.EKS.MIGEnabledValue() || r.DeployK8s.AKS.MIGEnabledValue()
}

// mergeMIGDevicePluginAndClusterPolicy sets Helm values for ClusterPolicy mig.strategy and the
// per-pool device-plugin ConfigMap (same on EKS and AKS).
func mergeMIGDevicePluginAndClusterPolicy(cfg *types.Config, poolNames []string, clusterMigStrategy string) string {
	const dpConfigName = "dante-mig-device-plugin-config"
	const dpDefaultKey = "dante-mig-default"
	dpData := map[string]any{
		dpDefaultKey: devicePluginConfigFileYAML("none"),
	}
	for _, poolName := range poolNames {
		spec := cfg.MIG.NodeGroups[poolName]
		poolStrat := "single"
		if strings.EqualFold(strings.TrimSpace(spec.Type), "mixed") {
			poolStrat = "mixed"
		}
		dpData[poolName] = devicePluginConfigFileYAML(poolStrat)
	}
	devicePluginRoot := map[string]any{
		"config": map[string]any{
			"create":  true,
			"name":    dpConfigName,
			"default": dpDefaultKey,
			"data":    dpData,
		},
	}
	if existing, ok := cfg.Values["devicePlugin"].(map[string]any); ok {
		for k, v := range existing {
			if k == "config" || k == "migStrategy" {
				continue
			}
			devicePluginRoot[k] = v
		}
	}
	cfg.Values["devicePlugin"] = devicePluginRoot
	cfg.Values["mig"] = map[string]any{
		"strategy": clusterMigStrategy,
	}
	return dpConfigName
}

func buildMIGNodeLabelApplies(poolNames []string, resolvedByPool map[string]eksMIGProfileResolution) []eksMIGLabelApply {
	applies := make([]eksMIGLabelApply, 0, len(poolNames))
	for _, poolName := range poolNames {
		res := resolvedByPool[poolName]
		applies = append(applies, eksMIGLabelApply{
			LabelSelector: fmt.Sprintf("workload-type=mig,node-group=%s", poolName),
			ProfileLabel:  res.LabelKey,
			PoolName:      poolName,
		})
	}
	return applies
}

func configureEKSMIGValues(cfg *types.Config, r tasks.WorkflowResults) ([]eksMIGLabelApply, error) {
	if !cfg.MIG.EnabledValue() {
		return nil, nil
	}
	if !deployK8sHasMIGNodePools(&r) {
		log.Warn("tasks.deploy-gpu-operator.mig.enabled is true but deploy-k8s did not define any mig_enabled node pools (EKS or AKS); skipping MIG configuration")
		return nil, nil
	}
	if len(cfg.MIG.NodeGroups) == 0 {
		log.Warn("tasks.deploy-gpu-operator.mig.enabled but no node pool entries under mig; add pool keys with type and profiles, or set enabled to false")
		return nil, nil
	}

	poolNames := sortedStringKeysFromMap(cfg.MIG.NodeGroups)
	resolvedByPool := make(map[string]eksMIGProfileResolution, len(poolNames))
	anyMixed := false
	for _, poolName := range poolNames {
		spec := cfg.MIG.NodeGroups[poolName]
		res, err := resolveMIGPoolLayout(spec.Type, spec.Profiles)
		if err != nil {
			return nil, fmt.Errorf("tasks.deploy-gpu-operator.mig.%s: %w", poolName, err)
		}
		resolvedByPool[poolName] = res
		if strings.EqualFold(strings.TrimSpace(spec.Type), "mixed") {
			anyMixed = true
		}
	}

	clusterMigStrategy, err := resolveEKSClusterMigStrategy(cfg.MIG.ClusterMigStrategy, anyMixed)
	if err != nil {
		return nil, fmt.Errorf("tasks.deploy-gpu-operator.mig: %w", err)
	}

	// If the cluster is mixed, every MIG node gets nvidia.com/mig.strategy=mixed from GFD; "single" pools
	// still use per-profile request names in the device plugin (nvidia.com/mig-*), not nvidia.com/gpu.
	if clusterMigStrategy == "mixed" {
		singleTypePools := make([]string, 0)
		for _, poolName := range poolNames {
			if !strings.EqualFold(strings.TrimSpace(cfg.MIG.NodeGroups[poolName].Type), "mixed") {
				singleTypePools = append(singleTypePools, poolName)
			}
		}
		if len(singleTypePools) > 0 {
			log.Notice("MIG: cluster uses mig.strategy mixed; GFD labels all MIG nodes nvidia.com/mig.strategy=mixed. "+
				"Pools with type: single in Dante still get per-profile device-plugin resources: request allocatable nvidia.com/mig-* (see kubectl describe node), not nvidia.com/gpu",
				"pools_type_single", strings.Join(singleTypePools, ","),
			)
		}
	}

	driverVersion := strings.TrimSpace(cfg.MIG.DriverVersion)
	if driverVersion == "" {
		driverVersion = "580.126.09"
	}

	if cfg.Values == nil {
		cfg.Values = make(map[string]any)
	}

	// AKS: partitions come from the node pool gpu_instance parameter — keep GPU Operator mig-manager off,
	// but apply the same Helm mig.strategy + device-plugin ConfigMaps + post-install labels as EKS.
	if r.DeployK8s.AKS.MIGEnabledValue() && !r.DeployK8s.EKS.MIGEnabledValue() {
		if dv := strings.TrimSpace(cfg.MIG.DriverVersion); dv != "" {
			driverVersion = dv
		} else if dv := strings.TrimSpace(r.DeployK8s.AKS.MIGDriverVersion); dv != "" {
			driverVersion = dv
		} else {
			driverVersion = "580.126.09"
		}
		cfg.Values["migManager"] = map[string]any{"enabled": false}
		cfg.Values["driver"] = map[string]any{
			"enabled":        true,
			"version":        driverVersion,
			"usePrecompiled": false,
			"upgradePolicy": map[string]any{
				"autoUpgrade":         true,
				"maxParallelUpgrades": 1,
				"maxUnavailable":      "25%",
				"waitForCompletion":   map[string]any{"timeoutSeconds": 0},
				"gpuPodDeletion":      map[string]any{"force": false, "timeoutSeconds": 300},
				"drain":               map[string]any{"enable": false},
			},
		}
		dpName := mergeMIGDevicePluginAndClusterPolicy(cfg, poolNames, clusterMigStrategy)
		applies := buildMIGNodeLabelApplies(poolNames, resolvedByPool)
		log.Notice("GPU operator configured for AKS MIG",
			"mig_manager", "disabled",
			"cluster_mig_strategy", clusterMigStrategy,
			"device_plugin_config", dpName,
			"driver_version", driverVersion,
			"pools", strings.Join(poolNames, ","))
		return applies, nil
	}

	migManagerValues := map[string]any{"enabled": true}
	customYAML := buildCombinedCustomMIGYAML(resolvedByPool)
	if customYAML != "" {
		migManagerValues["config"] = map[string]any{
			"name":   "dante-mig-parted-config",
			"create": true,
			"data": map[string]any{
				"config.yaml": customYAML,
			},
		}
	}
	cfg.Values["migManager"] = migManagerValues
	cfg.Values["driver"] = map[string]any{
		"enabled":        true,
		"version":        driverVersion,
		"usePrecompiled": false,
		"upgradePolicy": map[string]any{
			"autoUpgrade":         true,
			"maxParallelUpgrades": 1,
			"maxUnavailable":      "25%",
			"waitForCompletion":   map[string]any{"timeoutSeconds": 0},
			"gpuPodDeletion":      map[string]any{"force": false, "timeoutSeconds": 300},
			"drain":               map[string]any{"enable": false},
		},
	}

	dpConfigName := mergeMIGDevicePluginAndClusterPolicy(cfg, poolNames, clusterMigStrategy)
	applies := buildMIGNodeLabelApplies(poolNames, resolvedByPool)

	log.Notice("GPU operator configured for EKS MIG",
		"mig_manager", "enabled",
		"cluster_mig_strategy", clusterMigStrategy,
		"device_plugin_config", dpConfigName,
		"driver_version", driverVersion,
		"pools", strings.Join(poolNames, ","))

	return applies, nil
}

func sortedStringKeysFromMap(m map[string]types.MIGNodeGroupSpec) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

var kubernetesLabelValueRegex = regexp.MustCompile(`^(([A-Za-z0-9][-A-Za-z0-9_.]*)?[A-Za-z0-9])?$`)
var kubernetesLabelSafeCharRegex = regexp.MustCompile(`[^A-Za-z0-9_.-]`)

func isValidKubernetesLabelValue(v string) bool {
	if len(v) > 63 {
		return false
	}
	return kubernetesLabelValueRegex.MatchString(v)
}

type eksMIGProfileResolution struct {
	LabelKey        string
	Geometry        string
	MixedDevices    map[string]int
	UseCustomConfig bool
}

func (r eksMIGProfileResolution) deviceCounts() map[string]int {
	if len(r.MixedDevices) > 0 {
		return r.MixedDevices
	}
	if r.Geometry != "" {
		return map[string]int{r.Geometry: 1}
	}
	return nil
}

func resolveMIGPoolLayout(poolType string, profiles []string) (eksMIGProfileResolution, error) {
	if len(profiles) == 0 {
		return eksMIGProfileResolution{}, fmt.Errorf("profiles must be non-empty")
	}
	t := strings.ToLower(strings.TrimSpace(poolType))
	if t == "" {
		t = "single"
	}
	switch t {
	case "single":
		if len(profiles) != 1 {
			return eksMIGProfileResolution{}, fmt.Errorf("type single requires exactly one profile (got %d)", len(profiles))
		}
		return resolveEKSMIGProfile(strings.TrimSpace(profiles[0]))
	case "mixed":
		counts, err := profileCountsMixed(profiles)
		if err != nil {
			return eksMIGProfileResolution{}, err
		}
		labelSuffix := mixedLayoutLabelSuffix(counts)
		labelKey := "all-" + labelSuffix
		if !isValidKubernetesLabelValue(labelKey) {
			return eksMIGProfileResolution{}, fmt.Errorf("mixed layout produces invalid label key %q", labelKey)
		}
		return eksMIGProfileResolution{
			LabelKey:        labelKey,
			UseCustomConfig: true,
			MixedDevices:    counts,
		}, nil
	default:
		return eksMIGProfileResolution{}, fmt.Errorf("invalid type %q (use single or mixed)", poolType)
	}
}

func profileCountsMixed(profiles []string) (map[string]int, error) {
	counts := make(map[string]int)
	for _, p := range profiles {
		g := geometryFromProfileString(p)
		if g == "" {
			return nil, fmt.Errorf("invalid or unsupported MIG profile %q", strings.TrimSpace(p))
		}
		counts[g]++
	}
	return counts, nil
}

func geometryFromProfileString(profile string) string {
	p := strings.TrimSpace(profile)
	if g := expandMIGProfileShorthand(p); g != "" {
		return g
	}
	if g := normalizeMIGGeometry(p); g != "" {
		return g
	}
	return ""
}

// e.g. 1g.16gb, 2g.32gb (optional trailing g|gb)
var migVNgShorthand = regexp.MustCompile(`(?i)^v?(\d+)g\.(\d+)((gb)|(g))?$`)

// e.g. v1.16G -> 1g.16gb, v2.32G -> 2g.32gb
var migVDotShorthand = regexp.MustCompile(`(?i)^v(\d+)\.(\d+)g$`)

func expandMIGProfileShorthand(s string) string {
	s = strings.TrimSpace(s)
	if m := migVDotShorthand.FindStringSubmatch(s); m != nil {
		return fmt.Sprintf("%sg.%sgb", m[1], m[2])
	}
	if m := migVNgShorthand.FindStringSubmatch(s); m != nil {
		return fmt.Sprintf("%sg.%sgb", m[1], m[2])
	}
	return ""
}

func mixedLayoutLabelSuffix(counts map[string]int) string {
	keys := sortedGeometryKeys(counts)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%sx%d", sanitizeToKubernetesLabelValue(k), counts[k]))
	}
	raw := strings.Join(parts, "-")
	s := sanitizeToKubernetesLabelValue(raw)
	if s == "" {
		s = "mixed"
	}
	return s
}

func sortedGeometryKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func resolveEKSMIGProfile(profile string) (eksMIGProfileResolution, error) {
	if profile == "" {
		return eksMIGProfileResolution{}, fmt.Errorf("profile is empty; set profiles under tasks.deploy-gpu-operator.mig.<node_pool>")
	}

	if strings.HasPrefix(profile, "all-") {
		if !isValidKubernetesLabelValue(profile) {
			return eksMIGProfileResolution{}, fmt.Errorf("profile key %q is not a valid kubernetes label value", profile)
		}
		return eksMIGProfileResolution{
			LabelKey:        profile,
			UseCustomConfig: false,
		}, nil
	}

	geometry := geometryFromProfileString(profile)
	if geometry == "" {
		return eksMIGProfileResolution{}, fmt.Errorf("invalid MIG profile %q", profile)
	}

	keySuffix := sanitizeToKubernetesLabelValue(geometry)
	if keySuffix == "" {
		return eksMIGProfileResolution{}, fmt.Errorf("profile %q resolves to an empty label key", profile)
	}
	labelKey := "all-" + keySuffix
	if !isValidKubernetesLabelValue(labelKey) {
		return eksMIGProfileResolution{}, fmt.Errorf("profile %q produces invalid label key %q", profile, labelKey)
	}

	return eksMIGProfileResolution{
		LabelKey:        labelKey,
		Geometry:        geometry,
		UseCustomConfig: true,
	}, nil
}

func normalizeMIGGeometry(profile string) string {
	v := strings.TrimSpace(profile)
	v = strings.TrimPrefix(v, "mig-")
	v = strings.TrimPrefix(v, "all-")
	if strings.HasSuffix(v, "-gfx") && !strings.Contains(v, "+gfx") {
		v = strings.TrimSuffix(v, "-gfx") + "+gfx"
	}
	return v
}

func sanitizeToKubernetesLabelValue(v string) string {
	s := strings.TrimSpace(v)
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "+", "-")
	s = kubernetesLabelSafeCharRegex.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-._")
	if len(s) > 63 {
		s = s[:63]
		s = strings.Trim(s, "-._")
	}
	return s
}

func migConfigStanza(labelKey string, devices map[string]int) string {
	keys := sortedGeometryKeys(devices)
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("  %s:\n    - devices: all\n      mig-enabled: true\n      mig-devices:\n", labelKey))
	for _, k := range keys {
		sb.WriteString(fmt.Sprintf("        \"%s\": %d\n", k, devices[k]))
	}
	return sb.String()
}

// buildCombinedCustomMIGYAML returns non-empty YAML only when at least one pool needs a custom mig-parted config.
func buildCombinedCustomMIGYAML(resolvedByPool map[string]eksMIGProfileResolution) string {
	uniq := make(map[string]eksMIGProfileResolution)
	for _, res := range resolvedByPool {
		if !res.UseCustomConfig {
			continue
		}
		devs := res.deviceCounts()
		if len(devs) == 0 {
			continue
		}
		uniq[res.LabelKey] = res
	}
	if len(uniq) == 0 {
		return ""
	}
	keys := make([]string, 0, len(uniq))
	for k := range uniq {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	b.WriteString("version: v1\nmig-configs:\n  all-disabled:\n    - devices: all\n      mig-enabled: false\n")
	for _, lk := range keys {
		res := uniq[lk]
		b.WriteString(migConfigStanza(res.LabelKey, res.deviceCounts()))
	}
	return b.String()
}

func applyEKSMIGProfileToNodes(k kubectl.Client, a eksMIGLabelApply) error {
	nodes, err := k.GetNodesWithLabels(kubectl.GetNodesWithLabelsRequest{
		LabelSelector: a.LabelSelector,
	})
	if err != nil {
		return fmt.Errorf("failed to list MIG nodes by label %q: %w", a.LabelSelector, err)
	}
	if len(nodes.Items) == 0 {
		log.Warn("No nodes matched MIG selector; skipping MIG profile label", "selector", a.LabelSelector, "profile", a.ProfileLabel)
		return nil
	}
	for _, node := range nodes.Items {
		args := []string{
			"label", "nodes", node.Metadata.Name,
			fmt.Sprintf("nvidia.com/mig.config=%s", a.ProfileLabel),
			fmt.Sprintf("nvidia.com/device-plugin.config=%s", a.PoolName),
			"--overwrite",
		}
		if _, stderr, err := k.Exec(args...); err != nil {
			return fmt.Errorf("failed to label node %s (mig.config=%s device-plugin.config=%s): %w: %s",
				node.Metadata.Name, a.ProfileLabel, a.PoolName, err, strings.TrimSpace(string(stderr)))
		}
		log.Notice("Applied MIG profile to node", "node", node.Metadata.Name, "profile", a.ProfileLabel,
			"device_plugin_config", a.PoolName, "selector", a.LabelSelector)
	}
	log.Notice("Applied MIG profile to nodes", "profile", a.ProfileLabel, "node_count", len(nodes.Items), "selector", a.LabelSelector)
	return nil
}

func waitForMIGAllocatableResources(k kubectl.Client, mig types.MIGConfig, timeoutSeconds int, pollIntervalSeconds int) error {
	requireMIGResource := migConfigRequiresMIGResource(mig)
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	pollInterval := time.Duration(pollIntervalSeconds) * time.Second
	for {
		nodes, err := k.GetNodesWithLabels(kubectl.GetNodesWithLabelsRequest{LabelSelector: "workload-type=mig"})
		if err == nil {
			for _, node := range nodes.Items {
				if nodeHasExpectedMIGAllocatableResource(node, requireMIGResource) {
					return nil
				}
			}
		}
		if time.Now().After(deadline) {
			if requireMIGResource {
				return fmt.Errorf("no MIG node reported nvidia.com/mig-* allocatable resources")
			}
			return fmt.Errorf("no MIG node reported nvidia.com/gpu or nvidia.com/mig-* allocatable resources")
		}
		time.Sleep(pollInterval)
	}
}

func migConfigRequiresMIGResource(mig types.MIGConfig) bool {
	for _, spec := range mig.NodeGroups {
		if strings.EqualFold(strings.TrimSpace(spec.Type), "mixed") {
			return true
		}
	}
	return strings.EqualFold(strings.TrimSpace(mig.ClusterMigStrategy), "mixed")
}

func nodeHasExpectedMIGAllocatableResource(node kubectl.Node, requireMIGResource bool) bool {
	for name := range node.Status.Allocatable {
		if strings.HasPrefix(name, "nvidia.com/mig-") {
			return true
		}
		if !requireMIGResource && name == "nvidia.com/gpu" {
			return true
		}
	}
	return false
}

func collectAndReportMIGInventory(k kubectl.Client, namespace string) ([]types.MIGInventory, error) {
	nodes, err := k.GetNodesWithLabels(kubectl.GetNodesWithLabelsRequest{
		LabelSelector: "workload-type=mig",
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list MIG nodes: %w", err)
	}
	if len(nodes.Items) == 0 {
		log.Warn("MIG is enabled but no nodes matched workload-type=mig")
		return nil, nil
	}

	podsByNode := map[string]kubectl.Pod{}
	pods, err := k.ListPodsByPattern(namespace, "*mig-manager*")
	if err != nil {
		log.Warn("Failed to list MIG manager pods; reporting allocatable resources only", "namespace", namespace, "error", err)
	} else {
		for _, pod := range pods {
			if pod.Spec.NodeName != "" {
				podsByNode[pod.Spec.NodeName] = pod
			}
		}
	}

	inventory := make([]types.MIGInventory, 0, len(nodes.Items))
	for _, node := range nodes.Items {
		labels := node.Metadata.Labels
		inv := types.MIGInventory{
			NodeName:          node.Metadata.Name,
			AppliedProfile:    labels["nvidia.com/mig.config"],
			MIGStrategy:       labels["nvidia.com/mig.strategy"],
			GraphicsSupported: migProfileHasGraphics(labels["nvidia.com/mig.config"]),
			Resources:         migAllocatableResources(node),
		}

		if pod, ok := podsByNode[node.Metadata.Name]; ok {
			inv.PodName = pod.Metadata.Name
			out, stderr, err := execNvidiaSMIList(k, namespace, pod)
			if err != nil {
				log.Warn("Failed to run nvidia-smi in MIG manager pod",
					"node", node.Metadata.Name,
					"pod", pod.Metadata.Name,
					"stderr", strings.TrimSpace(string(stderr)),
					"error", err)
			} else {
				inv.NvidiaSMIOutput = strings.TrimSpace(string(out))
				inv.GraphicsSupported = inv.GraphicsSupported || migProfileHasGraphics(inv.NvidiaSMIOutput)
			}
		} else {
			log.Warn("No MIG manager pod found for node; reporting allocatable resources only", "node", node.Metadata.Name)
		}

		log.Notice("MIG inventory",
			"node", inv.NodeName,
			"mig_manager_pod", inv.PodName,
			"applied_profile", inv.AppliedProfile,
			"mig_strategy", inv.MIGStrategy,
			"graphics_supported", inv.GraphicsSupported,
			"allocatable", formatMIGInventoryResources(inv.Resources),
			"nvidia_smi", firstLine(inv.NvidiaSMIOutput))

		if recommended := recommendedMIGResource(inv.Resources); recommended != "" {
			log.Notice("MIG scheduling hint",
				"node", inv.NodeName,
				"request_resource", recommended,
				"request_quantity", "1")
		}
		inventory = append(inventory, inv)
	}
	return inventory, nil
}

func execNvidiaSMIList(k kubectl.Client, namespace string, pod kubectl.Pod) ([]byte, []byte, error) {
	container := migManagerContainerName(pod)
	args := []string{"exec", "-n", namespace, pod.Metadata.Name}
	if container != "" {
		args = append(args, "-c", container)
	}
	args = append(args, "--", "nvidia-smi", "-L")
	return k.Exec(args...)
}

func migManagerContainerName(pod kubectl.Pod) string {
	for _, c := range pod.Spec.Containers {
		if strings.Contains(c.Name, "mig-manager") {
			return c.Name
		}
	}
	if len(pod.Spec.Containers) == 1 {
		return pod.Spec.Containers[0].Name
	}
	return "nvidia-mig-manager"
}

func migAllocatableResources(node kubectl.Node) []types.MIGInventoryResource {
	resources := make([]types.MIGInventoryResource, 0)
	for name, qty := range node.Status.Allocatable {
		if strings.HasPrefix(name, "nvidia.com/mig-") || name == "nvidia.com/gpu" {
			resources = append(resources, types.MIGInventoryResource{Name: name, Quantity: qty})
		}
	}
	sort.Slice(resources, func(i, j int) bool {
		return resources[i].Name < resources[j].Name
	})
	return resources
}

func formatMIGInventoryResources(resources []types.MIGInventoryResource) string {
	parts := make([]string, 0, len(resources))
	for _, r := range resources {
		parts = append(parts, fmt.Sprintf("%s=%s", r.Name, r.Quantity))
	}
	return strings.Join(parts, ",")
}

func recommendedMIGResource(resources []types.MIGInventoryResource) string {
	for _, r := range resources {
		if strings.HasPrefix(r.Name, "nvidia.com/mig-") {
			return r.Name
		}
	}
	for _, r := range resources {
		if r.Name == "nvidia.com/gpu" {
			return r.Name
		}
	}
	return ""
}

func migProfileHasGraphics(value string) bool {
	return strings.Contains(strings.ToLower(value), "gfx")
}

func firstLine(value string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(value), "\n")
	return line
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
