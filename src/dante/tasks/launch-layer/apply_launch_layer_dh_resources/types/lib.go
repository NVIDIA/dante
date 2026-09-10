// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_launch_layer_dh_resources

// Config controls applying launchlayer-dh's prerequisite resources.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip apply-launch-layer-dh-resources"`
}

// Result records that the launchlayer-dh resources were applied.
type Result struct {
	Done bool `yaml:"done"`
}
