// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_rms

import (
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	buildtypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_simulator_images/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/deploy_rms/types"
	"testing"
)

func TestStageImageSelectionPreservesExplicitInputs(t *testing.T) {
	prior := &stages.Results{}
	prior.BuildNicoSimulatorImages = &buildtypes.Result{RMSImage: "registry.example.invalid/rms:from-build"}
	for _, mode := range []string{"built", "image", "source"} {
		t.Run(mode, func(t *testing.T) {
			c := types.Config{}
			if mode == "image" {
				c.ImageRepository, c.ImageTag = "registry.example.invalid/custom", "v1.2.3"
			}
			if mode == "source" {
				c.SourcePath, c.Revision = "/srv/rms/source", "v1.2.3"
			}
			req := request(tasks.WorkflowConfig{}, c, prior)
			switch mode {
			case "built":
				if req.ImageRepository != "registry.example.invalid/rms" || req.ImageTag != "from-build" {
					t.Fatal("earlier stage image was lost")
				}
			case "image":
				if req.ImageRepository != c.ImageRepository || req.ImageTag != c.ImageTag {
					t.Fatal("explicit image overridden")
				}
			case "source":
				if req.ImageRepository != "" || req.ImageTag != "" || req.SourcePath != c.SourcePath {
					t.Fatal("explicit source overridden")
				}
			}
		})
	}
}
