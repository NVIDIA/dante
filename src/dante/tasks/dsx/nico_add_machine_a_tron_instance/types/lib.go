// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_add_machine_a_tron_instance

type Config struct {
	Skip                 *bool  `yaml:"skip" default:"false" helptext:"If true, skip adding machine-a-tron instances"`
	Instances            int    `yaml:"instances" default:"10" helptext:"Number of simulated hosts for built-in override values; never applied to values_path or scale mode"`
	LifecycleHostCount   *int   `yaml:"lifecycle_host_count" default:"-1" helptext:"Optional total host count passed to the installer for custom-values sizing and verification; set with lifecycle_dpu_per_host"`
	LifecycleDPUPerHost  *int   `yaml:"lifecycle_dpu_per_host" default:"-1" helptext:"Optional common DPU count per host passed to the installer for custom-values sizing and verification; set with lifecycle_host_count"`
	Mode                 string `yaml:"mode" default:"override" helptext:"Machine-a-tron lifecycle mode: override or scale"`
	SourcePath           string `yaml:"source_path" path:"true" helptext:"Optional infra-controller checkout fallback when no prior NICo task result provides it"`
	KubeconfigPath       string `yaml:"kubeconfig_path" path:"true" helptext:"Optional remote NICo kubeconfig fallback when no prior task result provides it"`
	ValuesPath           string `yaml:"values_path" helptext:"Optional absolute path on the NICo SSH host to a base values file consumed by setup-machine-a-tron.sh"`
	ImageRegistry        string `yaml:"image_registry" envalias:"NICO_IMAGE_REGISTRY" helptext:"Optional machine-a-tron registry prefix override; built-in-values mode can also use an earlier image-build result"`
	ImageTag             string `yaml:"image_tag" envalias:"MAT_IMAGE_TAG" helptext:"Optional machine-a-tron image tag override; built-in-values mode can also use an earlier image-build result"`
	Namespace            string `yaml:"namespace" default:"nico-mat" helptext:"Kubernetes namespace managed by the machine-a-tron installer"`
	RegistryPullUsername string `yaml:"registry_pull_username" envalias:"REGISTRY_PULL_USERNAME" default:"$oauthtoken" helptext:"Username used when the machine-a-tron image pull secret must be created"`
	RegistryPullSecret   string `yaml:"registry_pull_secret" envalias:"REGISTRY_PULL_SECRET" secret:"true" helptext:"Optional password or API key used when the image pull secret is absent"`
	HelmQPS              int    `yaml:"helm_qps" default:"15" helptext:"Helm Kubernetes client queries per second passed to the installer; must not be negative"`
	HelmBurstLimit       int    `yaml:"helm_burst_limit" default:"30" helptext:"Helm Kubernetes client burst limit passed to the installer; must not be negative"`
}

type Result struct {
	Instances      int    `yaml:"instances"`
	SourcePath     string `yaml:"source_path"`
	KubeconfigPath string `yaml:"kubeconfig_path"`
	ValuesPath     string `yaml:"values_path"`
	Mode           string `yaml:"mode"`
	ImageRegistry  string `yaml:"image_registry"`
	ImageTag       string `yaml:"image_tag"`
	Release        string `yaml:"release"`
	Namespace      string `yaml:"namespace"`
}
