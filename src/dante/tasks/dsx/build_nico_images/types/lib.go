// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_nico_images

type Config struct {
	Skip                *bool  `yaml:"skip" default:"false" helptext:"If true, skip NICo image builds"`
	SourcePath          string `yaml:"source_path" path:"true" helptext:"Path to the unified NVIDIA infra-controller checkout"`
	Registry            string `yaml:"registry" helptext:"Destination registry namespace reachable by every cluster node"`
	Tag                 string `yaml:"tag" helptext:"Immutable image tag"`
	Target              string `yaml:"target" default:"images" helptext:"Supported upstream target: images or images-all"`
	BuilderName         string `yaml:"builder_name" default:"dante-nico" helptext:"Dedicated Docker Buildx builder whose cache is owned by this NICo deployment"`
	RegistryInsecure    *bool  `yaml:"registry_insecure" default:"true" helptext:"Configure the dedicated builder to push to the registry over insecure HTTP"`
	CreateCoreAlias     *bool  `yaml:"create_core_alias" default:"true" helptext:"Publish nvmetal-carbide as an alias of the nico image for current installer compatibility"`
	IncludeMachineATron *bool  `yaml:"include_machine_a_tron" default:"true" helptext:"Build and publish the machine-a-tron simulator image for the detected target architecture"`
	TimeoutSeconds      int    `yaml:"timeout_seconds" default:"28800" helptext:"Maximum time allowed for the complete image build"`
}

type Result struct {
	SourcePath   string   `yaml:"source_path"`
	Registry     string   `yaml:"registry"`
	Tag          string   `yaml:"tag"`
	Target       string   `yaml:"target"`
	Architecture string   `yaml:"architecture"`
	Images       []string `yaml:"images"`
}
