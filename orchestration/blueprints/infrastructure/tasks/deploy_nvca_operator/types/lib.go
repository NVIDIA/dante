// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nvca_operator

import (
	"time"
)

type Result struct{}

// Config defines configuration for deploying the NVCA Operator via Helm
// into an existing Kubernetes cluster.
type Config struct {
	Name      string         `yaml:"name" default:"nvca-operator" helptext:"Name of the Helm release"`
	Namespace string         `yaml:"namespace" default:"nvca-operator" helptext:"Namespace to deploy into"`
	Chart     string         `yaml:"chart" default:"nvcf/nvca-operator" helptext:"Full chart reference (e.g., nvcf/nvca-operator)"`
	Repo      string         `yaml:"repo" default:"https://helm.ngc.nvidia.com/nvidia/nvcf-byoc" helptext:"Helm repository URL"`
	Version   string         `yaml:"version" default:"1.15.7" helptext:"Optional chart version to pin (e.g., 1.15.7)"`
	WorkDir   string         `yaml:"work_dir" default:"nvca-operator-workspace" path:"true" helptext:"Scratch directory where helm charts and values will be stored"`
	Values    map[string]any `yaml:"values" default:"" helptext:"Additional Helm values to merge with task-computed values"`
	Secrets   SecretsConfig  `yaml:"secrets" helptext:"Configuration for creating image pull secrets"`

	SelfManaged *bool `yaml:"self_managed" default:"false" helptext:"If true, this NVCA Operator will be set to self-managed mode"`

	// Optional fields to auto-populate NVCA operator values
	ClusterID         string `yaml:"cluster_id" default:"" helptext:"BYOC Cluster ID (used for nvca-operator values)"`
	ClusterServiceKey string `yaml:"cluster_service_key" default:"" helptext:"BYOC Cluster service key (used for nvca-operator values)"`

	Skip      bool          `yaml:"skip" default:"false" helptext:"If true, skip installing the chart"`
	SkipWait  *bool         `yaml:"skip_wait" default:"false" helptext:"If true, skip waiting for nvca-system namespace and nvca service. Set to true if you don't expect an nvcf-backend resource to be created"`
	WaitAfter time.Duration `yaml:"wait_after" default:"5s" helptext:"How long to wait after nvca endpoints are ready before completing the task"`
}

// SecretsConfig contains configuration for creating image pull secrets
type SecretsConfig struct {
	Create       *bool  `yaml:"create" default:"true" helptext:"Whether to create the image pull secret"`
	Name         string `yaml:"name" default:"ngc-registry" helptext:"Name of the image pull secret"`
	RegistryHost string `yaml:"registry_host" default:"nvcr.io" helptext:"Container registry hostname"`
	Username     string `yaml:"username" default:"$oauthtoken" helptext:"Registry username"`
	Password     string `yaml:"password" helptext:"Registry password/token"`
}
