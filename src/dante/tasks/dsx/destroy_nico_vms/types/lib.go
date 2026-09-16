// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_vms

type Config struct {
	DPF                     DPFConfig `yaml:"dpf" helptext:"Optional modeled-DPU cleanup"`
	Skip                    *bool     `yaml:"skip" default:"false" helptext:"If true, skip NICo managed-host VM destruction"`
	WorkingDirectory        string    `yaml:"working_directory" path:"true" helptext:"Absolute remote NICo VM working directory containing the workspace-local vm binary and state"`
	RemoveVMDir             *bool     `yaml:"remove_vm_dir" default:"false" helptext:"If true, remove the NICo VM working directory and its cached images after teardown"`
	KubeconfigPath          string    `yaml:"kubeconfig_path" path:"true" helptext:"Remote kubeconfig used to remove NICo Multus attachments before VM teardown"`
	KubectlPath             string    `yaml:"kubectl_path" path:"true" default:"/snap/microk8s/current/kubectl" helptext:"Remote kubectl executable used for NICo attachment cleanup"`
	SudoPassword            string    `yaml:"sudo_password" envalias:"NICO_VM_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password for Multus and host bridge cleanup; defaults to ssh.password"`
	CleanupExpectedMachines *bool     `yaml:"cleanup_expected_machines" default:"true" helptext:"Delete Expected Machines explicitly recorded as created by exercise-nico-machine-flow before VM teardown"`
	SourcePath              string    `yaml:"source_path" path:"true" helptext:"Unified NICo checkout used to validate the deployed OpenAPI contract during Expected Machine cleanup"`
	APIBaseURL              string    `yaml:"api_base_url" helptext:"Optional NICo REST base URL; defaults to the private Visualizer REST forward"`
	APITokenURL             string    `yaml:"api_token_url" helptext:"Optional Keycloak token URL; defaults to the private Visualizer Keycloak forward"`
	APIClientID             string    `yaml:"api_client_id" helptext:"Optional provider-admin service-account client ID; defaults to NICo UI development auth"`
	APIClientSecret         string    `yaml:"api_client_secret" envalias:"NICO_MACHINE_FLOW_CLIENT_SECRET" secret:"true" helptext:"Optional provider-admin service-account secret; defaults to NICo UI development auth"`
	APIOrganization         string    `yaml:"api_organization" helptext:"NICo organization used in REST paths; defaults to the NICo UI organization"`
	APIInsecureSkipVerify   *bool     `yaml:"api_insecure_skip_verify" default:"false" helptext:"Allow an explicitly trusted lab endpoint with a self-signed TLS certificate"`
}

type DPFConfig struct {
	Enabled *bool `yaml:"enabled" default:"false" helptext:"Destroy the DPF modeled VM stack and restore owned attachments after DPF prerequisites are removed"`
}

type Result struct {
	WorkingDirectory          string   `yaml:"working_directory"`
	StackRemoved              bool     `yaml:"stack_removed"`
	NetworksDetached          bool     `yaml:"networks_detached"`
	MultusRemoved             bool     `yaml:"multus_removed"`
	DaemonRemoved             bool     `yaml:"daemon_removed"`
	WorkspaceRemoved          bool     `yaml:"workspace_removed"`
	ExpectedMachinesRemoved   int      `yaml:"expected_machines_removed"`
	RemovedExpectedMachineIDs []string `yaml:"removed_expected_machine_ids,omitempty"`
}
