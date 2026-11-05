// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// managedHostAssets contains source inputs only. Generated VM disks, Packer
// manifests, caches, and runtime state must never be added to this tree.
//
//go:embed all:assets/nico-local all:assets/nico-e2e
var managedHostAssets embed.FS

// AdminFabricScript returns the shared host-to-router setup used before ARM64 PXE boot.
func AdminFabricScript() ([]byte, error) {
	return managedHostAssets.ReadFile("assets/nico-local/configure-admin-fabric.sh")
}

func managedHostArchive() ([]byte, string, error) {
	var archive bytes.Buffer
	gzipWriter := gzip.NewWriter(&archive)
	tarWriter := tar.NewWriter(gzipWriter)
	err := fs.WalkDir(managedHostAssets, "assets", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if name == "assets" || entry.IsDir() {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("embedded NICo VM asset must not be a symlink: %s", name)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		assetName := strings.TrimPrefix(name, "assets/")
		assetName = path.Clean(assetName)
		if assetName == "." || strings.HasPrefix(assetName, "../") {
			return fmt.Errorf("invalid embedded NICo VM asset path: %s", name)
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = path.Join("examples", assetName)
		header.Mode = 0o644
		if strings.HasSuffix(assetName, ".sh") {
			header.Mode = 0o755
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			return err
		}
		content, err := managedHostAssets.ReadFile(name)
		if err != nil {
			return err
		}
		if _, err := tarWriter.Write(content); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		_ = tarWriter.Close()
		_ = gzipWriter.Close()
		return nil, "", err
	}
	for _, name := range []string{"configure-vm-cache.py", "helper-cache.sh", "materialize-disk.py"} {
		content, err := adapterAssets.ReadFile("assets/adapter/" + name)
		if err != nil {
			return nil, "", err
		}
		if err := tarWriter.WriteHeader(&tar.Header{Name: "dante/" + name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			return nil, "", err
		}
		if _, err := tarWriter.Write(content); err != nil {
			return nil, "", err
		}
	}
	if err := tarWriter.Close(); err != nil {
		return nil, "", err
	}
	if err := gzipWriter.Close(); err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(archive.Bytes())
	return archive.Bytes(), hex.EncodeToString(sum[:]), nil
}

// NICoLocalAssets returns the embedded nico-local tree, rooted at nico-local, read-only.
func NICoLocalAssets() (fs.FS, error) { return fs.Sub(managedHostAssets, "assets/nico-local") }
