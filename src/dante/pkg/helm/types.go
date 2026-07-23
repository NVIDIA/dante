// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package helm

type HelmfileSpec struct {
	Repositories []RepositorySpec `yaml:"repositories" default:"[]"`
	Releases     []ReleaseSpec    `yaml:"releases" default:"[]"`
}

type RepositorySpec struct {
	Name     string `yaml:"name" default:""`
	URL      string `yaml:"url" default:""`
	Username string `yaml:"username" default:""`
	Password string `yaml:"password" default:""`
}

type ReleaseSpec struct {
	Name      string           `yaml:"name" default:""`
	Chart     string           `yaml:"chart" default:""`
	Version   string           `yaml:"version" default:""`
	Namespace string           `yaml:"namespace" default:""`
	Values    []map[string]any `yaml:"values" default:"[]"`
	Labels    map[string]any   `yaml:"labels" default:"{}"`
	Wait      bool             `yaml:"wait" default:"false"`
}
