// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package analyze_nico_run

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	diagnose_types "github.com/nvidia/dante/src/dante/tasks/dsx/diagnose_nico/types"
	validate_types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico/types"
	validate_api_types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico_api/types"
	"gotest.tools/v3/assert"
)

func TestWriteSystemArtifactsSeparatesCategories(t *testing.T) {
	root := t.TempDir()
	err := writeSystemArtifacts(root, map[string][]byte{
		"environment/date.txt":   []byte("date\n"),
		"docker/docker-info.txt": []byte("docker\n"),
		"microk8s/pods.txt":      []byte("pods\n"),
	})
	assert.NilError(t, err)
	for _, name := range []string{"environment/date.txt", "docker/docker-info.txt", "microk8s/pods.txt"} {
		content, readErr := os.ReadFile(filepath.Join(root, name))
		assert.NilError(t, readErr)
		assert.Assert(t, len(content) > 0)
	}
	assert.Equal(t, countFiles(root), 3)
}

func TestWriteSystemArtifactsRejectsTraversal(t *testing.T) {
	err := writeSystemArtifacts(t.TempDir(), map[string][]byte{"../outside.txt": []byte("unsafe")})
	assert.ErrorContains(t, err, "invalid NICo system artifact path")
}

func TestSummarizeTaskExtractsSuccessDuration(t *testing.T) {
	started := time.Date(2026, 7, 25, 21, 0, 0, 0, time.UTC)
	summary := summarizeTask(1, "deploy-nico-core", taskLog{
		StartedAt: started,
		ActionLog: map[string][]actionEntry{
			"Run": {
				{Level: "NOTICE", Message: "Running task deploy-nico-core", Timestamp: started.Format(time.RFC3339Nano)},
				{Level: "NOTICE", Message: "Task deploy-nico-core completed successfully in 1m2.5s", Timestamp: started.Add(62500 * time.Millisecond).Format(time.RFC3339Nano)},
			},
		},
	})
	assert.Equal(t, summary.Status, "success")
	assert.Equal(t, summary.DurationMS, int64(62500))
	assert.Equal(t, summary.Phase, "deploy")
}

func TestSummarizeTaskExtractsFailureAndErrorCount(t *testing.T) {
	summary := summarizeTask(2, "validate-nico", taskLog{
		StartedAt: time.Now(),
		ActionLog: map[string][]actionEntry{
			"Run": {
				{Level: "ERROR", Message: "Task validate-nico failed: health check failed", Timestamp: time.Now().Format(time.RFC3339Nano)},
			},
		},
	})
	assert.Equal(t, summary.Status, "failed")
	assert.Equal(t, summary.ErrorCount, 1)
	assert.Equal(t, summary.Phase, "validate")
}

func TestDeriveFindingsIncludesRuntimeStateAndWorkloadInventory(t *testing.T) {
	summary := runSummary{
		TaskCount: 3, SuccessCount: 3, TotalDurationMS: 1500,
		SystemSnapshot: &nicoSystemSnapshotForTest,
		Inventory: &diagnose_types.Result{
			NodeCount: 1, ReadyNodeCount: 1, PodCount: 60, RunningPodCount: 57,
			CompletedPodCount: 3, DeploymentCount: 30, ReadyDeploymentCount: 30,
			StatefulSetCount: 6, ReadyStatefulSetCount: 6,
			DaemonSetCount: 2, ReadyDaemonSetCount: 2,
			HelmReleaseCount: 11, DeployedHelmReleaseCount: 11,
			PVCCount: 8, BoundPVCCount: 8, JobCount: 3,
		},
	}
	findings := deriveFindings(summary)
	assert.Equal(t, len(findings), 6)
	assert.Assert(t, strings.Contains(findings[2], "Remote host spark1"))
	assert.Assert(t, strings.Contains(findings[3], "deployments ready: 30/30"))
	assert.Assert(t, strings.Contains(findings[4], "Pods: 60 total"))
	assert.Assert(t, strings.Contains(findings[5], "Helm releases deployed: 11/11"))
}

func TestRenderHTMLIncludesDetailedInventoryAndReadinessEvidence(t *testing.T) {
	summary := runSummary{
		Title: "NICo analysis", Workflow: "deploy-nico", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Inventory: &diagnose_types.Result{
			KubernetesVersion: "v1.32.9", SourceRevision: "acbfdb7f",
			HelmReleases: []diagnose_types.HelmReleaseInventory{{
				Name: "nico", Namespace: "nico-system", Revision: "2", Status: "deployed", Chart: "nico-1.2.3", AppVersion: "1.2.3",
			}},
			ContainerImages: []diagnose_types.ContainerImageInventory{{
				Namespace: "nico-system", Pod: "nico-api-123", Container: "nico-api", Image: "registry/nico:acbfdb7f", ImageID: "sha256:1234",
			}},
			ConfigurationVersions: []diagnose_types.ConfigurationVersion{{Path: "/srv/nico/values.yaml", SHA256: "abcdef"}},
		},
		Readiness: &validate_types.Result{
			Passed: false, UpstreamHealthCheckRan: true, UpstreamHealthCheckPassed: false,
			UpstreamHealthCheckMessage: "database unavailable",
			Resources: []validate_types.ResourceResult{{
				Component: "NICo PostgreSQL", Kind: "StatefulSet", Namespace: "postgres", Name: "nico-pg-cluster",
				Desired: 3, Ready: 2, Passed: false, Message: "ready replicas 2/3; observed generation 5/5",
			}},
		},
		APIValidation: &validate_api_types.Result{Lifecycle: &validate_api_types.LifecycleResult{
			EnvironmentType: "simulator", Authenticated: true, Certification: "api-orchestration", Passed: true, MachineCount: 10,
			Operations: []validate_api_types.LifecycleOperationResult{{
				Name: "create-instance", Method: "POST", Path: "/v2/org/test-org/nico/instance", StatusCode: 201,
				ResourceID: "instance-1", TaskRunID: "run-1", ActualTerminal: "Ready", Passed: true,
				Transitions: []validate_api_types.LifecycleTransition{{State: "Pending", ObservedAt: "2026-08-20T00:00:00Z"}, {State: "Ready", ObservedAt: "2026-08-20T00:00:05Z"}},
			}},
			Skipped: []validate_api_types.LifecycleSkip{{Operation: "physical-certification", Reason: "Machine-a-Tron is a simulator"}},
		}},
	}
	revisionsMatch := true
	summary.APIValidation.Readiness = summary.Readiness
	summary.APIValidation.Deployment = &validate_api_types.DeploymentIdentity{
		SourceRevision: "acbfdb7f", OpenAPIRevision: "acbfdb7f", SourceRevisionMatches: &revisionsMatch,
		RuntimeImages: []validate_api_types.RuntimeImageIdentity{{
			Namespace: "nico-system", Pod: "nico-api-123", Container: "nico-api",
			Image: "registry/nico:acbfdb7f", ImageID: "sha256:1234",
		}},
	}
	page := renderHTML(summary)
	for _, expected := range []string{
		"v1.32.9", "acbfdb7f", "nico-1.2.3", "registry/nico:acbfdb7f", "sha256:1234",
		"/srv/nico/values.yaml", "abcdef", "NICo PostgreSQL", "nico-pg-cluster",
		"ready replicas 2/3; observed generation 5/5", "database unavailable",
		"api-orchestration", "create-instance", "instance-1", "run-1", "Pending @", "Machine-a-Tron is a simulator",
	} {
		assert.Assert(t, strings.Contains(page, expected), "analysis HTML missing %q", expected)
	}
	encoded, err := json.Marshal(summary)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(encoded), `"readiness"`))
	assert.Assert(t, strings.Contains(string(encoded), "ready replicas 2/3"))

	evidencePath := filepath.Join(t.TempDir(), "nico-lifecycle-evidence.json")
	assert.NilError(t, writeJSON(evidencePath, summary.APIValidation))
	evidence, err := os.ReadFile(evidencePath)
	assert.NilError(t, err)
	for _, expected := range []string{`"readiness"`, `"deployment"`, `"source_revision": "acbfdb7f"`, `"runtime_images"`, `"lifecycle"`} {
		assert.Assert(t, strings.Contains(string(evidence), expected), "lifecycle evidence missing %q", expected)
	}
}

func TestDeriveFindingsIncludesFailingComponentEvidence(t *testing.T) {
	findings := deriveFindings(runSummary{Readiness: &validate_types.Result{
		Resources: []validate_types.ResourceResult{
			{Component: "Core", Namespace: "nico-system", Name: "nico-api", Passed: true},
			{Component: "MetalLB speaker", Namespace: "metallb-system", Name: "metallb-speaker", Passed: false},
		},
	}})
	assert.Assert(t, strings.Contains(findings[len(findings)-1], "MetalLB speaker metallb-system/metallb-speaker"))
}

var nicoSystemSnapshotForTest = func() nico_lab.SystemSnapshotResult {
	return nico_lab.SystemSnapshotResult{
		Hostname: "spark1", OperatingSystem: "Linux", Architecture: "arm64",
		ClusterRuntime: "MicroK8s", ClusterStatus: "absent", RegistryName: "nico-registry",
	}
}()
