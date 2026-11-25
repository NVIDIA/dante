// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

// ReleaseValues layers target-host values files after the bundled Helm values.
type ReleaseValues struct {
	ValuesFiles []string `yaml:"values_files" helptext:"Absolute values-file paths already present on the target host, applied in order after bundled values"`
}
