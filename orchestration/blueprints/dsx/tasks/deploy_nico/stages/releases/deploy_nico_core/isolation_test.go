// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package deploy_nico_core

import (
	"strings"
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"

	shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_core/types"
)

func TestSeparateCoreRejectsImplicitExistingDatabaseBeforeConnecting(t *testing.T) {
	task := stage{conf: types.Config{Config: shared.Config{Namespace: "another-site"}}}
	err := task.run(&stages.Results{})
	if err == nil || !strings.Contains(err.Error(), "explicit postgresql_cluster") {
		t.Fatalf("expected isolated database validation, got %v", err)
	}
}
