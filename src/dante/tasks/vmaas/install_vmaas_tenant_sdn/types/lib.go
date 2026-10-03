// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package install_vmaas_tenant_sdn

import (
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	valuetypes "github.com/nvidia/dante/src/dante/pkg/dsx/vmaas/types"
)

// Config controls install-vmaas-tenant-sdn.
type Config struct {
	Releases              map[string]valuetypes.ReleaseValues `yaml:"releases" helptext:"Final values files by release name: multus, frr-k8s, ovn-k8s, reflector; files must exist on the target host"`
	ChartRegistry         charttypes.Config                   `yaml:"chart_registry" helptext:"Helm chart cache repository, enable flag, version and per-chart overrides; inherits global.chart_registry"`
	Skip                  *bool                               `yaml:"skip" default:"false" helptext:"If true, skip install-vmaas-tenant-sdn"`
	MirrorNamespace       string                              `yaml:"mirror_namespace" default:"launchlayer-dh" helptext:"Namespace holding the mirrored tenant admin kubeconfig Secret"`
	MirrorSecretName      string                              `yaml:"mirror_secret_name" default:"tenant-admin-kubeconfig" helptext:"Mirrored tenant admin kubeconfig Secret name"`
	PullSecretName        string                              `yaml:"pull_secret_name" default:"ngc-launchlayer-vmaas-dev-registry-creds" helptext:"NGC dockerconfigjson Secret created in each tenant SDN namespace"`
	NGCLaunchlayerAPIKey  string                              `yaml:"ngc_launchlayer_api_key" envconfig:"ngc_launchlayer_api_key" envalias:"NGC_LAUNCHLAYER_API_KEY" helptext:"NGC API key for the fcypcg1knhby/vmaas-dev org; leave empty if the pull secrets already exist in the tenant" secret:"true"`
	ServiceCIDR           string                              `yaml:"service_cidr" default:"10.112.0.0/12" helptext:"Tenant Service CIDR (must match create-vmaas-tenant-control-plane)"`
	PodNetwork            string                              `yaml:"pod_network" default:"172.16.0.0/16/26" helptext:"ovn-kubernetes pod network: tenant pod CIDR plus per-node subnet size"`
	CoreDNSClusterIP      string                              `yaml:"coredns_cluster_ip" default:"10.112.0.10" helptext:"Tenant CoreDNS Service IP (10th address of the Service CIDR)"`
	PodMTU                int                                 `yaml:"pod_mtu" default:"1392" helptext:"ovn-kubernetes pod MTU; 1392 fits the nico-local lab's 1450-byte VXLAN fabric behind a Geneve overlay, use 1440 on 1500-byte links"`
	ImageRepositoryPrefix string                              `yaml:"image_repository_prefix" default:"nvcr.io/fcypcg1knhby/vmaas-dev" helptext:"Registry org the SDN images are pulled from"`
}

// Result records what install-vmaas-tenant-sdn produced.
type Result struct {
	Done      bool   `yaml:"done"`
	APIServer string `yaml:"api_server"`
}
