// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_ncpdk

import (
	ncpdk_types "github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk/types"
)

// ConnectivityConfig is the cluster specification's connectivity block.
type ConnectivityConfig struct {
	Mode                    string `yaml:"mode" default:"direct" helptext:"direct uses the kubeconfig as it is; proxy forwards the API server through ssh_jump_host"`
	KubeconfigPath          string `yaml:"kubeconfig_path" helptext:"Absolute kubeconfig path on the target for the running cluster; defaults to provision-nvke-csc's kubeconfig"`
	IdentityPath            string `yaml:"identity_path" helptext:"Absolute path on the target of the cluster identity document; enroll writes it"`
	TargetKubeconfigContext string `yaml:"target_kubeconfig_context" helptext:"Kubeconfig context when the file holds several clusters"`
	SSHJumpHost             string `yaml:"ssh_jump_host" helptext:"SSH alias from the target user's ~/.ssh/config, for proxy mode"`
	KubeApiserverLocalPort  int    `yaml:"kube_apiserver_local_port" default:"8443" helptext:"Local port of deployctl's API server forward in proxy mode"`
}

// Config runs one action of NCPDK's OSS common-services blueprint.
type Config struct {
	Skip                  *bool                    `yaml:"skip" default:"false" helptext:"Skip the deployctl run"`
	Action                string                   `yaml:"action" default:"preview" helptext:"validate, preview, prepare, apply, check, delete or enroll"`
	SiteConfigDir         string                   `yaml:"site_config_dir" default:"/var/lib/dante/ncpdk/site-config" helptext:"Absolute site configuration directory on the target; holds the generated cluster specification"`
	InventoryRoot         string                   `yaml:"inventory_root" helptext:"Absolute path of the site inventory folder on the target; defaults to site_config_dir/inventory"`
	VaultPasswordFile     string                   `yaml:"vault_password_file" helptext:"Absolute path of the Ansible Vault password file on the target"`
	Site                  string                   `yaml:"site" helptext:"Site name; must equal the materialize specification's cluster name"`
	DSXEnv                string                   `yaml:"dsx_env" helptext:"Inventory environment folder, inventory/group_vars/<dsx_env>"`
	ArgocdURL             string                   `yaml:"argocd_url" helptext:"HTTPS URL of the Argo CD user interface; required for apply"`
	CarbideURL            string                   `yaml:"carbide_url" helptext:"NICo API URL, used when machineIngest runs"`
	Connectivity          ConnectivityConfig       `yaml:"connectivity" helptext:"How deployctl reaches the cluster"`
	Components            map[string]any           `yaml:"components" helptext:"spec.components: per-component enabled and parameters"`
	Selector              string                   `yaml:"selector" helptext:"Component selector, such as argocdApps or argocdApps..."`
	ForceBulk             *bool                    `yaml:"force_bulk" default:"false" helptext:"Allow delete to remove several components"`
	ConfirmSite           string                   `yaml:"confirm_site" helptext:"Must equal site for delete"`
	CAFile                string                   `yaml:"ca_file" helptext:"Trusted copy of the cluster's root CA on the target, for enroll; defaults to provision-nvke-csc's CA, else /etc/kubernetes/pki/ca.crt"`
	CollectionsDir        string                   `yaml:"collections_dir" helptext:"dsx-ansible-collections folder; defaults to install-ncpdk-tools' result"`
	Deployctl             string                   `yaml:"deployctl" helptext:"deployctl binary; defaults to install-ncpdk-tools' result"`
	Inventory             InventoryConfig          `yaml:"inventory" helptext:"Generate the Ansible inventory deployctl reads instead of providing it"`
	ArgocdRepositories    []ArgocdRepositoryConfig `yaml:"argocd_repositories" helptext:"Argo CD repository secrets written before apply, such as an OCI chart registry the render points at"`
	PrerequisiteManifests []ManifestConfig         `yaml:"prerequisite_manifests" helptext:"Kubernetes manifests applied before apply; one with after_crd is applied during apply once that CRD exists"`
	CRDTimeoutSeconds     int                      `yaml:"crd_timeout_seconds" default:"1800" helptext:"Time apply waits for a prerequisite manifest's after_crd, 1 to 14400 seconds"`
}

// InventoryConfig generates inventory_root from the collection and settings.
type InventoryConfig struct {
	Generate *bool          `yaml:"generate" default:"false" helptext:"Write hosts.yml, group_vars/all, group_vars/<dsx_env>/vars.yml and group_vars/<site>/main.yml on every run"`
	Values   map[string]any `yaml:"values" helptext:"Plain values for group_vars/<dsx_env>/vars.yml, over lab defaults (no single sign-on, Argo CD local admin); the NGC key (ngc.api_key) is sealed as nvcr_auth_token"`
}

// ArgocdRepositoryConfig is one Argo CD repository secret in the argocd namespace.
type ArgocdRepositoryConfig struct {
	Name        string `yaml:"name" helptext:"Repository name shown in Argo CD"`
	SecretName  string `yaml:"secret_name" helptext:"Secret name; defaults to dante-repo-<name>"`
	URL         string `yaml:"url" helptext:"Repository URL; for an OCI registry the registry path without a scheme, such as registry.example.com/charts"`
	Type        string `yaml:"type" default:"helm" helptext:"helm or git"`
	EnableOCI   *bool  `yaml:"enable_oci" default:"false" helptext:"The repository is an OCI Helm registry"`
	Username    string `yaml:"username" helptext:"User name, when the repository needs credentials"`
	Password    string `yaml:"password" secret:"true" helptext:"Password or token; prefer password_env"`
	PasswordEnv string `yaml:"password_env" helptext:"Environment variable in DANTE's environment that holds the password, so it stays out of the configuration file"`
}

// ManifestConfig is one prerequisite manifest file.
type ManifestConfig struct {
	Path     string `yaml:"path" helptext:"Local manifest file; relative to the workspace"`
	Name     string `yaml:"name" helptext:"Short name in logs; defaults to the file name without its extension"`
	AfterCRD string `yaml:"after_crd" helptext:"CRD an application installs that this manifest needs, such as certificaterequestpolicies.policy.cert-manager.io"`
}

type Result = ncpdk_types.DeployResult
