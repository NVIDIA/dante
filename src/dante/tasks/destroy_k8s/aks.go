// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_k8s

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/azure"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/tofu"
	"github.com/nvidia/dante/src/dante/tasks"
)

const (
	AKSIACModule = "k8s_deployment/aks"
)

func (t Task) destroyAKS(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	// Use cluster name from deploy-k8s configuration
	clusterName := t.workflowConf.Tasks.DeployK8s.ClusterName
	log.Info(fmt.Sprintf("Destroying AKS cluster %s...", clusterName))
	tc, err := tofu.NewClient(t.clients.Tofu)
	if err != nil {
		return r, fmt.Errorf("failed init tofu for destroy AKS: %w", err)
	}
	azureClient := azure.NewClient(t.clients.AKS)

	err = tc.Init(tofu.InitRequest{
		Module: AKSIACModule,
	})
	if err != nil {
		log.Notice("Failed: Init tofu for AKS")
		return r, fmt.Errorf("failed to init tofu for AKS: %w", err)
	}

	log.Notice("OK: Init tofu for AKS")

	// Run escape hatch if enabled
	err = t.nukeKubernetesResources(tc, AKSIACModule)
	if err != nil {
		log.Warn("Failed to nuke kubernetes resources (continuing anyway)", "error", err)
	}

	req := tofu.DestroyRequest{
		Module: AKSIACModule,
		Args: map[string]any{
			"cluster_name":        clusterName,
			"location":            t.clients.AKS.Location,
			"resource_group_name": t.clients.AKS.ResourceGroup,
			"client_secret":       t.clients.AKS.ClientSecret,
			"client_id":           t.clients.AKS.ClientID,
			"tenant_id":           t.clients.AKS.TenantID,
			"subscription_id":     t.clients.AKS.SubscriptionID,
		},
		SkipRefresh: *t.conf.EscapeHatchClearKubeFromState, // Skip refresh when we've cleared kube resources
	}
	err = tc.Destroy(req)
	if err != nil {
		log.Notice("Failed: Destroy tofu for AKS")
		// Even if Terraform destroy fails, attempt to delete the entire resource group
		if rg := t.clients.AKS.ResourceGroup; rg != "" {
			_ = azureClient.DeleteResourceGroup(context.Background(), rg)
		}
		return r, fmt.Errorf("failed to destroy tofu for AKS: %w", err)
	}
	log.Notice("OK: Destroy tofu for AKS")

	// Always attempt to delete the entire resource group to ensure full cleanup
	if rg := t.clients.AKS.ResourceGroup; rg != "" {
		if err := azureClient.DeleteResourceGroup(context.Background(), rg); err != nil {
			log.Warn("failed to delete resource group", "name", rg, "error", err)
		} else {
			log.Notice("OK: Deleted Azure Resource Group", "name", rg)
		}
	}

	return r, nil
}
