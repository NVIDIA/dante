// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_vmaas_jump_server

// Config controls deploy-vmaas-jump-server.
type Config struct {
	Image           string `yaml:"image" default:"ubuntu:24.04" helptext:"Jump-server base image or an exact compatible mirror reference"`
	PullSecretName  string `yaml:"pull_secret_name" helptext:"Optional existing image pull Secret in the host tenant namespace"`
	Skip            *bool  `yaml:"skip" default:"false" helptext:"If true, skip deploy-vmaas-jump-server"`
	TenantNamespace string `yaml:"tenant_namespace" default:"dsx-ll-tenant-0" helptext:"Namespace of the TenantControlPlane and its admin kubeconfig Secret"`
	Name            string `yaml:"name" default:"tenant" helptext:"TenantControlPlane name (kubeconfig Secret is <name>-admin-kubeconfig)"`
	TimeoutSeconds  int    `yaml:"timeout_seconds" default:"600" helptext:"Wait for the jump server pod to become Ready (it installs kubectl and k9s at start)"`
}

// Result records what deploy-vmaas-jump-server produced.
type Result struct {
	Done            bool   `yaml:"done"`
	TenantNamespace string `yaml:"tenant_namespace"`
}
