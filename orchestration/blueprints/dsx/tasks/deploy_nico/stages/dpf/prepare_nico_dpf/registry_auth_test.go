// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_dpf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	buildtypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_images/types"
	installtypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/install_nico_vm_prereqs/types"
	dntypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
)

func TestDPFPrepareRegistryAuthDryRunPrecedesStaging(t *testing.T) {
	previous, previousRecord := danteexec.DefaultExecMode, danteexec.DefaultRecordFile
	t.Cleanup(func() { danteexec.DefaultExecMode, danteexec.DefaultRecordFile = previous, previousRecord })
	danteexec.DefaultExecMode = "dry-run"
	danteexec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	conf, err := config.LoadWorkflowConfig(filepath.Join("..", "..", "..", "..", "..", "..", "..", "docs", "examples", "dsx", "dante-nico-dpf.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	deploy := conf.Tasks.DeployNico
	key := "fake-ngc-key-never-persist"
	deploy.PrepareNicoDpf.ImageRegistry = cachetypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: key}
	results := &stages.Results{Result: dntypes.Result{
		BuildNicoImages:      &buildtypes.Result{DPFEnabled: true, SourcePath: deploy.BuildNicoImages.SourcePath, Registry: deploy.BuildNicoImages.Registry, Tag: deploy.BuildNicoImages.Tag, DPFCharts: []string{"nico-host-1:5000/nico/nico-dpu-agent:0.1.0"}},
		InstallNicoVmPrereqs: &installtypes.Result{WorkingDirectory: deploy.InstallNicoVmPrereqs.WorkingDirectory},
	}}
	if _, err := Run(conf, deploy.PrepareNicoDpf, results); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(danteexec.DefaultRecordFile)
	if err != nil {
		t.Fatal(err)
	}
	record := string(data)
	login, stage := strings.Index(record, "authenticate DSX image registry"), strings.Index(record, "ssh stream input")
	if login < 0 || stage < 0 || login >= stage {
		t.Fatalf("authentication must precede staging: %s", data)
	}
	if strings.Contains(record, key) {
		t.Fatal("registry key leaked into dry-run actions")
	}
}
