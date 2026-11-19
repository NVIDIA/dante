// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import site "github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim/types"

type Config struct {
	site.Site    `yaml:",inline"`
	Skip         *bool `yaml:"skip" default:"false" helptext:"Skip the dsx-site host checks"`
	Fix          *bool `yaml:"fix" default:"false" helptext:"Apply the host settings that need no reboot (sysctl files, KVM device groups, the operator user, AppArmor complain mode)"`
	MinCPUs      int   `yaml:"min_cpus" default:"72" helptext:"Minimum online CPUs"`
	MinMemoryGiB int   `yaml:"min_memory_gib" default:"350" helptext:"Minimum memory in GiB"`
	MinDiskGiB   int   `yaml:"min_disk_gib" default:"1000" helptext:"Minimum free disk in GiB under work_dir"`
}

type Result struct {
	Report string `yaml:"report"`
}
