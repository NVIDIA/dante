// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import "testing"

func TestRemoteVMBuildConfigDefaultsAndOptIn(t *testing.T) {
	for _, tc := range []struct {
		yaml           string
		local, support bool
	}{
		{"tasks: {build-nico-vm-images: {}, build-nico-vm-runtime: {}}", true, false},
		{"tasks: {build-nico-vm-images: {local: false, build_support_images: true}, build-nico-vm-runtime: {local: false}}", false, true},
	} {
		conf, err := LoadWorkflowConfigFromLiteral(tc.yaml)
		if err != nil {
			t.Fatal(err)
		}
		images, runtime := conf.Tasks.BuildNicoVmImages, conf.Tasks.BuildNicoVmRuntime
		if images.Local == nil || *images.Local != tc.local || runtime.Local == nil || *runtime.Local != tc.local || images.BuildSupportImages == nil || *images.BuildSupportImages != tc.support {
			t.Fatalf("incorrect build defaults/overrides: %+v %+v", images, runtime)
		}
	}
}
