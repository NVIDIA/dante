// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_launch_layer_csc

// Config controls launchlayer-csc's validation gate.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip validate-launch-layer-csc"`
}

// Result records whether validation passed.
type Result struct {
	Passed bool `yaml:"passed"`
}
