// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_launch_layer_csc

// Config controls the CSC-tier csc Helm release.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip deploy-launch-layer-csc"`
}

// Result records that the CSC-tier launch-layer release was deployed.
type Result struct {
	Done bool `yaml:"done"`
}
