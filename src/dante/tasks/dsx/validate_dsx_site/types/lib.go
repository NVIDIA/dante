// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import site "github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim/types"

type Config struct {
	site.Site `yaml:",inline"`
	Skip      *bool `yaml:"skip" default:"false" helptext:"Skip the dsx-site acceptance checks"`
}

type Result struct {
	Passed bool `yaml:"passed"`
}
