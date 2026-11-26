// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package remove_infra

type Config struct {
	Skip bool `yaml:"skip" default:"false"`
}

// Result contains any outputs from the remove_infra task
// that might be needed by subsequent states
type Result struct {
	// Add any fields that need to be passed to other states
}
