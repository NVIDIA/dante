// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_machine_a_tron

type Config struct {
	Skip                   *bool  `yaml:"skip" default:"false" helptext:"If true, skip Machine-a-Tron cleanup"`
	Confirm                *bool  `yaml:"confirm" default:"false" helptext:"Required acknowledgement that this simulation-only cleanup truncates all NICo machine inventory"`
	SourcePath             string `yaml:"source_path" path:"true" helptext:"NICo deployment source containing helm-prereqs/cleanup-machine-a-tron.sh"`
	Namespace              string `yaml:"namespace" default:"nico-mat" helptext:"Kubernetes namespace containing Machine-a-Tron"`
	DeleteNamespace        *bool  `yaml:"delete_namespace" default:"false" helptext:"If true, delete the Machine-a-Tron namespace, pull secret, and copied secrets"`
	WaitTimeoutSeconds     int    `yaml:"wait_timeout_seconds" default:"300" helptext:"Maximum time to wait for Machine-a-Tron namespace deletion"`
	KeepDatabase           *bool  `yaml:"keep_database" default:"false" helptext:"If true, preserve the NICo machine graph instead of truncating simulation inventory"`
	KeepNicoCoreConfig     *bool  `yaml:"keep_nico_core_config" default:"false" helptext:"If true, preserve the Machine-a-Tron BMC proxy settings in NICo Core"`
	KeepVaultCredential    *bool  `yaml:"keep_vault_credential" default:"false" helptext:"If true, preserve Machine-a-Tron site, factory, and per-MAC BMC credentials in Vault"`
	KeepDPFCustomResources *bool  `yaml:"keep_dpf_custom_resources" default:"false" helptext:"If true, preserve DPF custom resources created for simulated machines"`
}

type Result struct {
	SourcePath       string `yaml:"source_path"`
	Release          string `yaml:"release"`
	Namespace        string `yaml:"namespace"`
	Removed          bool   `yaml:"removed"`
	NamespaceRemoved bool   `yaml:"namespace_removed"`
}
