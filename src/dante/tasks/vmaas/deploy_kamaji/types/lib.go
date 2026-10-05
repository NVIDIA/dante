// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_kamaji

import charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"

// Config controls deploy-kamaji.
type Config struct {
	ValuesFiles      []string          `yaml:"values_files" helptext:"Absolute values-file paths already on the target host, applied after bundled Kamaji values"`
	ChartRegistry    charttypes.Config `yaml:"chart_registry" helptext:"Helm chart cache repository, enable flag, version and per-chart overrides; inherits global.chart_registry"`
	Skip             *bool             `yaml:"skip" default:"false" helptext:"If true, skip deploy-kamaji"`
	Namespace        string            `yaml:"namespace" default:"dpf-operator-system" helptext:"Namespace for the Kamaji operator release (dsx-sbom shares it with DPF)"`
	Version          string            `yaml:"version" default:"1.4.0" helptext:"Kamaji chart version (oci://ghcr.io/nvidia/charts/kamaji)"`
	ImageRepository  string            `yaml:"image_repository" default:"ghcr.io/nvidia/kamaji" helptext:"Kamaji operator image repository"`
	ImageTag         string            `yaml:"image_tag" default:"v1.36.0-26.6.4" helptext:"Kamaji operator image tag"`
	EtcdStorageClass string            `yaml:"etcd_storage_class" default:"local-path" helptext:"StorageClass for the kamaji-etcd PersistentVolumeClaims"`
	DataStore        string            `yaml:"datastore" default:"default" helptext:"Name of the Kamaji DataStore the chart creates; TenantControlPlanes reference it"`
}

// Result records what deploy-kamaji produced.
type Result struct {
	Done      bool   `yaml:"done"`
	Namespace string `yaml:"namespace"`
	DataStore string `yaml:"datastore"`
}
