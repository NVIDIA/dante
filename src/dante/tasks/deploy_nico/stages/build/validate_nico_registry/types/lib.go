// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_registry

type Config struct {
	Skip     *bool    `yaml:"skip" default:"false" helptext:"If true, skip NICo registry validation"`
	Endpoint string   `yaml:"endpoint" helptext:"Reachable registry host and port without a URL scheme"`
	Scheme   string   `yaml:"scheme" default:"https" helptext:"Registry URL scheme: https or http"`
	Images   []string `yaml:"images" helptext:"Image repositories whose manifests must exist; an empty list only probes /v2/"`
	Tag      string   `yaml:"tag" helptext:"Immutable image tag to verify"`
}

type Result struct {
	Endpoint       string   `yaml:"endpoint"`
	Reachable      bool     `yaml:"reachable"`
	VerifiedImages []string `yaml:"verified_images"`
}
