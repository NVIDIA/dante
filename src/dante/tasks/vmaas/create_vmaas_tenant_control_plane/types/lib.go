// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_vmaas_tenant_control_plane

import imagetypes "github.com/nvidia/dante/src/dante/pkg/dsx/vmaas/types"

// Config controls create-vmaas-tenant-control-plane.
type Config struct {
	Images              imagetypes.TenantImages `yaml:"images" helptext:"Explicit Kamaji tenant control-plane and addon image repositories and existing pull Secret"`
	Skip                *bool                   `yaml:"skip" default:"false" helptext:"If true, skip create-vmaas-tenant-control-plane"`
	TenantNamespace     string                  `yaml:"tenant_namespace" default:"dsx-ll-tenant-0" helptext:"Host-side namespace of the TenantControlPlane"`
	Name                string                  `yaml:"name" default:"tenant" helptext:"TenantControlPlane name; Kamaji emits Secret <name>-admin-kubeconfig"`
	DataStore           string                  `yaml:"datastore" default:"default" helptext:"Kamaji DataStore name (created by deploy-kamaji)"`
	TenantAPIIP         string                  `yaml:"tenant_api_ip" helptext:"Optional LoadBalancer address for the tenant API (MetalLB loadBalancerIPs annotation, networkProfile.address and cert SAN); empty lets MetalLB assign one"`
	KubernetesVersion   string                  `yaml:"kubernetes_version" default:"v1.36.0" helptext:"Tenant Kubernetes version (the tenant KubeVirt/OVN stack and the NKE worker distro need 1.36); the installed Kamaji controller must be at least this version"`
	Replicas            int                     `yaml:"replicas" default:"1" helptext:"Control-plane replicas (dsx-sbom sites use 3)"`
	ServiceCIDR         string                  `yaml:"service_cidr" default:"10.112.0.0/12" helptext:"Tenant Service CIDR"`
	PodCIDR             string                  `yaml:"pod_cidr" default:"172.16.0.0/16" helptext:"Tenant Pod CIDR"`
	KonnectivityVersion string                  `yaml:"konnectivity_version" default:"v0.28.6" helptext:"Konnectivity server/agent version"`
	TimeoutSeconds      int                     `yaml:"timeout_seconds" default:"900" helptext:"Maximum seconds to wait for the control plane to become Ready and answer /healthz"`
}

// Result records what create-vmaas-tenant-control-plane produced.
type Result struct {
	Done             bool   `yaml:"done"`
	TenantNamespace  string `yaml:"tenant_namespace"`
	Name             string `yaml:"name"`
	Endpoint         string `yaml:"endpoint"`
	KubeconfigSecret string `yaml:"kubeconfig_secret"`
}
