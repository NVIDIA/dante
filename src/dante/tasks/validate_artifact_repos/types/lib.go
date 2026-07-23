// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_artifact_repos

type Registry int

const (
	NVCR      Registry = iota // 0
	GHCR                      // 1
	DockerHub                 // 2
)

type DockerImage struct {
	Registry Registry
	Image    string
	Tag      string
	Service  string
}

type Result struct {
	RegistryCheckResults map[string]error
	ImageCheckResults    map[string]error
	HelmCheckResults     map[string]error
}

type Config struct {
	AdditionalRegistries []string
	AdditionalImages     []DockerImage
	AdditionalHelmCharts []string

	Skip bool `yaml:"skip" default:"false"`
}
