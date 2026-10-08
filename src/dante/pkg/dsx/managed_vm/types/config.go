// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

type Config struct {
	InventoryOnly       *bool  `yaml:"inventory_only" default:"false" json:"inventoryOnly"`
	PowerEnabled        *bool  `yaml:"power_enabled" default:"false" json:"-" helptext:"Allow start, stop, restart, pause and resume for VMs in the configured runtime"`
	RuntimeDirectory    string `yaml:"runtime_directory" json:"runtimeDirectory"`
	Enabled             *bool  `yaml:"enabled" default:"false" json:"-"`
	WorkingDirectory    string `yaml:"working_directory" json:"workingDirectory"`
	ManifestFile        string `yaml:"manifest_file" json:"manifestFile"`
	ExpectedMachineFile string `yaml:"expected_machine_file" json:"expectedMachineFile"`
	JobsDirectory       string `yaml:"jobs_directory" json:"-"`
	KubectlPath         string `yaml:"kubectl_path" json:"kubectlPath"`
	KubeconfigPath      string `yaml:"kubeconfig_path" json:"kubeconfigPath"`
	CLIImage            string `yaml:"cli_image" json:"cliImage"`
	CLINamespace        string `yaml:"cli_namespace" json:"cliNamespace"`
	CLICertificateKey   string `yaml:"cli_certificate_key" json:"cliCertificateKey"`
	CLIPrivateKeyKey    string `yaml:"cli_private_key_key" json:"cliPrivateKeyKey"`
	CLISecret           string `yaml:"cli_secret" json:"cliSecret"`
	CoreAPIURL          string `yaml:"core_api_url" json:"coreAPIURL"`
	RESTURL             string `yaml:"-" json:"restURL"`
}
