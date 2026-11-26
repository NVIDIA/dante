// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_nico_simulator_images

import (
	"strings"
	"testing"

	"github.com/creasty/defaults"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_simulator_images/types"
	"gotest.tools/v3/assert"
)

func TestDryRunPreservesOptionalFleetNetworkImage(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })

	for _, buildNetwork := range []bool{false, true} {
		config := types.Config{
			BuildFleetNetwork: &buildNetwork,
			SourceRoot:        "/srv/nico-simulators", StratumRepository: "https://example.invalid/stratum.git",
			StratumRevision: strings.Repeat("a", 40), RMSRevision: strings.Repeat("b", 40),
			Registry: "registry.example.invalid/simulators",
		}
		assert.NilError(t, defaults.Set(&config))
		prior := &stages.Results{}
		result, err := Run(tasks.WorkflowConfig{}, config, prior)
		assert.NilError(t, err)
		assert.Assert(t, result != nil && result.Planned)
		assert.Equal(t, prior.BuildNicoSimulatorImages, result)
		// Dry-run cannot inspect the build host; real execution resolves arm64 or amd64.
		assert.Equal(t, result.StratumImage, "registry.example.invalid/simulators/stratumsim-remote:aaaaaaaaaaaa")
		assert.Equal(t, result.RMSImage, "registry.example.invalid/simulators/rms-api:bbbbbbbbbbbb")
		expectedNetwork := ""
		if buildNetwork {
			expectedNetwork = "registry.example.invalid/simulators/nico-fleet-network:py312-v1"
		}
		assert.Equal(t, result.NetworkImage, expectedNetwork)
	}
}
