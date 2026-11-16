// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

func TestNativeCNIPolicySurvivesConsumerConfiguration(t *testing.T) {
	withoutCache, err := DPFImageCacheEnvironment(cachetypes.Config{DPFCNISource: "public-v26.4.0"}, "")
	if err != nil || withoutCache["DANTE_DPF_CNI_SOURCE"] != "public-v26.4.0" {
		t.Fatal("explicit provenance must also govern uncached builds")
	}
	global := cachetypes.Config{Repository: "nvcr.io/org/team", DPFCNISource: "public-v26.4.0"}
	config := (cachetypes.Config{}).WithDefaults(global)
	native, err := DPFSupportImageInventory(DPFBuildSupportImagesRequest{SinglePlatform: true, Architecture: "arm64", ImageRegistry: global})
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := DPFImageCacheEnvironment(config, "")
	if err != nil {
		t.Fatal(err)
	}
	if runtime["DANTE_DPF_CNI_CACHE_IMAGE"] != native[1].Reference {
		t.Fatal("consumer recomputed legacy CNI identity")
	}
	if runtime["DANTE_DPF_CNI_SOURCE"] != "public-v26.4.0" {
		t.Fatal("consumer fallback lost native source provenance")
	}
	if runtime["DANTE_DPF_CNI_ARCH"] != "" {
		t.Fatal("consumer must preserve default ARM DPU target regardless of host")
	}
	explicit := (cachetypes.Config{DPFCNISource: "vendor"}).WithDefaults(global)
	value, err := explicit.NativeDPFCNI()
	if err != nil || value {
		t.Fatal("explicit vendor policy did not override inherited source")
	}
	_, err = (cachetypes.Config{DPFCNISource: "unknown"}).NativeDPFCNI()
	if err == nil {
		t.Fatal("unknown source policy accepted")
	}
}
