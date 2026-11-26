// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"encoding/base64"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
	"os/exec"
	"strings"
	"testing"
)

func TestRuntimeHTTPRegistrySelectionPreservesArtifactCachePolicy(t *testing.T) {
	for _, insecure := range []bool{false, true} {
		disabled := false
		env, err := vmRuntimeBuildEnvironment(vmtypes.RuntimeBuildConfig{
			RegistryInsecure: &insecure, ArtifactCache: &disabled,
			ImageRegistry: cachetypes.Config{Repository: "spark:5000/nico", ArtifactTag: "bundle-1.0.3"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if env["DANTE_VM_ARTIFACT_REGISTRY"] != "" || env["DANTE_VM_ARTIFACT_TAG"] != "" || env["DANTE_VM_ARTIFACT_PUBLISH"] != "false" {
			t.Fatal("HTTP selection re-enabled the disabled VM artifact cache")
		}
		helper, err := base64.StdEncoding.DecodeString(env["DANTE_DPF_IMAGE_CACHE_HELPERS"])
		if err != nil {
			t.Fatal(err)
		}
		if !insecure {
			if strings.Contains(string(helper), "--insecure") {
				t.Fatal("default helper changed TLS policy")
			}
			continue
		}
		for _, tc := range []struct{ image, want string }{
			{"spark:5000/nico:v1", "manifest inspect --insecure spark:5000/nico:v1"},
			{"nvcr.io/team/nico:v1", "manifest inspect nvcr.io/team/nico:v1"},
		} {
			script := string(helper) + "\ndocker() { printf '%s\\n' \"$*\"; }; dante_registry_inspect_selected " + tc.image
			out, err := exec.Command("bash", "-c", script).CombinedOutput()
			if err != nil || strings.TrimSpace(string(out)) != tc.want {
				t.Fatalf("%s: %s %v", tc.image, out, err)
			}
		}
	}
}
