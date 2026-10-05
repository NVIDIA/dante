// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_vmaas_tenant

// Config controls validate-vmaas-tenant.
type Config struct {
	Skip                 *bool  `yaml:"skip" default:"false" helptext:"If true, skip validate-vmaas-tenant"`
	DHNamespace          string `yaml:"dh_namespace" default:"launchlayer-dh" helptext:"Namespace of the BareMetalInstance objects"`
	VMNodeType           string `yaml:"vm_node_type" default:"gpu" helptext:"Required tenant VM worker nodeType label, cpu or gpu; must match provision-vmaas-vm and the instance type's shard-allocation node-types"`
	MinNodes             int    `yaml:"min_nodes" default:"1" helptext:"Minimum number of Ready tenant nodes"`
	ExpectVirtualization *bool  `yaml:"expect_virtualization" default:"true" helptext:"Also check the virtualization stack (cpu infra and vm_node_type workers, KubeVirt/CDI Deployed, longhorn default class, gpu-operator, allocator VM capacity)"`
	SkipGPUOperator      *bool  `yaml:"skip_gpu_operator" default:"false" helptext:"Do not expect gpu-operator (mirror install-vmaas-tenant-virtualization's skip_gpu_operator)"`
	SkipKyverno          *bool  `yaml:"skip_kyverno" default:"false" helptext:"Do not expect Kyverno and the vm-launcher-imagepullsecret policy (mirror install-vmaas-tenant-virtualization's skip_kyverno)"`
	WaitSeconds          int    `yaml:"wait_seconds" default:"600" helptext:"How long to keep retrying the checks before the result is final (SDN images are pulled after the join)"`
}

// Result records what validate-vmaas-tenant produced.
type Result struct {
	Done bool `yaml:"done"`
}
