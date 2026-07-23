// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_infra

import (
	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/tasks"
)

func (t Task) setupGenericK8s(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	var err error

	// Setup metallb
	err = helm.RepoAdd("", "https://metallb.github.io/metallb", "", "")
	if err != nil {
		return r, err
	}
	err = helm.Install("", "metallb/metallb", "metallb-system", "", "")
	if err != nil {
		return r, err
	}

	// Setup the nginx-ingress-controller
	err = helm.RepoAdd("", "https://kubernetes.github.io/ingress-nginx", "", "")
	if err != nil {
		return r, err
	}

	err = helm.NewClient().Install(helm.InstallRequest{
		Name:      "ingress-nginx",
		RepoPath:  "ingress-nginx/ingress-nginx",
		Namespace: "ingress-nginx",
		Values: map[string]any{
			"controller.service.type":            "NodePort",
			"controller.service.nodePorts.http":  "32080",
			"controller.service.nodePorts.https": "32443",
		}})
	if err != nil {
		return r, err
	}

	// Delegate to deploy-gpu-operator task to ensure GPU Operator is installed as part of setup-infra
	r, err = t.deployGPUOperator(r)
	if err != nil {
		return r, err
	}
	return r, nil
}
