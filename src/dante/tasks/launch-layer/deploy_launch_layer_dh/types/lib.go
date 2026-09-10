// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_launch_layer_dh

// Config controls the DH-tier inventory Helm release.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip deploy-launch-layer-dh"`
}

// Result records that the DH-tier launch-layer release was deployed.
type Result struct {
	Done bool `yaml:"done"`
}
