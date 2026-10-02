// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nvcf_sample

import sampletypes "github.com/nvidia/dante/src/dante/pkg/nvcf_sample/types"

// Config selects the sample lifecycle inputs.
type Config struct {
	Skip           *bool  `yaml:"skip" default:"false" helptext:"Skip this task"`
	StateDir       string `yaml:"state_dir" default:"/var/tmp/dante-nvcf-sample" helptext:"Absolute shared lifecycle directory on the SSH host, not on the controller"`
	Instance       string `yaml:"instance" default:"dante-nvcf" helptext:"Ownership identity and prefix for dedicated stack, operator, and models namespaces"`
	TimeoutSeconds int    `yaml:"timeout_seconds" default:"600" helptext:"Overall remote operation deadline in seconds"`
	Confirm        *bool  `yaml:"confirm" default:"false" helptext:"Explicitly allow removal of this sample’s owned resources; never resets MicroK8s"`
}

// Result reports completed lifecycle work without credentials.
type Result = sampletypes.Result
