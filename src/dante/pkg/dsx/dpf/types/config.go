// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/buildhost"
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
)

// BuildConfig produces service artifacts; modeled hardware is configured separately.
type BuildConfig struct {
	BuildCache buildhost.Config `yaml:"build_cache" helptext:"Shared Cargo dependency caches and cold-build controls"`

	Local            *bool             `yaml:"local" default:"false" helptext:"Run on the DANTE runner instead of the workspace SSH host"`
	SourcePath       string            `yaml:"source_path" helptext:"Absolute path to a clean infra-controller checkout on the build host"`
	SourceRevision   string            `yaml:"source_revision" helptext:"Required full lowercase source commit"`
	Registry         string            `yaml:"registry" default:"nvcr.io/0494871591892252/devtech-core" helptext:"Destination OCI namespace"`
	Tag              string            `yaml:"tag" default:"v1" helptext:"Service image tag"`
	ChartVersion     string            `yaml:"chart_version" default:"1.0.0" helptext:"Service chart SemVer version"`
	BuildVersion     string            `yaml:"build_version" default:"v1.0.0" helptext:"SemVer embedded in service binaries"`
	BuilderName      string            `yaml:"builder_name" default:"dante-dpf" helptext:"Dedicated Buildx builder managed by this task"`
	RegistryInsecure *bool             `yaml:"registry_insecure" default:"false" helptext:"Use HTTP for the destination registry"`
	ReuseBuilder     *bool             `yaml:"reuse_builder" default:"false" helptext:"Use an existing builder without reconfiguring it"`
	TimeoutSeconds   int               `yaml:"timeout_seconds" default:"28800" helptext:"Maximum complete build duration"`
	ChartRegistry    charttypes.Config `yaml:"chart_registry" helptext:"Helm chart cache; inherits global chart_registry"`
}

type BuildResult struct {
	Images          []string `yaml:"images"`
	Charts          []string `yaml:"charts"`
	ScoutBinaryPath string   `yaml:"scout_binary_path"`
	SourceRevision  string   `yaml:"source_revision"`
	Complete        bool     `yaml:"complete"`
}

// Release is a prebuilt Helm artifact. Releases are installed in configuration order.
type Release struct {
	Name        string   `yaml:"name" helptext:"Helm release name"`
	Namespace   string   `yaml:"namespace" default:"dpf-operator-system" helptext:"Target namespace"`
	Chart       string   `yaml:"chart" helptext:"Published OCI reference, HTTPS tgz URL, or absolute packaged tgz path"`
	Version     string   `yaml:"version" helptext:"Required pinned chart version; accepts an upstream v prefix"`
	ValuesFiles []string `yaml:"values_files" helptext:"Absolute values file paths on the deployment host"`
}

type DeployConfig struct {
	Local              *bool               `yaml:"local" default:"false" helptext:"Run on the DANTE runner instead of the workspace SSH host"`
	KubeconfigPath     string              `yaml:"kubeconfig_path" helptext:"Absolute kubeconfig path on the deployment host"`
	KubectlPath        string              `yaml:"kubectl_path" default:"kubectl" helptext:"Kubectl executable on the deployment host"`
	Releases           []Release           `yaml:"releases" helptext:"Ordered prebuilt prerequisite and DPF operator releases; must include dpf-operator"`
	Manifests          []string            `yaml:"manifests" helptext:"Ordered absolute paths to prepared DPF configuration manifests"`
	ServiceCredentials []ServiceCredential `yaml:"service_credentials" helptext:"Random service credentials created only when absent and replicated by DPF to tenant clusters"`
	TimeoutSeconds     int                 `yaml:"timeout_seconds" default:"600" helptext:"Helm readiness timeout per release"`
	ChartRegistry      charttypes.Config   `yaml:"chart_registry" helptext:"Helm chart cache; inherits global chart_registry"`
}

type ServiceCredential struct {
	Name      string `yaml:"name" helptext:"Kubernetes Secret name"`
	Namespace string `yaml:"namespace" default:"dpf-operator-system" helptext:"DPF operator namespace"`
	Key       string `yaml:"key" default:"password" helptext:"Secret data key containing the generated credential"`
}

type DeployResult struct {
	Releases  []string `yaml:"releases"`
	Manifests []string `yaml:"manifests"`
	Complete  bool     `yaml:"complete"`
}
