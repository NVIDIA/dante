// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_prerequisites

import (
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/deploy_nico_prerequisites/types"
	prepare_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/prepare_nico_dpf/types"
	"gotest.tools/v3/assert"
)

func TestPrerequisitesEnvironmentSelectsDPFMode(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		enabled    bool
	}{
		{name: "disabled", want: "true"},
		{name: "enabled", enabled: true, want: "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			environment := prerequisitesEnvironment(types.Config{
				DPF:         types.DPFConfig{Enabled: &tc.enabled},
				Environment: map[string]string{"KEEP": "value"},
			})
			assert.Equal(t, environment["NICO_SKIP_DPF"], tc.want)
			assert.Equal(t, environment["KEEP"], "value")
		})
	}
}

func TestPrerequisitesEnvironmentAddsDPFNetworkValues(t *testing.T) {
	enabled := true
	environment := prerequisitesEnvironment(types.Config{DPF: types.DPFConfig{Enabled: &enabled, DPUInterface: "eno1", DPUClusterVIP: "192.0.2.10"}})
	assert.Equal(t, environment["NICO_DPF_DPU_INTERFACE"], "eno1")
	assert.Equal(t, environment["NICO_DPF_DPU_CLUSTER_VIP"], "192.0.2.10")
}

func TestPrerequisitesPreserveStandaloneDPFOwnership(t *testing.T) {
	enabled := true
	conf := types.Config{DPF: types.DPFConfig{Enabled: &enabled, DPUInterface: "oob"}, Environment: map[string]string{"NICO_SKIP_DPF": "true"}}
	environment := prerequisitesEnvironment(conf)
	assert.Equal(t, environment["NICO_SKIP_DPF"], "true")
	assert.Equal(t, environment["NICO_DPF_DPU_INTERFACE"], "oob")
	assert.Equal(t, len(conf.Environment), 1)
}

func TestPrerequisitesTakeAnUnsetDPFNetworkValueFromThePreparedLab(t *testing.T) {
	enabled, disabled := true, false
	prior := &stages.Results{}
	prior.PrepareNicoDpf = &prepare_types.Result{DPUInterface: "nico-vm-oob", DPUClusterVIP: "192.168.50.232"}

	conf := withPreparedDPFNetwork(types.Config{DPF: types.DPFConfig{Enabled: &enabled, DPUInterface: "eno1"}}, prior)
	assert.Equal(t, conf.DPF.DPUInterface, "eno1")
	assert.Equal(t, conf.DPF.DPUClusterVIP, "192.168.50.232")

	conf = withPreparedDPFNetwork(types.Config{DPF: types.DPFConfig{Enabled: &enabled}}, &stages.Results{})
	assert.Equal(t, conf.DPF.DPUInterface, "")

	conf = withPreparedDPFNetwork(types.Config{DPF: types.DPFConfig{Enabled: &disabled}}, prior)
	assert.Equal(t, conf.DPF.DPUInterface, "")
}

// deploy-nico's parallel_lab_build runs this stage while prepare-nico-dpf is
// still writing its result, with both values passed in. The stage must then
// leave that result alone; the race detector fails this test if it reads it.
func TestPrerequisitesWithBothDPFNetworkValuesDoNotReadThePrepareResult(t *testing.T) {
	enabled := true
	prior := &stages.Results{}
	// Only the first write is ordered before the calls below. The later
	// ones are not, whichever goroutine happens to run first.
	started, written := make(chan struct{}), make(chan struct{})
	write := func() {
		prior.PrepareNicoDpf = &prepare_types.Result{DPUInterface: "other", DPUClusterVIP: "192.0.2.1"}
	}
	go func() {
		defer close(written)
		write()
		close(started)
		for range 1000 {
			write()
		}
	}()
	<-started
	for range 1000 {
		conf := withPreparedDPFNetwork(types.Config{DPF: types.DPFConfig{Enabled: &enabled, DPUInterface: "nico-vm-oob", DPUClusterVIP: "192.168.50.232"}}, prior)
		if conf.DPF.DPUInterface != "nico-vm-oob" || conf.DPF.DPUClusterVIP != "192.168.50.232" {
			t.Fatalf("configured values were replaced with %q and %q", conf.DPF.DPUInterface, conf.DPF.DPUClusterVIP)
		}
	}
	<-written
}
