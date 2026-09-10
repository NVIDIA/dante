// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package fix_nico_vpc_vni_pool

// Config controls the NICo vpc-vni resource pool fix.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip fix-nico-vpc-vni-pool"`
}

// Result records that the vpc-vni pool fix was applied.
type Result struct {
	Done bool `yaml:"done"`
}
