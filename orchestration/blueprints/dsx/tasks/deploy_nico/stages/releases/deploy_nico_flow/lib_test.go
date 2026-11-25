// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_flow

import (
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	configure_nico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/config/configure_nico/types"
)

func TestDefaultChartPath(t *testing.T) {
	legacy := &stages.Results{}
	legacy.ConfigureNico = &configure_nico.Result{SourcePath: "/src/nico", Flow: "/src/nico/helm/charts/nico-flow/values.yaml"}
	for _, test := range []struct {
		name, configured, source string
		prior                    *stages.Results
		want                     string
	}{
		{name: "configured chart wins", configured: "/charts/flow", source: "/src/nico", prior: legacy, want: "/charts/flow"},
		{name: "follows the layout configure-nico found", source: "/src/nico", prior: legacy, want: "/src/nico/helm/charts/nico-flow"},
		{name: "same checkout with a trailing slash", source: "/src/nico/", prior: legacy, want: "/src/nico/helm/charts/nico-flow"},
		{name: "another source checkout uses its own chart", source: "/src/other", prior: legacy, want: "/src/other/helm/nico-flow"},
		{name: "current layout without configure-nico", source: "/src/nico", prior: &stages.Results{}, want: "/src/nico/helm/nico-flow"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := defaultChartPath(test.configured, test.source, test.prior); got != test.want {
				t.Fatalf("got %s, want %s", got, test.want)
			}
		})
	}
}
