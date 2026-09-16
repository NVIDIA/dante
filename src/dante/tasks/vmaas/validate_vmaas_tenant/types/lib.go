// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_vmaas_tenant

// Config controls validate-vmaas-tenant.
type Config struct {
	Skip        *bool  `yaml:"skip" default:"false" helptext:"If true, skip validate-vmaas-tenant"`
	DHNamespace string `yaml:"dh_namespace" default:"launchlayer-dh" helptext:"Namespace of the BareMetalInstance objects"`
	MinNodes    int    `yaml:"min_nodes" default:"1" helptext:"Minimum number of Ready tenant nodes"`
	WaitSeconds int    `yaml:"wait_seconds" default:"600" helptext:"How long to keep retrying the checks before the result is final (SDN images are pulled after the join)"`
}

// Result records what validate-vmaas-tenant produced.
type Result struct {
	Done bool `yaml:"done"`
}
