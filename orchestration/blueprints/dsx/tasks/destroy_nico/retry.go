// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks/destroy_nico/types"
)

func (t Task) restNamespaceAbsent() (bool, error) {
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return false, err
	}
	defer closeSSH()
	// Result kubeconfigs may live on the controller; only the explicit path
	// identifies credentials available on this SSH target.
	client := nico.NewRemoteClient(sshClient, t.workflowConf.K8s.KubeConfigPath)
	return client.RESTNamespaceAbsent(context.Background(), t.conf.ClusterBackend == types.ClusterBackendMicroK8s)
}

// A retry after application removal must still run VM and Helm cleanup, but it
// cannot call the deleted REST API. The same applies to deferred DPF VM cleanup
// in the infrastructure phase. Keep the standalone all phase unchanged.
func (t Task) preparePhasedCleanup(probe func() (bool, error)) (Task, error) {
	c := t.conf
	if !enabled(c.VMLifecycle) || (c.Phase != types.PhaseApplications && c.Phase != types.PhaseInfrastructure) {
		return t, nil
	}
	dpf := enabled(c.DPFLifecycle.Enabled)
	deregister := c.Phase == types.PhaseApplications && !enabled(c.DeregisterNicoMachines.Skip)
	vmCleanup := ((c.Phase == types.PhaseApplications && !dpf) || (c.Phase == types.PhaseInfrastructure && dpf)) &&
		!enabled(c.DestroyNicoVms.Skip) && (c.DestroyNicoVms.CleanupExpectedMachines == nil || *c.DestroyNicoVms.CleanupExpectedMachines)
	if !deregister && !vmCleanup {
		return t, nil
	}
	absent, err := probe()
	if err != nil {
		return t, fmt.Errorf("verify NICo API state before phased cleanup: %w", err)
	}
	if absent {
		log.Notice("NICo REST namespace is absent; continuing VM and release cleanup without Expected Machine API calls")
		skip, cleanup := true, false
		t.conf.DeregisterNicoMachines.Skip = &skip
		t.conf.DestroyNicoVms.CleanupExpectedMachines = &cleanup
	}
	return t, nil
}
