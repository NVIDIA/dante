// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

// ImageSpec describes a source-built container and its optional published cache.
// The local registry remains the runtime destination, including on cache hits.
type ImageSpec struct {
	InputDerived bool   `json:"input_derived,omitempty" yaml:"input_derived,omitempty"`
	Key          string `json:"key" yaml:"key"`
	Name         string `json:"name" yaml:"name"`
	Path         string `json:"path" yaml:"path"`
	Tag          string `json:"tag" yaml:"tag"`
	Platform     string `json:"platform" yaml:"platform"`
	Reference    string `json:"reference" yaml:"reference"`
	LocalTag     string `json:"local_tag,omitempty" yaml:"local_tag,omitempty"`
}
