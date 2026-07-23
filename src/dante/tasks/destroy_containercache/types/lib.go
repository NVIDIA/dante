// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_containercache

type Result struct{}

type Config struct {
	Name      string `yaml:"name" default:"containercache"`
	Namespace string `yaml:"namespace" default:"container-caching"`
	Skip      bool   `yaml:"skip" default:"false"`
}
