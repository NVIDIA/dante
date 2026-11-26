// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package mirror_vmaas_tenant_kubeconfig

// Config controls mirror-vmaas-tenant-kubeconfig.
type Config struct {
	Skip             *bool    `yaml:"skip" default:"false" helptext:"If true, skip mirror-vmaas-tenant-kubeconfig"`
	TenantNamespace  string   `yaml:"tenant_namespace" default:"dsx-ll-tenant-0" helptext:"Namespace holding the TenantControlPlane's admin kubeconfig Secret"`
	Name             string   `yaml:"name" default:"tenant" helptext:"TenantControlPlane name (source Secret is <name>-admin-kubeconfig)"`
	TargetNamespaces []string `yaml:"target_namespaces" helptext:"Namespaces to receive the copy (default: launchlayer-dh); the DH launch-layer services mount it at /opt/launchlayer"`
	TargetSecretName string   `yaml:"target_secret_name" default:"tenant-admin-kubeconfig" helptext:"Secret name in each target namespace (matches the launch-layer values' tenant-kubeconfig volume)"`
}

// Result records what mirror-vmaas-tenant-kubeconfig produced.
type Result struct {
	Done             bool     `yaml:"done"`
	TargetNamespaces []string `yaml:"target_namespaces"`
	TargetSecretName string   `yaml:"target_secret_name"`
}
