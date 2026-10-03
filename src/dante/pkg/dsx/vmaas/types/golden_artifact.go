// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

// GoldenArtifactSource selects an immutable pristine disk bundle and the owned
// NICo PXE service that presents its verified bytes to CDI over HTTP.
type GoldenArtifactSource struct {
	Repository         string `yaml:"repository" json:"repository" helptext:"Artifact registry/namespace; empty inherits global.image_registry.repository when key is set"`
	Kind               string `yaml:"kind" json:"kind" default:"golden-image" helptext:"vmctl directory artifact family"`
	Key                string `yaml:"key" json:"key" helptext:"Required exact SHA-256 artifact input key when an artifact source is selected"`
	File               string `yaml:"file" json:"file" default:"disk.qcow2" helptext:"Relative regular disk file inside the restored pristine artifact"`
	SHA256             string `yaml:"sha256" json:"sha256" helptext:"Required SHA-256 of the pristine raw or qcow2 disk bytes"`
	VMBinary           string `yaml:"vm_binary" json:"vm_binary" default:"vm" helptext:"vmctl binary on the SSH admin host; supports artifacts restore"`
	RegistryConfigFile string `yaml:"registry_config_file" json:"registry_config_file" helptext:"Optional explicit Docker auth JSON on the admin host; copied into private temporary credentials. Ambient remote Docker credentials are not used"`
	HTTPOrigin         string `yaml:"http_origin" json:"http_origin" helptext:"Existing NICo PXE HTTP(S) origin reachable by tenant workers, such as http://192.168.49.201:8080"`
	PXENamespace       string `yaml:"pxe_namespace" json:"pxe_namespace" default:"nico-system" helptext:"Namespace owning the existing PXE Deployment"`
	PXEDeployment      string `yaml:"pxe_deployment" json:"pxe_deployment" default:"nico-pxe" helptext:"Existing owned PXE Deployment; all ready replicas receive the disk"`
	PXEContainer       string `yaml:"pxe_container" json:"pxe_container" default:"nico-pxe" helptext:"PXE container with the writable /forge-boot-artifacts volume"`
	TimeoutSeconds     int    `yaml:"timeout_seconds" json:"timeout_seconds" default:"1800" helptext:"Overall deadline for artifact restore, staging and HTTP verification"`
}

// Selected distinguishes an untouched HTTP default from an artifact selection.
// A partially configured artifact must fail validation instead of falling back
// to upstream HTTP. Default-valued convenience fields do not enable restore.
func (c GoldenArtifactSource) Selected() bool {
	return c.Key != "" || c.Repository != "" || c.SHA256 != "" || c.HTTPOrigin != "" || c.RegistryConfigFile != "" ||
		(c.Kind != "" && c.Kind != "golden-image") || (c.File != "" && c.File != "disk.qcow2") ||
		(c.VMBinary != "" && c.VMBinary != "vm") || (c.PXENamespace != "" && c.PXENamespace != "nico-system") ||
		(c.PXEDeployment != "" && c.PXEDeployment != "nico-pxe") || (c.PXEContainer != "" && c.PXEContainer != "nico-pxe") ||
		(c.TimeoutSeconds != 0 && c.TimeoutSeconds != 1800)
}
