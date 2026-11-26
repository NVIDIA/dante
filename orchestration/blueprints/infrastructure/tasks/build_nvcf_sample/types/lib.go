// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_nvcf_sample

import sampletypes "github.com/nvidia/dante/src/dante/pkg/nvcf_sample/types"

// Config selects the sample lifecycle inputs.
type Config struct {
	Skip             *bool  `yaml:"skip" default:"false" helptext:"Skip this task"`
	StateDir         string `yaml:"state_dir" default:"/var/tmp/dante-nvcf-sample" helptext:"Absolute shared lifecycle directory on the SSH host, not on the controller"`
	Instance         string `yaml:"instance" default:"dante-nvcf" helptext:"Ownership identity and prefix for dedicated stack, operator, and models namespaces"`
	TimeoutSeconds   int    `yaml:"timeout_seconds" default:"7200" helptext:"Overall remote operation deadline in seconds"`
	SourcePath       string `yaml:"source_path" helptext:"Optional prepared source path on the SSH host; empty downloads the selected GitHub revision automatically"`
	SourceRepository string `yaml:"source_repository" default:"NVIDIA/nvcf" helptext:"GitHub owner/repository fetched using controller credentials"`
	SourceRevision   string `yaml:"source_revision" default:"feat/new-llm-stack" helptext:"Commit or ref resolved to an immutable commit before downloading"`
}

// Result reports completed lifecycle work without credentials.
type Result = sampletypes.Result
