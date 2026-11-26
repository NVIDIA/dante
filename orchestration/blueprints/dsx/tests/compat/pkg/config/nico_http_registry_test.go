// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import "testing"

func TestVMHTTPRegistryRequiresExplicitOptIn(t *testing.T) {
	for _, insecure := range []bool{false, true} {
		literal := "tasks: {build-nico-vm-images: {}, build-nico-vm-runtime: {}}"
		if insecure {
			literal = "tasks: {build-nico-vm-images: {registry_insecure: true}, build-nico-vm-runtime: {registry_insecure: true}}"
		}
		conf, err := LoadWorkflowConfigFromLiteral(literal)
		if err != nil {
			t.Fatal(err)
		}
		images, runtime := conf.Tasks.BuildNicoVmImages.RegistryInsecure, conf.Tasks.BuildNicoVmRuntime.RegistryInsecure
		if images == nil || runtime == nil || *images != insecure || *runtime != insecure {
			t.Fatal("HTTP lookup opt-in/default was lost")
		}
	}
}
