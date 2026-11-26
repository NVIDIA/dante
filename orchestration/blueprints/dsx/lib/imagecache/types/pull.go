// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

type PullImage struct {
	Name        string `yaml:"name" helptext:"Unique image identifier and extraction directory name"`
	Source      string `yaml:"source" helptext:"Published container reference, preferably pinned by digest"`
	Destination string `yaml:"destination" helptext:"Optional local staging registry reference"`
	Platform    string `yaml:"platform" default:"linux/arm64" helptext:"Required container OS/architecture"`
	ExtractPath string `yaml:"extract_path" helptext:"Optional absolute directory inside the container to extract without running it"`
}
type PullConfig struct {
	WorkingDirectory string      `yaml:"working_directory" path:"true" helptext:"Dedicated local directory for extracted container inputs"`
	ImageRegistry    Config      `yaml:"image_registry" helptext:"Source registry authentication; inherits global image_registry"`
	DestinationTLS   *bool       `yaml:"destination_tls" default:"true" helptext:"Verify staging registry TLS; set false only for a local HTTP registry"`
	Images           []PullImage `yaml:"images" helptext:"Explicit published container inputs; missing images fail without build fallback"`
}
type PullResult struct {
	References []string          `yaml:"references"`
	Extracted  map[string]string `yaml:"extracted"`
	Complete   bool              `yaml:"complete"`
}
