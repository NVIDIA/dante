// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

// TenantImages selects supported Kamaji image repositories without changing versions.
type TenantImages struct {
	ControlPlaneRepository       string   `yaml:"control_plane_repository" helptext:"Optional registry/namespace for kube-apiserver, kube-controller-manager and kube-scheduler; uses the configured Kubernetes version"`
	CoreDNSRepository            string   `yaml:"core_dns_repository" helptext:"Optional registry/namespace to which Kamaji appends coredns; set core_dns_tag too"`
	CoreDNSTag                   string   `yaml:"core_dns_tag" helptext:"Explicit CoreDNS tag paired with core_dns_repository"`
	KonnectivityServerRepository string   `yaml:"konnectivity_server_repository" helptext:"Optional full proxy-server image repository without tag; retains konnectivity_version"`
	KonnectivityAgentRepository  string   `yaml:"konnectivity_agent_repository" helptext:"Optional full proxy-agent image repository without tag; retains konnectivity_version"`
	PullSecretName               string   `yaml:"pull_secret_name" helptext:"Existing Docker registry Secret in the host tenant namespace; attached to a dedicated control-plane ServiceAccount and copied to tenant kube-system before enabling mirrored addons"`
	PullSecretNamespaces         []string `yaml:"pull_secret_namespaces" helptext:"Optional additional tenant namespaces for the selected mirror Secret; kube-system is always included. Requires pull_secret_name distinct from the private VMaaS secret. Explicit launchlayer enables UUID-only VPC reflection. Empty preserves kube-system-only bootstrap"`
}
