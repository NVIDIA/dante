// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package deploy_nico_site_agent

import (
	"strings"
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"

	shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_site_agent/types"
)

func TestSeparateSiteRejectsSingleSiteBootstrapBeforeConnecting(t *testing.T) {
	task := stage{conf: types.Config{Config: shared.Config{Namespace: "another-site"}}}
	err := task.run(&stages.Results{})
	if err == nil || !strings.Contains(err.Error(), "prepare_dependencies: false") {
		t.Fatalf("expected isolated bootstrap validation, got %v", err)
	}
}
