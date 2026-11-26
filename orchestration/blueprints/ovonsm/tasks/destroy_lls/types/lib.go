// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_lls

type Result struct{}

type Config struct {
	Name        string `yaml:"name" default:"vm-operator"`
	Namespace   string `yaml:"namespace" default:"rp-vm-operator"`
	ClusterName string `yaml:"cluster_name" default:"" helptext:"Cluster name for resource cleanup"`
	Skip        bool   `yaml:"skip" default:"false"`
}
