// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_qwen

import qwentypes "github.com/nvidia/dante/src/dante/pkg/qwen/types"

type Config struct {
	Skip           *bool  `yaml:"skip" default:"false" helptext:"Skip this task"`
	StateDir       string `yaml:"state_dir" default:"/var/tmp/dante-qwen" helptext:"Canonical lifecycle directory on the SSH host"`
	Instance       string `yaml:"instance" default:"dante-qwen" helptext:"Name and ownership identity for the Qwen container and Kubernetes resources"`
	TimeoutSeconds int    `yaml:"timeout_seconds" default:"1200" helptext:"Overall remote operation deadline in seconds"`
	Namespace      string `yaml:"namespace" default:"dante-nvcf-models" helptext:"Namespace holding the Qwen model registration"`
	Confirm        *bool  `yaml:"confirm" default:"false" helptext:"Confirm removal of the owned Qwen registration and container; retain model cache"`
}

type Result = qwentypes.Result
