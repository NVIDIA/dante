// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_prerequisites

type Config struct {
	Skip       *bool  `yaml:"skip" default:"false" helptext:"If true, skip NICo prerequisite cleanup"`
	Confirm    *bool  `yaml:"confirm" default:"false" helptext:"Required acknowledgement for destructive NICo prerequisite cleanup"`
	SourcePath string `yaml:"source_path" path:"true" helptext:"NICo deployment source containing helm-prereqs/clean.sh"`
}

type Result struct {
	Removed bool `yaml:"removed"`
}
