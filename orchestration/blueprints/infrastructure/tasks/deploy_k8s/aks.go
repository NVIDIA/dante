// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_k8s

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/tofu"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_k8s/types"
)

const (
	AKSIACModule = "k8s_deployment/aks"
)

type aksModuleOutput struct {
	ClusterName         stringOutput `json:"kubernetes_cluster_name"`
	ResourceGroup       stringOutput `json:"resource_group_name"`
	ExternalDNSClientID stringOutput `json:"external_dns_client_id"`
}

type aksTerraformPool struct {
	VMSize                string            `json:"vm_size"`
	NodeCount             int               `json:"node_count"`
	MinCount              int               `json:"min_count"`
	MaxCount              int               `json:"max_count"`
	AutoScalingEnabled    bool              `json:"auto_scaling_enabled"`
	NodeLabels            map[string]string `json:"node_labels"`
	NodeTaints            []nodeGroupTaint  `json:"node_taints"`
	MIGEnabled            bool              `json:"mig_enabled"`
	MIGGPUInstanceProfile string            `json:"mig_gpu_instance_profile"`
}

func cloneNodeGroupMap(in map[string]types.NodeGroup) map[string]types.NodeGroup {
	out := make(map[string]types.NodeGroup, len(in))
	for k, v := range in {
		ng := v
		if v.Labels != nil {
			ng.Labels = maps.Clone(v.Labels)
		}
		if len(v.Taints) > 0 {
			ng.Taints = append([]types.NodeGroupTaint(nil), v.Taints...)
		}
		out[k] = ng
	}
	return out
}

func aksVMSize(g types.NodeGroup) string {
	if g.VMSize != "" {
		return g.VMSize
	}
	return g.InstanceType
}

func migConfigAutoscaleEnabled(m types.MIGConfig) bool {
	if m.EnableAutoscaling == nil {
		return true
	}
	return *m.EnableAutoscaling
}

func (t Task) mergeLegacyAKSMIGPool(groups map[string]types.NodeGroup) {
	if !t.conf.AKS.MIG.Enabled {
		return
	}
	if _, exists := groups["migpool"]; exists {
		return
	}
	for _, g := range groups {
		if g.MIGEnabledValue() {
			return
		}
	}
	m := t.conf.AKS.MIG
	enableAS := migConfigAutoscaleEnabled(m)
	des := m.NodeCount
	minN, maxN := m.MinCount, m.MaxCount
	if !enableAS {
		minN, maxN = des, des
	}
	migEn := true
	profile := m.GPUInstanceProfile
	groups["migpool"] = types.NodeGroup{
		InstanceType:          m.VMType,
		DesiredCapacity:       des,
		MinCapacity:           minN,
		MaxCapacity:           maxN,
		MIGEnabled:            &migEn,
		MIGGPUInstanceProfile: profile,
		Labels:                map[string]string{},
	}
}

func (t Task) defaultAKSNodeGroups() map[string]types.NodeGroup {
	pools := map[string]types.NodeGroup{
		"gpupool": {
			InstanceType:    "Standard_NV36ads_A10_v5",
			DesiredCapacity: 2,
			MinCapacity:     1,
			MaxCapacity:     2,
			Labels: map[string]string{
				"node-type":      "gpu",
				"nvidia.com/gpu": "true",
			},
		},
		"cachepool": {
			InstanceType:    "Standard_D8s_v3",
			DesiredCapacity: 1,
			MinCapacity:     1,
			MaxCapacity:     1,
			Labels:          map[string]string{},
		},
	}
	if t.conf.AKS.MIG.Enabled {
		m := t.conf.AKS.MIG
		enableAS := migConfigAutoscaleEnabled(m)
		des := m.NodeCount
		minN, maxN := m.MinCount, m.MaxCount
		if !enableAS {
			minN, maxN = des, des
		}
		migEn := true
		pools["migpool"] = types.NodeGroup{
			InstanceType:          m.VMType,
			DesiredCapacity:       des,
			MinCapacity:           minN,
			MaxCapacity:           maxN,
			MIGEnabled:            &migEn,
			MIGGPUInstanceProfile: m.GPUInstanceProfile,
			Labels:                map[string]string{},
		}
	}
	return pools
}

func (t Task) resolveAKSNodeGroups() map[string]types.NodeGroup {
	var pools map[string]types.NodeGroup
	if len(t.conf.AKS.NodeGroups) > 0 {
		pools = cloneNodeGroupMap(t.conf.AKS.NodeGroups)
		t.mergeLegacyAKSMIGPool(pools)
	} else {
		pools = t.defaultAKSNodeGroups()
	}
	return pools
}

// applyAKSMIGAzureLabels adds AKS-specific MIG node labels (gpu.nvidia.com/mig.profile) after EKS-shared MIG labels.
func (t Task) applyAKSMIGAzureLabels(nodeGroups map[string]types.NodeGroup) {
	for name, g := range nodeGroups {
		if !g.MIGEnabledValue() {
			continue
		}
		profile := g.MIGGPUInstanceProfile
		if profile == "" {
			profile = t.conf.AKS.MIG.GPUInstanceProfile
		}
		if profile == "" {
			profile = "MIG1g"
		}
		if g.Labels == nil {
			g.Labels = map[string]string{}
		}
		g.Labels["gpu.nvidia.com/mig.profile"] = profile
		nodeGroups[name] = g
		log.Notice("AKS MIG profile label applied", "pool", name, "gpu.nvidia.com/mig.profile", profile)
	}
}

func castAKSNodePoolsToTerraform(groups map[string]types.NodeGroup) map[string]aksTerraformPool {
	out := make(map[string]aksTerraformPool, len(groups))
	for name, g := range groups {
		vm := aksVMSize(g)
		if vm == "" {
			vm = "Standard_D2_v2"
		}
		autoSc := g.MaxCapacity != g.MinCapacity
		tf := aksTerraformPool{
			VMSize:             vm,
			NodeCount:          g.DesiredCapacity,
			AutoScalingEnabled: autoSc,
			NodeLabels:         g.Labels,
			NodeTaints:         castNodeGroupTaints(g.Taints),
			MIGEnabled:         g.MIGEnabledValue(),
		}
		if tf.NodeLabels == nil {
			tf.NodeLabels = map[string]string{}
		}
		if autoSc {
			tf.MinCount = g.MinCapacity
			tf.MaxCount = g.MaxCapacity
		} else {
			tf.MinCount = g.DesiredCapacity
			tf.MaxCount = g.DesiredCapacity
		}
		if g.MIGEnabledValue() {
			tf.MIGGPUInstanceProfile = g.MIGGPUInstanceProfile
			if tf.MIGGPUInstanceProfile == "" {
				tf.MIGGPUInstanceProfile = "MIG1g"
			}
		}
		out[name] = tf
	}
	return out
}

func firstMIGPoolGPUProfile(groups map[string]types.NodeGroup, global string) string {
	name := firstMIGNodePoolName(groups)
	if name == "" {
		return global
	}
	g := groups[name]
	if g.MIGGPUInstanceProfile != "" {
		return g.MIGGPUInstanceProfile
	}
	return global
}

func firstMIGPoolVMSize(groups map[string]types.NodeGroup) string {
	name := firstMIGNodePoolName(groups)
	if name == "" {
		return ""
	}
	return aksVMSize(groups[name])
}

func (t Task) validateAKSOptions(conf tasks.WorkflowConfig) {
	if conf.AKS.Location == "" {
		log.Suggestion("Azure region required when using AKS deploy mode", &conf, &conf.AKS.Location, "azure region")
	}
	if conf.Tasks.DeployK8s.ClusterName == "" {
		log.Suggestion("ClusterName required when deploying AKS cluster", &conf, &conf.Tasks.DeployK8s.ClusterName, "<cluster-name>")
	}
}

func (t Task) deployAKS(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	r.DeployK8s = &types.Result{}

	log.Debug(fmt.Sprintf("Using AKS subscription ID: %s", t.clients.AKS.SubscriptionID))

	if err := os.Setenv("ARM_USE_CLI", "false"); err != nil {
		return r, fmt.Errorf("failed to set ARM_USE_CLI: %w", err)
	}
	if err := os.Setenv("ARM_SUBSCRIPTION_ID", t.clients.AKS.SubscriptionID); err != nil {
		return r, fmt.Errorf("failed to set ARM_SUBSCRIPTION_ID: %w", err)
	}
	if err := os.Setenv("ARM_TENANT_ID", t.clients.AKS.TenantID); err != nil {
		return r, fmt.Errorf("failed to set ARM_TENANT_ID: %w", err)
	}
	if err := os.Setenv("ARM_CLIENT_ID", t.clients.AKS.ClientID); err != nil {
		return r, fmt.Errorf("failed to set ARM_CLIENT_ID: %w", err)
	}
	if err := os.Setenv("ARM_CLIENT_SECRET", t.clients.AKS.ClientSecret); err != nil {
		return r, fmt.Errorf("failed to set ARM_CLIENT_SECRET: %w", err)
	}

	if err := os.Setenv("AZURE_SUBSCRIPTION_ID", t.clients.AKS.SubscriptionID); err != nil {
		return r, fmt.Errorf("failed to set AZURE_SUBSCRIPTION_ID: %w", err)
	}
	if err := os.Setenv("AZURE_TENANT_ID", t.clients.AKS.TenantID); err != nil {
		return r, fmt.Errorf("failed to set AZURE_TENANT_ID: %w", err)
	}
	if err := os.Setenv("AZURE_CLIENT_ID", t.clients.AKS.ClientID); err != nil {
		return r, fmt.Errorf("failed to set AZURE_CLIENT_ID: %w", err)
	}
	if err := os.Setenv("AZURE_CLIENT_SECRET", t.clients.AKS.ClientSecret); err != nil {
		return r, fmt.Errorf("failed to set AZURE_CLIENT_SECRET: %w", err)
	}

	configNodeGroups := t.resolveAKSNodeGroups()
	t.applyMIGLabelsToNodeGroups(configNodeGroups)
	t.applyAKSMIGAzureLabels(configNodeGroups)
	tfPools := castAKSNodePoolsToTerraform(configNodeGroups)
	r.DeployK8s.AKS.NodeGroups = configNodeGroups

	tc, err := tofu.NewClient(t.clients.Tofu)
	if err != nil {
		return r, fmt.Errorf("failed to init tofu for deploy AKS: %w", err)
	}
	err = tc.Init(tofu.InitRequest{
		Module: AKSIACModule,
	})
	if err != nil {
		log.Notice("Failed: Init tofu for AKS")
		return r, fmt.Errorf("failed to init tofu for AKS: %w", err)
	}
	log.Notice("OK: Init tofu for AKS")

	if !t.conf.SkipApply {
		req := tofu.ApplyRequest{
			Module: AKSIACModule,
			Args: map[string]any{
				"cluster_name":        t.conf.ClusterName,
				"location":            t.clients.AKS.Location,
				"subscription_id":     t.clients.AKS.SubscriptionID,
				"tenant_id":           t.clients.AKS.TenantID,
				"client_id":           t.clients.AKS.ClientID,
				"client_secret":       t.clients.AKS.ClientSecret,
				"resource_group_name": t.clients.AKS.ResourceGroup,
				"node_pools":          tfPools,
			},
		}

		if t.conf.AKS.KubernetesVersion != "" {
			req.Args["kubernetes_version"] = t.conf.AKS.KubernetesVersion
		}

		log.Info("deploying AKS with node pool map", "pools", len(tfPools))
		err = tc.Apply(req)
		if err != nil {
			log.Notice("Failed: Apply tofu for AKS")
			return r, fmt.Errorf("failed to apply tofu for AKS: %w", err)
		}
		log.Notice("OK: Apply tofu for AKS")
	} else {
		log.Warn("Skipping terraform apply - no promises cluster is healthy!")
	}

	out, err := tc.Output(tofu.OutputRequest{
		Module: AKSIACModule,
	})
	if err != nil {
		return r, err
	}

	osOut := aksModuleOutput{}
	err = json.Unmarshal(out, &osOut)
	if err != nil {
		return r, fmt.Errorf("failed to unmarshal output from aks module: %w", err)
	}
	log.Debug(fmt.Sprintf("Loaded output from aks module: %+v", osOut))

	r.DeployK8s.ClusterName = osOut.ClusterName.Value
	r.DeployK8s.AKS.ResourceGroup = osOut.ResourceGroup.Value
	r.DeployK8s.AKS.ExternalDNSClientID = osOut.ExternalDNSClientID.Value
	r.DeployK8s.AKS.Location = t.clients.AKS.Location
	r.DeployK8s.AKS.SubscriptionID = t.clients.AKS.SubscriptionID
	r.DeployK8s.AKS.TenantID = t.clients.AKS.TenantID
	r.DeployK8s.AKS.ClientID = t.clients.AKS.ClientID
	r.DeployK8s.AKS.ClientSecret = t.clients.AKS.ClientSecret
	r.DeployK8s.AKS.ManagedIdentity = ""
	r.DeployK8s.AKS.CertificateID = ""

	mig := migNodePoolsEnabled(configNodeGroups)
	r.DeployK8s.AKS.MIGEnabled = &mig
	r.DeployK8s.AKS.MIGPoolName = firstMIGNodePoolName(configNodeGroups)
	r.DeployK8s.AKS.MIGVMSize = firstMIGPoolVMSize(configNodeGroups)
	r.DeployK8s.AKS.MIGGPUInstanceProfile = firstMIGPoolGPUProfile(configNodeGroups, t.conf.AKS.MIG.GPUInstanceProfile)
	r.DeployK8s.AKS.MIGStrategy = t.conf.AKS.MIG.Strategy
	r.DeployK8s.AKS.MIGDriverVersion = t.conf.AKS.MIG.DriverVersion
	if r.DeployK8s.AKS.MIGEnabledValue() {
		log.Notice("AKS MIG node pools present",
			"first_pool", r.DeployK8s.AKS.MIGPoolName,
			"vm_size", r.DeployK8s.AKS.MIGVMSize,
			"mig_profile", r.DeployK8s.AKS.MIGGPUInstanceProfile)
	}
	return r, nil
}
