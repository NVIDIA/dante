// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package packer

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/vm/internal/subprocess"
)

// CacheIdentity fingerprints the tools that create and normalize image disks.
// Plugin versions and source checksums remain recipe inputs.
func (c *Live) CacheIdentity(ctx context.Context, arch string) (string, error) {
	switch arch {
	case "amd64":
		arch = "x86_64"
	case "arm64":
		arch = "aarch64"
	}
	if arch != "x86_64" && arch != "aarch64" {
		return "", fmt.Errorf("unsupported image cache architecture %q", arch)
	}
	var identity strings.Builder
	for _, executable := range []string{"packer", "qemu-img", "qemu-system-" + arch} {
		var output bytes.Buffer
		if err := c.commandRunner().Run(ctx, subprocess.Spec{
			Operation: "inspect image builder version", Executable: executable,
			Arguments: []string{"--version"}, Stdout: &output, Stderr: &output, CaptureOutput: true,
		}); err != nil {
			return "", fmt.Errorf("inspect %s for image cache: %w", executable, err)
		}
		version := strings.TrimSpace(output.String())
		if version == "" {
			return "", fmt.Errorf("%s returned an empty version", executable)
		}
		fmt.Fprintf(&identity, "%s\x00%s\n", executable, version)
	}
	return identity.String(), nil
}
