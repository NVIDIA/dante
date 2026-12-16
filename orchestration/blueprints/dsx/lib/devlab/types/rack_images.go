// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

type RackImages struct {
	Registry         string `yaml:"registry" json:"registry" helptext:"Spark-local registry and namespace for the published role images"`
	Revision         string `yaml:"revision" json:"revision" helptext:"Full pinned infra-controller commit"`
	SourcePath       string `yaml:"source_path" json:"source_path" helptext:"Spark infra-controller checkout containing the selected commit"`
	Builder          string `yaml:"builder" json:"builder" helptext:"Spark Buildx builder configured for the site registry"`
	RegistryInsecure *bool  `yaml:"registry_insecure" json:"registry_insecure" default:"false" helptext:"Use HTTP for the selected site registry"`
	BMCImage         string `yaml:"bmc_image,omitempty" json:"bmc_image,omitempty" helptext:"Optional pinned Rust BMC parent in the selected registry"`
	BMCOSImage       string `yaml:"bmc_os_image,omitempty" json:"bmc_os_image,omitempty" helptext:"Optional digest-pinned Ubuntu package stage from the selected site registry"`
	ScoutInput       string `yaml:"scout_input,omitempty" json:"scout_input,omitempty" helptext:"Optional Spark directory containing the pinned scout.squashfs and discovery build receipt"`
	NVOSSourcePath   string `yaml:"nvos_source_path,omitempty" json:"nvos_source_path,omitempty" helptext:"Deprecated. The tray uses source_path"`
	NVOSRevision     string `yaml:"nvos_revision,omitempty" json:"nvos_revision,omitempty" helptext:"Deprecated. The tray uses revision"`
	NVOSBuilderImage string `yaml:"nvos_builder_image,omitempty" json:"nvos_builder_image,omitempty" helptext:"Optional digest-pinned ARM64 Rust builder compatible with the selected infra-controller revision"`
	NVOSArchive      string `yaml:"nvos_archive,omitempty" json:"nvos_archive,omitempty" helptext:"Absolute path to a prebuilt ARM64 tray NVOS image archive in the DANTE runner"`
	NVOSArchiveSHA   string `yaml:"nvos_archive_sha256,omitempty" json:"nvos_archive_sha256,omitempty" helptext:"SHA-256 of the exact tray NVOS image archive"`
}

// Configured distinguishes image build inputs from an omitted block populated with defaults.
func (r *RackImages) Configured() bool {
	if r == nil {
		return false
	}
	if r.RegistryInsecure != nil && *r.RegistryInsecure {
		return true
	}
	return *r != (RackImages{RegistryInsecure: r.RegistryInsecure})
}

type RackImage struct {
	Image       string `json:"image" yaml:"image"`
	Fingerprint string `json:"fingerprint" yaml:"fingerprint"`
}
