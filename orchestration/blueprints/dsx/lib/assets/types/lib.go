// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types contains dependency-free asset preparation results.
package types

type Secret struct {
	Namespace string `json:"namespace" yaml:"namespace"`
	Name      string `json:"name" yaml:"name"`
	Action    string `json:"action" yaml:"action"`
}

type Result struct {
	ChartPath   string   `json:"chart_path" yaml:"chart_path"`
	ChartSHA256 string   `json:"chart_sha256" yaml:"chart_sha256"`
	Secrets     []Secret `json:"secrets,omitempty" yaml:"secrets,omitempty"`
	Planned     bool     `json:"planned" yaml:"planned"`
}
