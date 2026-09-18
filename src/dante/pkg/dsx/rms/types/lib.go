// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types contains dependency-free RMS task results.
package types

type DeployResult struct {
	Namespace    string `yaml:"namespace"`
	Release      string `yaml:"release"`
	Endpoint     string `yaml:"endpoint"`
	Image        string `yaml:"image"`
	DatabaseMode string `yaml:"database_mode"`
	Validation   string `yaml:"validation"`
}

type DestroyResult struct {
	SkipReason   string `yaml:"skip_reason,omitempty"`
	Namespace    string `yaml:"namespace"`
	Release      string `yaml:"release"`
	Removed      bool   `yaml:"removed"`
	DataRetained bool   `yaml:"data_retained"`
}
