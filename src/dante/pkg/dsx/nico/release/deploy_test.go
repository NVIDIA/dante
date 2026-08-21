// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package release

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	release_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release/types"
)

func TestBuildImageDefaults(t *testing.T) {
	values := BuildImageDefaults("nvcr.io/example/nico", "sha")
	if got := values["global.image.repository"]; got != "nvcr.io/example/nico" {
		t.Fatalf("repository = %v", got)
	}
	if got := values["global.image.tag"]; got != "sha" {
		t.Fatalf("tag = %v", got)
	}
}

func TestCoreImageRepositoryUsesPublishedAlias(t *testing.T) {
	registry := "spark-devtech1:5000/nico"
	aliasValues := BuildImageDefaults(CoreImageRepository(registry, []string{"nico", "nvmetal-carbide"}), "sha")
	if got := aliasValues["global.image.repository"]; got != registry+"/nvmetal-carbide" {
		t.Fatalf("repository with alias = %q", got)
	}
	nativeValues := BuildImageDefaults(CoreImageRepository(registry, []string{"nico"}), "sha")
	if got := nativeValues["global.image.repository"]; got != registry+"/nico" {
		t.Fatalf("repository without alias = %q", got)
	}
}

func TestDeployWithKeepsBuildDefaultsSeparateFromExplicitValues(t *testing.T) {
	var request nico.ChartRequest
	_, err := DeployWith(nico.Client{}, release_types.Config{
		ValuesPath: "/site/values.yaml",
		Values:     map[string]any{"global.image.tag": "inline-tag"},
	}, "/srv/nico", "", Defaults{
		Phase: "test", RelativeChart: "helm", Release: "nico", Namespace: "nico-system",
		Values: BuildImageDefaults("spark:5000/nico/nvmetal-carbide", "build-tag"),
	}, func(got nico.ChartRequest) (nico.PhaseResult, error) {
		request = got
		return nico.PhaseResult{Release: got.Name, Namespace: got.Namespace}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if request.ValuesPath != "/site/values.yaml" {
		t.Fatalf("values path = %q", request.ValuesPath)
	}
	if got := request.DefaultValues["global.image.tag"]; got != "build-tag" {
		t.Fatalf("default tag = %v", got)
	}
	if got := request.Values["global.image.tag"]; got != "inline-tag" {
		t.Fatalf("inline tag = %v", got)
	}
}
