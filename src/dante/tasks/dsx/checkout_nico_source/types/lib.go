// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

type Config struct {
	Skip              *bool  `yaml:"skip" default:"false" helptext:"If true, skip the NICo source checkout"`
	Repository        string `yaml:"repository" helptext:"Git repository containing the unified NICo source"`
	Revision          string `yaml:"revision" helptext:"Required branch, tag, or commit to fetch and check out"`
	SourcePath        string `yaml:"source_path" path:"true" helptext:"Destination path for the unified NICo checkout"`
	Update            *bool  `yaml:"update" default:"true" helptext:"Fetch the configured revision from origin before checkout"`
	IncludeSubmodules *bool  `yaml:"include_submodules" default:"true" helptext:"Initialize and update repository submodules recursively"`
}

type Result struct {
	Repository string `yaml:"repository"`
	Revision   string `yaml:"revision"`
	SourcePath string `yaml:"source_path"`
}
