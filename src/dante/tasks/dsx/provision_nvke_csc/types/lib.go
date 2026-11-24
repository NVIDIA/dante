// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package provision_nvke_csc

import (
	nvke_types "github.com/nvidia/dante/src/dante/pkg/dsx/nvke/types"
)

// Config creates the NVKE common-services cluster on the simulated site's csc-host.
type Config struct {
	Skip          *bool  `yaml:"skip" default:"false" helptext:"Skip the cluster bootstrap"`
	HostContainer string `yaml:"host_container" default:"dsx-site-host" helptext:"dsx-site host container that runs the site's vm CLI; empty when the site runs on the host itself (host_container.enabled false)"`
	Operator      string `yaml:"operator" default:"ubuntu" helptext:"Site operator user that owns the VM daemon (deploy-dsx-site's operator)"`
	Guest         string `yaml:"guest" default:"csc-host" helptext:"VM that becomes the cluster's one node; it must boot the NVKE node image"`
	GuestDir      string `yaml:"guest_dir" default:"/opt/dante-nvke" helptext:"Absolute directory in the guest for the bootstrap clients, the site spec, the SPIRE CA and the run's logs"`
	Dir           string `yaml:"dir" default:"/var/lib/dante/nvke" helptext:"Absolute directory on the target for the tool cache, the kubeconfig, the CA and the etcd encryption key"`

	ClusterName          string           `yaml:"cluster_name" default:"dsx-sim-csc" helptext:"Kubernetes cluster name (clusterName in the site spec)"`
	NodeName             string           `yaml:"node_name" helptext:"Node name in the site spec; empty uses the guest's host name"`
	NodeIP               string           `yaml:"node_ip" default:"10.44.0.13" helptext:"The guest's management address; the API server listens there"`
	K8sVersion           string           `yaml:"k8s_version" default:"1.36.3" helptext:"Kubernetes version; the node image must carry its kubeadm packages"`
	CNIName              string           `yaml:"cni_name" default:"ovn-kubernetes" helptext:"CNI plugin; nvkectl supports ovn-kubernetes"`
	CNIVersion           string           `yaml:"cni_version" helptext:"OVN-Kubernetes version; empty uses the node agent's default"`
	PodCIDR              string           `yaml:"pod_cidr" default:"10.244.0.0/16" helptext:"Pod network CIDR; must not overlap the site networks"`
	ServiceCIDR          string           `yaml:"service_cidr" default:"10.96.0.0/16" helptext:"Service network CIDR; must not overlap the site networks"`
	EtcdEncryption       *bool            `yaml:"etcd_encryption" default:"true" helptext:"Encrypt the API's etcd data at rest; a cluster built without it cannot be encrypted later"`
	SystemReservedMemory string           `yaml:"system_reserved_memory" helptext:"kubelet system-reserved memory such as 4Gi; empty keeps NVKE's default (16Gi)"`
	TrustDomain          string           `yaml:"trust_domain" helptext:"SPIFFE trust domain; empty lets nvkectl derive one from the cluster name"`
	OIDCProviders        []map[string]any `yaml:"oidc_providers" helptext:"cluster.oidcProviders for the API server (at most 5; https issuers; name, issuerURL, audiences, usernameClaim, usernamePrefix and caBundle each). Fixed at creation"`
	MaxPods              int              `yaml:"max_pods" default:"220" helptext:"kubelet pod limit set through a systemd drop-in before the bootstrap (the site spec has no field for it); 0 keeps kubelet's default 110"`
	DataVolume           *bool            `yaml:"data_volume" default:"true" helptext:"Format the guest's empty data disk once and mount it for containerd, kubelet and etcd before the bootstrap"`

	NVKEControllerImage      string            `yaml:"nvke_controller_image" helptext:"NVKE controller image (--nvke-controller-image), with a tag or digest; defaults to artifacts_dir's"`
	ProvisionedProviderImage string            `yaml:"provisioned_provider_image" helptext:"Provisioned cluster-api provider image (--provisioned-provider-image), with a tag or digest; defaults to artifacts_dir's"`
	ArtifactsDir             string            `yaml:"artifacts_dir" helptext:"Directory on the target with deploy-dsx-site's NVKE artifacts (nvke.json; <work_dir>/dsx-site/outputs/nvke with csc_host_image nvke). nvkectl and the two images come from there unless set; the images are loaded into the guest and side-loaded"`
	Tools                    []nvke_types.Tool `yaml:"tools" helptext:"Bootstrap clients to stage into the guest (nvkectl, kind, clusterctl, nerdctl-full); each with url and sha256. nvkectl, kind, clusterctl, nerdctl, helm and kubectl must be in the guest afterwards (kubectl comes with the Kubernetes package)"`
	RegistryHost             string            `yaml:"registry_host" helptext:"Registry to log nerdctl in to in the guest, for private bootstrap images"`
	RegistryUser             string            `yaml:"registry_user" envalias:"NVKE_REGISTRY_USER" helptext:"Registry user name"`
	RegistryToken            string            `yaml:"registry_token" envalias:"NVKE_REGISTRY_TOKEN" secret:"true" helptext:"Registry token; passed to nerdctl login on stdin"`
	Env                      map[string]string `yaml:"env" helptext:"Extra NVKECTL_* variables for nvkectl, such as NVKECTL_BOOTSTRAP_NODE_IMAGE"`
	TimeoutMinutes           int               `yaml:"timeout_minutes" default:"45" helptext:"nvkectl --timeout, 5 to 240 minutes; DANTE waits 15 minutes longer"`
	KeepBootstrapCluster     *bool             `yaml:"keep_bootstrap_cluster" default:"false" helptext:"Leave the bootstrap kind cluster in the guest (debugging)"`
	RetryFailed              *bool             `yaml:"retry_failed" default:"false" helptext:"Start a new bootstrap when the last one failed; by default a failed run stops the task with its log"`
	ReportOnly               *bool             `yaml:"report_only" default:"false" helptext:"Only report the cluster from this task's record on the target, without reaching the guest or changing anything: its kubeconfig and CA, or state absent when there is no record. For teardown workflows, which may run again after the site is gone"`

	HostRoutes []string `yaml:"host_routes" helptext:"Site CIDRs, such as 10.44.0.0/15, that the target routes through host_container's address so host-side clients reach the cluster's API; needs host_container"`
}

type Result = nvke_types.ProvisionResult
