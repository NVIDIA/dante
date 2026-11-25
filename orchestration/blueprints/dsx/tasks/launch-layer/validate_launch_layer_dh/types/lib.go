// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_launch_layer_dh

import nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"

// Config controls launchlayer-dh's validation gate.
type Config struct {
	HelperPod     nicotypes.HelperPodImage `yaml:"helper_pod" helptext:"Optional image and existing namespace-local pull secret for Postgres validation Pods"`
	HTTPHelperPod nicotypes.HelperPodImage `yaml:"http_helper_pod" helptext:"Optional image containing curl and existing namespace-local pull secret for HTTP validation Pods"`
	Skip          *bool                    `yaml:"skip" default:"false" helptext:"If true, skip validate-launch-layer-dh"`
}

// Result records whether validation passed.
type Result struct {
	Passed bool `yaml:"passed"`
}
