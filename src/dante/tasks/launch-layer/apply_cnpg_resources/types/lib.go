// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_cnpg_resources

import nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"

// Config controls applying the shared CNPG cluster's prerequisite resources.
type Config struct {
	HelperPod nicotypes.HelperPodImage `yaml:"helper_pod" helptext:"Image and existing namespace-local pull secret for this task’s temporary setup or validation Pods"`
	Skip      *bool                    `yaml:"skip" default:"false" helptext:"If true, skip apply-cnpg-resources"`
}

// Result records that the CNPG resources were applied.
type Result struct {
	Done bool `yaml:"done"`
}
