// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

type ImagePublication struct {
	Image       string `yaml:"image" helptext:"Local VM image name or hash"`
	Destination string `yaml:"destination" helptext:"Explicit OCI registry repository and tag"`
}
type ImagePublishConfig struct {
	StateDirectory string             `yaml:"state_directory" path:"true" helptext:"VM state containing the built images"`
	VMBinaryPath   string             `yaml:"vm_binary_path" path:"true" helptext:"DANTE vm executable"`
	Images         []ImagePublication `yaml:"images" helptext:"VM images and tagged OCI destinations"`
}
type ImagePublishResult struct {
	References []string `yaml:"references"`
	Complete   bool     `yaml:"complete"`
}
