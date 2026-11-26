// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package configure_nico_registry_trust

type Config struct {
	Skip       *bool  `yaml:"skip" default:"false" helptext:"If true, skip K3s registry configuration"`
	Endpoint   string `yaml:"endpoint" helptext:"Registry host and port without a URL scheme"`
	Insecure   *bool  `yaml:"insecure" default:"false" helptext:"Use explicit HTTP transport for an isolated lab registry"`
	CAFile     string `yaml:"ca_file" path:"true" helptext:"Optional certificate-authority file trusted by K3s"`
	TargetPath string `yaml:"target_path" default:"/etc/rancher/k3s/registries.yaml" helptext:"K3s registry configuration path on this node"`
	UseSudo    *bool  `yaml:"use_sudo" default:"true" helptext:"Use sudo to install the K3s registry configuration"`
	RestartK3s *bool  `yaml:"restart_k3s" default:"false" helptext:"Restart K3s after changing registry trust"`
}

type Result struct {
	Endpoint   string `yaml:"endpoint"`
	TargetPath string `yaml:"target_path"`
	Restarted  bool   `yaml:"restarted"`
}
