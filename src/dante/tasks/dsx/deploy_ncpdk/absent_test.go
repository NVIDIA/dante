// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_ncpdk

import (
	"testing"

	nvke_types "github.com/nvidia/dante/src/dante/pkg/dsx/nvke/types"
	"github.com/nvidia/dante/src/dante/tasks"
)

// A delete in a teardown run again after the CSC is gone has nothing to do;
// it does not connect to the host. Other actions, and a configured
// kubeconfig, still run.
func TestDeleteOfAnAbsentClusterIsANoOp(t *testing.T) {
	conf := config(t, "delete")
	conf.Selector, conf.ConfirmSite = "argocd", "site1"
	conf.Connectivity.KubeconfigPath = ""
	absent := &nvke_types.ProvisionResult{State: nvke_types.StateAbsent}
	results, err := Task{conf: conf}.Run(tasks.WorkflowResults{InstallNcpdkTools: installed(), ProvisionNvkeCsc: absent})
	if err != nil || results.DeployNcpdk == nil || results.DeployNcpdk.Validation != "cluster-absent" || results.DeployNcpdk.Selector != "argocd" {
		t.Fatalf("absent: %+v, %v", results.DeployNcpdk, err)
	}
	// With a kubeconfig configured the task goes on (and here fails to reach a host).
	conf.Connectivity.KubeconfigPath = "/home/ubuntu/.kube/site1.config"
	if results, err := (Task{conf: conf}).Run(tasks.WorkflowResults{InstallNcpdkTools: installed(), ProvisionNvkeCsc: absent}); err == nil && results.DeployNcpdk != nil && results.DeployNcpdk.Validation == "cluster-absent" {
		t.Fatal("a configured kubeconfig was skipped")
	}
}
