// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"testing/fstest"
)

func TestReferenceArchive(t *testing.T) {
	payload, digest, err := referenceArchive()
	if err != nil {
		t.Fatal(err)
	}
	again, repeatedDigest, err := referenceArchive()
	if err != nil {
		t.Fatal(err)
	}
	if digest != repeatedDigest || !bytes.Equal(payload, again) {
		t.Fatal("reference archive is not deterministic")
	}
	compressed, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer compressed.Close()
	archive := tar.NewReader(compressed)
	required := map[string]bool{"go.mod": false, "examples/nico-local-dpf/vm.yaml": false, "examples/nico-local-dpf/prepare.sh": false, "examples/nico-local-dpf/src/bmc-proxy/main.go": false, "library/nico/lab/attach-nico.sh": false, "dante-source-manifest.json": false}
	for _, name := range []string{"devices/power_reset_controller/main.go", "devices/power_reset_controller/go.mod", "devices/mlx5/guest/dma-driver/Makefile", "library/dpu/build/install-mlx5-driver.sh", "library/dpu/mlx5-backend-network"} {
		required[name] = false
	}
	for {
		header, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == "LICENSE" {
			t.Fatal("reference archive contains a redundant root license")
		}
		if strings.HasSuffix(header.Name, ".go.txt") || strings.Contains(header.Name, "/output/") || strings.HasSuffix(header.Name, "/packer-manifest.json") {
			t.Fatalf("incorrect snapshot output: %s", header.Name)
		}
		if _, found := required[header.Name]; found {
			required[header.Name] = true
		}
		if strings.HasSuffix(header.Name, ".sh") && header.Mode&0o111 == 0 {
			t.Fatalf("script not executable: %s", header.Name)
		}
		if header.Name == "library/dpu/mlx5-backend-network" && header.Mode&0o111 == 0 {
			t.Fatal("extensionless packet backend helper is not executable")
		}
	}
	for name, found := range required {
		if !found {
			t.Errorf("missing snapshot dependency: %s", name)
		}
	}
}

func TestArchiveRejectsInvalidInputs(t *testing.T) {
	content := []byte("source input\n")
	sum := sha256.Sum256(content)
	valid := snapshotEntry{Path: "input.go", Storage: "input.go.txt", SHA256: hex.EncodeToString(sum[:])}
	for _, test := range []struct {
		name    string
		entries []snapshotEntry
		want    string
	}{
		{"checksum", []snapshotEntry{{Path: valid.Path, Storage: valid.Storage, SHA256: "invalid"}}, "checksum mismatch"},
		{"traversal", []snapshotEntry{{Path: "../input", Storage: valid.Storage, SHA256: valid.SHA256}}, "invalid or duplicate"},
		{"duplicate", []snapshotEntry{valid, valid}, "invalid or duplicate"},
		{"missing", []snapshotEntry{{Path: valid.Path, Storage: "missing", SHA256: valid.SHA256}}, "read NICo DPF"},
	} {
		t.Run(test.name, func(t *testing.T) {
			manifest, err := json.Marshal(snapshotManifest{Files: test.entries})
			if err != nil {
				t.Fatal(err)
			}
			root := fstest.MapFS{"manifest.json": &fstest.MapFile{Data: manifest}, valid.Storage: &fstest.MapFile{Data: content}}
			payload, digest, err := archiveReference(root)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("unexpected result: %v", err)
			}
			if payload != nil || digest != "" {
				t.Fatal("invalid reference returned an archive")
			}
		})
	}
}
