// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types holds the local identity values that workflow configuration
// and results share, without the client's dependencies.
package types

// TransitKey is an OpenBao transit key created when absent.
type TransitKey struct {
	Name       string `json:"name" yaml:"name"`
	Type       string `json:"type" yaml:"type"`
	Exportable *bool  `json:"exportable" yaml:"exportable" default:"false"`
}

// PKIMount is an OpenBao PKI mount for the site's issuers.
type PKIMount struct {
	Path       string                    `json:"path" yaml:"path" helptext:"Mount path, such as pki_int/site"`
	MaxTTL     string                    `json:"max_ttl" yaml:"max_ttl" helptext:"Maximum lease TTL, such as 87600h; default 8760h"`
	CA         string                    `json:"ca" yaml:"ca" helptext:"generate (a root made in OpenBao) or lab (the local identity CA)"`
	CommonName string                    `json:"common_name" yaml:"common_name" helptext:"Common name of a generated root"`
	Roles      map[string]map[string]any `json:"roles" yaml:"roles" helptext:"Roles by name, each with its OpenBao parameters; written on every run"`
}

// Certificate is a TLS certificate issued from a PKI role into a KV v2 entry
// (fields ca.crt, chain.crt, tls.crt and tls.key).
type Certificate struct {
	PKIMount   string   `json:"pki_mount" yaml:"pki_mount" helptext:"PKI mount that issues it"`
	Role       string   `json:"role" yaml:"role" helptext:"PKI role that issues it"`
	CommonName string   `json:"common_name" yaml:"common_name" helptext:"Certificate common name, such as *.site.example.com"`
	AltNames   []string `json:"alt_names" yaml:"alt_names" helptext:"Extra DNS names"`
	TTL        string   `json:"ttl" yaml:"ttl" helptext:"Certificate lifetime, such as 720h"`
	KVMount    string   `json:"kv_mount" yaml:"kv_mount" helptext:"KV v2 mount the certificate is stored in"`
	KVPath     string   `json:"kv_path" yaml:"kv_path" helptext:"Path of the entry in kv_mount"`
}

// ClusterTrust is a JWT auth mount for a site cluster's service accounts.
type ClusterTrust struct {
	KubeconfigPath string   `json:"kubeconfig_path" yaml:"kubeconfig_path" helptext:"Kubeconfig on the target for the cluster; its API server publishes the service-account keys"`
	Mount          string   `json:"mount" yaml:"mount" helptext:"Auth mount path; default jwt/k8s/<cluster_name>"`
	ClusterName    string   `json:"cluster_name" yaml:"cluster_name" helptext:"Cluster name for the default mount"`
	Roles          []string `json:"roles" yaml:"roles" helptext:"JWT roles to write, one per site service that logs in"`
	Policies       []string `json:"policies" yaml:"policies" helptext:"Policies every role grants, from policies; a role's own policies go in role_bindings"`
	Audiences      []string `json:"audiences" yaml:"audiences" helptext:"Accepted token audiences besides the cluster's issuer"`
	TTL            string   `json:"ttl" yaml:"ttl" helptext:"Token TTL; default 1h"`
	// RoleBindings limits who may log in with a role.
	RoleBindings map[string]RoleBinding `json:"role_bindings" yaml:"role_bindings" helptext:"Required for every role: bound_subject, or bound_claims with a sub pattern (system:serviceaccount:<namespace>:<name>, namespace or name without *), that a service-account token must carry to log in with it"`
}

// RoleBinding limits a JWT role to the tokens of given service accounts and
// names the policies that only this role grants.
type RoleBinding struct {
	BoundSubject string            `json:"bound_subject" yaml:"bound_subject" helptext:"Exact sub claim, such as system:serviceaccount:<namespace>:<name>"`
	BoundClaims  map[string]string `json:"bound_claims" yaml:"bound_claims" helptext:"Claims and the glob pattern each must match, such as sub: system:serviceaccount:*:vault-secrets-reader"`
	Policies     []string          `json:"policies" yaml:"policies" helptext:"Policies this role grants in addition to cluster_trust.policies; each must be in policies, with no path made only of wildcards (such as \"*\") and none under sys/, auth/ or identity/ other than the token's own self-service"`
}

// Result is safe to store in workflow results: it carries endpoints and
// counts, never credentials.
type Result struct {
	Address      string   `json:"address" yaml:"address"`
	VaultAddress string   `json:"vault_address" yaml:"vault_address"`
	Namespace    string   `json:"namespace" yaml:"namespace"`
	Realm        string   `json:"realm" yaml:"realm"`
	Audience     string   `json:"audience" yaml:"audience"`
	IssuerURL    string   `json:"issuer_url" yaml:"issuer_url"`
	JWKSURL      string   `json:"jwks_url" yaml:"jwks_url"`
	TokenURL     string   `json:"token_url" yaml:"token_url"`
	CAPath       string   `json:"ca_path" yaml:"ca_path"`
	Clients      []string `json:"clients" yaml:"clients"`
	TransitKeys  []string `json:"transit_keys" yaml:"transit_keys"`
	ActiveKIDs   []string `json:"active_kids,omitempty" yaml:"active_kids,omitempty"`
	KVWritten    int      `json:"kv_written" yaml:"kv_written"`
	KVKept       int      `json:"kv_kept" yaml:"kv_kept"`
	Review       []string `json:"review,omitempty" yaml:"review,omitempty"`
	// PKIMounts, Certificates (KV entries) and the cluster trust the run set up.
	PKIMounts         []string `json:"pki_mounts,omitempty" yaml:"pki_mounts,omitempty"`
	Certificates      []string `json:"certificates,omitempty" yaml:"certificates,omitempty"`
	ClusterTrustMount string   `json:"cluster_trust_mount,omitempty" yaml:"cluster_trust_mount,omitempty"`
	ClusterIssuer     string   `json:"cluster_issuer,omitempty" yaml:"cluster_issuer,omitempty"`
	Validation        string   `json:"validation" yaml:"validation"`
}

// DestroyResult names what destroy-local-identity tears down: the data
// directory and the containers it checks, whether or not they existed.
type DestroyResult struct {
	DataDir    string   `json:"data_dir" yaml:"data_dir"`
	Containers []string `json:"containers" yaml:"containers"`
	Purge      bool     `json:"purge" yaml:"purge"`
	Validation string   `json:"validation" yaml:"validation"`
}
