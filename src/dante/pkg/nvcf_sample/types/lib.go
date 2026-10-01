// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

// Result records completed actions without credential values.
type Result struct {
	Executed       bool   `yaml:"executed" json:"executed"`
	Operation      string `yaml:"operation" json:"operation"`
	Instance       string `yaml:"instance" json:"instance"`
	StateDir       string `yaml:"state_dir" json:"state_dir"`
	ModelName      string `yaml:"model_name,omitempty" json:"model_name,omitempty"`
	GatewayService string `yaml:"gateway_service,omitempty" json:"gateway_service,omitempty"`
}
