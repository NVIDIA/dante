// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_k8s

import (
	"fmt"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

// installAWSLoadBalancerController installs the AWS Load Balancer Controller via Helm
func (t Task) installAWSLoadBalancerController(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	log.Info("Installing AWS Load Balancer Controller via Helm")

	// Get kubeconfig from results
	if r.GetKubeConfig == nil || r.GetKubeConfig.KubeConfig == "" {
		return r, fmt.Errorf("kubeconfig not found in workflow results")
	}

	// Create helm and kubectl clients
	h := helm.NewClient(helm.WithConfigPath(r.GetKubeConfig.KubeConfig))
	k, err := kubectl.NewClient(kubectl.WithConfigPath(r.GetKubeConfig.KubeConfig))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	// Ensure kube-system namespace exists (it should, but let's be safe)
	if err := k.CreateNamespace(kubectl.CreateNamespaceRequest{
		Namespace: "kube-system",
	}); err != nil {
		log.Debug("kube-system namespace already exists or failed to create", "error", err)
	}

	// Add the EKS Helm repository
	log.Info("Adding EKS Helm chart repository")
	if err := h.RepoAdd(helm.RepoAddRequest{
		Name: "",
		URL:  "https://aws.github.io/eks-charts",
	}); err != nil {
		return r, fmt.Errorf("failed to add eks helm repo: %w", err)
	}

	// Install or upgrade AWS Load Balancer Controller
	log.Info("Installing AWS Load Balancer Controller chart", "role_arn", r.DeployK8s.EKS.LoadBalancerControllerRoleARN)

	installReq := helm.InstallRequest{
		Name:      "aws-load-balancer-controller",
		RepoPath:  "eks-charts/aws-load-balancer-controller",
		Namespace: "kube-system",
		Version:   "1.16.0", // Pin version to avoid breaking changes from newer chart versions
		Values: map[string]any{
			"clusterName": r.DeployK8s.ClusterName,
			"region":      r.DeployK8s.EKS.Region,
			"serviceAccount": map[string]any{
				"create": true,
				"name":   "aws-load-balancer-controller",
				"annotations": map[string]interface{}{
					"eks.amazonaws.com/role-arn": r.DeployK8s.EKS.LoadBalancerControllerRoleARN,
				},
			},
			// VPC ID is automatically detected by the controller
			"enableWaf":    false,
			"enableWafv2":  false,
			"enableShield": false,
		},
	}

	if err := h.Install(installReq); err != nil {
		return r, fmt.Errorf("failed to install AWS Load Balancer Controller: %w", err)
	}

	// Wait for the deployment to be ready
	log.Info("Waiting for AWS Load Balancer Controller deployment to be ready")
	if err := waitForAWSLBCDeployment(k, 300, 10); err != nil {
		return r, fmt.Errorf("AWS Load Balancer Controller deployment not ready: %w", err)
	}

	// Wait for the webhook service to have endpoints (critical for Service mutations)
	log.Info("Waiting for AWS Load Balancer Controller webhook service endpoints")
	if err := waitForAWSLBCWebhook(k, 120, 5); err != nil {
		return r, fmt.Errorf("AWS Load Balancer Controller webhook not ready: %w", err)
	}

	log.Notice("OK: Installed AWS Load Balancer Controller")
	return r, nil
}

// waitForAWSLBCDeployment waits for the AWS Load Balancer Controller deployment to be ready.
// timeoutSeconds defines the overall timeout, pollIntervalSeconds defines the polling cadence.
func waitForAWSLBCDeployment(k kubectl.Client, timeoutSeconds int, pollIntervalSeconds int) error {
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	pollInterval := time.Duration(pollIntervalSeconds) * time.Second
	deploymentName := "aws-load-balancer-controller"
	namespace := "kube-system"

	for {
		// Check deployment status using kubectl
		stdout, stderr, err := k.Exec("get", "deployment", deploymentName, "-n", namespace,
			"-o", "jsonpath={.status.readyReplicas}/{.status.replicas}")
		if err != nil {
			if time.Now().After(deadline) {
				return fmt.Errorf("deployment %s not found in namespace %s: %w (stderr: %s)", deploymentName, namespace, err, string(stderr))
			}
			log.Debug("Waiting for deployment to exist", "deployment", deploymentName, "namespace", namespace)
			time.Sleep(pollInterval)
			continue
		}

		status := strings.TrimSpace(string(stdout))
		parts := strings.Split(status, "/")
		if len(parts) == 2 && parts[0] != "" && parts[1] != "" && parts[0] == parts[1] {
			log.Notice("AWS Load Balancer Controller deployment is ready", "status", status)
			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("deployment %s not ready in namespace %s within timeout (status: %s)", deploymentName, namespace, status)
		}

		log.Debug("Waiting for deployment to be ready", "deployment", deploymentName, "status", status)
		time.Sleep(pollInterval)
	}
}

// waitForAWSLBCWebhook waits for the AWS Load Balancer Controller webhook service to have endpoints.
// This is critical because Kubernetes will reject Service mutations if the webhook has no endpoints.
func waitForAWSLBCWebhook(k kubectl.Client, timeoutSeconds int, pollIntervalSeconds int) error {
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	pollInterval := time.Duration(pollIntervalSeconds) * time.Second
	serviceName := "aws-load-balancer-webhook-service"
	namespace := "kube-system"

	for {
		// Check if the endpoints exist and have addresses
		stdout, _, err := k.Exec("get", "endpoints", serviceName, "-n", namespace,
			"-o", "jsonpath={.subsets[*].addresses[*].ip}")
		if err != nil {
			if time.Now().After(deadline) {
				return fmt.Errorf("endpoints for %s not found in namespace %s within timeout", serviceName, namespace)
			}
			log.Debug("Waiting for webhook endpoints to exist", "service", serviceName)
			time.Sleep(pollInterval)
			continue
		}

		ips := strings.TrimSpace(string(stdout))
		if ips != "" {
			log.Notice("AWS Load Balancer Controller webhook endpoints ready", "endpoints", ips)
			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("webhook service %s has no endpoints in namespace %s within timeout", serviceName, namespace)
		}

		log.Debug("Waiting for webhook endpoints to be registered", "service", serviceName)
		time.Sleep(pollInterval)
	}
}
