// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package deploy_nico_core

import (
	shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release/types"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_core/types"
	"strings"
	"testing"
)

func TestSeparateCoreRejectsImplicitExistingDatabaseBeforeConnecting(t *testing.T) {
	task := Task{conf: types.Config{Config: shared.Config{Namespace: "another-site"}}}
	_, err := task.Run(tasks.WorkflowResults{})
	if err == nil || !strings.Contains(err.Error(), "explicit postgresql_cluster") {
		t.Fatalf("expected isolated database validation, got %v", err)
	}
}
