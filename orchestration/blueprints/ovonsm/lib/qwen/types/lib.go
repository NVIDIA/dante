// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

type Result struct {
	Executed  bool   `json:"executed" yaml:"executed"`
	Operation string `json:"operation" yaml:"operation"`
	Instance  string `json:"instance" yaml:"instance"`
	StateDir  string `json:"state_dir" yaml:"state_dir"`
	ModelName string `json:"model_name,omitempty" yaml:"model_name,omitempty"`
}
