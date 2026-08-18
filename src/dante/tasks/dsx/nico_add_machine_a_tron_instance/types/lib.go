// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_add_machine_a_tron_instance

type Config struct {
	Skip                 *bool  `yaml:"skip" default:"false" helptext:"If true, skip adding machine-a-tron instances"`
	Instances            int    `yaml:"instances" default:"10" helptext:"Number of simulated host instances to add"`
	SourcePath           string `yaml:"source_path" path:"true" helptext:"Optional infra-controller checkout fallback when no prior NICo task result provides it"`
	KubeconfigPath       string `yaml:"kubeconfig_path" path:"true" helptext:"Optional remote NICo kubeconfig fallback when no prior task result provides it"`
	ImageRegistry        string `yaml:"image_registry" envalias:"NICO_IMAGE_REGISTRY" helptext:"Optional machine-a-tron registry prefix override; when unset, use an earlier image-build result"`
	ImageTag             string `yaml:"image_tag" envalias:"MAT_IMAGE_TAG" helptext:"Optional machine-a-tron image tag override; when unset, use an earlier image-build result"`
	Namespace            string `yaml:"namespace" default:"nico-mat" helptext:"Kubernetes namespace for machine-a-tron"`
	RegistryPullUsername string `yaml:"registry_pull_username" envalias:"REGISTRY_PULL_USERNAME" default:"$oauthtoken" helptext:"Username used only when the machine-a-tron image pull secret must be created"`
	RegistryPullSecret   string `yaml:"registry_pull_secret" envalias:"REGISTRY_PULL_SECRET" secret:"true" helptext:"Optional password or API key used only when the image pull secret is absent"`
}

type Result struct {
	Instances      int    `yaml:"instances"`
	SourcePath     string `yaml:"source_path"`
	KubeconfigPath string `yaml:"kubeconfig_path"`
	ImageRegistry  string `yaml:"image_registry"`
	ImageTag       string `yaml:"image_tag"`
	Release        string `yaml:"release"`
	Namespace      string `yaml:"namespace"`
}
