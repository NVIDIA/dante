// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types defines dependency-free RMS lifecycle results.
package types

// Result records public deployment metadata; supplied chart values may contain secrets and are omitted.
type Result struct {
	Executed     bool   `yaml:"executed" json:"executed"`
	Repository   string `yaml:"repository,omitempty" json:"repository,omitempty"`
	Revision     string `yaml:"revision,omitempty" json:"revision,omitempty"`
	SourcePath   string `yaml:"source_path,omitempty" json:"source_path,omitempty"`
	ChartPath    string `yaml:"chart_path" json:"chart_path"`
	Namespace    string `yaml:"namespace" json:"namespace"`
	Release      string `yaml:"release" json:"release"`
	Endpoint     string `yaml:"endpoint" json:"endpoint"`
	Image        string `yaml:"image" json:"image"`
	DatabaseMode string `yaml:"database_mode" json:"database_mode"`
	Validation   string `yaml:"validation" json:"validation"`
}

type DestroyResult struct {
	Executed     bool   `yaml:"executed" json:"executed"`
	Removed      bool   `yaml:"removed" json:"removed"`
	DataRetained bool   `yaml:"data_retained" json:"data_retained"`
	Namespace    string `yaml:"namespace" json:"namespace"`
	Release      string `yaml:"release" json:"release"`
	SkipReason   string `yaml:"skip_reason,omitempty" json:"skip_reason,omitempty"`
}
