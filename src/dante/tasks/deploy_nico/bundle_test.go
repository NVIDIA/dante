// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package deploy_nico

import (
	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	"testing"
)

func TestVMBundleSelectionFlowsToPreparation(t *testing.T) {
	c := workflowConfig(types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(false)}, nil)
	c.Tasks.DeployNico.DeployNicoVms.Bundle = vmtypes.BundleConfig{Reference: "localhost:5000/test/bundle:v1", PlainHTTP: boolPtr(true)}
	initialized, err := InitTask(c)
	if err != nil {
		t.Fatal(err)
	}
	selection := initialized.(*Task).conf.PrepareNicoDpf.Bundle
	if selection.Reference != c.Tasks.DeployNico.DeployNicoVms.Bundle.Reference || selection.PlainHTTP == nil || !*selection.PlainHTTP {
		t.Fatalf("lost bundle selection: %+v", selection)
	}
	c.Tasks.DeployNico.PrepareNicoDpf.Bundle.Reference = "localhost:5000/test/other:v1"
	if _, err := InitTask(c); err == nil {
		t.Fatal("accepted conflicting VM bundles")
	}
}
