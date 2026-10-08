// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import "encoding/json"

type ImagePublication struct {
	Image       string `yaml:"image" helptext:"Local VM image name or hash"`
	Destination string `yaml:"destination" helptext:"Explicit OCI registry repository and tag"`
}
type ImagePublishConfig struct {
	RuntimeDirectory   string             `yaml:"runtime_directory" path:"true" helptext:"Optional inactive build-nico-vm-runtime output; publish its helpers, firmware, device packages, CNI and installation media with the disks"`
	RuntimeDestination string             `yaml:"runtime_destination" helptext:"Immutable tagged OCI destination for the runtime descriptor and binary payload; required with runtime_directory"`
	StateDirectory     string             `yaml:"state_directory" path:"true" helptext:"VM state containing the built images"`
	VMBinaryPath       string             `yaml:"vm_binary_path" path:"true" helptext:"DANTE vm executable"`
	Images             []ImagePublication `yaml:"images" helptext:"VM images and tagged OCI destinations"`
}
type PublishedRuntimeArtifact struct {
	Kind      string `json:"kind" yaml:"kind"`
	Name      string `json:"name" yaml:"name"`
	Reference string `json:"reference" yaml:"reference"`
	Digest    string `json:"digest" yaml:"digest"`
	Platform  string `json:"platform,omitempty" yaml:"platform,omitempty"`
}
type ImagePublishResult struct {
	Artifacts  []PublishedRuntimeArtifact `json:"artifacts,omitempty" yaml:"artifacts,omitempty"`
	References []string                   `yaml:"references"`
	Images     []PublishedVMImage         `yaml:"images" json:"images"`
	Complete   bool                       `yaml:"complete"`
}

// PublishedVMImage binds a local disk identity to its verified OCI manifest.
type PublishedVMImage struct {
	Image        string          `json:"image" yaml:"image"`
	Reference    string          `json:"reference" yaml:"reference"`
	Digest       string          `json:"digest" yaml:"digest"`
	VMHash       string          `json:"vm_hash" yaml:"vm_hash"`
	Architecture string          `json:"architecture" yaml:"architecture"`
	BuildInput   json.RawMessage `json:"build_input,omitempty" yaml:"build_input,omitempty"`
}
