// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nvcf_sample

import sampletypes "github.com/nvidia/dante/src/dante/pkg/nvcf_sample/types"

// Config selects the sample lifecycle inputs.
type Config struct {
	Skip           *bool  `yaml:"skip" default:"false" helptext:"Skip this task"`
	StateDir       string `yaml:"state_dir" default:"/var/tmp/dante-nvcf-sample" helptext:"Absolute shared lifecycle directory on the SSH host, not on the controller"`
	Instance       string `yaml:"instance" default:"dante-nvcf" helptext:"Ownership identity and prefix for dedicated stack, operator, and models namespaces"`
	TimeoutSeconds int    `yaml:"timeout_seconds" default:"600" helptext:"Overall remote operation deadline in seconds"`
	BackendAddress string `yaml:"backend_address" helptext:"Optional non-loopback IP of an external OpenAI-compatible server reachable from pods; empty uses the fixed-response sample"`
	BackendPort    int    `yaml:"backend_port" default:"8000" helptext:"Port of the external model server"`
	ModelName      string `yaml:"model_name" helptext:"Exact model ID served by the external backend; empty selects test-model for the built-in sample"`
	GPUProduct     string `yaml:"gpu_product" helptext:"Optional GPU product reported by Pylon for the backend"`
}

// Result reports completed lifecycle work without credentials.
type Result = sampletypes.Result
