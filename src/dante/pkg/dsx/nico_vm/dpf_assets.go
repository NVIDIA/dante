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
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_dpf"
)

// Example assets and host configuration scripts are maintained separately.
// DPFArchive combines them for staging on the VM host.
//
//go:embed all:assets/reference
var referenceAssets embed.FS

//go:embed assets/reference/examples/nico-local-dpf/src/flint/main.go.txt
var dpfFlintSource string

// DPFFlintSource returns the vendored firmware query adapter used by native DPUs.
func DPFFlintSource() string { return dpfFlintSource }

// profileAssets composes a manifest from shared VM sources and the DPF profile.
type profileAssets struct{ shared, dpf fs.FS }

func (a profileAssets) Open(name string) (fs.File, error) {
	if strings.HasPrefix(name, "_dpf/") {
		return a.dpf.Open(strings.TrimPrefix(name, "_dpf/"))
	}
	return a.shared.Open(name)
}

type snapshotEntry struct {
	Path    string `json:"path"`
	Storage string `json:"storage"`
	SHA256  string `json:"sha256"`
}

type snapshotManifest struct {
	Source         string          `json:"source"`
	SnapshotSHA256 string          `json:"snapshot_sha256"`
	Files          []snapshotEntry `json:"files"`
}

func referenceArchive() ([]byte, string, error) {
	root, err := fs.Sub(referenceAssets, "assets/reference")
	if err != nil {
		return nil, "", err
	}
	profile, err := nico_dpf.Assets()
	if err != nil {
		return nil, "", err
	}
	return archiveReference(profileAssets{shared: root, dpf: profile})
}

func archiveReference(root fs.FS) (payload []byte, digest string, resultErr error) {
	manifestBytes, err := fs.ReadFile(root, "manifest.json")
	if err != nil {
		return nil, "", fmt.Errorf("read NICo DPF snapshot manifest: %w", err)
	}
	var manifest snapshotManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return nil, "", fmt.Errorf("decode NICo DPF snapshot manifest: %w", err)
	}
	if len(manifest.Files) == 0 {
		return nil, "", fmt.Errorf("NICo DPF snapshot contains no source inputs")
	}
	var buffer bytes.Buffer
	compressed := gzip.NewWriter(&buffer)
	archive := tar.NewWriter(compressed)
	defer func() {
		resultErr = errors.Join(resultErr, archive.Close(), compressed.Close())
		if resultErr == nil {
			payload = buffer.Bytes()
			sum := sha256.Sum256(payload)
			digest = hex.EncodeToString(sum[:])
		}
	}()
	seen := map[string]bool{}
	for _, entry := range manifest.Files {
		if !fs.ValidPath(entry.Path) || !fs.ValidPath(entry.Storage) || seen[entry.Path] {
			return nil, "", fmt.Errorf("invalid or duplicate NICo DPF snapshot path: %q", entry.Path)
		}
		seen[entry.Path] = true
		content, err := fs.ReadFile(root, entry.Storage)
		if err != nil {
			return nil, "", fmt.Errorf("read NICo DPF snapshot input %s: %w", entry.Path, err)
		}
		sum := sha256.Sum256(content)
		if hex.EncodeToString(sum[:]) != entry.SHA256 {
			return nil, "", fmt.Errorf("NICo DPF snapshot input checksum mismatch: %s", entry.Path)
		}
		mode := int64(0o644)
		if bytes.HasPrefix(content, []byte("#!")) || strings.HasSuffix(entry.Path, ".sh") || strings.HasSuffix(entry.Path, ".py") || path.Base(entry.Path) == "build" {
			mode = 0o755
		}
		if err := archive.WriteHeader(&tar.Header{Name: entry.Path, Mode: mode, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			return nil, "", err
		}
		if _, err := archive.Write(content); err != nil {
			return nil, "", err
		}
	}
	if err := archive.WriteHeader(&tar.Header{Name: "dante-source-manifest.json", Mode: 0o644, Size: int64(len(manifestBytes)), Typeflag: tar.TypeReg}); err != nil {
		return nil, "", err
	}
	if _, err := archive.Write(manifestBytes); err != nil {
		return nil, "", err
	}
	return nil, "", nil
}
