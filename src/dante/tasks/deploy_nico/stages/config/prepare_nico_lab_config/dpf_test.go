// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_lab_config

import (
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	dntypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	build "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_images/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/config/prepare_nico_lab_config/types"
)

func TestDPFArtifactDefaults(t *testing.T) {
	results := &stages.Results{Result: dntypes.Result{BuildNicoImages: &build.Result{
		DPFEnabled: true, Registry: "registry.example/nico", Tag: "test",
		DPFCharts: []string{"oci://registry.example/charts/nico-dpu-agent:0.2.0_build.1"},
	}}}
	request := nico_lab.LabConfigRequest{DPFEnabled: true}
	if err := applyDPFArtifactDefaults(&request, types.DPFConfig{}, results); err != nil {
		t.Fatal(err)
	}
	if request.DPFServiceRegistry != "registry.example/nico" || request.DPFImageTag != "test" || request.DPFHelmRepository != "oci://registry.example/charts" || request.DPFChartVersion != "0.2.0+build.1" {
		t.Fatalf("incomplete artifact handoff: %+v", request)
	}
	request = nico_lab.LabConfigRequest{DPFEnabled: true}
	if err := applyDPFArtifactDefaults(&request, types.DPFConfig{ImageTag: "override", BFBURL: "http://pxe.example/dpu.qcow2"}, results); err != nil {
		t.Fatal(err)
	}
	if request.DPFImageTag != "override" || request.DPFBFBURL != "http://pxe.example/dpu.qcow2" {
		t.Fatalf("explicit values lost: %+v", request)
	}
	request = nico_lab.LabConfigRequest{}
	if err := applyDPFArtifactDefaults(&request, types.DPFConfig{ImageTag: "ignored"}, results); err != nil {
		t.Fatal(err)
	}
	if request.DPFImageTag != "" {
		t.Fatal("disabled DPF configured artifacts")
	}
	request.DPFEnabled = true
	if err := applyDPFArtifactDefaults(&request, types.DPFConfig{ImageTag: "partial"}, &stages.Results{}); err == nil {
		t.Fatal("incomplete artifact configuration accepted")
	}
}
