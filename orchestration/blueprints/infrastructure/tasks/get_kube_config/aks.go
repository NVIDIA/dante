// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package get_kube_config

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

func (t Task) validateAKSOptions(conf tasks.WorkflowConfig) {
	if conf.AKS.Location == "" {
		log.Suggestion("Azure region required when using AKS deploy mode", &conf, &conf.AKS.Location, "azure region")
	}
}

func (t Task) clusterExistsAKS() (bool, error) {
	clusterName := t.workflowConf.Tasks.DeployK8s.ClusterName
	if clusterName == "" {
		clusterName = t.conf.ClusterName
	}

	log.Notice(fmt.Sprintf("Checking if AKS cluster exists: %s", clusterName))

	// Login with service principal for Azure CLI authentication
	loginCmd := exec.Command("az", "login",
		"--service-principal",
		"--tenant", t.clients.AKS.TenantID,
		"--username", t.clients.AKS.ClientID,
		"--password", t.clients.AKS.ClientSecret)

	if output, err := loginCmd.CombinedOutput(); err != nil {
		return false, fmt.Errorf("failed to login with service principal: %w, output: %s", err, string(output))
	}

	// Set subscription
	subCmd := exec.Command("az", "account", "set", "--subscription", t.clients.AKS.SubscriptionID)
	if output, err := subCmd.CombinedOutput(); err != nil {
		return false, fmt.Errorf("failed to set subscription: %w, output: %s", err, string(output))
	}

	// Check if cluster exists
	cmd := exec.Command("az", "aks", "show",
		"--resource-group", t.clients.AKS.ResourceGroup,
		"--name", clusterName)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		stderrStr := stderr.String()
		// Check if the error is because the cluster doesn't exist
		if strings.Contains(stderrStr, "ResourceNotFound") || strings.Contains(stderrStr, "could not be found") {
			log.Notice(fmt.Sprintf("AKS cluster does not exist: %s", clusterName))
			return false, nil
		}
		// Other errors should be returned
		return false, fmt.Errorf("failed to check if AKS cluster exists: %w, stderr: %s", err, stderrStr)
	}

	log.Notice(fmt.Sprintf("AKS cluster exists: %s", clusterName))
	return true, nil
}

func (t Task) makeAKSKubeConfig() error {
	log.Notice(fmt.Sprintf("Ensuring kube config is present at: %s", t.conf.OutputKubeConfigPath))

	// Get the cluster name from DeployK8s task (where cluster was created)
	clusterName := t.workflowConf.Tasks.DeployK8s.ClusterName
	if clusterName == "" {
		// Fallback to GetKubeConfig's own cluster name if specified
		clusterName = t.conf.ClusterName
	}

	// Login with service principal for Azure CLI authentication
	loginCmd := exec.Command("az", "login",
		"--service-principal",
		"--tenant", t.clients.AKS.TenantID,
		"--username", t.clients.AKS.ClientID,
		"--password", t.clients.AKS.ClientSecret)

	if output, err := loginCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to login with service principal: %w, output: %s", err, string(output))
	}

	// Set subscription
	subCmd := exec.Command("az", "account", "set", "--subscription", t.clients.AKS.SubscriptionID)
	if output, err := subCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to set subscription: %w, output: %s", err, string(output))
	}

	kcCmd := exec.Command("az", "aks", "get-credentials",
		"--resource-group", t.clients.AKS.ResourceGroup,
		"--name", clusterName,
		"--file", t.conf.OutputKubeConfigPath)

	kcCmd.Stdout = log.StdoutStream()
	kcCmd.Stderr = log.StderrStream()

	err := kcCmd.Run()
	if err != nil {
		return fmt.Errorf("failed to get kube config from azure: %w", err)
	}
	return nil
}
