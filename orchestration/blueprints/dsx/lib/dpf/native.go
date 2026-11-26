// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dpf

import (
	_ "embed"
	"strings"
)

// NativeCompilerOverlay retains the ARM cross toolchain while adding native
// dependencies for AMD64 service binaries. Guest firmware still uses ARM.
const NativeCompilerOverlay = `RUN apt-get update && apt-get install -y --no-install-recommends \
    g++ libudev-dev:amd64 libssl-dev:amd64 libtss2-dev:amd64 pkg-config && \
    rm -rf /var/lib/apt/lists/*`

//go:embed assets/native-recipes.py
var NativeRecipeAdapter string

// NativeServicesDockerfile uses matching native libraries and the unmodified,
// checksum-pinned AMD64 MFT package from the same release as the ARM package.
func NativeServicesDockerfile() string {
	return strings.NewReplacer(
		"aarch64-linux-gnu", "x86_64-linux-gnu",
		"target-arm64-local/aarch64-unknown-linux-gnu", "target-amd64-local/x86_64-unknown-linux-gnu",
		"arm64-sbsa/mft_4.34.1-25_arm64.deb", "x86_64/mft_4.34.1-25_amd64.deb",
		"5a42f6e47957c2c80b4c08b0087da2aa088d958d1a72eda1fb29275d979f8afe", "a46ba562edc274fc3f6a6d817bc43edec89d93cbf9a6cb5a6a870fa5a0655627",
	).Replace(ServicesDockerfile)
}

// NativeServicesRecipe includes all local adaptations in the cache identity.
func NativeServicesRecipe() string {
	return NativeServicesDockerfile() + NativeCompilerOverlay + NativeRecipeAdapter
}
