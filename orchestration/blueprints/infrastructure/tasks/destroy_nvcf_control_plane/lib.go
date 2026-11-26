// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nvcf_control_plane

import (
	"fmt"

	helm "github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	deploy_types "github.com/nvidia/dante/src/dante/tasks/deploy_nvcf_control_plane/types"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nvcf_control_plane/types"
)

const (
	TaskName    = "destroy-nvcf-control-plane"
	Description = "Destroys NVCF control plane Helm charts"
)

// defaultNamespaces matches the namespaces used in the root SelfHostedJustfile
var defaultNamespaces = map[string]string{
	"helm-nvcf-cassandra":          "cassandra-system",
	"helm-nvcf-openbao-server":     "vault-system",
	"helm-nvcf-nats":               "nats-system",
	"helm-nvcf-api-keys":           "api-keys",
	"helm-nvcf-sis":                "sis",
	"helm-nvcf-ess-api":            "ess",
	"helm-nvcf-api":                "nvcf",
	"helm-nvcf-invocation-service": "nvcf",
	"helm-nvcf-grpc-proxy":         "nvcf",
	"helm-nvcf-notary-service":     "nvcf",
}

type Task struct {
	conf         types.Config
	deployConf   deploy_types.Config
	clients      tasks.ClientConfig
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DestroyNvcfControlPlane,
		deployConf:   conf.Tasks.DeployNvcfControlPlane,
		clients:      conf.Clients(),
		workflowConf: conf,
	}

	if t.conf.Skip {
		return t, nil
	}

	return t, nil
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: DestroyNvcfControlPlane skipped")
		return r, nil
	}

	// Check if cluster exists - if GetKubeConfig was run and cluster doesn't exist, return early
	if r.GetKubeConfig != nil && !r.GetKubeConfig.ClusterExists {
		log.Notice("Cluster does not exist, skipping destroy-nvcf-control-plane")
		r.DestroyNvcfControlPlane = &types.Result{}
		return r, nil
	}

	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}
	helmClient := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)))

	// Define chart uninstallation order (reverse of deployment)
	chartUninstalls := []struct {
		name        string
		chartName   string
		releaseName string
		namespace   string
	}{
		{"Notary", "helm-nvcf-notary-service", "", t.deployConf.Charts.Notary.ChartConfig.Namespace},
		{"gRPC Proxy", "helm-nvcf-grpc-proxy", "", t.deployConf.Charts.GRPCProxy.ChartConfig.Namespace},
		{"Invocation", "helm-nvcf-invocation-service", "", t.deployConf.Charts.Invocation.ChartConfig.Namespace},
		{"API", "helm-nvcf-api", "", t.deployConf.Charts.API.ChartConfig.Namespace},
		{"ESS", "helm-nvcf-ess-api", "", t.deployConf.Charts.ESS.ChartConfig.Namespace},
		{"SIS", "helm-nvcf-sis", "", t.deployConf.Charts.SIS.ChartConfig.Namespace},
		{"API Keys", "helm-nvcf-api-keys", "", t.deployConf.Charts.APIKeys.ChartConfig.Namespace},
		{"NATS", "helm-nvcf-nats", "nats", t.deployConf.Charts.Nats.ChartConfig.Namespace},
		{"OpenBao", "helm-nvcf-openbao-server", "openbao-server", t.deployConf.Charts.Openbao.ChartConfig.Namespace},
		{"Cassandra", "helm-nvcf-cassandra", "cassandra", t.deployConf.Charts.Cassandra.ChartConfig.Namespace},
	}

	// Uninstall each chart
	for _, uninstall := range chartUninstalls {
		// Use default namespace if not explicitly configured
		namespace := uninstall.namespace
		if namespace == "" {
			namespace = defaultNamespaces[uninstall.chartName]
			log.Debug("Using default namespace for chart", "chart", uninstall.name, "namespace", namespace)
		}

		log.Info("Uninstalling chart", "chart", uninstall.name, "namespace", namespace)
		releaseName := uninstall.releaseName
		if releaseName == "" {
			releaseName = uninstall.chartName
		}

		if err := helmClient.Uninstall(helm.UninstallRequest{
			Name:      releaseName,
			Namespace: namespace,
		}); err != nil {
			log.Warn("Failed to uninstall chart", "chart", uninstall.name, "error", err)
			// Continue with other uninstalls even if one fails
		}

		log.Info("Deleting PVCs", "namespace", namespace)
		_, stderr, err := k.Exec("delete", "pvc", "--all", "-n", namespace)
		if err != nil {
			log.Warn("Failed to delete PVCs", "namespace", namespace, "stderr", string(stderr))
		}

		log.Info("Deleting namespace", "namespace", namespace)
		if err := k.DeleteNamespace(kubectl.DeleteNamespaceRequest{
			Namespace: namespace,
		}); err != nil {
			log.Warn("Failed to delete namespace", "namespace", namespace, "error", err)
		}
	}

	log.Notice("OK: NVCF Control Plane destroyed successfully")

	r.DestroyNvcfControlPlane = &types.Result{}
	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}
