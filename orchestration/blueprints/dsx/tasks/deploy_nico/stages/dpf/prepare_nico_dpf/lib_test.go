// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_dpf

import (
	"strings"
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	dntypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"

	buildtypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_images/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/prepare_nico_dpf/types"
	installtypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/install_nico_vm_prereqs/types"
)

func TestDPFBuildResultsAndOverrides(t *testing.T) {
	r := &stages.Results{Result: dntypes.Result{BuildNicoImages: &buildtypes.Result{DPFEnabled: true, SourcePath: "/home/test/build", Registry: "host:5000/nico", Tag: "built", DPFCharts: []string{"host:5000/nico/nico-dpu-agent:0.2.0_build.1"}}}}
	request, err := resolveRequest(types.Config{SourcePath: "/home/test/lab"}, r)
	if err != nil {
		t.Fatal(err)
	}
	if request.ChartVersion != "0.2.0+build.1" || request.Registry != "host:5000/nico" || request.ImageTag != "built" || !strings.HasPrefix(request.ScoutBinaryPath, "/home/test/build/") {
		t.Fatalf("bad build handoff: %#v", request)
	}
	request, err = resolveRequest(types.Config{DPF: types.DPFConfig{Registry: "override/nico", ChartVersion: "1.0.0", ScoutBinaryPath: "/opt/nico/scout", ImageTag: "explicit"}}, r)
	if err != nil {
		t.Fatal(err)
	}
	if request.Registry != "override/nico" || request.ChartVersion != "1.0.0" || request.ScoutBinaryPath != "/opt/nico/scout" || request.ImageTag != "explicit" {
		t.Fatalf("overrides lost: %#v", request)
	}
	r.InstallNicoVmPrereqs = &installtypes.Result{WorkingDirectory: "/home/test/vm", VMBinarySource: "dante-bundled-binary"}
	request, err = resolveRequest(types.Config{}, r)
	if err != nil || request.WorkingDirectory != r.InstallNicoVmPrereqs.WorkingDirectory {
		t.Fatalf("shared VM installation result rejected: request=%#v err=%v", request, err)
	}
}
