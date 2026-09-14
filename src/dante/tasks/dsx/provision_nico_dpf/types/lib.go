// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package provision_nico_dpf

type Config struct {
	Skip             *bool     `yaml:"skip" default:"false" helptext:"Skip DPF provisioning and validation"`
	WorkingDirectory string    `yaml:"working_directory" path:"true" helptext:"Prepared remote DPF VM workspace; defaults to deploy-nico-vms or prepare-nico-dpf results"`
	DPF              DPFConfig `yaml:"dpf" helptext:"Optional DPF provisioning"`
}
type DPFConfig struct {
	Enabled *bool `yaml:"enabled" default:"false" helptext:"Reconcile and verify the three modeled DPUs after DPF Expected Machine enrollment"`
}
type Result struct {
	WorkingDirectory string `yaml:"working_directory"`
	ReadyDPUs        int    `yaml:"ready_dpus"`
	Verified         bool   `yaml:"verified"`
}
