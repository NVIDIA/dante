// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

type Config struct {
	Skip          *bool  `yaml:"skip" default:"false" helptext:"If true, skip NICo OpenAPI container cleanup"`
	Confirm       *bool  `yaml:"confirm" default:"false" helptext:"Required confirmation before removing the DANTE-owned NICo OpenAPI container"`
	ContainerName string `yaml:"container_name" default:"dante-nico-openapi" helptext:"DANTE-owned Swagger UI container name on the remote NICo host"`
}

type Result struct {
	ContainerName string `yaml:"container_name"`
	Removed       bool   `yaml:"removed"`
}
