// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"strings"
)

// The stock CNI identity includes its pinned vendor image and export recipe.
// Keep unrelated VM outputs and mutable runtime state out of this identity.
func dpfCNIInputDigest(source, adapter fs.FS) (string, error) {
	h := sha256.New()
	_, _ = fmt.Fprint(h, "dante-stock-ovs-cni-v1\x00linux/arm64\x00")
	add := func(root fs.FS, name string) error {
		content, err := fs.ReadFile(root, name)
		if err != nil {
			return fmt.Errorf("read DPF CNI build input %s: %w", name, err)
		}
		_, _ = fmt.Fprintf(h, "%d:%s%d:", len(name), name, len(content))
		_, _ = h.Write(content)
		return nil
	}
	for _, directory := range []string{"examples/nico-local-dpf/cni-image"} {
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
	if err := add(adapter, "assets/adapter/image-cache.sh"); err != nil {
		return "", err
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

// Both native leaves use the same pinned public source and recipe identity.
// Platform is enforced by publication; runtime guest extraction still chooses ARM.
func dpfNativeCNIInputDigest(adapter fs.FS) (string, error) {
	h := sha256.New()
	_, _ = fmt.Fprint(h, "dante-native-ovs-cni-v1\x00")
	for _, name := range []string{"assets/adapter/build-native-cni.sh", "assets/adapter/image-cache.sh"} {
		content, err := fs.ReadFile(adapter, name)
		if err != nil {
			return "", fmt.Errorf("read native CNI input %s: %w", name, err)
		}
		_, _ = fmt.Fprintf(h, "%d:%s%d:", len(name), name, len(content))
		_, _ = h.Write(content)
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
