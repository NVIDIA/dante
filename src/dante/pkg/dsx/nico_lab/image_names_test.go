// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"reflect"
	"strings"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

func TestRequiredImagePlatformsMatchSourceTargets(t *testing.T) {
	for _, target := range []string{"images", "images-arm64", "images-all"} {
		req := BuildImagesRequest{Target: target, Architecture: "arm64", IncludeMachineATron: true, DPFEnabled: true}
		images, err := ImageInventory(req)
		if err != nil {
			t.Fatal(err)
		}
		for _, image := range images {
			want := []string{"linux/arm64"}
			if image.Key == "machine-validation-runner" {
				want = []string{"linux/amd64"}
			} else if image.Platform != "" {
				want = []string{image.Platform}
			} else if target == "images-all" {
				want = []string{"linux/amd64", "linux/arm64"}
			}
			if got := requiredImagePlatforms(req, image); !reflect.DeepEqual(got, want) {
				t.Fatalf("%s/%s requires %v, got %v", target, image.Key, want, got)
			}
			if image.Key == "machine-a-tron" && image.Platform != "linux/arm64" {
				t.Fatalf("native machine-a-tron was treated as multiarch: %+v", image)
			}
		}
	}
}

func TestImageInventoryUsesSourceRepositoryNames(t *testing.T) {
	for _, dpf := range []bool{false, true} {
		req := BuildImagesRequest{Target: "images-all", DPFEnabled: dpf, SourceRevision: strings.Repeat("a", 40), IncludeMachineATron: true, Architecture: "arm64", Registry: "localhost:5000/build", Tag: "source", ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
		inventory, err := ImageInventory(req)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]string{
			"nico": "nico", "nico-rest-api": "nico-rest-api", "nico-mcp": "nico-mcp", "machine-a-tron": "machine-a-tron",
			"machine-validation": "machine-validation", "machine-validation-runner": "machine-validation-runner",
			"boot-artifacts-x86_64": "boot-artifacts-x86_64", "nico-pxe-builder": "carbide-pxe-builder",
			"nico-buildcontainer-amd64": "nico-buildcontainer", "nico-buildcontainer-arm64": "nico-buildcontainer",
			"nico-runtime-container-amd64": "nico-runtime-container", "nico-runtime-container-arm64": "nico-runtime-container",
		}
		if dpf {
			for _, name := range []string{"forge-dpu-agent", "forge-dhcp-server", "carbide-fmds", "otelcol-contrib", "transceiver-exporter"} {
				want["nico-dpf-"+name] = name
			}
			want["nico-dpf-arm64-builder"] = "build-artifacts-container-cross-aarch64"
			want["nico-dpf-build-artifacts"] = "build-artifacts"
		} else {
			want["nico-bfb-arm64-builder"] = "build-artifacts-container-cross-aarch64"
			want["nico-bfb-builder"] = "bfb-builder"
		}
		seen := map[string]bool{}
		for _, spec := range inventory {
			if seen[spec.Reference] {
				t.Fatalf("two source-built images resolve to %s", spec.Reference)
			}
			seen[spec.Reference] = true
			if name, ok := want[spec.Key]; ok {
				if spec.Path != name || spec.Reference != "nvcr.io/org/team/"+name+":"+spec.Tag {
					t.Fatalf("source name lost for %s: %+v", spec.Key, spec)
				}
				delete(want, spec.Key)
			}
		}
		if len(want) != 0 {
			t.Fatalf("required source recipes absent: %v", want)
		}
	}
}

func TestBaseImageNameMergePreservesExplicitOverrides(t *testing.T) {
	req := BuildImagesRequest{Target: "images-all", Tag: "source", ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team", Tag: "common", Images: map[string]cachetypes.Reference{
		"nico-buildcontainer-arm64": {Path: "custom-builder", Tag: "operator-tag"},
	}}}
	inventory, err := ImageInventory(req)
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range inventory {
		if spec.Key == "nico-buildcontainer-arm64" && spec.Reference != "nvcr.io/org/team/custom-builder:operator-tag" {
			t.Fatalf("explicit image override changed: %+v", spec)
		}
		if spec.Key == "nico-buildcontainer-amd64" && spec.Reference != "nvcr.io/org/team/nico-buildcontainer:common-amd64" {
			t.Fatalf("common tag lost source architecture: %+v", spec)
		}
	}
}
