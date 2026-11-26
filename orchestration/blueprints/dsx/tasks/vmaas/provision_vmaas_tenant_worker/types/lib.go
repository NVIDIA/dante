// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package provision_vmaas_tenant_worker

// Config controls provision-vmaas-tenant-worker.
type Config struct {
	Skip             *bool    `yaml:"skip" default:"false" helptext:"If true, skip provision-vmaas-tenant-worker"`
	InstanceTypes    []string `yaml:"instance_types" helptext:"LaunchLayer instance types with compute-form baremetal-node to provision one worker of each, in order (default: spark-arm-node then spark-arm-gpu-node)"`
	InstanceType     string   `yaml:"instance_type" helptext:"Single instance type to provision instead of instance_types"`
	HostOSProfile    string   `yaml:"host_os_profile" helptext:"Optional host_os_profile override for the compute-api request (default: the instance type's)"`
	OrgID            string   `yaml:"org_id" default:"ncx" helptext:"Request owner org (a tenant with quota in tenant-mgmt)"`
	UserID           string   `yaml:"user_id" default:"dante" helptext:"Request owner user id"`
	Username         string   `yaml:"username" default:"dante" helptext:"Request owner username"`
	VPCID            string   `yaml:"vpc_id" helptext:"BARE_METAL VPC id to place the worker in; empty uses/creates the VPC named vpc_name"`
	VPCName          string   `yaml:"vpc_name" default:"dante-vmaas-workers" helptext:"VPC name looked up (and created if missing) when vpc_id is empty"`
	SSHPublicKeyPath string   `yaml:"ssh_public_key_path" helptext:"SSH public key on the admin host for the request; empty generates ~/.dante/vmaas/tenant-worker-ssh once"`
	CSCNamespace     string   `yaml:"csc_namespace" default:"launchlayer-csc" helptext:"Namespace of compute-api and vpc"`
	DHNamespace      string   `yaml:"dh_namespace" default:"launchlayer-dh" helptext:"Namespace of the BareMetalInstance objects"`
	MaxAllocated     int      `yaml:"max_allocated" default:"2" helptext:"Quota granted to the owner tenant for instance_type when it has none (tenant-mgmt max_instance_grant)"`
	TimeoutMinutes   int      `yaml:"timeout_minutes" default:"75" helptext:"Wait for RUNNING plus tenant node Ready"`
}

// Worker records one provisioned worker.
type Worker struct {
	InstanceType string `yaml:"instance_type"`
	InstanceID   string `yaml:"instance_id"`
	RequestID    string `yaml:"request_id"`
	VPCID        string `yaml:"vpc_id"`
	NodeName     string `yaml:"node_name"`
}

// Result records what provision-vmaas-tenant-worker produced.
type Result struct {
	Done    bool     `yaml:"done"`
	Workers []Worker `yaml:"workers"`
}
