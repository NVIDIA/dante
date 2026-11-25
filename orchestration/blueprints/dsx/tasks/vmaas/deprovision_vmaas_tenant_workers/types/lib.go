// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deprovision_vmaas_tenant_workers

// Config controls deprovision-vmaas-tenant-workers.
type Config struct {
	Skip           *bool    `yaml:"skip" default:"false" helptext:"If true, skip deprovision-vmaas-tenant-workers"`
	InstanceTypes  []string `yaml:"instance_types" helptext:"Cluster-node instance types whose instances are deleted (default: spark-arm-node and spark-arm-gpu-node)"`
	OrgID          string   `yaml:"org_id" default:"ncx" helptext:"Owner org of the instances"`
	CSCNamespace   string   `yaml:"csc_namespace" default:"launchlayer-csc" helptext:"Namespace of compute-api"`
	DHNamespace    string   `yaml:"dh_namespace" default:"launchlayer-dh" helptext:"Namespace of the BareMetalInstance objects"`
	TimeoutMinutes int      `yaml:"timeout_minutes" default:"60" helptext:"Wait for TERMINATED, Node removal and the hosts back in the allocator"`
}

// Result records what deprovision-vmaas-tenant-workers produced.
type Result struct {
	Done bool `yaml:"done"`
}
