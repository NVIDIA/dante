// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_local_identity

import (
	local_identity "github.com/nvidia/dante/src/dante/pkg/dsx/local_identity/types"
)

// Config runs a lab OpenBao and Keycloak on the workflow's SSH target and seeds
// them for a DSX OS site that points spec.vault and spec.authServices at them.
type Config struct {
	Skip               *bool                        `yaml:"skip" default:"false" helptext:"Skip the local identity deployment"`
	Address            string                       `yaml:"address" helptext:"IPv4 address on the target host that OpenBao and Keycloak bind to; the site's applications reach them here"`
	DataDir            string                       `yaml:"data_dir" default:"/var/lib/dante/local-identity" helptext:"Absolute directory on the target host, at least two levels below /, for the lab CA, OpenBao data and the Keycloak realm file"`
	OpenBaoImage       string                       `yaml:"openbao_image" helptext:"OpenBao image pinned by digest (repository[:tag]@sha256:...)"`
	KeycloakImage      string                       `yaml:"keycloak_image" helptext:"Keycloak image pinned by digest (repository[:tag]@sha256:...)"`
	Namespace          string                       `yaml:"namespace" helptext:"OpenBao namespace the site's applications use; empty selects the root namespace"`
	Realm              string                       `yaml:"realm" default:"dsx" helptext:"Keycloak realm that issues the site's tokens"`
	Audience           string                       `yaml:"audience" default:"dsx" helptext:"Audience added to every client's access tokens"`
	ClientScopes       []string                     `yaml:"client_scopes" helptext:"Extra OpenID Connect client scopes created in the realm and added to every client, such as carbide"`
	Clients            []string                     `yaml:"clients" helptext:"Confidential client-credentials clients to create in addition to those the seed plan names"`
	TransitKeys        []local_identity.TransitKey  `yaml:"transit_keys" helptext:"OpenBao transit keys to create when absent, each with name, type and exportable"`
	Policies           map[string]string            `yaml:"policies" helptext:"OpenBao ACL policies by name, written on every run"`
	SeedPlanPath       string                       `yaml:"seed_plan_path" path:"true" helptext:"Local JSON seed plan listing the KV entries the site reads and how each value is produced; not with seed_cluster"`
	SeedCluster        string                       `yaml:"seed_cluster" helptext:"Rendered cluster whose secrets-operator objects list the KV entries to seed: the seed plan is generated from the render; empty turns it off"`
	SiteRepoDir        string                       `yaml:"site_repo_dir" default:"/var/lib/dante/ncpdk/site" helptext:"Absolute path on the target of the rendered site's Git repository, for seed_cluster"`
	RepoPath           string                       `yaml:"repo_path" default:"materialized_files" helptext:"Folder in the site repository that holds the renders, for seed_cluster"`
	SeedOverridesPath  string                       `yaml:"seed_overrides_path" path:"true" helptext:"Local YAML seed overrides applied after the built-in ones, for seed_cluster: value kinds, and entries that charts outside the render read"`
	Overwrite          *bool                        `yaml:"overwrite" default:"false" helptext:"Replace KV entries that already exist; by default a rerun keeps them"`
	HTTPIssuer         *bool                        `yaml:"http_issuer" default:"false" helptext:"For private networks only: issue tokens with an http:// issuer on Keycloak's plain-HTTP listener, for site applications that cannot trust the lab CA"`
	WaitTimeoutSeconds int                          `yaml:"wait_timeout_seconds" default:"600" helptext:"Time allowed for OpenBao and Keycloak to answer after start, 30 to 3600 seconds"`
	PKIMounts          []local_identity.PKIMount    `yaml:"pki_mounts" helptext:"OpenBao PKI mounts for the site's issuers, each with path, ca (generate or lab), max_ttl and roles"`
	Certificates       []local_identity.Certificate `yaml:"certificates" helptext:"TLS certificates issued from a PKI role into KV v2 entries (ca.crt, chain.crt, tls.crt, tls.key), such as the shared gateway's"`
	ClusterTrust       local_identity.ClusterTrust  `yaml:"cluster_trust" helptext:"A JWT auth mount that trusts a site cluster's service-account keys, with one role per site service; read through kubeconfig_path, which it requires; without cluster_trust the task changes no trust settings, and roles it wrote earlier stay until deleted in OpenBao"`
}

type Result = local_identity.Result
