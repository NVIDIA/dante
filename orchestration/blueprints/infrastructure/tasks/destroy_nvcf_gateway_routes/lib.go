// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nvcf_gateway_routes

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nvcf_gateway_routes/types"
)

const (
	TaskName    = "destroy-nvcf-gateway-routes"
	Description = "Destroys NVCF Envoy Gateway routes"

	// Namespace constants - must match deploy task
	gatewayNamespace = "envoy-gateway-system"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing destroy-nvcf-gateway-routes")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DestroyNvcfGatewayRoutes,
		clients:      c.Clients(),
	}
	return &t, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	// Check if cluster exists - if GetKubeConfig was run and cluster doesn't exist, return early
	if r.GetKubeConfig != nil && !r.GetKubeConfig.ClusterExists {
		log.Notice("Cluster does not exist, skipping destroy-nvcf-gateway-routes")
		return r, nil
	}

	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	h := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)))

	// Step 1: Delete EnvoyProxy and GatewayClass
	if err := t.deleteEnvoyProxyAndGatewayClass(k); err != nil {
		log.Warn("Failed to delete EnvoyProxy/GatewayClass (may not exist)", "error", err)
	}

	// Step 2: Uninstall Envoy Gateway Helm release
	if err := t.uninstallEnvoyGateway(h); err != nil {
		// Log but don't fail - release may not exist
		log.Warn("Failed to uninstall Envoy Gateway Helm release", "error", err)
	}

	// Step 3: Delete the namespaces (both envoy-gateway-system and envoy-gateway)
	if err := t.deleteNamespaces(k); err != nil {
		log.Warn("Failed to delete namespaces (may not exist)", "error", err)
	}

	log.Notice("OK: NVCF Gateway Routes destroyed")
	return r, nil
}

// deleteEnvoyProxyAndGatewayClass deletes the EnvoyProxy and GatewayClass resources
func (t Task) deleteEnvoyProxyAndGatewayClass(k kubectl.Client) error {
	log.Notice("Deleting EnvoyProxy and GatewayClass resources")

	// Delete Gateway resources in envoy-gateway namespace
	log.Info("Deleting Gateway nvcf-gateway", "namespace", gatewayNamespace)
	if _, _, err := k.Exec("delete", "gateway", "nvcf-gateway", "-n", gatewayNamespace, "--ignore-not-found"); err != nil {
		log.Warn("Failed to delete Gateway", "error", err)
	}

	// Delete HTTPRoute in envoy-gateway namespace
	log.Info("Deleting HTTPRoute nvcf-api", "namespace", gatewayNamespace)
	if _, _, err := k.Exec("delete", "httproute", "nvcf-api", "-n", gatewayNamespace, "--ignore-not-found"); err != nil {
		log.Warn("Failed to delete HTTPRoute", "error", err)
	}

	// Delete TCPRoute in envoy-gateway namespace
	log.Info("Deleting TCPRoute grpc", "namespace", gatewayNamespace)
	if _, _, err := k.Exec("delete", "tcproute", "grpc", "-n", gatewayNamespace, "--ignore-not-found"); err != nil {
		log.Warn("Failed to delete TCPRoute", "error", err)
	}

	// Delete GatewayClass (cluster-scoped)
	log.Info("Deleting GatewayClass", "name", t.conf.EnvoyGatewayName)
	if _, _, err := k.Exec("delete", "gatewayclass", t.conf.EnvoyGatewayName, "--ignore-not-found"); err != nil {
		log.Warn("Failed to delete GatewayClass", "error", err)
	}

	// Delete EnvoyProxy in envoy-gateway-system namespace
	log.Info("Deleting EnvoyProxy nvcf-proxy-config", "namespace", gatewayNamespace)
	if _, _, err := k.Exec("delete", "envoyproxy", "nvcf-proxy-config", "-n", gatewayNamespace, "--ignore-not-found"); err != nil {
		log.Warn("Failed to delete EnvoyProxy", "error", err)
	}

	// Delete ReferenceGrant in nvcf namespace
	log.Info("Deleting ReferenceGrant allow-routes-to-nvcf", "namespace", "nvcf")
	if _, _, err := k.Exec("delete", "referencegrant", "allow-routes-to-nvcf", "-n", "nvcf", "--ignore-not-found"); err != nil {
		log.Warn("Failed to delete ReferenceGrant", "error", err)
	}

	log.Notice("OK: EnvoyProxy and GatewayClass deleted")
	return nil
}

// uninstallEnvoyGateway uninstalls the Envoy Gateway Helm release
func (t Task) uninstallEnvoyGateway(h helm.Client) error {
	log.Notice("Uninstalling Envoy Gateway Helm release", "name", t.conf.EnvoyGatewayName, "namespace", gatewayNamespace)

	if err := h.Uninstall(helm.UninstallRequest{
		Name:      t.conf.EnvoyGatewayName,
		Namespace: gatewayNamespace,
	}); err != nil {
		// Ignore "not found" errors for idempotency
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			log.Notice("Helm release not found; skipping uninstall", "name", t.conf.EnvoyGatewayName)
			return nil
		}
		return fmt.Errorf("failed to uninstall Envoy Gateway: %w", err)
	}

	log.Notice("OK: Envoy Gateway uninstalled")
	return nil
}

// deleteNamespaces deletes both envoy-gateway-system and envoy-gateway namespaces
func (t Task) deleteNamespaces(k kubectl.Client) error {
	namespacesToDelete := []string{gatewayNamespace, gatewayNamespace}

	for _, ns := range namespacesToDelete {
		log.Notice("Deleting namespace", "namespace", ns)
		if _, _, err := k.Exec("delete", "namespace", ns, "--ignore-not-found"); err != nil {
			log.Warn("Failed to delete namespace", "namespace", ns, "error", err)
		} else {
			log.Notice("OK: Namespace deleted", "namespace", ns)
		}
	}

	return nil
}
