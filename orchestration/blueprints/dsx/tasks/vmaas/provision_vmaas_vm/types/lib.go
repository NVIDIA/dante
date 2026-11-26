// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package provision_vmaas_vm

// Config controls provision-vmaas-vm.
type Config struct {
	Skip             *bool  `yaml:"skip" default:"false" helptext:"If true, skip provision-vmaas-vm"`
	InstanceType     string `yaml:"instance_type" default:"vm-lab" helptext:"LaunchLayer instance type with compute-form vm; its vm-profile selects the VM shape and golden image"`
	VMNodeType       string `yaml:"vm_node_type" default:"gpu" helptext:"Required tenant worker nodeType label, cpu or gpu; must match the instance type's shard-allocation node-types"`
	VMProfile        string `yaml:"vm_profile" helptext:"Optional settings vm_profiles entry (name or name:version) overriding the instance type's vm-profile"`
	OrgID            string `yaml:"org_id" default:"ncx" helptext:"Owner org (tenant) of the VM"`
	UserID           string `yaml:"user_id" default:"dante" helptext:"Owner user id"`
	Username         string `yaml:"username" default:"dante" helptext:"Owner username"`
	VPCName          string `yaml:"vpc_name" default:"dante-vmaas-vms" helptext:"VIRTUALIZED VPC the VM joins; created when missing (VMs cannot use the workers' BARE_METAL VPC: vpc-shard only builds the tenant namespace and UDN for VIRTUALIZED VPCs)"`
	VPCID            string `yaml:"vpc_id" helptext:"Explicit VPC id instead of vpc_name"`
	SSHPublicKeyPath string `yaml:"ssh_public_key_path" helptext:"Public key injected into the VM; defaults to the tenant-worker key provision-vmaas-tenant-worker generated"`
	MaxAllocated     int    `yaml:"max_allocated" default:"2" helptext:"Quota granted to the owner tenant for instance_type when it has none"`
	TimeoutMinutes   int    `yaml:"timeout_minutes" default:"30" helptext:"Wait for RUNNING and a running VirtualMachineInstance"`
}

// Result records the running VM.
type Result struct {
	Done         bool   `yaml:"done"`
	InstanceType string `yaml:"instance_type"`
	InstanceID   string `yaml:"instance_id"`
	RequestID    string `yaml:"request_id"`
	VPCID        string `yaml:"vpc_id"`
	VMName       string `yaml:"vm_name"`
	Node         string `yaml:"node"`
	IP           string `yaml:"ip"`
}
