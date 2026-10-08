// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

// BundleConfig selects one complete, architecture-specific VM artifact set.
type BundleConfig struct {
	Reference string `yaml:"reference" helptext:"OCI VM bundle reference with an explicit tag or sha256 digest; empty retains the prepared local workspace"`
	PlainHTTP *bool  `yaml:"plain_http" default:"false" helptext:"Use plain HTTP for the selected bundle registry; only for an explicitly trusted local registry"`
}
