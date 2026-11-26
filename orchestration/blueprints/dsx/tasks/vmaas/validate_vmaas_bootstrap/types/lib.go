// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_vmaas_bootstrap

// Config controls validate-vmaas-bootstrap.
type Config struct {
	Skip             *bool    `yaml:"skip" default:"false" helptext:"If true, skip validate-vmaas-bootstrap"`
	KamajiNamespace  string   `yaml:"kamaji_namespace" default:"dpf-operator-system" helptext:"Namespace of the Kamaji operator release"`
	TenantNamespace  string   `yaml:"tenant_namespace" default:"dsx-ll-tenant-0" helptext:"Namespace of the TenantControlPlane"`
	Name             string   `yaml:"name" default:"tenant" helptext:"TenantControlPlane name"`
	TargetNamespaces []string `yaml:"target_namespaces" helptext:"Namespaces that must hold the mirrored kubeconfig (default: launchlayer-dh)"`
	TargetSecretName string   `yaml:"target_secret_name" default:"tenant-admin-kubeconfig" helptext:"Mirrored Secret name"`
}

// Result records what validate-vmaas-bootstrap produced.
type Result struct {
	Done bool `yaml:"done"`
}
