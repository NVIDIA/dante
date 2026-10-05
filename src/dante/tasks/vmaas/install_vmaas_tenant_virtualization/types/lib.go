// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package install_vmaas_tenant_virtualization

import (
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	valuetypes "github.com/nvidia/dante/src/dante/pkg/dsx/vmaas/types"
)

// Config controls install-vmaas-tenant-virtualization.
type Config struct {
	Releases                      map[string]valuetypes.ReleaseValues `yaml:"releases" helptext:"Final values files by release name: longhorn, kyverno, gpu-operator; files must exist on the target host"`
	KubeVirtImageRepositoryPrefix string                              `yaml:"kubevirt_image_repository_prefix" helptext:"Optional mirror registry/namespace for the five pinned KubeVirt images; preserves image names and versions. Empty retains the embedded NVIDIA source references"`
	CDIImageRepositoryPrefix      string                              `yaml:"cdi_image_repository_prefix" helptext:"Optional mirror registry/namespace for the seven pinned CDI images; preserves names and versions and configures namespace-local pull secrets. Empty retains quay.io/kubevirt"`
	ChartRegistry                 charttypes.Config                   `yaml:"chart_registry" helptext:"Helm chart cache repository, enable flag, version and per-chart overrides; inherits global.chart_registry"`
	Skip                          *bool                               `yaml:"skip" default:"false" helptext:"If true, skip install-vmaas-tenant-virtualization"`
	PullSecretName                string                              `yaml:"pull_secret_name" default:"ngc-launchlayer-vmaas-dev-registry-creds" helptext:"NGC dockerconfigjson Secret for KubeVirt and, when CDI images are mirrored, CDI and golden-image namespaces"`
	CDIPullSecretName             string                              `yaml:"cdi_pull_secret_name" helptext:"Optional CDI Docker registry Secret; empty inherits pull_secret_name. A distinct name must already exist in tenant cdi and default namespaces and is never overwritten with ngc_launchlayer_api_key; also provision it in each VM VPC namespace"`
	NGCLaunchlayerAPIKey          string                              `yaml:"ngc_launchlayer_api_key" envconfig:"ngc_launchlayer_api_key" envalias:"NGC_LAUNCHLAYER_API_KEY" helptext:"NGC API key for the fcypcg1knhby/vmaas-dev org; leave empty if the pull secret already exists in the tenant" secret:"true"`
	UseEmulation                  *bool                               `yaml:"use_emulation" default:"false" helptext:"KubeVirt developerConfiguration.useEmulation: run VMs under TCG on workers without /dev/kvm (lab without nested virtualization). Keep false on real hardware"`
	LabSizing                     *bool                               `yaml:"lab_sizing" default:"false" helptext:"Size longhorn for a small tenant (one replica of each CSI sidecar and of the UI instead of the chart's 3/2); ytl keeps the chart defaults"`
	SkipGPUOperator               *bool                               `yaml:"skip_gpu_operator" default:"false" helptext:"Leave gpu-operator out (deployed by default as on ytl; idles on hosts without a passthrough GPU)"`
	SkipKyverno                   *bool                               `yaml:"skip_kyverno" default:"false" helptext:"Leave Kyverno and the vm-launcher-imagepullsecret ClusterPolicy out (deployed by default, as dsx-sbom does; the policy attaches the mirrored NGC pull secret to the default ServiceAccount of every VPC namespace)"`
	TimeoutSeconds                int                                 `yaml:"timeout_seconds" default:"900" helptext:"Wait per operator/CR (KubeVirt and CDI phase Deployed, longhorn)"`
}

// Result records what install-vmaas-tenant-virtualization produced.
type Result struct {
	Done         bool `yaml:"done"`
	UseEmulation bool `yaml:"use_emulation"`
}
