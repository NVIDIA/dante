// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

func cniIdentityFixture() (fstest.MapFS, fstest.MapFS) {
	source := fstest.MapFS{}
	for _, name := range []string{"examples/nico-local-dpf/src/ovs-cni/native_linux.go.txt", "examples/nico-local-dpf/cni-image/Containerfile", "examples/nico-local-dpf/cni-image/build-linked.sh", "examples/nico-local-dpf/cni-image/assets.tsv", "internal/diagnostic/error.go.txt", "go.mod.txt", "go.sum.txt"} {
		source[name] = &fstest.MapFile{Data: []byte(name)}
	}
	adapter := fstest.MapFS{}
	for _, name := range []string{"assets/adapter/configure.py", "assets/adapter/configure-helpers.py"} {
		adapter[name] = &fstest.MapFile{Data: []byte(name)}
	}
	return source, adapter
}

func TestDPFCNICacheIdentityTracksBuildInputs(t *testing.T) {
	source, adapter := cniIdentityFixture()
	original, err := dpfCNIInputDigest(source, adapter)
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []fstest.MapFS{source, adapter} {
		for name, file := range fixture {
			t.Run(name, func(t *testing.T) {
				before := file.Data
				file.Data = append(append([]byte{}, before...), []byte("changed")...)
				changed, err := dpfCNIInputDigest(source, adapter)
				file.Data = before
				if err != nil {
					t.Fatal(err)
				}
				if changed == original {
					t.Fatalf("changed build input retained stale cache identity: %s", name)
				}
			})
		}
	}
	source["mutable/runtime/output"] = &fstest.MapFile{Data: []byte("unrelated")}
	unchanged, err := dpfCNIInputDigest(source, adapter)
	if err != nil || unchanged != original {
		t.Fatalf("runtime output changed build identity: %s, %v", unchanged, err)
	}
	delete(source, "internal/diagnostic/error.go.txt")
	if _, err := dpfCNIInputDigest(source, adapter); err == nil {
		t.Fatal("missing dependency accepted")
	}
}

func TestDPFCNICacheReferenceCannotSelectLegacyTag(t *testing.T) {
	root, err := fs.Sub(referenceAssets, "assets/reference")
	if err != nil {
		t.Fatal(err)
	}
	digest, err := dpfCNIInputDigest(root, adapterAssets)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		config cachetypes.Config
		prefix string
	}{
		{"default", cachetypes.Config{Repository: "nvcr.io/org/team"}, "nvcr.io/org/team/nico-local-ovs-cni:0.0.1"},
		{"common", cachetypes.Config{Repository: "nvcr.io/org/team", Tag: "selected"}, "nvcr.io/org/team/nico-local-ovs-cni:selected"},
		{"image", cachetypes.Config{Repository: "nvcr.io/org/team", Images: map[string]cachetypes.Reference{"nico-dpf-ovs-cni": {Repository: "localhost:5000/cache", Path: "cni", Tag: "exact"}}}, "localhost:5000/cache/cni:exact"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			specs, err := DPFSupportImageInventory(DPFBuildSupportImagesRequest{ImageRegistry: tc.config})
			if err != nil {
				t.Fatal(err)
			}
			want := tc.prefix + "-inputs" + digest
			if specs[1].Reference != want || specs[1].InputDerived {
				t.Fatalf("CNI recipe did not qualify selected reference: %+v", specs[1])
			}
			env, err := DPFImageCacheEnvironment(tc.config, "")
			if err != nil || env["DANTE_DPF_CNI_CACHE_IMAGE"] != want {
				t.Fatalf("runtime differs from inventory: %s, %v", env["DANTE_DPF_CNI_CACHE_IMAGE"], err)
			}
		})
	}
	ref := dpfCNIReference("localhost:5000/cache/cni:"+strings.Repeat("a", 128), digest)
	if len(ref[strings.LastIndexByte(ref, ':')+1:]) != 128 || !strings.HasSuffix(ref, digest) {
		t.Fatalf("identity lost while bounding long tag: %s", ref)
	}
}
