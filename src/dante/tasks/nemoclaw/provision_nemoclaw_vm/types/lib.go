// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package provision_nemoclaw_vm

import tasks "github.com/nvidia/dante/src/dante/tasks/types"

type Result struct {
	Name                     string            `yaml:"name"`
	Provider                 string            `yaml:"provider"`
	Region                   string            `yaml:"region"`
	PublicIP                 string            `yaml:"public_ip"`
	PrivateIP                string            `yaml:"private_ip"`
	Hostname                 string            `yaml:"hostname"`
	SSHConnectionMethod      string            `yaml:"ssh_connection_method"`
	SSHHost                  string            `yaml:"ssh_host"`
	SSHPort                  int               `yaml:"ssh_port"`
	InstanceID               string            `yaml:"instance_id"`
	SSMTarget                string            `yaml:"ssm_target"`
	SSMEnabled               bool              `yaml:"ssm_enabled"`
	AssociatePublicIPAddress bool              `yaml:"associate_public_ip_address"`
	IACModule                string            `yaml:"iac_module"`
	StateFile                string            `yaml:"state_file"`
	TFVars                   map[string]string `yaml:"tfvars"`
	Metrics                  string            `yaml:"metrics"`
}

type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Provider           string `yaml:"provider" default:"aws" helptext:"Cloud provider for VM provisioning. AWS is the only supported value right now"`
	IACModule          string `yaml:"iac_module" default:"" helptext:"Optional OpenTofu module path. Defaults to the built-in AWS NemoClaw VM module for provider aws"`
	StateFile          string `yaml:"state_file" default:"" path:"true" helptext:"Optional override for the tofu state file used by this task"`
	TFVarsFile         string `yaml:"tfvars_file" default:"" path:"true" helptext:"Optional tfvars file passed to OpenTofu"`
	CSPCredentialsFile string `yaml:"csp_credentials_file" default:"" path:"true" helptext:"Legacy optional workspace-local env file containing CSP credentials that Dante exports during the OpenTofu run. New workspaces should prefer top-level aws.profile and aws.shared_config_file with a mounted AWS config file"`

	Name                       string      `yaml:"name" helptext:"Base name to use for Terraform-managed resources. The default AWS module appends a stable timestamp suffix stored in OpenTofu state"`
	PublicKey                  string      `yaml:"public_key" helptext:"SSH public key to inject into the provisioned VM"`
	AllowedCIDRs               []string    `yaml:"allowed_cidrs" helptext:"CIDR blocks allowed by the Terraform module. When omitted, explicit aws-ssm transport allows no inbound CIDRs; other transports auto-detect the current client public IP"`
	InstanceType               string      `yaml:"instance_type" default:"g5.4xlarge" helptext:"AWS EC2 instance type passed to the Terraform module"`
	SSHReadinessTimeoutSeconds int         `yaml:"ssh_readiness_timeout_seconds" default:"600" helptext:"Maximum seconds to wait for SSH to become reachable after provisioning the VM"`
	SSHConnectionMethod        string      `yaml:"ssh_connection_method" default:"auto" helptext:"SSH transport to publish after provisioning: auto, direct, or aws-ssm. Auto uses AWS SSM when the VM publishes an SSM target, otherwise direct public SSH"`
	SSMLocalHost               string      `yaml:"ssm_local_host" default:"127.0.0.1" helptext:"Local host to bind when ssh_connection_method uses aws-ssm"`
	SSMLocalPort               int         `yaml:"ssm_local_port" default:"0" helptext:"Local port to bind when ssh_connection_method uses aws-ssm. Use 0 to choose an available port"`
	SSMRemotePort              int         `yaml:"ssm_remote_port" default:"22" helptext:"Remote VM port reached by the AWS SSM SSH tunnel"`
	SSMTunnelTimeoutSeconds    int         `yaml:"ssm_tunnel_timeout_seconds" default:"300" helptext:"Maximum seconds to wait for the AWS SSM SSH tunnel to become reachable"`
	Tags                       []tasks.KVP `yaml:"tags" helptext:"Additional AWS resource tags applied to the provisioned VM infrastructure"`

	TFVars []tasks.KVP `yaml:"tfvars" helptext:"Additional Terraform variables passed to the module as key-value pairs"`
}
