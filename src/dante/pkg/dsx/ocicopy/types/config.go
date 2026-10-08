// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

import cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"

type Artifact struct {
	Source      string `yaml:"source" helptext:"Digest-pinned OCI source reference"`
	Destination string `yaml:"destination" helptext:"Tagged destination reference"`
}
type Config struct {
	Artifacts      []Artifact        `yaml:"artifacts" helptext:"Published containers, charts or other OCI artifacts to copy without building"`
	DestinationTLS *bool             `yaml:"destination_tls" default:"true" helptext:"Use HTTPS for the destination; false explicitly selects an HTTP lab registry"`
	ImageRegistry  cachetypes.Config `yaml:"image_registry" helptext:"Source registry authentication; inherits global.image_registry"`
}
type Result struct {
	References []string `yaml:"references"`
	Complete   bool     `yaml:"complete"`
}
