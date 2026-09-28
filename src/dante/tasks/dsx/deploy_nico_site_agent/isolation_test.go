// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package deploy_nico_site_agent

import (
	shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release/types"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_site_agent/types"
	"strings"
	"testing"
)

func TestSeparateSiteRejectsSingleSiteBootstrapBeforeConnecting(t *testing.T) {
	task := Task{conf: types.Config{Config: shared.Config{Namespace: "another-site"}}}
	_, err := task.Run(tasks.WorkflowResults{})
	if err == nil || !strings.Contains(err.Error(), "prepare_dependencies: false") {
		t.Fatalf("expected isolated bootstrap validation, got %v", err)
	}
}
