// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_stratum_sim

import stratumsim "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/types"

type Config struct {
	Skip             *bool    `yaml:"skip" default:"false" helptext:"Skip the simulator deployment"`
	Namespace        string   `yaml:"namespace" default:"stratumsim" helptext:"Namespace for this isolated simulator instance"`
	Name             string   `yaml:"name" default:"stratumsim" helptext:"Instance name, a DNS label of at most 40 characters"`
	Image            string   `yaml:"image" helptext:"Caller-supplied StratumSIM runtime image with an explicit version or sha256 digest"`
	DatasetFile      string   `yaml:"dataset_file" path:"true" helptext:"Local YAML or JSON equipment dataset; relative paths resolve against the workspace"`
	Racks            []string `yaml:"racks" helptext:"Rack labels to start; defaults to the first rack; use ['*'] to start all racks"`
	ImagePullSecrets []string `yaml:"image_pull_secrets" helptext:"Existing image-pull Secret names in the selected namespace"`
	CPURequest       string   `yaml:"cpu_request" default:"250m" helptext:"Simulator container CPU request"`
	CPULimit         string   `yaml:"cpu_limit" default:"4" helptext:"Simulator container CPU limit"`
	MemoryRequest    string   `yaml:"memory_request" default:"512Mi" helptext:"Simulator container memory request"`
	MemoryLimit      string   `yaml:"memory_limit" default:"8Gi" helptext:"Simulator container memory limit"`
	TimeoutSeconds   int      `yaml:"timeout_seconds" default:"600" helptext:"Overall deployment, API, and endpoint-readiness timeout"`
}

type Result = stratumsim.Result
