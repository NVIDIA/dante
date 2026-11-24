// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types holds the NVKE values that workflow configuration and results
// share, without the client's dependencies.
package types

// Tool is one bootstrap client staged into the guest: a binary, or the
// nerdctl-full archive from which nerdctl and its CNI plugins are taken.
type Tool struct {
	Name    string `yaml:"name" json:"name" helptext:"File name under bin/ in the guest, such as nvkectl, kind or clusterctl; nerdctl-full for the nerdctl archive"`
	URL     string `yaml:"url" json:"url" helptext:"http(s) or file:// URL the target host fetches the file from"`
	SHA256  string `yaml:"sha256" json:"sha256" helptext:"SHA-256 of the downloaded file"`
	Archive string `yaml:"archive" json:"archive" helptext:"Empty for a single binary; nerdctl-full for nerdctl's full release archive; tar for a .tar.gz from which member is taken"`
	Member  string `yaml:"member" json:"member,omitempty" helptext:"With archive tar: the file in the archive that becomes bin/<name>, such as linux-arm64/helm"`
}

// ProvisionResult describes the NVKE common-services cluster that
// provision-nvke-csc created. Paths are on the workflow's SSH target.
type ProvisionResult struct {
	ClusterName       string `json:"cluster_name" yaml:"cluster_name"`
	KubeconfigPath    string `json:"kubeconfig_path" yaml:"kubeconfig_path"`
	APIEndpoint       string `json:"api_endpoint" yaml:"api_endpoint"`
	CAPath            string `json:"ca_path" yaml:"ca_path"`
	NodeName          string `json:"node_name" yaml:"node_name"`
	NodeIP            string `json:"node_ip" yaml:"node_ip"`
	TPMEKThumbprint   string `json:"tpm_ek_thumbprint,omitempty" yaml:"tpm_ek_thumbprint,omitempty"`
	EncryptionKeyPath string `json:"encryption_key_path,omitempty" yaml:"encryption_key_path,omitempty"`
	SiteSpecPath      string `json:"site_spec_path,omitempty" yaml:"site_spec_path,omitempty"`
	// APIReachable reports whether the target host itself reached the API
	// server's /readyz; deploy-ncpdk needs that.
	APIReachable bool `json:"api_reachable" yaml:"api_reachable"`
	// HostRoutes are the target host's routes to the site networks, as
	// "<cidr> via <address> dev <device>".
	HostRoutes []string `json:"host_routes,omitempty" yaml:"host_routes,omitempty"`
	// State is set by report_only: present, or absent when the target has
	// no record of the cluster.
	State      string `json:"state,omitempty" yaml:"state,omitempty"`
	Validation string `json:"validation" yaml:"validation"`
}

// States that report_only returns.
const (
	StatePresent = "present"
	StateAbsent  = "absent"
)

// DestroyResult describes what destroy-nvke-csc removed. Paths are on the
// workflow's SSH target.
type DestroyResult struct {
	ClusterName string `json:"cluster_name" yaml:"cluster_name"`
	// State is "removed", or "absent" when the target holds no record of the
	// cluster (a second destroy, or a host where provision never ran).
	State string `json:"state" yaml:"state"`
	// GuestReachable is false when the guest no longer exists (the site was
	// destroyed first); only the target's files and routes are then removed.
	GuestReachable bool     `json:"guest_reachable" yaml:"guest_reachable"`
	NodeReset      bool     `json:"node_reset" yaml:"node_reset"`
	RemovedFiles   []string `json:"removed_files,omitempty" yaml:"removed_files,omitempty"`
	RemovedRoutes  []string `json:"removed_routes,omitempty" yaml:"removed_routes,omitempty"`
	Validation     string   `json:"validation" yaml:"validation"`
}
