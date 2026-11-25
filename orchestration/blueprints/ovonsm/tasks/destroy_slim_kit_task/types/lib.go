// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_slim_kit_task

import (
	"errors"
	"strings"
)

type Result struct {
	Namespace    string `yaml:"namespace"`
	ManifestPath string `yaml:"manifest_path"`
}

type Config struct {
	Skip bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Namespace       string `yaml:"namespace" default:"omni-streaming" helptext:"Target namespace for generated resources"`
	HelmReleaseName string `yaml:"helm_release_name" default:"slim-kit" helptext:"Helm release name used to uninstall the slim-kit chart"`
	Replicas        int    `yaml:"replicas" default:"1" helptext:"Number of slim Kit instances originally deployed"`
	StartIndex      int    `yaml:"start_index" default:"0" helptext:"Starting index originally used during deploy"`

	WorkDir string `yaml:"work_dir" default:"slim-kit-helm-chart" path:"true" helptext:"Directory for generated Helm artifacts"`
}

func (c Config) Validate() error {
	if c.Replicas < 1 {
		return errors.New("replicas must be greater than or equal to 1")
	}
	if c.StartIndex < 0 {
		return errors.New("start_index must be greater than or equal to 0")
	}
	if strings.TrimSpace(c.WorkDir) == "" {
		return errors.New("work_dir must not be empty")
	}
	return nil
}
