// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_microk8s

import management "github.com/nvidia/dante/src/dante/pkg/dsx/mirage/management/types"

type Config struct {
	MirageMode          *bool             `yaml:"mirage_mode" default:"false" helptext:"Place the management MicroK8s node in the owned Incus system container"`
	Management          management.Config `yaml:"management" helptext:"Pinned Incus image, storage pool and stable deployment identity"`
	Skip                *bool             `yaml:"skip" default:"false" helptext:"If true, skip MicroK8s startup"`
	SudoPassword        string            `yaml:"sudo_password" envalias:"NICO_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password for the MicroK8s host; defaults to ssh.password"`
	InstallIfMissing    *bool             `yaml:"install_if_missing" default:"false" helptext:"Install MicroK8s from the configured snap channel when absent"`
	Channel             string            `yaml:"channel" default:"1.32/stable" helptext:"MicroK8s snap channel to install or refresh"`
	RestartExisting     *bool             `yaml:"restart_existing" default:"false" helptext:"Restart an already-running MicroK8s installation before validation"`
	BridgeNetfilter     *bool             `yaml:"bridge_netfilter" default:"true" helptext:"Enable and persist Kubernetes bridge netfilter and IPv4 forwarding on the host"`
	ProxyMode           string            `yaml:"proxy_mode" default:"iptables" helptext:"Kube-proxy mode written to the MicroK8s service arguments"`
	EnableDNS           *bool             `yaml:"enable_dns" default:"true" helptext:"Enable the MicroK8s DNS addon"`
	EnableHostpath      *bool             `yaml:"enable_hostpath_storage" default:"true" helptext:"Enable the MicroK8s hostpath storage addon"`
	EnsureSchedulable   *bool             `yaml:"ensure_schedulable" default:"true" helptext:"Remove control-plane NoSchedule taints so a single-node NICo lab can run workloads"`
	RaiseIPAMBlockLimit *bool             `yaml:"raise_ipam_block_limit" default:"true" helptext:"Raise Calico's per-node IPAM block limit and calico-node liveness/readiness probe thresholds so a single-node NICo lab can schedule many namespaces without pods getting stuck pending or calico-node crash-looping"`
	InsecureRegistries  []string          `yaml:"insecure_registries" helptext:"Explicit HTTP registries trusted by MicroK8s containerd"`
	KubeconfigPath      string            `yaml:"kubeconfig_path" default:"~/.kube/config" helptext:"Remote kubeconfig path used by NICo kubectl and Helm commands"`
	WaitTimeoutSeconds  int               `yaml:"wait_timeout_seconds" default:"600" helptext:"Maximum time to wait for MicroK8s and its node"`
}

type Result struct {
	Management                *management.Selection `yaml:"management,omitempty"`
	Channel                   string                `yaml:"channel"`
	ContainerRuntime          string                `yaml:"container_runtime"`
	KubeconfigPath            string                `yaml:"kubeconfig_path"`
	Status                    string                `yaml:"status"`
	CalicoAutodetectionMethod string                `yaml:"calico_autodetection_method"`
	CalicoNodeIP              string                `yaml:"calico_node_ip"`
}
