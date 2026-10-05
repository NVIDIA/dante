// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

// PrerequisiteReleaseValues selects caller-owned values for an exact operator release.
type PrerequisiteReleaseValues struct {
	ValuesFiles []string `yaml:"values_files" json:"values_files" helptext:"Absolute readable values files on the SSH target; applied after built-in operator values"`
}
