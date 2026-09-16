// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package vmaas ports the LaunchLayer VMaaS host-side bootstrap
// (dsx-sbom components/kamaji and
// components/launchlayer-vmaas-compute-bootstrap) into idempotent,
// live-verified dante steps that run against an existing NICo/LaunchLayer
// MicroK8s cluster over SSH, without ArgoCD.
//
// VMaaS runs VMs on a tenant Kubernetes cluster whose control plane Kamaji
// hosts on the DH cluster. The VM business logic stays in the host
// launch-layer release and reaches the tenant through a kubeconfig. This
// package covers the pieces that must exist before either side can be
// wired up: the Kamaji operator, the tenant namespace and NGC pull secret,
// the TenantControlPlane itself, and the kubeconfig copy the DH
// launch-layer services mount at /opt/launchlayer/admin.conf.
//
// Reference environment: dsx-dev-envs configs/ytl-dev2-dh1 (dsx-sbom
// 4de257f). ArgoCD glue (Applications, sync waves, the
// register-argocd-cluster Job, the jump server, the pull-secret CronJob) is
// deliberately not reproduced.
package vmaas

const (
	// KamajiNamespace is where dsx-sbom installs the Kamaji operator
	// (shared with DPF, hence the name).
	KamajiNamespace = "dpf-operator-system"
	// KamajiChartRef and KamajiChartVersion pin the NVIDIA Kamaji fork chart
	// dsx-sbom uses (components/sbom/values.yaml `kamaji:`).
	KamajiChartRef     = "oci://ghcr.io/nvidia/charts/kamaji"
	KamajiChartVersion = "1.4.0"
	KamajiImageRepo    = "ghcr.io/nvidia/kamaji"
	KamajiImageTag     = "v1.36.0-26.6.4"
	KamajiCfsslTag     = "v1.6.5"
	// KamajiDataStore is the etcd DataStore the chart creates; TCPs refer
	// to it by name.
	KamajiDataStore = "default"

	// DefaultTenantNamespace and DefaultTenantName follow the bootstrap
	// chart (secondaryClusters[0].tcpNamespace, kamajiTCP.name).
	DefaultTenantNamespace = "dsx-ll-tenant-0"
	DefaultTenantName      = "tenant"
	// PullSecretName is the NGC fcypcg1knhby/vmaas-dev pull secret every
	// tenant namespace (and the bootstrap namespace) needs.
	PullSecretName = "ngc-launchlayer-vmaas-dev-registry-creds"

	// Tenant control-plane defaults (bootstrap chart kamajiTCP block).
	DefaultKubernetesVersion   = "v1.36.0"
	DefaultServiceCIDR         = "10.112.0.0/12"
	DefaultPodCIDR             = "172.16.0.0/16"
	DefaultKonnectivityVersion = "v0.28.6"

	// MirroredKubeconfigSecret is the Secret name the DH launch-layer
	// values mount at /opt/launchlayer (values-dh.yaml: tenant-kubeconfig
	// volume, secretName tenant-admin-kubeconfig). Kamaji emits
	// <tcp>-admin-kubeconfig in the tenant namespace; nothing in dsx-sbom
	// copies it, so dante does.
	MirroredKubeconfigSecret = "tenant-admin-kubeconfig"
	// LaunchLayerDHNamespace is dante's DH launch-layer release namespace
	// (pkg/dsx/launchlayer deploys release "inventory" there).
	LaunchLayerDHNamespace = "launchlayer-dh"
)

// KubeconfigSecretName is the Secret Kamaji writes for a TenantControlPlane.
func KubeconfigSecretName(tenantName string) string {
	return tenantName + "-admin-kubeconfig"
}
