// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_kube_users

import "time"

type UserAccess string

const (
	UserAccessAdmin    UserAccess = "admin"
	UserAccessReadOnly UserAccess = "read_only"
	UserAccessEdit     UserAccess = "edit"
)

type UserScope string

const (
	UserScopeCluster   UserScope = "cluster"
	UserScopeNamespace UserScope = "namespace"
)

type UserConfig struct {
	Name                    string     `yaml:"name" helptext:"Required immutable identifier used for idempotent ServiceAccount, RBAC, and kubeconfig naming"`
	Access                  UserAccess `yaml:"access" default:"read_only" helptext:"Access profile to grant: admin, read_only, or edit"`
	Scope                   UserScope  `yaml:"scope" default:"cluster" helptext:"Binding scope: cluster or namespace"`
	Namespaces              []string   `yaml:"namespaces" helptext:"Namespaces for namespace-scoped access; if empty uses default_namespace"`
	ServiceAccountNamespace string     `yaml:"service_account_namespace" helptext:"Namespace for the generated ServiceAccount; defaults to service_account_namespace on task config"`
}

type Config struct {
	Skip                    bool          `yaml:"skip" default:"false" helptext:"If true, skip this task"`
	Workspace               string        `yaml:"workspace" default:"kube_user_configs" path:"true" helptext:"Directory where kube user artifacts are written"`
	DefaultNamespace        string        `yaml:"default_namespace" default:"default" helptext:"Fallback namespace when a namespace-scoped user does not provide namespaces"`
	ServiceAccountNamespace string        `yaml:"service_account_namespace" default:"default" helptext:"Default namespace for generated ServiceAccounts"`
	Users                   []UserConfig  `yaml:"users" helptext:"User entries to configure with Kubernetes RBAC and optional kubeconfig export"`
	ExportKubeconfigs       *bool         `yaml:"export_kubeconfigs" default:"true" helptext:"Export a kubeconfig for each user entry with an embedded ServiceAccount bearer token"`
	TokenDuration           time.Duration `yaml:"token_duration" default:"168h" helptext:"Requested ServiceAccount token duration used when generating embedded kubeconfig tokens"`
	UseLegacyToken          *bool         `yaml:"use_legacy_token" default:"true" helptext:"Use legacy long-lived ServiceAccount token secrets instead of TokenRequest tokens"`
}

type UserResult struct {
	Name                    string   `yaml:"name"`
	Access                  string   `yaml:"access"`
	Scope                   string   `yaml:"scope"`
	Namespaces              []string `yaml:"namespaces,omitempty"`
	ServiceAccountName      string   `yaml:"service_account_name"`
	ServiceAccountNamespace string   `yaml:"service_account_namespace"`
	BindingNames            []string `yaml:"binding_names,omitempty"`
	KubeconfigPath          string   `yaml:"kubeconfig_path,omitempty"`
}

type Result struct {
	KubeconfigOutputDir string       `yaml:"kubeconfig_output_dir"`
	Users               []UserResult `yaml:"users"`
}
