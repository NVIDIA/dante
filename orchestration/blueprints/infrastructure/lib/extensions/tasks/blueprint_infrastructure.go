// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tasks

import "os"

func infrastructureKubeConfig(c WorkflowConfig, r WorkflowResults) string {
	if r.TaskResult("get-kube-config") != nil && r.TaskResultString("get-kube-config", "KubeConfig") != "" {
		return r.TaskResultString("get-kube-config", "KubeConfig")
	}
	if c.K8s.KubeConfigPath != "" {
		return c.K8s.KubeConfigPath
	}
	// Fallback for non-consecutive reruns: reuse persisted kubeconfig produced by get-kube-config or deploy-k8s.
	if c.TaskConfigString("get-kube-config", "OutputKubeConfigPath") != "" {
		if _, err := os.Stat(c.TaskConfigString("get-kube-config", "OutputKubeConfigPath")); err == nil {
			return c.TaskConfigString("get-kube-config", "OutputKubeConfigPath")
		}
	}
	if c.TaskConfigString("deploy-k8s", "OutputKubeConfigPath") != "" {
		if _, err := os.Stat(c.TaskConfigString("deploy-k8s", "OutputKubeConfigPath")); err == nil {
			return c.TaskConfigString("deploy-k8s", "OutputKubeConfigPath")
		}
	}
	return c.K8s.KubeConfigPath
}
