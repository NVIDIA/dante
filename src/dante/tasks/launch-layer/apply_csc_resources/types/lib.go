// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_csc_resources

// Config controls applying launchlayer-csc's prerequisite resources.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip apply-csc-resources"`
}

// Result records that the launchlayer-csc resources were applied.
type Result struct {
	Done bool `yaml:"done"`
}
