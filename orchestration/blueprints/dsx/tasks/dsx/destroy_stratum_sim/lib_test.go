// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_stratum_sim

import (
	"strings"
	"testing"

	"github.com/creasty/defaults"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_stratum_sim/types"
)

func TestAbsenceShortcutStillRequiresConfirmationBeforeSSH(t *testing.T) {
	config := types.Config{}
	if err := defaults.Set(&config); err != nil {
		t.Fatal(err)
	}
	if config.SkipIfMicroK8sAbsent == nil || *config.SkipIfMicroK8sAbsent {
		t.Fatal("MicroK8s shortcut must be opt-in")
	}
	*config.SkipIfMicroK8sAbsent = true
	_, err := (Task{conf: config}).Run(tasks.WorkflowResults{})
	if err == nil || !strings.Contains(err.Error(), "confirm: true") {
		t.Fatalf("confirmation did not precede SSH/probe: %v", err)
	}
}
