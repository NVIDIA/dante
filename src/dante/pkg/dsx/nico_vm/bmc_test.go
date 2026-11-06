// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os/exec"
	"strings"
	"testing"
)

func TestBMCSourceConfiguration(t *testing.T) {
	const revision = "d9c1c82f70a8c0829cb7fb1567676dba9d3dca4c"
	for _, tc := range []struct {
		name   string
		source BMCSourceConfig
		valid  bool
	}{
		{"default", BMCSourceConfig{}, true},
		{"commit", BMCSourceConfig{Revision: revision}, true},
		{"local", BMCSourceConfig{SourcePath: "/opt/bmc"}, true},
		{"local commit", BMCSourceConfig{SourcePath: "/opt/bmc", Revision: revision}, true},
		{"fork", BMCSourceConfig{Repository: "https://example.com/bmc.git", Revision: revision}, true},
		{"ambiguous sources", BMCSourceConfig{SourcePath: "/opt/bmc", Repository: "https://example.com/bmc.git", Revision: revision}, false},
		{"mutable ref", BMCSourceConfig{Revision: "main"}, false},
		{"short ref", BMCSourceConfig{Revision: revision[:12]}, false},
		{"unpinned fork", BMCSourceConfig{Repository: "https://example.com/bmc.git"}, false},
		{"relative source", BMCSourceConfig{SourcePath: "../bmc"}, false},
		{"option repository", BMCSourceConfig{Repository: "--upload-pack=bad", Revision: revision}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateBMCSource(tc.source); (err == nil) != tc.valid {
				t.Fatalf("validation error = %v; want valid %v", err, tc.valid)
			}
		})
	}
}

func TestSharedBMCBuilder(t *testing.T) {
	command := exec.Command("python3", "dpf_test_assets/bmc_builder_test.py", "assets/nico-local")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("shared BMC builder tests: %v\n%s", err, output)
	}
}

// Both deployed profiles must consume identical recipes and simulator patches.
func TestProfilesShareBMCAssets(t *testing.T) {
	read := func(payload []byte) map[string][]byte {
		compressed, err := gzip.NewReader(bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		defer compressed.Close()
		archive := tar.NewReader(compressed)
		assets := map[string][]byte{}
		for {
			header, err := archive.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(header.Name, "__pycache__") || strings.HasSuffix(header.Name, ".pyc") {
				t.Fatalf("generated cache in source archive: %s", header.Name)
			}
			if strings.HasPrefix(header.Name, "examples/nico-local/bmc/") || strings.HasPrefix(header.Name, "examples/nico-local/bmc-mock/") || header.Name == "examples/nico-local/build-bmc-mock.sh" {
				body, err := io.ReadAll(archive)
				if err != nil {
					t.Fatal(err)
				}
				assets[header.Name] = body
			}
		}
		return assets
	}
	normal, _, err := managedHostArchive()
	if err != nil {
		t.Fatal(err)
	}
	dpf, _, err := DPFArchive()
	if err != nil {
		t.Fatal(err)
	}
	a, b := read(normal), read(dpf)
	if len(a) == 0 || len(a) != len(b) {
		t.Fatalf("shared BMC asset counts: %d != %d", len(a), len(b))
	}
	for name, content := range a {
		if !bytes.Equal(content, b[name]) {
			t.Errorf("profiles disagree on shared BMC asset %s", name)
		}
	}
}
