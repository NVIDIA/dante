// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"testing"

	"gotest.tools/v3/assert"
)

func TestNormalizeDiagnosticsTailLines(t *testing.T) {
	assert.Equal(t, normalizeDiagnosticsTailLines(-1), -1)
	assert.Equal(t, normalizeDiagnosticsTailLines(1), 1)
	assert.Equal(t, normalizeDiagnosticsTailLines(200), 200)
	assert.Equal(t, normalizeDiagnosticsTailLines(0), 200)
	assert.Equal(t, normalizeDiagnosticsTailLines(-2), 200)
}

func TestNormalizeDiagnosticsFollowSeconds(t *testing.T) {
	assert.Equal(t, normalizeDiagnosticsFollowSeconds(30), 30)
	assert.Equal(t, normalizeDiagnosticsFollowSeconds(0), 0)
	assert.Equal(t, normalizeDiagnosticsFollowSeconds(-1), 0)
}

func TestParseDiagnosticsResult(t *testing.T) {
	output := `
DANTE_NICO_DIAG_CLUSTER_STATUS=microk8s is running
DANTE_NICO_DIAG_REGISTRY_PRESENT=1
DANTE_NICO_DIAG_NODE_COUNT=2
DANTE_NICO_DIAG_READY_NODE_COUNT=2
DANTE_NICO_DIAG_POD_COUNT=64
DANTE_NICO_DIAG_RUNNING_POD_COUNT=60
DANTE_NICO_DIAG_COMPLETED_POD_COUNT=3
DANTE_NICO_DIAG_PENDING_POD_COUNT=1
DANTE_NICO_DIAG_FAILED_POD_COUNT=0
DANTE_NICO_DIAG_TERMINATING_POD_COUNT=2
DANTE_NICO_DIAG_RESTARTING_POD_COUNT=4
DANTE_NICO_DIAG_DEPLOYMENT_COUNT=30
DANTE_NICO_DIAG_READY_DEPLOYMENT_COUNT=30
DANTE_NICO_DIAG_STATEFULSET_COUNT=6
DANTE_NICO_DIAG_READY_STATEFULSET_COUNT=6
DANTE_NICO_DIAG_DAEMONSET_COUNT=2
DANTE_NICO_DIAG_READY_DAEMONSET_COUNT=2
DANTE_NICO_DIAG_JOB_COUNT=4
DANTE_NICO_DIAG_FAILED_JOB_COUNT=0
DANTE_NICO_DIAG_PVC_COUNT=8
DANTE_NICO_DIAG_BOUND_PVC_COUNT=8
DANTE_NICO_DIAG_HELM_RELEASE_COUNT=11
DANTE_NICO_DIAG_DEPLOYED_HELM_RELEASE_COUNT=11
DANTE_NICO_DIAG_WARNING_EVENT_COUNT=7
`
	result := parseDiagnosticsResult(output)
	assert.Equal(t, result.ClusterStatus, "microk8s is running")
	assert.Equal(t, result.RegistryPresent, true)
	assert.Equal(t, result.NodeCount, 2)
	assert.Equal(t, result.ReadyNodeCount, 2)
	assert.Equal(t, result.PodCount, 64)
	assert.Equal(t, result.RunningPodCount, 60)
	assert.Equal(t, result.CompletedPodCount, 3)
	assert.Equal(t, result.PendingPodCount, 1)
	assert.Equal(t, result.FailedPodCount, 0)
	assert.Equal(t, result.TerminatingPodCount, 2)
	assert.Equal(t, result.RestartingPodCount, 4)
	assert.Equal(t, result.DeploymentCount, 30)
	assert.Equal(t, result.ReadyDeploymentCount, 30)
	assert.Equal(t, result.StatefulSetCount, 6)
	assert.Equal(t, result.ReadyStatefulSetCount, 6)
	assert.Equal(t, result.DaemonSetCount, 2)
	assert.Equal(t, result.ReadyDaemonSetCount, 2)
	assert.Equal(t, result.JobCount, 4)
	assert.Equal(t, result.FailedJobCount, 0)
	assert.Equal(t, result.PVCCount, 8)
	assert.Equal(t, result.BoundPVCCount, 8)
	assert.Equal(t, result.HelmReleaseCount, 11)
	assert.Equal(t, result.DeployedHelmReleaseCount, 11)
	assert.Equal(t, result.WarningEventCount, 7)
}
