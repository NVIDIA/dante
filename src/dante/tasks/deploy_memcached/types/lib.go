// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_memcached

type Result struct{}

// Config defines configuration for deploying memcached via the bitnami Helm chart
// into an existing Kubernetes cluster.
type Config struct {
	Name      string         `yaml:"name" default:"memcached-service-r3" helptext:"Name of the Helm release"`
	Repo      string         `yaml:"repo" default:"https://charts.bitnami.com/bitnami" helptext:"Helm repository URL"`
	Namespace string         `yaml:"namespace" default:"omni-streaming" helptext:"Namespace to deploy into"`
	Chart     string         `yaml:"chart" default:"bitnami/memcached" helptext:"Full chart reference (e.g., bitnami/memcached)"`
	Version   string         `yaml:"version" default:"" helptext:"Optional chart version to pin"`
	WorkDir   string         `yaml:"work_dir" default:"memcached-workspace" path:"true" helptext:"Scratch directory where helm values will be stored"`
	Values    map[string]any `yaml:"values" default:"" helptext:"Values to merge with the default Helm values"`

	Skip bool `yaml:"skip" default:"false" helptext:"If true, skip installing the chart"`
}
