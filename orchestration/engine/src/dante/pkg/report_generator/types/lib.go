// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_generator

type OutputMode string

const (
	OutputModeFile = "file"
)

type Result struct {
}

type FileConfig struct {
	Directory string `yaml:"directory" report:"true" default:"engine/"`
}

type Config struct {
	OutputMode OutputMode `yaml:"output_mode" default:"file"`
	Suffix     string     `yaml:"suffix" default:"" helptext:"Optional 16-character lowercase alphanumeric report directory suffix override. If empty, a random suffix is generated per run."`

	// File configs
	File FileConfig
}
