// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deprovision_nemoclaw_vm

import tasks "github.com/nvidia/dante/src/dante/tasks/types"

type Result struct {
	Name      string            `yaml:"name"`
	Provider  string            `yaml:"provider"`
	IACModule string            `yaml:"iac_module"`
	StateFile string            `yaml:"state_file"`
	TFVars    map[string]string `yaml:"tfvars"`
}

type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Provider           string `yaml:"provider" default:"aws" helptext:"Cloud provider for VM deprovisioning. AWS is the only supported value right now"`
	IACModule          string `yaml:"iac_module" default:"" helptext:"Optional OpenTofu module path. Defaults to the built-in AWS NemoClaw VM module for provider aws"`
	StateFile          string `yaml:"state_file" default:"" path:"true" helptext:"Optional override for the tofu state file used by this task"`
	TFVarsFile         string `yaml:"tfvars_file" default:"" path:"true" helptext:"Optional tfvars file passed to OpenTofu"`
	CSPCredentialsFile string `yaml:"csp_credentials_file" default:"" path:"true" helptext:"Legacy optional workspace-local env file containing CSP credentials that Dante exports during the OpenTofu run. New workspaces should prefer top-level aws.profile and aws.shared_config_file with a mounted AWS config file"`

	Name         string      `yaml:"name" helptext:"Base name used by the Terraform-managed resources. For the default AWS module, the generated timestamp suffix is read from the OpenTofu state"`
	PublicKey    string      `yaml:"public_key" helptext:"SSH public key used by the Terraform module"`
	AllowedCIDRs []string    `yaml:"allowed_cidrs" helptext:"CIDR blocks used by the Terraform module"`
	InstanceType string      `yaml:"instance_type" default:"g5.4xlarge" helptext:"AWS EC2 instance type passed to the Terraform module"`
	Tags         []tasks.KVP `yaml:"tags" helptext:"Additional AWS resource tags applied to the NemoClaw VM infrastructure"`

	TFVars []tasks.KVP `yaml:"tfvars" helptext:"Additional Terraform variables passed to the module as key-value pairs"`
}
