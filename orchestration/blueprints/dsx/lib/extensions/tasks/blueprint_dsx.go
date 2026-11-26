// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	chartcache "github.com/nvidia/dante/src/dante/pkg/chartcache/types"
	imagecache "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

type VisualizerNICoUIConfig struct {
	Enabled               *bool                               `yaml:"enabled" default:"false" helptext:"If true, serve the embedded NICo UI directly from the Visualizer"`
	Path                  string                              `yaml:"path" default:"/nico-ui/" helptext:"Browser-facing Visualizer path used for the embedded NICo UI"`
	DataMode              string                              `yaml:"data_mode" default:"live" helptext:"NICo UI data mode: live uses NICo APIs and mock uses checked-in development fixtures"`
	Organization          string                              `yaml:"organization" default:"test-org" helptext:"NICo organization inserted into REST API paths"`
	NICoAPIBasePath       string                              `yaml:"nico_api_base_path" default:"/proxy/nico-rest/" helptext:"Same-origin Visualizer route used for NICo REST API requests"`
	KubernetesStatus      *bool                               `yaml:"kubernetes_status" default:"true" helptext:"Enable the separate read-only Kubernetes workload status view"`
	KubernetesAPIBasePath string                              `yaml:"kubernetes_api_base_path" default:"/proxy/nico-k8s/" helptext:"Same-origin Visualizer route used for read-only Kubernetes status requests"`
	PreparedMachineFile   string                              `yaml:"prepared_machine_file" helptext:"Optional server-local Expected Machine JSON draft for trusted development-auth environments; loaded only when opening the create dialog"`
	PreparedFilesRoot     string                              `yaml:"prepared_files_root" helptext:"Approved directory for prepared JSON drafts; defaults to the workspace; symlinks cannot escape this root"`
	PreparedOSFile        string                              `yaml:"prepared_os_file" helptext:"Optional server-local Operating System JSON draft for onboarding"`
	CLIDownloadDirectory  string                              `yaml:"cli_download_directory" helptext:"Directory containing nicocli-darwin-arm64, nicocli-darwin-amd64, nicocli-linux-arm64 and nicocli-linux-amd64"`
	InstanceSSHUser       string                              `yaml:"instance_ssh_user" default:"rocky" helptext:"Default guest username for the final onboarding SSH command"`
	InstanceSSHJumpHost   string                              `yaml:"instance_ssh_jump_host" helptext:"Deprecated compatibility field; NICo UI only prepares direct SSH examples"`
	InstanceSSHHelper     string                              `yaml:"instance_ssh_helper" helptext:"Deprecated compatibility field; configure DANTE instance_terminal profiles for routed SSH"`
	InstanceTerminal      VisualizerInstanceTerminalConfig    `yaml:"instance_terminal" helptext:"Optional browser SSH terminal using DANTE-managed connection profiles"`
	DevelopmentAuth       VisualizerNICoDevelopmentAuthConfig `yaml:"development_auth" helptext:"Optional DANTE-managed development identity for NICo REST API requests"`
	SSHAccess             map[string]VisualizerNICoSSHAccess  `yaml:"ssh_access" helptext:"Public VM helper connection profiles keyed by NICo site ID; VM names are resolved from live expected-machine registrations"`
}

type VisualizerNICoSSHAccess struct {
	Host      string `yaml:"host" json:"host" helptext:"User@host or SSH alias for the host running the VM helper; public browser configuration"`
	VMCommand string `yaml:"vm_command" json:"vmCommand" helptext:"VM helper executable path on that host; defaults to vm from PATH when omitted"`
	ProxyJump string `yaml:"proxy_jump" json:"proxyJump,omitempty" helptext:"Optional comma-separated SSH jump hosts passed to ssh -J"`
}

type VisualizerInstanceTerminalConfig struct {
	PublicOrigin     string                           `yaml:"public_origin" helptext:"Optional external HTTPS origin when DANTE is behind a trusted TLS reverse proxy"`
	Profiles         []VisualizerSSHConnectionProfile `yaml:"profiles" helptext:"Named SSH connection profiles; omit to preserve the legacy onboarding helper"`
	HelperConfigFile string                           `yaml:"helper_config_file" helptext:"Optional SSH helper configuration file, passed as --config; contains deployment-specific routes and credential paths"`
	Enabled          *bool                            `yaml:"enabled" default:"false" helptext:"Enable instance SSH sessions through the DANTE-hosted UI"`
	HelperPath       string                           `yaml:"helper_path" helptext:"Absolute local SSH helper executable; accepts --address and --user, retains keys server-side"`
	SiteIDs          []string                         `yaml:"site_ids" helptext:"Only instances at these NICo Sites may open terminal sessions"`
	CIDRs            []string                         `yaml:"cidrs" helptext:"Only NICo-returned instance addresses inside these networks may be used"`
}

type VisualizerNICoDevelopmentAuthConfig struct {
	Enabled       *bool  `yaml:"enabled" default:"false" helptext:"If true, inject a DANTE-managed development bearer token into NICo REST proxy requests"`
	ClientID      string `yaml:"client_id" default:"ncx-service" helptext:"Development Keycloak service-account client ID"`
	ClientSecret  string `yaml:"client_secret" envalias:"NICO_DEV_CLIENT_SECRET" secret:"true" helptext:"Development Keycloak service-account client secret; never exposed to the browser"`
	TokenPath     string `yaml:"token_path" default:"/realms/nico/protocol/openid-connect/token" helptext:"Keycloak token endpoint path used by the Visualizer"`
	AdminUser     string `yaml:"admin_user" default:"admin" helptext:"Bundled development Keycloak administrator used to configure organization roles"`
	AdminPassword string `yaml:"admin_password" envalias:"NICO_DEV_ADMIN_PASSWORD" secret:"true" helptext:"Bundled development Keycloak administrator password; never exposed to the browser"`
}

type VisualizerSSHConnectionProfile struct {
	ID                       string                      `yaml:"id" helptext:"Stable profile identifier"`
	Name                     string                      `yaml:"name" helptext:"Human-readable connection name"`
	SiteIDs                  []string                    `yaml:"site_ids" helptext:"NICo Sites allowed to use this profile"`
	TenantIDs                []string                    `yaml:"tenant_ids" helptext:"NICo tenant IDs allowed to use this profile"`
	UserIDs                  []string                    `yaml:"user_ids" helptext:"NICo user IDs authorized for this profile in bearer-auth deployments"`
	AllowDevelopmentIdentity *bool                       `yaml:"allow_development_identity" default:"false" helptext:"Explicitly allow the shared DANTE lab identity; does not represent per-user authorization"`
	GuestUser                string                      `yaml:"guest_user" helptext:"Guest SSH account"`
	Route                    string                      `yaml:"route" default:"ssh" helptext:"ssh for direct/bastion access, or simulator for the configured lab helper"`
	CIDRs                    []string                    `yaml:"cidrs" helptext:"Allowed Instance IP ranges for these Sites"`
	Port                     int                         `yaml:"port" default:"22" helptext:"Guest SSH port"`
	PrivateKeyFile           string                      `yaml:"private_key_file" helptext:"Server-local private key reference; never sent to the browser"`
	KnownHostsFile           string                      `yaml:"known_hosts_file" helptext:"Operator-provisioned guest host-key trust"`
	Bastion                  *VisualizerSSHBastionConfig `yaml:"bastion" helptext:"Optional separately authenticated SSH jump host"`
	HelperPath               string                      `yaml:"helper_path" helptext:"Absolute simulator helper executable"`
	HelperConfigFile         string                      `yaml:"helper_config_file" helptext:"Absolute simulator routing and credential configuration"`
}

type VisualizerSSHBastionConfig struct {
	Host           string `yaml:"host" helptext:"Bastion hostname or IP"`
	Port           int    `yaml:"port" default:"22" helptext:"Bastion SSH port"`
	User           string `yaml:"user" helptext:"Bastion SSH user"`
	PrivateKeyFile string `yaml:"private_key_file" helptext:"Server-local bastion credential"`
	KnownHostsFile string `yaml:"known_hosts_file" helptext:"Operator-provisioned bastion host-key trust"`
}

func (c WorkflowConfig) ImageRegistryDefaults() imagecache.Config {
	defaults := c.Global.ImageRegistry
	defaults.NGCAPIKey = c.NGC.APIKey
	return defaults
}

func (c WorkflowConfig) ChartRegistryDefaults() chartcache.Config {
	defaults := c.Global.ChartRegistry
	defaults.NGCAPIKey = c.NGC.APIKey
	return defaults
}
