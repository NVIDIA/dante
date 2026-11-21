// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	deploy_nico_prerequisites_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/deploy_nico_prerequisites/types"
	"github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/prepare_nico_dpf"
	prepare_nico_dpf_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/prepare_nico_dpf/types"
)

// Beside the lab build the prerequisites cannot read the prepare-nico-dpf
// result, so they are given the same interface and address it records.
func TestPrerequisitesBesideLabTakeTheLabInterfaceAndAddress(t *testing.T) {
	yes, no := true, false
	var prepares prepare_nico_dpf_types.Config
	prepares.Skip, prepares.DPF.Enabled = &no, &yes

	got := prerequisitesBesideLab(deploy_nico_prerequisites_types.Config{}, prepares)
	if got.DPF.DPUInterface != prepare_nico_dpf.DPUInterface || got.DPF.DPUClusterVIP != prepare_nico_dpf.DPUClusterVIP {
		t.Fatalf("prerequisites use %q and %q, want the prepared lab's %q and %q",
			got.DPF.DPUInterface, got.DPF.DPUClusterVIP, prepare_nico_dpf.DPUInterface, prepare_nico_dpf.DPUClusterVIP)
	}

	var configured deploy_nico_prerequisites_types.Config
	configured.DPF.DPUInterface, configured.DPF.DPUClusterVIP = "eno1", "10.0.0.9"
	got = prerequisitesBesideLab(configured, prepares)
	if got.DPF.DPUInterface != "eno1" || got.DPF.DPUClusterVIP != "10.0.0.9" {
		t.Fatalf("configured values were replaced with %q and %q", got.DPF.DPUInterface, got.DPF.DPUClusterVIP)
	}

	// A skipped prepare-nico-dpf records nothing, so nothing is passed in.
	skipped := prepares
	skipped.Skip = &yes
	got = prerequisitesBesideLab(deploy_nico_prerequisites_types.Config{}, skipped)
	if got.DPF.DPUInterface != "" || got.DPF.DPUClusterVIP != "" {
		t.Fatalf("a skipped prepare-nico-dpf passed in %q and %q", got.DPF.DPUInterface, got.DPF.DPUClusterVIP)
	}
}

// The API server restart fails a prerequisites install in progress, so it
// waits for the lab and the install, and is skipped when either failed.
func TestLabBesidePrerequisitesRestartsTheAPIAfterBoth(t *testing.T) {
	var running, restarted atomic.Int32
	stage := func() error {
		running.Add(1)
		defer running.Add(-1)
		time.Sleep(20 * time.Millisecond)
		return nil
	}
	err := labBesidePrerequisites(stage, stage, func() error {
		if running.Load() != 0 {
			t.Error("the API server restarted while a stage was running")
		}
		restarted.Add(1)
		return nil
	})
	if err != nil || restarted.Load() != 1 {
		t.Fatalf("restarts=%d error=%v", restarted.Load(), err)
	}

	failed := errors.New("install failed")
	err = labBesidePrerequisites(stage, func() error { return failed }, func() error {
		restarted.Add(1)
		return nil
	})
	if !errors.Is(err, failed) || restarted.Load() != 1 {
		t.Fatalf("a failed install must skip the restart: restarts=%d error=%v", restarted.Load(), err)
	}

	refused := errors.New("restart failed")
	if err := labBesidePrerequisites(stage, stage, func() error { return refused }); !errors.Is(err, refused) {
		t.Fatalf("a failed restart must fail the deployment: %v", err)
	}
}
