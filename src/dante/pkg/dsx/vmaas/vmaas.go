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
// The tenant side follows: the SDN stack (multus, frr-k8s, ovn-kubernetes,
// reflector) registered into the empty tenant, the first worker requested
// through compute-api as a cluster node, and the jump server for operators.
//
// Reference environment: dsx-dev-envs configs/ytl-dev2-dh1 (dsx-sbom
// 4de257f). ArgoCD glue (Applications, sync waves, the
// register-argocd-cluster Job, the pull-secret CronJob) is deliberately not
// reproduced.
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
	// LaunchLayerCSCNamespace is dante's CSC launch-layer release namespace
	// (compute-api, vpc, settings).
	LaunchLayerCSCNamespace = "launchlayer-csc"

	// Tenant-side SDN charts, pinned to what dsx-sbom
	// components/launchlayer-vmaas-compute/values.yaml deploys (chart
	// versions) with ytl-dev2-dh1's overrides. All four come from the NGC
	// fcypcg1knhby/vmaas-dev Helm repo, which pkg/dsx/launchlayer adds as
	// "dsx-ngc-ll" (https://helm.ngc.nvidia.com/fcypcg1knhby/vmaas-dev/).
	TenantHelmRepo            = "dsx-ngc-ll"
	MultusChartVersion        = "1.0.9"
	MultusNamespace           = "kube-system"
	MultusImageTag            = "c8c1200d-46016737"
	FRRK8sChartVersion        = "0.0.25-1"
	FRRK8sNamespace           = "frr-k8s-system"
	OVNKubernetesChartVersion = "1.5.14"
	OVNKubernetesNamespace    = "ovn-kubernetes"
	ReflectorChartVersion     = "10.0.22"
	ReflectorNamespace        = "reflector"
	// ReflectorSourceNamespace holds the copy of the pull secret that carries
	// the reflector annotations (dsx-sbom launchlayer-vmaas-compute-bootstrap
	// values: syncImagePullSecrets.reflectSourceNamespace). Reflector mirrors
	// that copy into every namespace whose name matches
	// ReflectorAutoNamespaces, i.e. the VPC namespaces vpc-shard creates
	// (named after the VPC UUID), as they appear.
	ReflectorSourceNamespace = "launchlayer"
	ReflectorAutoNamespaces  = "^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$"
	// Kyverno on the tenant (dsx-sbom MR 554: components/launchlayer-vmaas-compute
	// kyverno block, chart defaults) and the vm-launcher-imagepullsecret
	// ClusterPolicy that appends the mirrored pull secret to the default
	// ServiceAccount of every k8s.ovn.org/primary-user-defined-network
	// namespace, so virt-launcher pods pull without a per-namespace hand step.
	KyvernoNamespace           = "kyverno"
	KyvernoChartRepoName       = "kyverno"
	KyvernoChartRepoURL        = "https://kyverno.github.io/kyverno"
	KyvernoChartVersion        = "3.7.1"
	VMLauncherPullSecretPolicy = "vm-launcher-imagepullsecret"
	VMaaSImageRepositoryPrefix = "nvcr.io/fcypcg1knhby/vmaas-dev"
	// OVNKubernetesValuesFile selects the chart's overlay-without-DPU
	// profile (values-vmaas-no-dpu-ovn-ic.yaml): ovnkube-control-plane +
	// ovnkube-single-node-zone per worker, Geneve overlay, no ovs-node/DPU
	// components. The values-vmaas-nooverlay-dpu-host.yaml profile instead
	// needs paired host/DPU controllers, outside this software installer.
	// See tasks/vmaas/README.md for the profile boundary, not an in-place flip.
	OVNKubernetesValuesFile = "values-vmaas-no-dpu-ovn-ic.yaml"
	// ChartImagesValuesFile is the per-chart pinned image list both the
	// ovn-kubernetes and frr-k8s charts ship and dsx-sbom passes as a
	// values file.
	ChartImagesValuesFile = "values-images.yaml"
	// ClusterDefaultNAD is the namespace/name of the default-network
	// NetworkAttachmentDefinition: ovn-kubernetes renders it, multus
	// delegates to it (dsx-sbom multus values and the vmaas DPU profiles).
	ClusterDefaultNAD = "default/cluster-network"
	// DefaultPodNetwork is the ovn-kubernetes net_cidr: kamajiTCP.podCidr
	// with /26 per-node subnets (dsx-sbom customValues).
	DefaultPodNetwork = "172.16.0.0/16/26"
	// DefaultCoreDNSClusterIP is the tenant's CoreDNS Service IP (the 10th
	// address of kamajiTCP.serviceCidr), ovn-kubernetes' corednsClusterIP.
	DefaultCoreDNSClusterIP = "10.112.0.10"
	// DefaultPodMTU is the ovn-kubernetes pod MTU. The chart's no-DPU
	// profile assumes 1500-byte host links (mtu 1440 = 1500 - 60 Geneve).
	// On the nico-local lab the tenant hosts sit behind a VXLAN fabric that
	// carries 1450 bytes (the same figure the nico-pxe and controller
	// return routes use), so 1450 - 58 = 1392.
	DefaultPodMTU = 1392

	// DefaultWorkerInstanceType is the LaunchLayer instance type
	// pkg/dsx/launchlayer defines for the tenant worker (`compute-form:
	// baremetal-node`, cluster-node-profile nke-worker:1.0.0).
	DefaultWorkerInstanceType = "spark-arm-node"
	// DefaultGPUWorkerInstanceType is the VM-capacity worker
	// (cluster-node-profile nke-gpu-worker:1.0.0, nodeType=gpu).
	DefaultGPUWorkerInstanceType = "spark-arm-gpu-node"
	// DefaultWorkerVPCName names the BARE_METAL VPC the worker request is
	// placed in when no vpc_id is given (created if missing).
	DefaultWorkerVPCName = "dante-vmaas-workers"
)

// KubeconfigSecretName is the Secret Kamaji writes for a TenantControlPlane.
func KubeconfigSecretName(tenantName string) string {
	return tenantName + "-admin-kubeconfig"
}
