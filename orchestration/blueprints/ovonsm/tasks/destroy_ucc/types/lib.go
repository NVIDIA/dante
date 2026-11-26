// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_ucc

type Result struct{}

type Config struct {
	Name      string `yaml:"name" default:"ucc"`
	Namespace string `yaml:"namespace" default:"ucc"`
	Skip      bool   `yaml:"skip" default:"false"`
}
