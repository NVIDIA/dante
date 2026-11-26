// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

// BMCSourceConfig selects the shared simulator source for either VM stack.
// Empty fields select the shared simulator's pinned source commit.
type BMCSourceConfig struct {
	SourcePath string `yaml:"source_path" json:"source_path" path:"true" helptext:"Optional existing remote infra-controller source directory for the shared BMC simulator"`
	Repository string `yaml:"repository" json:"repository" helptext:"Optional BMC infra-controller Git repository; requires an immutable revision and excludes source_path"`
	Revision   string `yaml:"revision" json:"revision" helptext:"Optional full 40-character source commit; checked out in an isolated copy before applying the shared BMC patches"`
}
