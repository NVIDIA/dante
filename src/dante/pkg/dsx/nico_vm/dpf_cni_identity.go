// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"strings"
)

// The linked CNI compiles the pinned upstream archive, example adapter and
// diagnostic package. Its build recipe also fixes the toolchain and ARM64 base.
// Keep unrelated VM outputs and mutable runtime state out of this identity.
func dpfCNIInputDigest(source, adapter fs.FS) (string, error) {
	h := sha256.New()
	_, _ = fmt.Fprint(h, "dante-linked-ovs-cni-v1\x00linux/arm64\x00")
	add := func(root fs.FS, name string) error {
		content, err := fs.ReadFile(root, name)
		if err != nil {
			return fmt.Errorf("read DPF CNI build input %s: %w", name, err)
		}
		_, _ = fmt.Fprintf(h, "%d:%s%d:", len(name), name, len(content))
		_, _ = h.Write(content)
		return nil
	}
	for _, directory := range []string{"examples/nico-local-dpf/src/ovs-cni", "examples/nico-local-dpf/cni-image", "internal/diagnostic"} {
		files := 0
		err := fs.WalkDir(source, directory, func(name string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("DPF CNI build input is not a regular file: %s", name)
			}
			files++
			return add(source, name)
		})
		if err != nil {
			return "", fmt.Errorf("hash DPF CNI build inputs: %w", err)
		}
		if files == 0 {
			return "", fmt.Errorf("DPF CNI build input directory is empty: %s", directory)
		}
	}
	for _, name := range []string{"go.mod.txt", "go.sum.txt"} {
		if err := add(source, name); err != nil {
			return "", err
		}
	}
	// These transformations produce the copied build workspace from the snapshot.
	for _, name := range []string{"assets/adapter/configure.py", "assets/adapter/configure-helpers.py"} {
		if err := add(adapter, name); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func dpfCNIReference(reference, digest string) string {
	separator := strings.LastIndexByte(reference, ':')
	tag := reference[separator+1:]
	// Resolve has already validated the reference; retain the complete identity
	// even for a caller-selected 128-character tag.
	if len(tag) > 57 {
		tag = tag[:57]
	}
	return reference[:separator+1] + tag + "-inputs" + digest
}
