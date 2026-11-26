// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"encoding/base64"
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
	helmInventory := base64.StdEncoding.EncodeToString([]byte(`[{"name":"nico","namespace":"nico-system","revision":"4","status":"deployed","chart":"nico-1.2.3","app_version":"1.2.3"}]`))
	imageInventory := base64.StdEncoding.EncodeToString([]byte(`[{"namespace":"nico-rest","pod":"nico-rest-api-1","container":"api","image":"registry/nico-rest-api:abc","image_id":"registry/nico-rest-api@sha256:def"}]`))
	configPath := base64.StdEncoding.EncodeToString([]byte("/srv/nico/helm-prereqs/values.yaml"))
	output := `
DANTE_NICO_DIAG_CLUSTER_STATUS=microk8s is running
DANTE_NICO_DIAG_KUBERNETES_VERSION=v1.32.4
DANTE_NICO_DIAG_SOURCE_REVISION=0123456789abcdef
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
` + "DANTE_NICO_DIAG_HELM_RELEASES_B64=" + helmInventory + "\n" +
		"DANTE_NICO_DIAG_CONTAINER_IMAGES_B64=" + imageInventory + "\n" +
		"DANTE_NICO_DIAG_CONFIG_0=" + configPath + ",abcdef123456\n"
	result := parseDiagnosticsResult(output, 1)
	assert.Equal(t, result.ClusterStatus, "microk8s is running")
	assert.Equal(t, result.KubernetesVersion, "v1.32.4")
	assert.Equal(t, result.SourceRevision, "0123456789abcdef")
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
	assert.Equal(t, len(result.HelmReleases), 1)
	assert.Equal(t, result.HelmReleases[0].Chart, "nico-1.2.3")
	assert.Equal(t, len(result.ContainerImages), 1)
	assert.Equal(t, result.ContainerImages[0].ImageID, "registry/nico-rest-api@sha256:def")
	assert.Equal(t, len(result.ConfigurationVersions), 1)
	assert.Equal(t, result.ConfigurationVersions[0].Path, "/srv/nico/helm-prereqs/values.yaml")
	assert.Equal(t, result.ConfigurationVersions[0].SHA256, "abcdef123456")
}
