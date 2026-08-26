// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_vms

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	buildtypes "github.com/nvidia/dante/src/dante/tasks/dsx/build_nico_images/types"
	registrytypes "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_registry/types"
)

func TestResolvePXEArtifactBaseImage(t *testing.T) {
	t.Run("explicit configuration wins", func(t *testing.T) {
		got, err := resolvePXEArtifactBaseImage("registry.example/nico/core:pinned", tasks.WorkflowResults{
			BuildNicoImages: &buildtypes.Result{Registry: "ignored", Tag: "ignored", Images: []string{"nvmetal-carbide"}},
		})
		if err != nil || got != "registry.example/nico/core:pinned" {
			t.Fatalf("got %q, %v", got, err)
		}
	})

	t.Run("uses current core alias build result", func(t *testing.T) {
		got, err := resolvePXEArtifactBaseImage("", tasks.WorkflowResults{
			BuildNicoImages: &buildtypes.Result{
				Registry: "localhost:5000/nico/", Tag: "immutable", Images: []string{"nico", "nvmetal-carbide"},
			},
		})
		if err != nil || got != "localhost:5000/nico/nvmetal-carbide:immutable" {
			t.Fatalf("got %q, %v", got, err)
		}
	})

	t.Run("uses loopback for the registry deployed on the build host", func(t *testing.T) {
		got, err := resolvePXEArtifactBaseImage("", tasks.WorkflowResults{
			DeployNicoRegistry: &registrytypes.Result{Endpoint: "nico-workspace-2:5000"},
			BuildNicoImages: &buildtypes.Result{
				Registry: "nico-workspace-2:5000/nico", Tag: "immutable", Images: []string{"nvmetal-carbide"},
			},
		})
		if err != nil || got != "127.0.0.1:5000/nico/nvmetal-carbide:immutable" {
			t.Fatalf("got %q, %v", got, err)
		}
	})

	t.Run("preserves an external registry", func(t *testing.T) {
		got, err := resolvePXEArtifactBaseImage("", tasks.WorkflowResults{
			DeployNicoRegistry: &registrytypes.Result{Endpoint: "nico-workspace-2:5000"},
			BuildNicoImages: &buildtypes.Result{
				Registry: "registry.example/nico", Tag: "immutable", Images: []string{"nvmetal-carbide"},
			},
		})
		if err != nil || got != "registry.example/nico/nvmetal-carbide:immutable" {
			t.Fatalf("got %q, %v", got, err)
		}
	})

	t.Run("fails without a published core alias", func(t *testing.T) {
		if _, err := resolvePXEArtifactBaseImage("", tasks.WorkflowResults{
			BuildNicoImages: &buildtypes.Result{Registry: "localhost:5000/nico", Tag: "immutable", Images: []string{"nico"}},
		}); err == nil {
			t.Fatal("expected missing artifact base image error")
		}
	})
}
