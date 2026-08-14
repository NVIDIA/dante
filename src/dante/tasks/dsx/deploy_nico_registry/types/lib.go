// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_registry

type Config struct {
	Skip       *bool  `yaml:"skip" default:"false" helptext:"If true, skip local NICo registry deployment"`
	Name       string `yaml:"name" default:"nico-registry" helptext:"Docker container name for the registry"`
	Image      string `yaml:"image" default:"registry:2" helptext:"Public OCI registry image"`
	Address    string `yaml:"address" helptext:"Address advertised to all Kubernetes nodes"`
	Port       int    `yaml:"port" default:"5000" helptext:"Host port exposed for the registry"`
	DataVolume string `yaml:"data_volume" default:"nico-registry-data" helptext:"Persistent Docker volume used for registry data"`
}

type Result struct {
	Name     string `yaml:"name"`
	Endpoint string `yaml:"endpoint"`
	Created  bool   `yaml:"created"`
}
