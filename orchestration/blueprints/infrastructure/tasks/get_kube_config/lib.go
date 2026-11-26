// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package get_kube_config

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/get_kube_config/types"
)

const (
	TaskName    = "get-kube-config"
	Description = "Retrieves kubeconfig for Kubernetes cluster"
)

type Task struct {
	conf         types.Config
	clients      tasks.ClientConfig
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (task tasks.Task, err error) {
	t := Task{
		conf:         conf.Tasks.GetKubeConfig,
		clients:      conf.Clients(),
		workflowConf: conf,
	}
	// Ensure cluster name is set; fall back to deploy-k8s cluster name
	if t.conf.ClusterName == "" {
		t.conf.ClusterName = conf.Tasks.DeployK8s.ClusterName
	}
	if t.conf.Skip {
		log.Notice("OK: GetKubeConfig skipped")
		return t, nil
	}
	switch conf.Global.Environment {
	case tasks.EnvironmentMicrok8s:
	case tasks.EnvironmentEKS, tasks.EnvironmentNVCFBYOC:
	case tasks.EnvironmentAKS:
	default:
		t.conf.Skip = true
		log.Notice(fmt.Sprintf("GetKubeConfig not implemented for environment %s", conf.Global.Environment))
		return t, nil
	}
	t.validateOptions(conf)
	return t, nil
}

func (t Task) validateOptions(conf tasks.WorkflowConfig) {
	switch conf.Global.Environment {
	case tasks.EnvironmentEKS, tasks.EnvironmentNVCFBYOC:
		t.validateEKSOptions(conf)
	case tasks.EnvironmentMicrok8s:
		t.validateMicrok8sOptions(conf)
	case tasks.EnvironmentAKS:
		t.validateAKSOptions(conf)
	}

}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	// The plugin deploys the kube cluster based on the environment
	// Once the cluster is ready,
	// We can start to add extra resources that are related to infra/cloud environment
	// Once we have that kube cluster.
	// For example - if we configured TLS in a specific way,
	// That might involve adding secrets to the cluster to be used downstream
	if t.conf.Skip {
		log.Notice("OK: GetKubeConfig skipped")
		// Set fallback kubeconfig path even when skipped
		r.GetKubeConfig = &types.Result{
			KubeConfig:    t.workflowConf.Tasks.GetKubeConfig.OutputKubeConfigPath,
			ClusterName:   t.conf.ClusterName,
			ClusterExists: true,
		}
		return r, nil
	}

	var err error
	clusterExists := true

	switch t.workflowConf.Global.Environment {
	case tasks.EnvironmentMicrok8s:
		// For microk8s, assume cluster exists (local cluster)
		err = t.makeMicrok8sKubeConfig()
		if err != nil {
			return r, err
		}
	case tasks.EnvironmentEKS, tasks.EnvironmentNVCFBYOC:
		// Check if cluster exists in AWS
		clusterExists, err = t.clusterExistsEKS()
		if err != nil {
			return r, err
		}
		if !clusterExists {
			log.Notice("EKS cluster does not exist, skipping kubeconfig generation")
			r.GetKubeConfig = &types.Result{
				KubeConfig:    t.workflowConf.Tasks.GetKubeConfig.OutputKubeConfigPath,
				ClusterName:   t.conf.ClusterName,
				ClusterExists: false,
			}
			return r, nil
		}
		err = t.makeEKSKubeConfig()
		if err != nil {
			return r, err
		}
	case tasks.EnvironmentAKS:
		// Check if cluster exists in Azure
		clusterExists, err = t.clusterExistsAKS()
		if err != nil {
			return r, err
		}
		if !clusterExists {
			log.Notice("AKS cluster does not exist, skipping kubeconfig generation")
			r.GetKubeConfig = &types.Result{
				KubeConfig:    t.workflowConf.Tasks.GetKubeConfig.OutputKubeConfigPath,
				ClusterName:   t.conf.ClusterName,
				ClusterExists: false,
			}
			return r, nil
		}
		err = t.makeAKSKubeConfig()
		if err != nil {
			return r, err
		}
	default:
		panic("Dev error - don't allow the state to be created with invalid environment")
	}

	r.GetKubeConfig = &types.Result{
		KubeConfig:    t.workflowConf.Tasks.GetKubeConfig.OutputKubeConfigPath,
		ClusterName:   t.conf.ClusterName,
		ClusterExists: clusterExists,
	}

	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}
