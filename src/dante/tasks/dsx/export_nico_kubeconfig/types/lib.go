// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package export_nico_kubeconfig

type Config struct {
	Skip         *bool  `yaml:"skip" default:"false" helptext:"If true, skip exporting the NICo MicroK8s kubeconfig"`
	SudoPassword string `yaml:"sudo_password" envalias:"NICO_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password for the MicroK8s host; defaults to ssh.password"`
	OutputPath   string `yaml:"output_path" default:"kubeconfig/nico-microk8s-spark.yaml" report:"true" helptext:"Lens-compatible kubeconfig path inside the current run report directory"`
}

type Result struct {
	OutputPath     string `yaml:"output_path"`
	CurrentContext string `yaml:"current_context"`
	Server         string `yaml:"server"`
}
