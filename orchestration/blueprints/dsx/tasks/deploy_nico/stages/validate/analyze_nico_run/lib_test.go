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
	tasklifecycle "github.com/nvidia/dante/src/dante/pkg/task_lifecycle"
	diagnose_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/diagnose_nico/types"
	validate_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/validate_nico/types"
	machine_flow_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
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

func TestSummarizeTaskUsesStructuredLifecycleAndWarningOutcome(t *testing.T) {
	started := time.Date(2026, 8, 21, 20, 0, 0, 0, time.UTC)
	events := []tasklifecycle.Event{
		{TaskName: "validate-nico", RecordedAt: started, State: tasklifecycle.State{State: "running", Attempt: 1, InvocationID: "deploy:2:1:validate-nico", InvocationIndex: 2, Occurrence: 1, StartedAt: started}},
		{TaskName: "validate-nico", RecordedAt: started.Add(3 * time.Second), State: tasklifecycle.State{State: "success", Status: "success", Attempt: 1, InvocationID: "deploy:2:1:validate-nico", InvocationIndex: 2, Occurrence: 1, StartedAt: started, Duration: 3 * time.Second}},
	}
	summary := summarizeTaskWithLifecycle(2, 1, "validate-nico", taskLog{ActionLog: map[string][]actionEntry{
		"Run": {{Level: "WARN", Message: "partial API evidence retained", Timestamp: started.Add(time.Second).Format(time.RFC3339Nano)}},
	}}, events)
	assert.Equal(t, summary.Status, "warning")
	assert.Equal(t, summary.InvocationID, "deploy:2:1:validate-nico")
	assert.Equal(t, summary.DurationMS, int64(3000))
	assert.Equal(t, len(summary.Attempts), 1)
	assert.Equal(t, summary.Attempts[0].Status, "warning")
	assert.Assert(t, summary.EndedAt != "")
}

func TestSummarizeTaskDoesNotDoubleCountFinalPolicyTransition(t *testing.T) {
	started := time.Date(2026, 8, 21, 20, 0, 0, 0, time.UTC)
	base := tasklifecycle.State{Attempt: 1, InvocationID: "deploy:1:1:validate-nico", InvocationIndex: 1, Occurrence: 1, StartedAt: started, Duration: 2 * time.Second}
	success := base
	success.State = "success"
	success.Status = "success"
	failed := base
	failed.State = "failed"
	failed.Status = "failed"
	failed.Error = "minimum successes not reached"
	summary := summarizeTaskWithLifecycle(1, 1, "validate-nico", taskLog{}, []tasklifecycle.Event{
		{TaskName: "validate-nico", RecordedAt: started.Add(2 * time.Second), State: success},
		{TaskName: "validate-nico", RecordedAt: started.Add(2 * time.Second), State: failed},
	})
	assert.Equal(t, summary.Status, "failed")
	assert.Equal(t, summary.DurationMS, int64(2000))
	assert.Equal(t, len(summary.Attempts), 1)
	assert.Equal(t, summary.Attempts[0].Error, "minimum successes not reached")
}

func TestBundleRedactsSecretsAndProducesRelativeChecksumInventory(t *testing.T) {
	root := t.TempDir()
	assert.NilError(t, os.MkdirAll(filepath.Join(root, "logs"), 0755))
	assert.NilError(t, os.WriteFile(filepath.Join(root, "run-summary.json"), []byte(`{"token":"configured-secret-value"}`), 0644))
	assert.NilError(t, os.WriteFile(filepath.Join(root, "run-summary.html"), []byte("Authorization: Bearer abcdefghijklmnop"), 0644))
	assert.NilError(t, os.WriteFile(filepath.Join(root, "nico-lifecycle-evidence.json"), []byte(`{"status":"pass"}`), 0644))
	assert.NilError(t, os.WriteFile(filepath.Join(root, "logs", "selected-task-log.json"), []byte(`{"password":"another-secret"}`), 0644))
	assert.NilError(t, redactBundle(root, []string{"configured-secret-value"}))
	manifest, err := buildPortableManifest(root, runSummary{RunID: "run-1", Workflow: "deploy-nico"})
	assert.NilError(t, err)
	assert.Assert(t, len(manifest.Artifacts) >= 4)
	for _, artifact := range manifest.Artifacts {
		assert.Assert(t, !filepath.IsAbs(artifact.Path))
		assert.Equal(t, len(artifact.SHA256), 64)
	}
	assert.NilError(t, writeJSON(filepath.Join(root, "manifest.json"), manifest))
	check := checkBundle(root, []string{"manifest.json", "run-summary.json", "run-summary.html", "nico-lifecycle-evidence.json", "logs/selected-task-log.json"})
	assert.Equal(t, check.Status, "pass")
	assert.Equal(t, len(check.SecretScan.Findings), 0)
	content, err := os.ReadFile(filepath.Join(root, "run-summary.json"))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(content), "<redacted>"))
}

func TestBundleRedactionPreservesEscapedJSONLogMessages(t *testing.T) {
	root := t.TempDir()
	logPath := filepath.Join(root, "selected-task-log.json")
	content := []byte(`{"message":"Remote stdout content=secret \"vault-cluster-keys\" deleted","password":"another-secret"}`)
	assert.NilError(t, os.WriteFile(logPath, content, 0644))

	assert.NilError(t, redactBundle(root, nil))
	redacted, err := os.ReadFile(logPath)
	assert.NilError(t, err)
	assert.Assert(t, json.Valid(redacted))
	assert.Assert(t, strings.Contains(string(redacted), `secret \"vault-cluster-keys\" deleted`))
	assert.Assert(t, strings.Contains(string(redacted), `"password":"<redacted>"`))
}

func TestBundleRedactsSignedRegistryRedirects(t *testing.T) {
	root := t.TempDir()
	keyID := "AKIA" + strings.Repeat("W", 16)
	base := "https://cdn.example.invalid/blob?"
	query := "region=demo&X-Amz-Credential=" + keyID + "%2Fscope&X-Amz-Signature=signed-value&akamai_signature=edge-value"
	event := "Failed to pull: Get \"" + base + query + "\": TLS handshake timeout"
	encoded, err := json.Marshal(map[string]string{"message": event})
	assert.NilError(t, err)
	files := map[string]string{
		"events.txt":   event,
		"logs.json":    string(encoded),
		"summary.html": strings.ReplaceAll(event, "&", "&amp;"),
	}
	for name, body := range files {
		assert.NilError(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0600))
	}
	assert.Assert(t, len(scanSecretFindings(root)) > 0)
	assert.NilError(t, redactBundle(root, nil))
	assert.Equal(t, len(scanSecretFindings(root)), 0)
	for name := range files {
		body, err := os.ReadFile(filepath.Join(root, name))
		assert.NilError(t, err)
		assert.Assert(t, strings.Contains(string(body), base+"<redacted>"))
		assert.Assert(t, strings.Contains(string(body), "TLS handshake timeout"))
		for _, sensitive := range []string{keyID, "signed-value", "edge-value"} {
			assert.Assert(t, !strings.Contains(string(body), sensitive))
		}
	}
	assert.Equal(t, len(jsonParseErrors(root)), 0)
	assert.Assert(t, !signedQueryParameter.MatchString("?X-Amz-Signature=<redacted>"))
	unsigned := base + "namespace=demo&tag=pinned"
	assert.Equal(t, redactText(unsigned, nil), unsigned)
}

func TestSecretScanRequiresExplicitAssignment(t *testing.T) {
	root := t.TempDir()
	logPath := filepath.Join(root, "selected-task-log.json")
	assert.NilError(t, os.WriteFile(logPath, []byte(`{"message":"NICo SSH auth selected method=password host=nico-host-2"}`), 0o600))
	assert.Equal(t, len(scanSecretFindings(root)), 0)

	assert.NilError(t, os.WriteFile(logPath, []byte(`{"password":"another-secret"}`), 0o600))
	findings := scanSecretFindings(root)
	assert.Equal(t, len(findings), 1)
	assert.Equal(t, findings[0].Pattern, "secret_assignment")

	assert.NilError(t, redactBundle(root, nil))
	assert.Equal(t, len(scanSecretFindings(root)), 0)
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
	}
	revisionsMatch := true
	summary.Readiness.Lifecycle = &validate_types.LifecycleResult{
		EnvironmentType: "simulator", Authenticated: true, Certification: "read-only-api", Passed: true, MachineCount: 10,
		Operations: []validate_types.LifecycleOperationResult{{
			Name: "verify-instance-detail", Method: "GET", Path: "/v2/org/{org}/nico/instance/{id}", StatusCode: 200,
			ResourceID: "instance-1", ExpectedTerminal: []string{"Matching resource ID"}, ActualTerminal: "Resource ID matched", Passed: true,
		}},
		Skipped: []validate_types.LifecycleSkip{{Operation: "physical-certification", Reason: "Modeled VMs do not provide physical certification"}},
	}
	summary.Readiness.Deployment = &validate_types.DeploymentIdentity{
		SourceRevision: "acbfdb7f", OpenAPIRevision: "acbfdb7f", SourceRevisionMatches: &revisionsMatch,
		RuntimeImages: []validate_types.RuntimeImageIdentity{{
			Namespace: "nico-system", Pod: "nico-api-123", Container: "nico-api",
			Image: "registry/nico:acbfdb7f", ImageID: "sha256:1234",
		}},
	}
	evidence := buildLifecycleEvidence(summary)
	summary.LifecycleEvidence = &evidence
	page := renderHTML(summary)
	for _, expected := range []string{
		"v1.32.9", "acbfdb7f", "nico-1.2.3", "registry/nico:acbfdb7f", "sha256:1234",
		"/srv/nico/values.yaml", "abcdef", "NICo PostgreSQL", "nico-pg-cluster",
		"ready replicas 2/3; observed generation 5/5", "database unavailable",
		"read-only-api", "verify-instance-detail", "instance-1", "Matching resource ID", "Modeled VMs do not provide physical certification",
		"Full lifecycle certified", "not_exercised", "JSON artifact is authoritative",
	} {
		assert.Assert(t, strings.Contains(page, expected), "analysis HTML missing %q", expected)
	}
	encoded, err := json.Marshal(summary)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(encoded), `"readiness"`))
	assert.Assert(t, strings.Contains(string(encoded), "ready replicas 2/3"))

	evidencePath := filepath.Join(t.TempDir(), "nico-lifecycle-evidence.json")
	assert.NilError(t, writeJSON(evidencePath, summary.LifecycleEvidence))
	evidenceJSON, err := os.ReadFile(evidencePath)
	assert.NilError(t, err)
	for _, expected := range []string{
		`"artifact_type": "nico-lifecycle-evidence"`, `"exact_workload_readiness"`, `"immutable_deployment"`,
		`"source_revision": "acbfdb7f"`, `"runtime_images"`, `"authenticated_api"`,
		`"task_ids": []`, `"ordered_transitions": []`, `"full_lifecycle_certified": false`,
	} {
		assert.Assert(t, strings.Contains(string(evidenceJSON), expected), "lifecycle evidence missing %q", expected)
	}
}

func TestBuildLifecycleEvidencePassesOnlyReadOnlyCertification(t *testing.T) {
	revisionsMatch := true
	summary := runSummary{
		Workflow: "deploy-nico", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Readiness: &validate_types.Result{
			Passed: true, Resources: []validate_types.ResourceResult{{Name: "nico-api", Passed: true}}, Namespaces: []validate_types.NamespaceResult{{Name: "nico-system", Passed: true}},
			Deployment: &validate_types.DeploymentIdentity{
				SourceRevision: "abc123", OpenAPIRevision: "abc123", SourceRevisionMatches: &revisionsMatch,
				RuntimeImages: []validate_types.RuntimeImageIdentity{{Image: "registry/nico:abc123", ImageID: "sha256:123"}},
			},
			Lifecycle: &validate_types.LifecycleResult{
				EnvironmentType: "simulator", Authenticated: true, Certification: "read-only-api", Passed: true, MachineCount: 20,
				Operations: []validate_types.LifecycleOperationResult{
					{Name: "authenticate", Method: "POST", Path: "/realms/nico/protocol/openid-connect/token", StatusCode: 200, Passed: true},
					{Name: "verify-discovered-machines", Method: "GET", Path: "/v2/org/{org}/nico/machine", StatusCode: 200, Passed: true},
					{Name: "verify-machine-detail", Method: "GET", Path: "/v2/org/{org}/nico/machine/{id}", StatusCode: 200, ResourceType: "machine", ResourceID: "machine-1", Passed: true},
					{Name: "verify-allocations", Method: "GET", Path: "/v2/org/{org}/nico/allocation", StatusCode: 200, Passed: true},
					{Name: "verify-allocation-detail", Method: "GET", Path: "/v2/org/{org}/nico/allocation/{id}", StatusCode: 200, ResourceType: "allocation", ResourceID: "allocation-1", Passed: true},
					{Name: "verify-instances", Method: "GET", Path: "/v2/org/{org}/nico/instance", StatusCode: 200, Passed: true},
					{Name: "verify-instance-detail", Method: "GET", Path: "/v2/org/{org}/nico/instance/{id}", StatusCode: 200, ResourceType: "instance", ResourceID: "instance-1", Passed: true},
				},
			},
		},
	}
	evidence := buildLifecycleEvidence(summary)
	assert.Assert(t, evidence.Certification.Passed)
	assert.Assert(t, evidence.WorkloadReadiness != nil)
	assert.Assert(t, evidence.WorkloadReadiness.Deployment == nil)
	assert.Assert(t, evidence.WorkloadReadiness.Lifecycle == nil)
	assert.Equal(t, evidence.Certification.Result, "pass")
	assert.Equal(t, evidence.Certification.Classification, "read-only-api")
	assert.Assert(t, !evidence.Certification.FullLifecycleCertified)
	assert.Equal(t, evidence.ResourceLifecycle.Allocations.Status, "read_only_passed")
	assert.Equal(t, evidence.ResourceLifecycle.Instances.Status, "read_only_passed")
	assert.Equal(t, evidence.ResourceLifecycle.Provisioning.Status, "not_exercised")
	assert.Equal(t, evidence.AsyncTasks.Status, "not_exercised")
	assert.Equal(t, len(evidence.Identifiers.Resources), 3)
	assert.Equal(t, len(evidence.Identifiers.TaskIDs), 0)
	assert.Assert(t, len(evidence.UnsupportedOperations) >= 6)
	assert.Assert(t, len(evidence.Certification.Limitations) > 0)
}

func TestBuildLifecycleEvidencePreservesEarlyReadinessFailure(t *testing.T) {
	readiness := &validate_types.Result{
		Passed: false, ValidationMessage: "nico-rest unavailable",
		Resources: []validate_types.ResourceResult{{Name: "nico-rest-api", Passed: false, Message: "0/1 ready"}},
	}
	readiness.Lifecycle = &validate_types.LifecycleResult{
		EnvironmentType: "simulator", Certification: "read-only-api", Passed: false,
		Skipped: []validate_types.LifecycleSkip{{Operation: "authenticated read-only NICo API operations", Reason: "workload readiness failed"}},
	}
	evidence := buildLifecycleEvidence(runSummary{Readiness: readiness})
	assert.Assert(t, evidence.WorkloadReadiness != nil)
	assert.Assert(t, !evidence.WorkloadReadiness.Passed)
	assert.Equal(t, evidence.WorkloadReadiness.ValidationMessage, "nico-rest unavailable")
	assert.Equal(t, evidence.Certification.Result, "fail")
	assert.Assert(t, strings.Contains(strings.Join(evidence.Certification.Reasons, " "), "readiness"))
}

func TestBuildLifecycleEvidenceIncludesVMBackedMachineFlow(t *testing.T) {
	now := time.Now().UTC()
	evidence := buildLifecycleEvidence(runSummary{MachineFlow: &machine_flow_types.Result{
		Passed:           true,
		ExpectedMachines: []machine_flow_types.ExpectedMachineResult{{ID: "expected-1", MachineID: "machine-1"}},
		DPUAgents:        []machine_flow_types.DPUAgentObservation{{MachineID: "dpu-machine-1", Ready: true}},
		Operations: []machine_flow_types.OperationResult{
			{Name: "authenticate-machine-flow", Method: "POST", Passed: true},
			{Name: "power-machine", Method: "PATCH", ResourceType: "machine", ResourceID: "machine-1", Passed: true},
		},
		Transitions: []machine_flow_types.Transition{{ResourceType: "machine", ResourceID: "machine-1", State: "Ready", ObservedAt: now}},
		Power: &machine_flow_types.PowerResult{
			MachineID: "machine-1", Action: "ForceRestart", BeforeBootID: "before", AfterBootID: "after", TerminalState: "Ready", Passed: true,
		},
		Validation: &machine_flow_types.ValidationResult{ValidationID: "validation-1", MachineID: "machine-1", TerminalState: "Success", Passed: true},
	}})
	assert.Assert(t, evidence.AuthenticatedAPI.Authenticated)
	assert.Assert(t, evidence.AuthenticatedAPI.Passed)
	assert.Equal(t, evidence.ResourceLifecycle.Power.Status, "passed")
	assert.Equal(t, evidence.AsyncTasks.Status, "passed")
	assert.Equal(t, evidence.Identifiers.Status, "resource_ids_and_transitions")
	assert.Equal(t, len(evidence.Identifiers.OrderedTransitions), 1)
	assert.Assert(t, !hasUnsupportedOperation(evidence.UnsupportedOperations, "power operations"))
	assert.Assert(t, !hasUnsupportedOperation(evidence.UnsupportedOperations, "NICo task transition certification"))
}

func hasUnsupportedOperation(skips []validate_types.LifecycleSkip, operation string) bool {
	for _, skip := range skips {
		if skip.Operation == operation {
			return true
		}
	}
	return false
}

func TestBuildLifecycleEvidenceDoesNotPassPartialReadCoverage(t *testing.T) {
	evidence := buildLifecycleEvidence(runSummary{Readiness: &validate_types.Result{
		Lifecycle: &validate_types.LifecycleResult{Operations: []validate_types.LifecycleOperationResult{
			{Name: "verify-allocations", Method: "GET", Path: "/v2/org/{org}/nico/allocation", StatusCode: 200, Passed: true},
			{Name: "verify-discovered-machines", Method: "GET", Path: "/v2/org/{org}/nico/machine", StatusCode: 200, Passed: true},
		}},
	}})
	assert.Equal(t, evidence.ResourceLifecycle.Allocations.Status, "incomplete")
	assert.Assert(t, strings.Contains(evidence.ResourceLifecycle.Allocations.Reason, "verify-allocation-detail"))
	assert.Equal(t, evidence.DiscoveryAndInventory.Status, "incomplete")
	assert.Assert(t, strings.Contains(evidence.DiscoveryAndInventory.Reason, "verify-machine-detail"))
}

func TestBuildLifecycleEvidenceReportsEmptyCollectionWithoutDetailCoverage(t *testing.T) {
	evidence := buildLifecycleEvidence(runSummary{Readiness: &validate_types.Result{
		Lifecycle: &validate_types.LifecycleResult{Operations: []validate_types.LifecycleOperationResult{
			{Name: "verify-allocations", Method: "GET", StatusCode: 200, ActualTerminal: "count=0", Passed: true},
		}},
	}})
	assert.Equal(t, evidence.ResourceLifecycle.Allocations.Status, "empty_collection_verified")
	assert.Assert(t, strings.Contains(evidence.ResourceLifecycle.Allocations.Reason, "detail was not exercised"))
	assert.Assert(t, !evidence.Certification.FullLifecycleCertified)
}

func TestBuildLifecycleEvidenceRecordsCleanupWithoutClaimingPreservation(t *testing.T) {
	evidence := buildLifecycleEvidence(runSummary{Tasks: []taskSummary{
		{Name: "destroy-nico-rest", Phase: "destroy", Status: "success"},
		{Name: "destroy-nico-lab", Phase: "destroy", Status: "success"},
	}})
	assert.Equal(t, evidence.Cleanup.Status, "task_results_only")
	assert.Equal(t, len(evidence.Cleanup.Tasks), 2)
	assert.Equal(t, evidence.SentinelPreservation.Status, "not_evaluated")
	assert.Equal(t, evidence.CleanRoom.Status, "selected_not_certified")
	assert.Assert(t, !evidence.Certification.FullLifecycleCertified)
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
