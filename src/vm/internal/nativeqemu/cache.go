// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nativeqemu

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/nvidia/dante/src/vm/internal/clients/qemu/native"
	"github.com/nvidia/dante/src/vm/internal/invocation"
	"github.com/nvidia/dante/src/vm/internal/subprocess"
)

// QEMU embeds its installation prefix and links system libraries. Include both
// the prefix and the builder/runtime dependency versions before sharing a build.
func cacheKey(ctx context.Context, root string) (string, error) {
	if runtime.GOOS != "linux" {
		return "", fmt.Errorf("native QEMU artifact caching requires Linux")
	}
	release, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "", err
	}
	// Configure auto-detects optional system libraries. Include the complete
	// package inventory, including versioned compiler packages, rather than
	// assuming a short dependency list describes the generated runtime ABI.
	versions, err := subprocess.Output(ctx, subprocess.Spec{Operation: "inspect native QEMU dependencies", Executable: "dpkg-query", Arguments: []string{"-W", "-f=${binary:Package}=${Version}=${Architecture}\\n"}, Environment: []string{"LC_ALL=C"}, CaptureOutput: true})
	if err != nil {
		return "", fmt.Errorf("inspect native QEMU build dependencies: %w", err)
	}
	if len(versions) == 0 {
		return "", fmt.Errorf("native QEMU dependency inventory is empty")
	}
	env, scoped := invocation.Environ(ctx)
	if !scoped {
		env = os.Environ()
	}
	inputs := map[string]string{}
	for _, key := range []string{"PATH", "CC", "CXX", "CFLAGS", "CXXFLAGS", "CPPFLAGS", "LDFLAGS", "CPATH", "LIBRARY_PATH", "LD_LIBRARY_PATH", "PKG_CONFIG_PATH", "PKG_CONFIG_LIBDIR"} {
		for _, variable := range env {
			if value, ok := strings.CutPrefix(variable, key+"="); ok {
				inputs[key] = value
			}
		}
	}
	return inputDigest(root, native.BuildID(), release, versions, inputs)
}

func inputDigest(root, recipe string, release, versions []byte, inputs map[string]string) (string, error) {
	data, err := json.Marshal(struct {
		Schema, Host, Root, Recipe, Release, Packages string
		Environment                                   map[string]string
	}{"vm.native-qemu/build/v2", runtime.GOOS + "/" + runtime.GOARCH, root, recipe, string(release), string(versions), inputs})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}
