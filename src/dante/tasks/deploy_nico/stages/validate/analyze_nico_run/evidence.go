// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package analyze_nico_run

import (
	"fmt"
	"sort"
	"strings"
	"time"

	diagnose_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/diagnose_nico/types"
	validate_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/validate_nico/types"
	machine_flow_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
)

type lifecycleEvidence struct {
	SchemaVersion         string                         `json:"schema_version"`
	ArtifactType          string                         `json:"artifact_type"`
	GeneratedAt           string                         `json:"generated_at"`
	Workflow              string                         `json:"workflow"`
	Environment           evidenceEnvironment            `json:"environment"`
	Deployment            deploymentEvidence             `json:"immutable_deployment"`
	AuthenticatedAPI      authenticatedAPIEvidence       `json:"authenticated_api"`
	Identifiers           identifierEvidence             `json:"identifiers"`
	WorkloadReadiness     *validate_types.Result         `json:"exact_workload_readiness,omitempty"`
	DiscoveryAndInventory discoveryInventoryEvidence     `json:"discovery_and_inventory"`
	ResourceLifecycle     resourceLifecycleEvidence      `json:"resource_lifecycle"`
	AsyncTasks            evidenceAssessment             `json:"nico_tasks_and_task_runs"`
	NegativeLifecycle     evidenceAssessment             `json:"failure_recovery_and_cancellation"`
	UnsupportedOperations []validate_types.LifecycleSkip `json:"unsupported_operations"`
	Cleanup               cleanupEvidence                `json:"granular_cleanup"`
	SentinelPreservation  evidenceAssessment             `json:"sentinel_preservation"`
	CleanRoom             evidenceAssessment             `json:"clean_room"`
	CycleResiduals        cycleResidualEvidence          `json:"cycle_residual_checks"`
	Certification         certificationEvidence          `json:"certification"`
}

type evidenceEnvironment struct {
	Type            string `json:"type"`
	Hostname        string `json:"hostname,omitempty"`
	OperatingSystem string `json:"operating_system,omitempty"`
	Architecture    string `json:"architecture,omitempty"`
	ClusterRuntime  string `json:"cluster_runtime,omitempty"`
	ClusterStatus   string `json:"cluster_status,omitempty"`
}

type deploymentEvidence struct {
	SourceRevision        string                                `json:"source_revision,omitempty"`
	OpenAPIRevision       string                                `json:"openapi_revision,omitempty"`
	SourceRevisionMatches *bool                                 `json:"source_revision_matches,omitempty"`
	RuntimeImages         []validate_types.RuntimeImageIdentity `json:"runtime_images"`
	Configuration         []configurationEvidence               `json:"configuration"`
}

type configurationEvidence struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type authenticatedAPIEvidence struct {
	Authenticated bool                                      `json:"authenticated"`
	Passed        bool                                      `json:"passed"`
	Operations    []validate_types.LifecycleOperationResult `json:"operations"`
	Prerequisites []validate_types.LifecycleOperationResult `json:"prerequisite_assertions"`
}

type identifierEvidence struct {
	Resources          []resourceIdentifier `json:"resources"`
	TaskIDs            []string             `json:"task_ids"`
	TaskRunIDs         []string             `json:"task_run_ids"`
	OrderedTransitions []stateTransition    `json:"ordered_transitions"`
	Status             string               `json:"status"`
	Reason             string               `json:"reason"`
}

type resourceIdentifier struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Operation string `json:"operation"`
}

type stateTransition struct {
	TaskID       string `json:"task_id,omitempty"`
	TaskRunID    string `json:"task_run_id,omitempty"`
	ResourceType string `json:"resource_type,omitempty"`
	ResourceID   string `json:"resource_id,omitempty"`
	State        string `json:"state"`
	Message      string `json:"message,omitempty"`
	ObservedAt   string `json:"observed_at"`
}

type discoveryInventoryEvidence struct {
	Status       string                                    `json:"status"`
	Reason       string                                    `json:"reason"`
	MachineCount int                                       `json:"machine_count"`
	Operations   []validate_types.LifecycleOperationResult `json:"operations"`
	Kubernetes   kubernetesInventoryEvidence               `json:"kubernetes"`
}

type kubernetesInventoryEvidence struct {
	ClusterStatus     string `json:"cluster_status,omitempty"`
	KubernetesVersion string `json:"kubernetes_version,omitempty"`
	Nodes             string `json:"nodes"`
	Pods              string `json:"pods"`
	Deployments       string `json:"deployments"`
	StatefulSets      string `json:"stateful_sets"`
	DaemonSets        string `json:"daemon_sets"`
	HelmReleases      string `json:"helm_releases"`
	PersistentVolumes string `json:"persistent_volume_claims"`
}

type resourceLifecycleEvidence struct {
	Allocations  operationGroup     `json:"allocations"`
	Instances    operationGroup     `json:"instances"`
	Provisioning evidenceAssessment `json:"provisioning"`
	Power        evidenceAssessment `json:"power"`
}

type operationGroup struct {
	Status     string                                    `json:"status"`
	Reason     string                                    `json:"reason"`
	Operations []validate_types.LifecycleOperationResult `json:"operations"`
}

type evidenceAssessment struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type cleanupEvidence struct {
	Status string                `json:"status"`
	Reason string                `json:"reason"`
	Tasks  []cleanupTaskEvidence `json:"tasks"`
}

type cleanupTaskEvidence struct {
	Name         string `json:"name"`
	Status       string `json:"status"`
	DurationMS   int64  `json:"duration_ms"`
	WarningCount int    `json:"warning_count"`
	ErrorCount   int    `json:"error_count"`
}

type cycleResidualEvidence struct {
	FirstCycle  evidenceAssessment `json:"first_cycle"`
	SecondCycle evidenceAssessment `json:"second_cycle"`
}

type certificationEvidence struct {
	Classification         string   `json:"classification"`
	Scope                  string   `json:"scope"`
	Result                 string   `json:"result"`
	Passed                 bool     `json:"passed"`
	FullLifecycleCertified bool     `json:"full_lifecycle_certified"`
	Reasons                []string `json:"reasons"`
	Limitations            []string `json:"limitations"`
}

func buildLifecycleEvidence(summary runSummary) lifecycleEvidence {
	evidence := lifecycleEvidence{
		SchemaVersion: "1.0", ArtifactType: "nico-lifecycle-evidence",
		GeneratedAt: summary.CreatedAt, Workflow: summary.Workflow,
		Environment:           evidenceEnvironment{Type: "unknown"},
		Deployment:            deploymentEvidence{RuntimeImages: make([]validate_types.RuntimeImageIdentity, 0), Configuration: make([]configurationEvidence, 0)},
		AuthenticatedAPI:      authenticatedAPIEvidence{Operations: make([]validate_types.LifecycleOperationResult, 0), Prerequisites: make([]validate_types.LifecycleOperationResult, 0)},
		Identifiers:           identifierEvidence{Resources: make([]resourceIdentifier, 0), TaskIDs: make([]string, 0), TaskRunIDs: make([]string, 0), OrderedTransitions: make([]stateTransition, 0)},
		DiscoveryAndInventory: discoveryInventoryEvidence{Operations: make([]validate_types.LifecycleOperationResult, 0)},
		ResourceLifecycle: resourceLifecycleEvidence{
			Allocations:  operationGroup{Operations: make([]validate_types.LifecycleOperationResult, 0)},
			Instances:    operationGroup{Operations: make([]validate_types.LifecycleOperationResult, 0)},
			Provisioning: notExercised("Provisioning is a mutating operation and is outside the authenticated read-only validation scope."),
			Power:        notExercised("Machine power operations are mutating hardware operations and are outside the authenticated read-only validation scope."),
		},
		AsyncTasks:            notExercised("The read-only suite verifies task-run API visibility but does not launch or poll NICo asynchronous tasks."),
		NegativeLifecycle:     notExercised("Induced failure, retry/recovery, and cancellation require mutating lifecycle operations and are outside the current read-only scope."),
		UnsupportedOperations: make([]validate_types.LifecycleSkip, 0),
		SentinelPreservation:  evidenceAssessment{Status: "not_evaluated", Reason: "No sentinel-preservation result is produced by the current workflow."},
		CleanRoom:             evidenceAssessment{Status: "not_selected", Reason: "No dedicated-lab clean-room reset was selected in this analyzed workflow."},
		CycleResiduals: cycleResidualEvidence{
			FirstCycle:  evidenceAssessment{Status: "not_evaluated", Reason: "This artifact describes one DANTE run and has no prior-cycle residual input."},
			SecondCycle: evidenceAssessment{Status: "not_evaluated", Reason: "A second deploy/destroy cycle was not correlated into this run."},
		},
		Certification: certificationEvidence{
			Classification: "not-certified", Scope: "authenticated read-only NICo API and exact workload readiness",
			Result: "fail", Reasons: make([]string, 0), Limitations: make([]string, 0),
		},
	}

	if summary.SystemSnapshot != nil {
		evidence.Environment.Hostname = summary.SystemSnapshot.Hostname
		evidence.Environment.OperatingSystem = summary.SystemSnapshot.OperatingSystem
		evidence.Environment.Architecture = summary.SystemSnapshot.Architecture
		evidence.Environment.ClusterRuntime = summary.SystemSnapshot.ClusterRuntime
		evidence.Environment.ClusterStatus = summary.SystemSnapshot.ClusterStatus
	}
	if summary.Inventory != nil {
		evidence.Deployment.SourceRevision = summary.Inventory.SourceRevision
		for _, image := range summary.Inventory.ContainerImages {
			evidence.Deployment.RuntimeImages = append(evidence.Deployment.RuntimeImages, validate_types.RuntimeImageIdentity{
				Namespace: image.Namespace, Pod: image.Pod, Container: image.Container, Image: image.Image, ImageID: image.ImageID,
			})
		}
		evidence.Deployment.Configuration = configurationEvidenceFromInventory(summary.Inventory)
		evidence.DiscoveryAndInventory.Kubernetes = kubernetesInventoryFromResult(summary.Inventory)
	}
	if summary.Readiness != nil {
		if summary.Readiness.Deployment != nil {
			deployment := summary.Readiness.Deployment
			if deployment.SourceRevision != "" {
				evidence.Deployment.SourceRevision = deployment.SourceRevision
			}
			if deployment.OpenAPIRevision != "" {
				evidence.Deployment.OpenAPIRevision = deployment.OpenAPIRevision
			}
			evidence.Deployment.SourceRevisionMatches = deployment.SourceRevisionMatches
			if len(deployment.RuntimeImages) > 0 {
				evidence.Deployment.RuntimeImages = append(evidence.Deployment.RuntimeImages[:0], deployment.RuntimeImages...)
			}
		}
		if summary.Readiness.Lifecycle != nil {
			lifecycle := summary.Readiness.Lifecycle
			if lifecycle.EnvironmentType != "" {
				evidence.Environment.Type = lifecycle.EnvironmentType
			}
			evidence.AuthenticatedAPI.Authenticated = lifecycle.Authenticated
			evidence.AuthenticatedAPI.Passed = lifecycle.Passed
			evidence.DiscoveryAndInventory.MachineCount = lifecycle.MachineCount
			evidence.UnsupportedOperations = append(evidence.UnsupportedOperations, lifecycle.Skipped...)
			for _, operation := range lifecycle.Operations {
				if operation.Method == "GET" || operation.Method == "POST" {
					evidence.AuthenticatedAPI.Operations = append(evidence.AuthenticatedAPI.Operations, operation)
				} else {
					evidence.AuthenticatedAPI.Prerequisites = append(evidence.AuthenticatedAPI.Prerequisites, operation)
				}
				if operation.ResourceID != "" {
					evidence.Identifiers.Resources = append(evidence.Identifiers.Resources, resourceIdentifier{
						Type: operation.ResourceType, ID: operation.ResourceID, Operation: operation.Name,
					})
				}
				classifyLifecycleOperation(&evidence, operation)
			}
			if lifecycle.Certification != "" {
				evidence.Certification.Classification = lifecycle.Certification
			}
		}
	}
	if summary.Readiness != nil {
		readiness := *summary.Readiness
		readiness.APIURL = ""
		readiness.APIStatusCode = 0
		readiness.APIDurationMS = 0
		readiness.Deployment = nil
		readiness.Lifecycle = nil
		evidence.WorkloadReadiness = &readiness
	}
	for _, task := range summary.Tasks {
		if task.InvocationID == "" {
			continue
		}
		evidence.Identifiers.TaskIDs = append(evidence.Identifiers.TaskIDs, task.InvocationID)
		for _, attempt := range task.Attempts {
			runID := fmt.Sprintf("%s:attempt:%d", task.InvocationID, attempt.Attempt)
			evidence.Identifiers.TaskRunIDs = append(evidence.Identifiers.TaskRunIDs, runID)
			if attempt.StartedAt != "" {
				evidence.Identifiers.OrderedTransitions = append(evidence.Identifiers.OrderedTransitions, stateTransition{TaskID: task.InvocationID, TaskRunID: runID, State: "running", ObservedAt: attempt.StartedAt})
			}
			observedAt := attempt.EndedAt
			if observedAt == "" {
				observedAt = summary.CreatedAt
			}
			evidence.Identifiers.OrderedTransitions = append(evidence.Identifiers.OrderedTransitions, stateTransition{TaskID: task.InvocationID, TaskRunID: runID, State: attempt.Status, ObservedAt: observedAt})
		}
	}
	powerExercised, asyncExercised := addMachineFlowEvidence(&evidence, summary.MachineFlow)
	if summary.MachineFlow != nil {
		if len(evidence.Identifiers.OrderedTransitions) > 0 {
			evidence.Identifiers.Status = "resource_ids_and_transitions"
			evidence.Identifiers.Reason = "DANTE workflow transitions and NICo resource IDs with task-owned state observations are recorded for the VM-backed Machine flow."
		} else {
			evidence.Identifiers.Status = "resource_ids_only"
			evidence.Identifiers.Reason = "Resource IDs from the VM-backed Machine flow are recorded; no ordered transition evidence was supplied."
		}
	} else {
		evidence.Identifiers.Status = "dante_lifecycle_collected"
		evidence.Identifiers.Reason = "DANTE workflow invocation IDs, attempt IDs, and ordered engine transitions are recorded. NICo asynchronous task IDs remain outside read-only validation because no NICo task was launched."
	}
	finalizeOperationGroup(&evidence.ResourceLifecycle.Allocations, []string{"verify-allocations", "verify-allocation-detail"}, "Authenticated allocation collection and detail reads were not completed.")
	finalizeOperationGroup(&evidence.ResourceLifecycle.Instances, []string{"verify-instances", "verify-instance-detail"}, "Authenticated instance collection and detail reads were not completed.")
	finalizeDiscovery(&evidence.DiscoveryAndInventory)
	evidence.Cleanup = cleanupEvidenceFromTasks(summary.Tasks)
	if hasTask(summary.Tasks, "destroy-nico-lab") {
		evidence.CleanRoom = evidenceAssessment{Status: "selected_not_certified", Reason: "The clean-room task was selected, but this artifact does not independently establish dedicated-lab ownership or sentinel preservation."}
	}
	appendStandardUnsupported(&evidence.UnsupportedOperations, powerExercised, asyncExercised)
	finalizeCertification(&evidence, summary)
	return evidence
}

func notExercised(reason string) evidenceAssessment {
	return evidenceAssessment{Status: "not_exercised", Reason: reason}
}

func classifyLifecycleOperation(evidence *lifecycleEvidence, operation validate_types.LifecycleOperationResult) {
	switch operation.Name {
	case "verify-registered-sites", "verify-site-topology", "verify-expected-machine-inventory", "verify-discovered-machines", "verify-machine-detail":
		evidence.DiscoveryAndInventory.Operations = append(evidence.DiscoveryAndInventory.Operations, operation)
	case "verify-allocations", "verify-allocation-detail":
		evidence.ResourceLifecycle.Allocations.Operations = append(evidence.ResourceLifecycle.Allocations.Operations, operation)
	case "verify-instances", "verify-instance-detail":
		evidence.ResourceLifecycle.Instances.Operations = append(evidence.ResourceLifecycle.Instances.Operations, operation)
	}
}

func addMachineFlowEvidence(evidence *lifecycleEvidence, result *machine_flow_types.Result) (bool, bool) {
	if result == nil {
		return false, false
	}
	hadAuthenticatedEvidence := evidence.AuthenticatedAPI.Authenticated || len(evidence.AuthenticatedAPI.Operations) > 0
	flowAuthenticated := false
	flowAPIPassed := true
	flowAPICount := 0
	for _, operation := range result.Operations {
		converted := machineFlowOperationEvidence(operation)
		switch operation.Method {
		case "GET", "POST", "PATCH", "DELETE":
			flowAPICount++
			flowAPIPassed = flowAPIPassed && operation.Passed
			evidence.AuthenticatedAPI.Operations = append(evidence.AuthenticatedAPI.Operations, converted)
		default:
			evidence.AuthenticatedAPI.Prerequisites = append(evidence.AuthenticatedAPI.Prerequisites, converted)
		}
		if operation.Name == "authenticate-machine-flow" && operation.Passed {
			flowAuthenticated = true
		}
		if operation.ResourceID != "" {
			appendResourceIdentifier(&evidence.Identifiers, operation.ResourceType, operation.ResourceID, operation.Name)
		}
	}
	if flowAuthenticated {
		evidence.AuthenticatedAPI.Authenticated = true
	}
	if flowAPICount > 0 {
		if hadAuthenticatedEvidence {
			evidence.AuthenticatedAPI.Passed = evidence.AuthenticatedAPI.Passed && flowAPIPassed
		} else {
			evidence.AuthenticatedAPI.Passed = flowAuthenticated && flowAPIPassed
		}
	}
	for _, expected := range result.ExpectedMachines {
		appendResourceIdentifier(&evidence.Identifiers, "expected-machine", expected.ID, "exercise-nico-machine-flow")
		appendResourceIdentifier(&evidence.Identifiers, "machine", expected.MachineID, "expected-machine-association")
	}
	for _, dpu := range result.DPUAgents {
		appendResourceIdentifier(&evidence.Identifiers, "dpu-machine", dpu.MachineID, "dpu-agent-enrollment")
	}
	for _, transition := range result.Transitions {
		evidence.Identifiers.OrderedTransitions = append(evidence.Identifiers.OrderedTransitions, stateTransition{
			ResourceType: transition.ResourceType, ResourceID: transition.ResourceID,
			State: transition.State, Message: transition.Message,
			ObservedAt: transition.ObservedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	powerExercised := result.Power != nil
	if result.Power != nil {
		status := "failed"
		if result.Power.Passed {
			status = "passed"
		}
		evidence.ResourceLifecycle.Power = evidenceAssessment{
			Status: status,
			Reason: fmt.Sprintf("NICo %s was submitted once for Machine %s; host boot identity changed from %s to %s and NICo reached %s.",
				result.Power.Action, result.Power.MachineID, result.Power.BeforeBootID, result.Power.AfterBootID, result.Power.TerminalState),
		}
	}
	asyncExercised := result.Validation != nil
	if result.Validation != nil {
		status := "failed"
		if result.Validation.Passed {
			status = "passed"
		}
		evidence.AsyncTasks = evidenceAssessment{
			Status: status,
			Reason: fmt.Sprintf("On-demand Machine validation %s for Machine %s was launched once and polled to %s.", result.Validation.ValidationID, result.Validation.MachineID, result.Validation.TerminalState),
		}
		appendResourceIdentifier(&evidence.Identifiers, "machine-validation-run", result.Validation.ValidationID, "start-machine-validation")
	}
	if result.Passed {
		evidence.Certification.Scope = "authenticated NICo API, exact workload readiness, and VM-backed Machine power and validation flow"
	}
	return powerExercised, asyncExercised
}

func machineFlowOperationEvidence(operation machine_flow_types.OperationResult) validate_types.LifecycleOperationResult {
	return validate_types.LifecycleOperationResult{
		Name: operation.Name, Method: operation.Method, Path: operation.Path,
		StatusCode: operation.StatusCode, DurationMS: operation.DurationMS,
		ResourceType: operation.ResourceType, ResourceID: operation.ResourceID,
		ExpectedTerminal: append([]string(nil), operation.ExpectedTerminal...),
		ActualTerminal:   operation.ActualTerminal, Passed: operation.Passed, Message: operation.Message,
	}
}

func appendResourceIdentifier(identifiers *identifierEvidence, resourceType, id, operation string) {
	if id == "" {
		return
	}
	for _, existing := range identifiers.Resources {
		if existing.Type == resourceType && existing.ID == id && existing.Operation == operation {
			return
		}
	}
	identifiers.Resources = append(identifiers.Resources, resourceIdentifier{Type: resourceType, ID: id, Operation: operation})
}

func finalizeOperationGroup(group *operationGroup, required []string, incompleteReason string) {
	if len(group.Operations) == 0 {
		group.Status, group.Reason = "not_observed", incompleteReason
		return
	}
	for _, operation := range group.Operations {
		if !operation.Passed {
			group.Status, group.Reason = "failed", operation.Message
			return
		}
	}
	if missing := missingOperationNames(group.Operations, required); len(missing) > 0 {
		if len(required) == 2 && len(missing) == 1 && missing[0] == required[1] {
			for _, operation := range group.Operations {
				if operation.Name == required[0] && operation.StatusCode == 200 && operation.ActualTerminal == "count=0" {
					group.Status = "empty_collection_verified"
					group.Reason = "Authenticated collection read passed with no resources; selected-resource detail was not exercised."
					return
				}
			}
		}
		group.Status = "incomplete"
		group.Reason = fmt.Sprintf("%s Missing operations: %s.", incompleteReason, strings.Join(missing, ", "))
		return
	}
	group.Status = "read_only_passed"
	group.Reason = "Collection and selected-resource detail reads passed; no resources were created, changed, or deleted."
}

func finalizeDiscovery(discovery *discoveryInventoryEvidence) {
	if len(discovery.Operations) == 0 {
		discovery.Status = "not_observed"
		discovery.Reason = "Discovery and inventory APIs were not completed."
		return
	}
	for _, operation := range discovery.Operations {
		if !operation.Passed {
			discovery.Status, discovery.Reason = "failed", operation.Message
			return
		}
	}
	required := []string{"verify-registered-sites", "verify-site-topology", "verify-expected-machine-inventory", "verify-discovered-machines", "verify-machine-detail"}
	if missing := missingOperationNames(discovery.Operations, required); len(missing) > 0 {
		discovery.Status = "incomplete"
		discovery.Reason = fmt.Sprintf("Discovery and inventory API coverage is incomplete. Missing operations: %s.", strings.Join(missing, ", "))
		return
	}
	discovery.Status = "read_only_passed"
	discovery.Reason = "Expected and discovered inventory presence checks passed; temporal inventory convergence was not polled."
}

func missingOperationNames(operations []validate_types.LifecycleOperationResult, required []string) []string {
	observed := make(map[string]bool, len(operations))
	for _, operation := range operations {
		observed[operation.Name] = true
	}
	missing := make([]string, 0)
	for _, name := range required {
		if !observed[name] {
			missing = append(missing, name)
		}
	}
	return missing
}

func cleanupEvidenceFromTasks(tasks []taskSummary) cleanupEvidence {
	cleanup := cleanupEvidence{Status: "not_exercised", Reason: "No destroy tasks were recorded in this analyzed workflow.", Tasks: make([]cleanupTaskEvidence, 0)}
	for _, task := range tasks {
		if task.Phase == "destroy" {
			cleanup.Tasks = append(cleanup.Tasks, cleanupTaskEvidence{
				Name: task.Name, Status: task.Status, DurationMS: task.DurationMS,
				WarningCount: task.WarningCount, ErrorCount: task.ErrorCount,
			})
		}
	}
	if len(cleanup.Tasks) == 0 {
		return cleanup
	}
	cleanup.Status = "task_results_only"
	cleanup.Reason = "Destroy task outcomes are recorded, but deletion boundaries and unrelated-resource preservation require separate sentinel evidence."
	for _, task := range cleanup.Tasks {
		if task.Status == "failed" {
			cleanup.Status = "failed"
			cleanup.Reason = fmt.Sprintf("Cleanup task %s failed.", task.Name)
			break
		}
	}
	return cleanup
}

func hasTask(tasks []taskSummary, name string) bool {
	for _, task := range tasks {
		if task.Name == name {
			return true
		}
	}
	return false
}

func appendStandardUnsupported(skips *[]validate_types.LifecycleSkip, powerExercised, asyncExercised bool) {
	standard := []validate_types.LifecycleSkip{
		{Operation: "allocation mutation", Reason: "The selected validation scope permits allocation reads only."},
		{Operation: "instance mutation", Reason: "The selected validation scope permits instance reads only."},
		{Operation: "provisioning", Reason: "Provisioning changes resource state and is outside the read-only validation scope."},
		{Operation: "failure retry and cancellation", Reason: "Negative lifecycle orchestration is outside the current read-only validation scope."},
	}
	if !powerExercised {
		standard = append(standard, validate_types.LifecycleSkip{Operation: "power operations", Reason: "Power operations change hardware state and are outside the read-only validation scope."})
	}
	if !asyncExercised {
		standard = append(standard, validate_types.LifecycleSkip{Operation: "NICo task transition certification", Reason: "No asynchronous NICo task is launched by the read-only validation suite."})
	}
	filtered := (*skips)[:0]
	for _, skip := range *skips {
		if powerExercised && skip.Operation == "power operations" {
			continue
		}
		if asyncExercised && skip.Operation == "NICo task transition certification" {
			continue
		}
		filtered = append(filtered, skip)
	}
	*skips = filtered
	existing := make(map[string]bool, len(*skips))
	for _, skip := range *skips {
		existing[skip.Operation] = true
	}
	for _, skip := range standard {
		if !existing[skip.Operation] {
			*skips = append(*skips, skip)
		}
	}
}

func finalizeCertification(evidence *lifecycleEvidence, summary runSummary) {
	reasons := make([]string, 0)
	if summary.FailureCount > 0 {
		reasons = append(reasons, fmt.Sprintf("%d DANTE workflow tasks failed", summary.FailureCount))
	}
	if evidence.WorkloadReadiness == nil || !evidence.WorkloadReadiness.Passed {
		reasons = append(reasons, "exact NICo workload readiness did not pass")
	}
	if summary.Readiness == nil || summary.Readiness.Lifecycle == nil || !summary.Readiness.Lifecycle.Passed || !summary.Readiness.Lifecycle.Authenticated {
		reasons = append(reasons, "authenticated read-only NICo API validation did not pass")
	}
	if evidence.Deployment.SourceRevision == "" || len(evidence.Deployment.RuntimeImages) == 0 || evidence.Deployment.SourceRevisionMatches == nil || !*evidence.Deployment.SourceRevisionMatches {
		reasons = append(reasons, "immutable NICo source and runtime image correlation is incomplete")
	}
	evidence.Certification.Reasons = reasons
	evidence.Certification.Passed = len(reasons) == 0
	if evidence.Certification.Passed {
		evidence.Certification.Result = "pass"
	} else {
		evidence.Certification.Result = "fail"
	}
	evidence.Certification.FullLifecycleCertified = false
	if len(evidence.UnsupportedOperations) > 0 {
		evidence.Certification.Limitations = append(evidence.Certification.Limitations,
			"Full lifecycle certification is not claimed because mutating, async, negative, cleanup-preservation, and repeated-cycle paths were not all exercised.")
	}
}

func configurationEvidenceFromInventory(inventory *diagnose_types.Result) []configurationEvidence {
	result := make([]configurationEvidence, 0, len(inventory.ConfigurationVersions))
	for _, configuration := range inventory.ConfigurationVersions {
		result = append(result, configurationEvidence{Path: configuration.Path, SHA256: configuration.SHA256})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result
}

func kubernetesInventoryFromResult(inventory *diagnose_types.Result) kubernetesInventoryEvidence {
	return kubernetesInventoryEvidence{
		ClusterStatus: inventory.ClusterStatus, KubernetesVersion: inventory.KubernetesVersion,
		Nodes:             fmt.Sprintf("%d/%d ready", inventory.ReadyNodeCount, inventory.NodeCount),
		Pods:              fmt.Sprintf("%d/%d running or completed", inventory.RunningPodCount+inventory.CompletedPodCount, inventory.PodCount),
		Deployments:       fmt.Sprintf("%d/%d ready", inventory.ReadyDeploymentCount, inventory.DeploymentCount),
		StatefulSets:      fmt.Sprintf("%d/%d ready", inventory.ReadyStatefulSetCount, inventory.StatefulSetCount),
		DaemonSets:        fmt.Sprintf("%d/%d ready", inventory.ReadyDaemonSetCount, inventory.DaemonSetCount),
		HelmReleases:      fmt.Sprintf("%d/%d deployed", inventory.DeployedHelmReleaseCount, inventory.HelmReleaseCount),
		PersistentVolumes: fmt.Sprintf("%d/%d bound", inventory.BoundPVCCount, inventory.PVCCount),
	}
}

func lifecycleEvidenceAssessments(evidence lifecycleEvidence) [][]string {
	return [][]string{
		{"NICo tasks and task-runs", evidence.AsyncTasks.Status, evidence.AsyncTasks.Reason},
		{"Failure, recovery, and cancellation", evidence.NegativeLifecycle.Status, evidence.NegativeLifecycle.Reason},
		{"Granular cleanup", evidence.Cleanup.Status, evidence.Cleanup.Reason},
		{"Sentinel preservation", evidence.SentinelPreservation.Status, evidence.SentinelPreservation.Reason},
		{"Clean-room reset", evidence.CleanRoom.Status, evidence.CleanRoom.Reason},
		{"First-cycle residual check", evidence.CycleResiduals.FirstCycle.Status, evidence.CycleResiduals.FirstCycle.Reason},
		{"Second-cycle residual check", evidence.CycleResiduals.SecondCycle.Status, evidence.CycleResiduals.SecondCycle.Reason},
	}
}

func lifecycleEvidenceSkipRows(skips []validate_types.LifecycleSkip) [][]string {
	rows := make([][]string, 0, len(skips))
	for _, skip := range skips {
		rows = append(rows, []string{skip.Operation, skip.Reason})
	}
	return rows
}

func certificationReasonText(certification certificationEvidence) string {
	if len(certification.Reasons) == 0 {
		return "None"
	}
	return strings.Join(certification.Reasons, "; ")
}

func certificationLimitationText(certification certificationEvidence) string {
	if len(certification.Limitations) == 0 {
		return "None"
	}
	return strings.Join(certification.Limitations, "; ")
}
