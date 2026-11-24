// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package render_ncpdk_site

import (
	ncpdk_types "github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk/types"
)

// OAuthConfig is the site's token issuer for spec.authServices.oauth.
type OAuthConfig struct {
	IssuerURL string `yaml:"issuer_url" helptext:"Token issuer; must equal the tokens' iss claim"`
	JWKSURL   string `yaml:"jwks_url" helptext:"Issuer JWKS URL"`
	TokenURL  string `yaml:"token_url" helptext:"Token endpoint"`
	Audience  string `yaml:"audience" helptext:"Audience the site's services require"`
}

// SiteBootstrapConfig points the NICo REST site agent bootstrap at Keycloak.
type SiteBootstrapConfig struct {
	Enabled  *bool  `yaml:"enabled" default:"true" helptext:"Point the site agent bootstrap at the Keycloak client instead of NVIDIA's token service"`
	URL      string `yaml:"url" helptext:"Keycloak base URL reachable from the cluster; defaults to deploy-local-identity's HTTP endpoint"`
	Realm    string `yaml:"realm" helptext:"Keycloak realm; defaults to deploy-local-identity's realm"`
	ClientID string `yaml:"client_id" default:"nico-rest-site" helptext:"Keycloak client the bootstrap uses"`
}

// Config renders one cluster's Argo CD manifests with the SBOM materializer.
type Config struct {
	Skip               *bool               `yaml:"skip" default:"false" helptext:"Skip the render"`
	SiteRepoDir        string              `yaml:"site_repo_dir" default:"/var/lib/dante/ncpdk/site" helptext:"Absolute path of the site Git repository on the target; created when absent"`
	ClusterName        string              `yaml:"cluster_name" helptext:"Cluster name; the render lands in materialized_files/<cluster_name>"`
	ClusterRole        string              `yaml:"cluster_role" helptext:"SBOM role layer, such as common-services, datahall or nico-only"`
	MaterializerImage  string              `yaml:"materializer_image" helptext:"Materializer image to pull, pinned by digest; empty uses the image that install-ncpdk-tools got through its artifact catalog"`
	DSXRepo            string              `yaml:"dsx_repo" helptext:"Git repository URL Argo CD reads the render from"`
	DSXRepoPath        string              `yaml:"dsx_repo_path" default:"materialized_files" helptext:"Folder in that repository that holds the renders"`
	DSXRepoRef         string              `yaml:"dsx_repo_ref" default:"main" helptext:"Revision Argo CD reads"`
	HelmRepo           string              `yaml:"helm_repo" helptext:"Helm chart repository the applications pull from"`
	OCIRepo            string              `yaml:"oci_repo" helptext:"OCI chart registry the applications pull from"`
	ImageRepo          string              `yaml:"image_repo" helptext:"Container image registry the applications pull from"`
	VaultAddress       string              `yaml:"vault_address" helptext:"Secret store address; defaults to deploy-local-identity's vault_address"`
	VaultNamespace     string              `yaml:"vault_namespace" helptext:"Secret store namespace; empty inherits deploy-local-identity's namespace"`
	RootVaultNamespace *bool               `yaml:"root_vault_namespace" default:"false" helptext:"Use the secret store's root namespace even when deploy-local-identity reports one"`
	OAuth              OAuthConfig         `yaml:"oauth" helptext:"spec.authServices.oauth; defaults to deploy-local-identity's issuer"`
	SiteBootstrap      SiteBootstrapConfig `yaml:"site_bootstrap" helptext:"NICo REST site agent bootstrap identity"`
	Apps               map[string]any      `yaml:"apps" helptext:"spec.apps entries, such as enabled toggles"`
	Overrides          map[string]any      `yaml:"overrides" helptext:"spec.overrides chart values"`
	Spec               map[string]any      `yaml:"spec" helptext:"Other spec fields; fields this task sets take precedence"`
	Commit             *bool               `yaml:"commit" default:"true" helptext:"Commit the specification and render in the site repository"`
	SiteFilesDir       string              `yaml:"site_files_dir" helptext:"Local folder whose files are written to clusters/<cluster_name>/files in the site repository before the render, such as NICo's site files; relative to the workspace"`
	SiteFiles          []SiteFileConfig    `yaml:"site_files" helptext:"Single site files, each a path under clusters/<cluster_name>/files and a local source file; added to site_files_dir's files"`
	Preflight          *bool               `yaml:"preflight" default:"true" helptext:"After the render, check from the target that the registries serve the manifest of every image and the metadata of every chart it pulls, with the NGC API key for NGC and anonymously elsewhere; stop and list each one they do not serve"`
	GitServer          GitServerConfig     `yaml:"git_server" helptext:"Serve the site repository read-only with git daemon on the target, for a cluster that reads dsx_repo from the host"`
}

// SiteFileConfig is one file under clusters/<cluster_name>/files.
type SiteFileConfig struct {
	Path   string `yaml:"path" helptext:"Path under clusters/<cluster_name>/files, such as carbide-api/carbide-api-site-config.toml"`
	Source string `yaml:"source" helptext:"Local file with the content; relative to the workspace"`
}

// GitServerConfig runs git daemon for the site repository as a systemd unit.
type GitServerConfig struct {
	Enabled *bool  `yaml:"enabled" default:"false" helptext:"Install and start the dante-ncpdk-git.service unit"`
	Address string `yaml:"address" helptext:"IPv4 address on the target that the cluster reaches; defaults to deploy-local-identity's address"`
	Port    int    `yaml:"port" default:"9418" helptext:"git daemon port"`
	BaseDir string `yaml:"base_dir" helptext:"Exported folder; defaults to the folder that holds site_repo_dir, so the repository is served as git://<address>/<repo folder name>"`
}

type Result = ncpdk_types.RenderResult
