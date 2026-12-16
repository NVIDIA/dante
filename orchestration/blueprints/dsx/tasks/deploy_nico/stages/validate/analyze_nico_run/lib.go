// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package analyze_nico_run

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	tasklifecycle "github.com/nvidia/dante/src/dante/pkg/task_lifecycle"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/analyze_nico_run/types"
	diagnose_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/diagnose_nico/types"
	validate_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/validate_nico/types"
	machine_flow_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
	"gopkg.in/yaml.v3"
)

const (
	stageName = "analyze-nico-run"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

type actionEntry struct {
	Level     string `json:"level"`
	Message   string `json:"message"`
	Timestamp string `json:"timestamp"`
}

type taskLog struct {
	StartedAt time.Time                `json:"started_at"`
	ActionLog map[string][]actionEntry `json:"action_log"`
}

type taskSummary struct {
	Sequence       int            `json:"sequence"`
	Name           string         `json:"name"`
	Phase          string         `json:"phase"`
	Status         string         `json:"status"`
	InvocationID   string         `json:"invocation_id"`
	Occurrence     int            `json:"occurrence"`
	StartedAt      string         `json:"started_at,omitempty"`
	EndedAt        string         `json:"ended_at,omitempty"`
	DurationMS     int64          `json:"duration_ms"`
	WarningCount   int            `json:"warning_count"`
	ErrorCount     int            `json:"error_count"`
	Attempts       []taskAttempt  `json:"attempts"`
	ResolvedInputs map[string]any `json:"resolved_inputs"`
	EvidenceRefs   []string       `json:"evidence_refs"`
	Highlights     []string       `json:"highlights,omitempty"`
}

type taskAttempt struct {
	Attempt    int    `json:"attempt"`
	Status     string `json:"status"`
	StartedAt  string `json:"started_at,omitempty"`
	EndedAt    string `json:"ended_at,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	Reason     string `json:"reason,omitempty"`
	Error      string `json:"error,omitempty"`
}

type telemetrySummary struct {
	MetricsStatus string `json:"metrics_status"`
	MetricsRef    string `json:"metrics_ref,omitempty"`
	TracesStatus  string `json:"traces_status"`
	TracesReason  string `json:"traces_reason"`
}

type runSummary struct {
	SchemaVersion     string                         `json:"schema_version"`
	Title             string                         `json:"title"`
	Workflow          string                         `json:"workflow"`
	CreatedAt         string                         `json:"created_at"`
	TaskCount         int                            `json:"task_count"`
	SuccessCount      int                            `json:"success_count"`
	WarningCount      int                            `json:"warning_count"`
	FailureCount      int                            `json:"failure_count"`
	SkippedCount      int                            `json:"skipped_count"`
	UnknownCount      int                            `json:"unknown_count"`
	TotalDurationMS   int64                          `json:"total_duration_ms"`
	Tasks             []taskSummary                  `json:"tasks"`
	RunID             string                         `json:"run_id"`
	Telemetry         telemetrySummary               `json:"telemetry"`
	Inventory         *diagnose_types.Result         `json:"inventory,omitempty"`
	Readiness         *validate_types.Result         `json:"readiness,omitempty"`
	MachineFlow       *machine_flow_types.Result     `json:"machine_flow,omitempty"`
	LifecycleEvidence *lifecycleEvidence             `json:"lifecycle_evidence"`
	SystemSnapshot    *nico_lab.SystemSnapshotResult `json:"system_snapshot,omitempty"`
	Findings          []string                       `json:"findings"`
}

// Run executes the analyze-nico-run stage: Builds a NICo-only lifecycle
// summary for the Visualizer Analysis tab. It records its result on
// prior.AnalyzeNicoRun so later stages can consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.AnalyzeNicoRun, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	analysisDir := strings.TrimSpace(t.conf.OutputDir)
	if analysisDir == "" {
		reportDir := strings.TrimSpace(t.workflowConf.Global.Reporter.File.Directory)
		if reportDir == "" {
			return fmt.Errorf("%s requires an active file reporter directory or output_dir", stageName)
		}
		analysisDir = filepath.Join(filepath.Dir(reportDir), "analysis")
	}
	if err := os.MkdirAll(analysisDir, 0755); err != nil {
		return fmt.Errorf("create NICo analysis directory: %w", err)
	}

	summary, err := t.buildSummary(prior)
	if err != nil {
		return err
	}
	includeSnapshot := t.conf.IncludeSystemSnapshot == nil || *t.conf.IncludeSystemSnapshot
	includeArtifacts := t.conf.IncludeSystemArtifacts == nil || *t.conf.IncludeSystemArtifacts
	if includeSnapshot || includeArtifacts {
		sshClient, closeSSH, connectErr := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
		if connectErr != nil {
			return connectErr
		}
		client := nico_lab.NewClient(sshClient).WithKubeconfig(t.workflowConf.K8s.KubeConfigPath)
		if includeSnapshot {
			snapshot, snapshotErr := client.CaptureSystemSnapshot(nico_lab.SystemSnapshotRequest{
				RegistryName: t.conf.RegistryName,
			})
			if snapshotErr != nil {
				closeSSH()
				return snapshotErr
			}
			summary.SystemSnapshot = &snapshot
		}
		if includeArtifacts {
			artifacts, artifactErr := client.CaptureSystemArtifacts()
			if artifactErr != nil {
				closeSSH()
				return artifactErr
			}
			if artifactErr := writeSystemArtifacts(filepath.Join(analysisDir, "system"), artifacts.Files); artifactErr != nil {
				closeSSH()
				return artifactErr
			}
		}
		closeSSH()
	}
	evidence := buildLifecycleEvidence(summary)
	summary.LifecycleEvidence = &evidence
	summary.Findings = deriveFindings(summary)
	logsDir := filepath.Join(analysisDir, "logs")
	telemetryDir := filepath.Join(analysisDir, "telemetry")
	if err := os.MkdirAll(logsDir, 0755); err != nil {
		return fmt.Errorf("create NICo analysis logs directory: %w", err)
	}
	if err := os.WriteFile(filepath.Join(logsDir, "selected-task-log.json"), []byte(log.GetReport()), 0644); err != nil {
		return fmt.Errorf("write sanitized NICo task log snapshot: %w", err)
	}
	metricsPath := ""
	if boolValue(t.conf.IncludeMetrics, true) {
		if err := os.MkdirAll(telemetryDir, 0755); err != nil {
			return fmt.Errorf("create NICo analysis telemetry directory: %w", err)
		}
		exportedStats, exportErr := stats.Export(context.Background())
		if exportErr != nil {
			return fmt.Errorf("export DANTE metrics for NICo analysis: %w", exportErr)
		}
		metricsPath = filepath.Join(telemetryDir, "metrics.json")
		if err := os.WriteFile(metricsPath, []byte(exportedStats), 0644); err != nil {
			return fmt.Errorf("write NICo metrics snapshot: %w", err)
		}
		summary.Telemetry.MetricsStatus = "collected"
		summary.Telemetry.MetricsRef = "telemetry/metrics.json"
	} else {
		summary.Telemetry.MetricsStatus = "disabled"
	}

	summaryJSON := filepath.Join(analysisDir, "run-summary.json")
	summaryHTML := filepath.Join(analysisDir, "run-summary.html")
	lifecycleEvidence := filepath.Join(analysisDir, "nico-lifecycle-evidence.json")
	if err := writeJSON(lifecycleEvidence, summary.LifecycleEvidence); err != nil {
		return err
	}
	manifestPath := filepath.Join(analysisDir, "manifest.json")
	bundleCheckPath := filepath.Join(analysisDir, "bundle-check.json")
	if err := writeJSON(summaryJSON, summary); err != nil {
		return err
	}
	if err := os.WriteFile(summaryHTML, []byte(renderHTML(summary)), 0644); err != nil {
		return fmt.Errorf("write NICo analysis HTML: %w", err)
	}
	if err := redactBundle(analysisDir, t.workflowConf.GetStringsToMask()); err != nil {
		return fmt.Errorf("redact NICo analysis bundle: %w", err)
	}
	manifest, err := buildPortableManifest(analysisDir, summary)
	if err != nil {
		return err
	}
	if err := writeJSON(manifestPath, manifest); err != nil {
		return err
	}
	required := []string{"manifest.json", "run-summary.json", "run-summary.html", "nico-lifecycle-evidence.json", "logs/selected-task-log.json"}
	if metricsPath != "" {
		required = append(required, "telemetry/metrics.json")
	}
	check := checkBundle(analysisDir, required)
	if err := writeJSON(bundleCheckPath, check); err != nil {
		return err
	}
	systemDir := filepath.Join(analysisDir, "system")
	prior.AnalyzeNicoRun = &types.Result{
		AnalysisDirectory: analysisDir, Manifest: manifestPath, SummaryJSON: summaryJSON, SummaryHTML: summaryHTML,
		SystemDirectory: systemDir, SystemArtifactCount: countFiles(systemDir),
		TaskCount: summary.TaskCount, SuccessCount: summary.SuccessCount, FailureCount: summary.FailureCount,
		SkippedCount: summary.SkippedCount, TotalDurationMS: summary.TotalDurationMS,
		LifecycleEvidenceJSON: lifecycleEvidence,
		BundleCheckJSON:       bundleCheckPath, MetricsJSON: metricsPath,
	}
	log.Notice("NICo lifecycle analysis is ready", "analysis_dir", analysisDir, "tasks", summary.TaskCount,
		"succeeded", summary.SuccessCount, "warnings", summary.WarningCount, "failed", summary.FailureCount, "bundle_check", check.Status)
	if check.Status == "unsafe" {
		return fmt.Errorf("NICo analysis bundle failed secret scan; see %s", bundleCheckPath)
	}
	if check.Status == "incomplete" {
		return fmt.Errorf("NICo analysis bundle is incomplete; see %s", bundleCheckPath)
	}
	return nil
}

func boolValue(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func writeSystemArtifacts(root string, files map[string][]byte) error {
	for name, content := range files {
		cleanName := filepath.Clean(name)
		if cleanName == "." || filepath.IsAbs(cleanName) || cleanName == ".." || strings.HasPrefix(cleanName, ".."+string(filepath.Separator)) {
			return fmt.Errorf("invalid NICo system artifact path %q", name)
		}
		artifactPath := filepath.Join(root, cleanName)
		if err := os.MkdirAll(filepath.Dir(artifactPath), 0755); err != nil {
			return fmt.Errorf("create NICo system artifact directory: %w", err)
		}
		if err := os.WriteFile(artifactPath, content, 0644); err != nil {
			return fmt.Errorf("write NICo system artifact %s: %w", name, err)
		}
	}
	return nil
}

func countFiles(root string) int {
	count := 0
	_ = filepath.Walk(root, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			count++
		}
		return nil
	})
	return count
}

func (t stage) buildSummary(prior *stages.Results) (runSummary, error) {
	var logs map[string]taskLog
	if err := json.Unmarshal([]byte(log.GetReport()), &logs); err != nil {
		return runSummary{}, fmt.Errorf("decode DANTE action log for NICo analysis: %w", err)
	}
	title := strings.TrimSpace(t.conf.Title)
	if title == "" {
		title = "NICo Full Lifecycle Run Analysis"
	}
	summary := runSummary{
		SchemaVersion: "2.0", Title: title, Workflow: t.workflowConf.WorkflowName,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Tasks: make([]taskSummary, 0),
		RunID: runID(t.workflowConf), Inventory: prior.DiagnoseNico, Readiness: prior.ValidateNico,
		MachineFlow: prior.ExerciseNicoMachineFlow,
		Telemetry:   telemetrySummary{TracesStatus: "not_collected", TracesReason: "DANTE exports spans to a configured OTLP collector but does not retain a local span snapshot."},
	}
	events := tasklifecycle.Snapshot()
	occurrences := map[string]int{}
	for index, invocation := range t.workflowConf.Workflows[t.workflowConf.WorkflowName] {
		if invocation.Name == stageName {
			continue
		}
		occurrences[invocation.Name]++
		resolvedInputs, resolveErr := t.resolvedInputs(invocation)
		if resolveErr != nil {
			return runSummary{}, resolveErr
		}
		entry := summarizeTaskWithLifecycle(index+1, occurrences[invocation.Name], invocation.Name, logs[invocation.Name], events)
		entry.ResolvedInputs = resolvedInputs
		entry.EvidenceRefs = evidenceReferences(invocation.Name)
		summary.Tasks = append(summary.Tasks, entry)
		summary.TotalDurationMS += entry.DurationMS
		switch entry.Status {
		case "success":
			summary.SuccessCount++
		case "warning":
			summary.WarningCount++
		case "failed":
			summary.FailureCount++
		case "skipped":
			summary.SkippedCount++
		default:
			summary.UnknownCount++
		}
	}
	summary.TaskCount = len(summary.Tasks)
	return summary, nil
}

func runID(conf tasks.WorkflowConfig) string {
	if value := strings.TrimSpace(conf.RunTimestamp); value != "" {
		return value
	}
	if value := strings.TrimSpace(conf.ReportDir); value != "" {
		return filepath.Base(value)
	}
	return strings.TrimSpace(conf.WorkflowName)
}

func (t stage) resolvedInputs(invocation tasks.TaskInvocation) (map[string]any, error) {
	stepConfig, err := t.workflowConf.WithTaskInvocationConfig(invocation)
	if err != nil {
		return nil, fmt.Errorf("resolve inputs for %s: %w", invocation.Name, err)
	}
	raw, err := yaml.Marshal(stepConfig.Tasks)
	if err != nil {
		return nil, fmt.Errorf("encode resolved inputs for %s: %w", invocation.Name, err)
	}
	values := map[string]any{}
	if err := yaml.Unmarshal(raw, &values); err != nil {
		return nil, fmt.Errorf("decode resolved inputs for %s: %w", invocation.Name, err)
	}
	resolved, _ := values[invocation.Name].(map[string]any)
	return redactStructuredMap(resolved), nil
}

func redactStructuredMap(values map[string]any) map[string]any {
	out := make(map[string]any, len(values))
	for key, value := range values {
		lower := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
		if strings.Contains(lower, "password") || strings.Contains(lower, "secret") || strings.Contains(lower, "token") ||
			strings.Contains(lower, "credential") || strings.Contains(lower, "api_key") || strings.Contains(lower, "private_key") || lower == "authorization" {
			out[key] = "<redacted>"
			continue
		}
		switch typed := value.(type) {
		case map[string]any:
			out[key] = redactStructuredMap(typed)
		case []any:
			redacted := make([]any, len(typed))
			for i, item := range typed {
				if child, ok := item.(map[string]any); ok {
					redacted[i] = redactStructuredMap(child)
				} else {
					redacted[i] = item
				}
			}
			out[key] = redacted
		default:
			out[key] = value
		}
	}
	return out
}

func evidenceReferences(name string) []string {
	refs := []string{"logs/selected-task-log.json#/" + name}
	switch name {
	case "diagnose-nico":
		refs = append(refs, "run-summary.json#/inventory")
	case "validate-nico":
		refs = append(refs, "run-summary.json#/readiness", "nico-lifecycle-evidence.json#/authenticated_api")
	default:
		if strings.HasPrefix(name, "destroy-") {
			refs = append(refs, "nico-lifecycle-evidence.json#/granular_cleanup")
		}
	}
	return refs
}

func summarizeTaskWithLifecycle(sequence, occurrence int, name string, bucket taskLog, events []tasklifecycle.Event) taskSummary {
	entry := summarizeTask(sequence, name, bucket)
	entry.Occurrence = occurrence
	entry.Attempts = make([]taskAttempt, 0)
	matching := make([]tasklifecycle.Event, 0)
	for _, event := range events {
		if event.TaskName == name && event.State.InvocationIndex == sequence && event.State.Occurrence == occurrence {
			matching = append(matching, event)
		}
	}
	if len(matching) == 0 {
		entry.InvocationID = fmt.Sprintf("%s:%d:%d:%s", "legacy", sequence, occurrence, name)
		return entry
	}
	entry.InvocationID = matching[0].State.InvocationID
	entry.Status = "running"
	entry.DurationMS = 0
	entry.StartedAt = ""
	entry.EndedAt = ""
	for _, event := range matching {
		state := event.State
		if state.State == "running" {
			entry.Attempts = append(entry.Attempts, taskAttempt{Attempt: state.Attempt, Status: "running", StartedAt: formatLifecycleTime(state.StartedAt)})
			continue
		}
		entry.Status = state.State
		if state.Status != "" {
			entry.Status = state.Status
		}
		startedAt := state.StartedAt
		if startedAt.IsZero() {
			startedAt = event.RecordedAt
		}
		attempt := taskAttempt{Attempt: state.Attempt, Status: entry.Status, StartedAt: formatLifecycleTime(startedAt), DurationMS: state.Duration.Milliseconds(), Reason: state.Reason, Error: state.Error}
		if !startedAt.IsZero() {
			attempt.EndedAt = formatLifecycleTime(startedAt.Add(state.Duration))
		}
		if len(entry.Attempts) > 0 && entry.Attempts[len(entry.Attempts)-1].Attempt == state.Attempt {
			entry.Attempts[len(entry.Attempts)-1] = attempt
		} else {
			entry.Attempts = append(entry.Attempts, attempt)
		}
		if entry.StartedAt == "" && attempt.StartedAt != "" {
			entry.StartedAt = attempt.StartedAt
		}
		if attempt.EndedAt != "" {
			entry.EndedAt = attempt.EndedAt
		}
	}
	entry.DurationMS = 0
	for _, attempt := range entry.Attempts {
		entry.DurationMS += attempt.DurationMS
	}
	if entry.Status == "success" && entry.WarningCount > 0 {
		entry.Status = "warning"
		if len(entry.Attempts) > 0 {
			entry.Attempts[len(entry.Attempts)-1].Status = "warning"
		}
	}
	return entry
}

func formatLifecycleTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func summarizeTask(sequence int, name string, bucket taskLog) taskSummary {
	entry := taskSummary{Sequence: sequence, Name: name, Phase: taskPhase(name), Status: "unknown"}
	if !bucket.StartedAt.IsZero() {
		entry.StartedAt = bucket.StartedAt.UTC().Format(time.RFC3339Nano)
	}
	actions := make([]actionEntry, 0)
	for _, group := range bucket.ActionLog {
		actions = append(actions, group...)
	}
	sort.Slice(actions, func(i, j int) bool { return actions[i].Timestamp < actions[j].Timestamp })
	for _, action := range actions {
		switch strings.ToUpper(action.Level) {
		case "WARN":
			entry.WarningCount++
		case "ERROR":
			entry.ErrorCount++
		}
		message := strings.TrimSpace(action.Message)
		if strings.HasPrefix(message, "Skipping task "+name) {
			entry.Status = "skipped"
		}
		if strings.HasPrefix(message, "Task "+name+" failed:") || message == "Task "+name+" failed to complete" {
			entry.Status = "failed"
			appendHighlight(&entry, message)
		}
		successPrefix := "Task " + name + " completed successfully in "
		if strings.HasPrefix(message, successPrefix) {
			entry.Status = "success"
			if duration, err := time.ParseDuration(strings.TrimSpace(strings.TrimPrefix(message, successPrefix))); err == nil {
				entry.DurationMS = duration.Milliseconds()
			}
		}
		if strings.Contains(message, "ALL CHECKS PASSED") ||
			strings.Contains(message, "DANTE_NICO_") ||
			(strings.ToUpper(action.Level) == "WARN" && len(entry.Highlights) < 4) {
			appendHighlight(&entry, message)
		}
	}
	if entry.Status == "unknown" && !bucket.StartedAt.IsZero() {
		entry.Status = "running"
	}
	if !bucket.StartedAt.IsZero() && entry.DurationMS > 0 {
		entry.EndedAt = bucket.StartedAt.Add(time.Duration(entry.DurationMS) * time.Millisecond).UTC().Format(time.RFC3339Nano)
	}
	return entry
}

func appendHighlight(entry *taskSummary, message string) {
	if message == "" || len(entry.Highlights) >= 4 {
		return
	}
	if len(message) > 300 {
		message = message[:300] + "..."
	}
	for _, existing := range entry.Highlights {
		if existing == message {
			return
		}
	}
	entry.Highlights = append(entry.Highlights, message)
}

func taskPhase(name string) string {
	switch {
	case strings.HasPrefix(name, "destroy-"):
		return "destroy"
	case strings.HasPrefix(name, "validate-"), strings.HasPrefix(name, "diagnose-"):
		return "validate"
	case strings.HasPrefix(name, "checkout-"), strings.HasPrefix(name, "build-"), strings.HasPrefix(name, "prepare-"), strings.HasPrefix(name, "configure-"):
		return "prepare"
	default:
		return "deploy"
	}
}

func deriveFindings(summary runSummary) []string {
	findings := []string{
		fmt.Sprintf("%d of %d lifecycle tasks succeeded cleanly; %d succeeded with warnings, %d failed, and %d were skipped.", summary.SuccessCount, summary.TaskCount, summary.WarningCount, summary.FailureCount, summary.SkippedCount),
		fmt.Sprintf("The sum of recorded task execution time was %s.", formatDuration(summary.TotalDurationMS)),
	}
	if summary.SystemSnapshot != nil {
		snapshot := summary.SystemSnapshot
		findings = append(findings, fmt.Sprintf(
			"Remote host %s is %s/%s; %s reports %s and registry %s present=%t.",
			snapshot.Hostname, snapshot.OperatingSystem, snapshot.Architecture, snapshot.ClusterRuntime,
			snapshot.ClusterStatus, snapshot.RegistryName, snapshot.RegistryPresent,
		))
	}
	if summary.Inventory != nil {
		inventory := summary.Inventory
		findings = append(findings,
			fmt.Sprintf("Kubernetes nodes ready: %d/%d; deployments ready: %d/%d; StatefulSets ready: %d/%d; DaemonSets ready: %d/%d.",
				inventory.ReadyNodeCount, inventory.NodeCount,
				inventory.ReadyDeploymentCount, inventory.DeploymentCount,
				inventory.ReadyStatefulSetCount, inventory.StatefulSetCount,
				inventory.ReadyDaemonSetCount, inventory.DaemonSetCount),
			fmt.Sprintf("Pods: %d total, %d running, %d completed, %d pending, %d failed, %d terminating, and %d with restart history.",
				inventory.PodCount, inventory.RunningPodCount, inventory.CompletedPodCount,
				inventory.PendingPodCount, inventory.FailedPodCount, inventory.TerminatingPodCount,
				inventory.RestartingPodCount),
			fmt.Sprintf("Helm releases deployed: %d/%d; persistent volume claims bound: %d/%d; failed Jobs: %d/%d; warning events observed: %d.",
				inventory.DeployedHelmReleaseCount, inventory.HelmReleaseCount,
				inventory.BoundPVCCount, inventory.PVCCount,
				inventory.FailedJobCount, inventory.JobCount, inventory.WarningEventCount),
		)
	}
	if summary.Readiness != nil {
		passed := 0
		failed := make([]string, 0)
		for _, resource := range summary.Readiness.Resources {
			if resource.Passed {
				passed++
				continue
			}
			failed = append(failed, fmt.Sprintf("%s %s/%s", resource.Component, resource.Namespace, resource.Name))
		}
		finding := fmt.Sprintf("Exact NICo readiness gates passed: %d/%d resources.", passed, len(summary.Readiness.Resources))
		if len(failed) > 0 {
			finding += " Failed: " + strings.Join(failed, "; ") + "."
		}
		findings = append(findings, finding)
	}
	if summary.Readiness != nil && summary.Readiness.Lifecycle != nil {
		lifecycle := summary.Readiness.Lifecycle
		findings = append(findings, fmt.Sprintf(
			"Authenticated NICo read-only APIs: %s; environment: %s; certification: %s; operations: %d; skipped with reasons: %d.",
			statusText(lifecycle.Passed), lifecycle.EnvironmentType, lifecycle.Certification,
			len(lifecycle.Operations), len(lifecycle.Skipped)))
		if deployment := summary.Readiness.Deployment; deployment != nil {
			findings = append(findings, fmt.Sprintf(
				"Readiness identity correlation: source %s; OpenAPI %s; runtime images: %d; revisions matched: %t.",
				deployment.SourceRevision, deployment.OpenAPIRevision, len(deployment.RuntimeImages),
				deployment.SourceRevisionMatches != nil && *deployment.SourceRevisionMatches))
		}
	}
	if summary.LifecycleEvidence != nil {
		certification := summary.LifecycleEvidence.Certification
		findings = append(findings, fmt.Sprintf(
			"Lifecycle evidence classification: %s; scoped result: %s; full lifecycle certified: %t.",
			certification.Classification, certification.Result, certification.FullLifecycleCertified))
	}
	return findings
}

func renderHTML(summary runSummary) string {
	var rows strings.Builder
	for _, task := range summary.Tasks {
		highlights := "—"
		if len(task.Highlights) > 0 {
			highlights = html.EscapeString(strings.Join(task.Highlights, " | "))
		}
		resolvedInputs, _ := json.Marshal(task.ResolvedInputs)
		fmt.Fprintf(&rows, `<tr><td>%d</td><td><code>%s</code><br><small class="mono">%s</small></td><td>%s</td><td><span class="status %s">%s</span></td><td class="mono">%s</td><td class="mono">%s</td><td class="number">%s</td><td class="number">%d</td><td class="number">%d</td><td class="mono">%s</td><td><details><summary>inputs</summary><pre class="mono">%s</pre></details></td><td>%s</td></tr>`,
			task.Sequence, html.EscapeString(task.Name), html.EscapeString(task.InvocationID), html.EscapeString(task.Phase), html.EscapeString(task.Status),
			html.EscapeString(task.Status), html.EscapeString(task.StartedAt), html.EscapeString(task.EndedAt), formatDuration(task.DurationMS), task.WarningCount, task.ErrorCount,
			html.EscapeString(strings.Join(task.EvidenceRefs, " | ")), html.EscapeString(string(resolvedInputs)), highlights)
	}
	var findings strings.Builder
	for _, finding := range summary.Findings {
		fmt.Fprintf(&findings, "<li>%s</li>", html.EscapeString(finding))
	}
	snapshot := "<p>No remote system snapshot was requested.</p>"
	if summary.SystemSnapshot != nil {
		value := summary.SystemSnapshot
		snapshot = fmt.Sprintf(
			`<dl><dt>Host</dt><dd>%s</dd><dt>Platform</dt><dd>%s / %s / %s</dd><dt>CPU</dt><dd>%d logical CPUs</dd><dt>Memory available</dt><dd>%s</dd><dt>Disk free</dt><dd>%s</dd><dt>Cluster runtime</dt><dd>%s: %s</dd><dt>Registry present</dt><dd>%t</dd><dt>Kubernetes reachable</dt><dd>%t</dd></dl>`,
			html.EscapeString(value.Hostname), html.EscapeString(value.OperatingSystem), html.EscapeString(value.Architecture),
			html.EscapeString(value.Kernel), value.CPUCount, formatBytes(value.MemoryAvailableBytes),
			formatBytes(value.DiskFreeBytes), html.EscapeString(value.ClusterRuntime),
			html.EscapeString(value.ClusterStatus), value.RegistryPresent, value.KubernetesReachable)
	}
	inventory := renderInventory(summary.Inventory)
	readiness := renderReadiness(summary.Readiness)
	lifecycle := renderLifecycleEvidence(summary.LifecycleEvidence)
	return fmt.Sprintf(`<!doctype html><html><head><meta charset="utf-8"><title>%s</title><style>
:root{color-scheme:light;font-family:Inter,ui-sans-serif,system-ui,-apple-system,sans-serif;color:#1f2937;background:#f8fafc}
body{margin:0;padding:28px}.wrap{max-width:1500px;margin:auto}.cards{display:grid;grid-template-columns:repeat(6,minmax(130px,1fr));gap:12px;margin:20px 0}
.card,section{background:white;border:1px solid #dbe3ec;border-radius:10px;padding:18px;box-shadow:0 1px 2px #0000000d}.value{font-size:28px;font-weight:700}
.label{font-size:12px;text-transform:uppercase;color:#64748b}.success{color:#15803d}.warning{color:#a16207}.failed{color:#b91c1c}.skipped{color:#a16207}.unknown,.running{color:#475569}
table{border-collapse:collapse;width:100%%;font-size:13px}th,td{border-bottom:1px solid #e2e8f0;padding:10px;text-align:left;vertical-align:top}th{background:#f1f5f9;position:sticky;top:0}.number{text-align:right;white-space:nowrap}.table-scroll{overflow-x:auto;margin:12px 0 22px}.mono{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;overflow-wrap:anywhere}
.status{font-weight:700;text-transform:uppercase;font-size:11px}code{font-size:12px}dl{display:grid;grid-template-columns:180px 1fr;gap:8px}dt{font-weight:700}dd{margin:0}
</style></head><body><div class="wrap"><h1>%s</h1><p>Workflow <code>%s</code> · run <code>%s</code> · generated %s</p>
<div class="cards"><div class="card"><div class="label">Tasks</div><div class="value">%d</div></div><div class="card"><div class="label">Succeeded</div><div class="value success">%d</div></div><div class="card"><div class="label">Warnings</div><div class="value warning">%d</div></div><div class="card"><div class="label">Failed</div><div class="value failed">%d</div></div><div class="card"><div class="label">Skipped</div><div class="value skipped">%d</div></div><div class="card"><div class="label">Recorded task time</div><div class="value">%s</div></div></div>
<section><h2>Run summary</h2><ul>%s</ul></section><section><h2>NICo workload inventory</h2>%s</section><section><h2>NICo exact readiness</h2>%s</section><section><h2>Lifecycle evidence and certification</h2>%s</section><section><h2>Task timings and status</h2><div class="table-scroll"><table><thead><tr><th>#</th><th>Task / invocation</th><th>Phase</th><th>Status</th><th>Started</th><th>Ended</th><th>Duration</th><th>Warnings</th><th>Errors</th><th>Evidence</th><th>Resolved inputs</th><th>Log-derived highlights</th></tr></thead><tbody>%s</tbody></table></div></section><section><h2>Remote system snapshot</h2>%s</section>
</div></body></html>`,
		html.EscapeString(summary.Title), html.EscapeString(summary.Title), html.EscapeString(summary.Workflow), html.EscapeString(summary.RunID),
		html.EscapeString(summary.CreatedAt), summary.TaskCount, summary.SuccessCount, summary.WarningCount, summary.FailureCount,
		summary.SkippedCount, formatDuration(summary.TotalDurationMS), findings.String(), inventory, readiness, lifecycle, rows.String(), snapshot)
}

func renderLifecycleEvidence(value *lifecycleEvidence) string {
	if value == nil {
		return "<p>No lifecycle evidence artifact was generated.</p>"
	}
	revisionsMatch := value.Deployment.SourceRevisionMatches != nil && *value.Deployment.SourceRevisionMatches
	overview := fmt.Sprintf(
		`<p><strong>The JSON artifact is authoritative.</strong> This page renders the same evidence for review.</p><dl><dt>Scoped result</dt><dd>%s</dd><dt>Classification</dt><dd>%s</dd><dt>Scope</dt><dd>%s</dd><dt>Full lifecycle certified</dt><dd>%t</dd><dt>Environment</dt><dd>%s / %s / %s</dd><dt>Authenticated</dt><dd>%t</dd><dt>Source revision</dt><dd class="mono">%s</dd><dt>OpenAPI revision</dt><dd class="mono">%s</dd><dt>Revisions matched</dt><dd>%t</dd><dt>Runtime image identities</dt><dd>%d</dd><dt>Discovered machines</dt><dd>%d</dd><dt>Certification reasons</dt><dd>%s</dd><dt>Limitations</dt><dd>%s</dd></dl>`,
		html.EscapeString(value.Certification.Result), html.EscapeString(value.Certification.Classification),
		html.EscapeString(value.Certification.Scope), value.Certification.FullLifecycleCertified,
		html.EscapeString(value.Environment.Type), html.EscapeString(value.Environment.OperatingSystem), html.EscapeString(value.Environment.Architecture),
		value.AuthenticatedAPI.Authenticated, html.EscapeString(value.Deployment.SourceRevision), html.EscapeString(value.Deployment.OpenAPIRevision),
		revisionsMatch, len(value.Deployment.RuntimeImages), value.DiscoveryAndInventory.MachineCount,
		html.EscapeString(certificationReasonText(value.Certification)), html.EscapeString(certificationLimitationText(value.Certification)))
	operations := make([][]string, 0, len(value.AuthenticatedAPI.Operations)+len(value.AuthenticatedAPI.Prerequisites))
	for _, operation := range append(append([]validate_types.LifecycleOperationResult{}, value.AuthenticatedAPI.Prerequisites...), value.AuthenticatedAPI.Operations...) {
		operations = append(operations, []string{
			operation.Name, operation.Method, operation.Path, fmt.Sprint(operation.StatusCode), operation.ResourceType,
			operation.ResourceID, strings.Join(operation.ExpectedTerminal, ", "), operation.ActualTerminal,
			statusText(operation.Passed), operation.Message,
		})
	}
	resourceRows := make([][]string, 0, len(value.Identifiers.Resources))
	for _, resource := range value.Identifiers.Resources {
		resourceRows = append(resourceRows, []string{resource.Type, resource.ID, resource.Operation})
	}
	coverageRows := [][]string{
		{"Discovery and inventory", value.DiscoveryAndInventory.Status, value.DiscoveryAndInventory.Reason},
		{"Allocation reads", value.ResourceLifecycle.Allocations.Status, value.ResourceLifecycle.Allocations.Reason},
		{"Instance reads", value.ResourceLifecycle.Instances.Status, value.ResourceLifecycle.Instances.Reason},
		{"Provisioning", value.ResourceLifecycle.Provisioning.Status, value.ResourceLifecycle.Provisioning.Reason},
		{"Power", value.ResourceLifecycle.Power.Status, value.ResourceLifecycle.Power.Reason},
	}
	evidenceJSON, _ := json.MarshalIndent(value, "", "  ")
	return overview + "<h3>Authenticated operations and prerequisite assertions</h3>" + renderTable(
		[]string{"Operation", "Method", "Redacted route", "HTTP", "Resource", "Resource ID", "Expected", "Actual", "Status", "Evidence"}, operations,
	) + "<h3>Recorded resource identifiers</h3>" + renderTable(
		[]string{"Resource", "ID", "Operation"}, resourceRows,
	) + "<h3>Lifecycle coverage</h3>" + renderTable(
		[]string{"Area", "Status", "Reason"}, coverageRows,
	) + "<h3>Cleanup, preservation, negative paths, and cycles</h3>" + renderTable(
		[]string{"Area", "Status", "Reason"}, lifecycleEvidenceAssessments(*value),
	) + "<h3>Unsupported or unexercised operations</h3>" + renderTable(
		[]string{"Operation", "Explicit reason"}, lifecycleEvidenceSkipRows(value.UnsupportedOperations),
	) + `<details><summary>Machine-readable evidence mirror</summary><pre class="mono">` + html.EscapeString(string(evidenceJSON)) + "</pre></details>"
}

func renderInventory(value *diagnose_types.Result) string {
	if value == nil {
		return "<p>No structured Kubernetes inventory was collected.</p>"
	}
	overview := fmt.Sprintf(
		`<dl><dt>Cluster</dt><dd>%s</dd><dt>Kubernetes version</dt><dd class="mono">%s</dd><dt>NICo source revision</dt><dd class="mono">%s</dd><dt>Registry present</dt><dd>%t</dd><dt>Nodes ready</dt><dd>%d / %d</dd><dt>Pods</dt><dd>%d running, %d completed, %d pending, %d failed, %d terminating, %d with restart history (%d total)</dd><dt>Deployments ready</dt><dd>%d / %d</dd><dt>StatefulSets ready</dt><dd>%d / %d</dd><dt>DaemonSets ready</dt><dd>%d / %d</dd><dt>Helm releases deployed</dt><dd>%d / %d</dd><dt>PVCs bound</dt><dd>%d / %d</dd><dt>Failed Jobs</dt><dd>%d / %d</dd><dt>Warning events</dt><dd>%d</dd></dl>`,
		html.EscapeString(value.ClusterStatus), html.EscapeString(value.KubernetesVersion), html.EscapeString(value.SourceRevision), value.RegistryPresent,
		value.ReadyNodeCount, value.NodeCount,
		value.RunningPodCount, value.CompletedPodCount, value.PendingPodCount,
		value.FailedPodCount, value.TerminatingPodCount, value.RestartingPodCount, value.PodCount,
		value.ReadyDeploymentCount, value.DeploymentCount,
		value.ReadyStatefulSetCount, value.StatefulSetCount,
		value.ReadyDaemonSetCount, value.DaemonSetCount,
		value.DeployedHelmReleaseCount, value.HelmReleaseCount,
		value.BoundPVCCount, value.PVCCount,
		value.FailedJobCount, value.JobCount, value.WarningEventCount)

	helmRows := make([][]string, 0, len(value.HelmReleases))
	for _, release := range value.HelmReleases {
		helmRows = append(helmRows, []string{release.Name, release.Namespace, release.Revision, release.Status, release.Chart, release.AppVersion})
	}
	imageRows := make([][]string, 0, len(value.ContainerImages))
	for _, image := range value.ContainerImages {
		imageRows = append(imageRows, []string{image.Namespace, image.Pod, image.Container, image.Image, image.ImageID})
	}
	configRows := make([][]string, 0, len(value.ConfigurationVersions))
	for _, version := range value.ConfigurationVersions {
		configRows = append(configRows, []string{version.Path, version.SHA256})
	}
	return overview + "<h3>Helm releases</h3>" + renderTable(
		[]string{"Release", "Namespace", "Revision", "Status", "Chart", "App version"}, helmRows,
	) + "<h3>Runtime images</h3>" + renderTable(
		[]string{"Namespace", "Pod", "Container", "Image", "Image ID"}, imageRows,
	) + "<h3>Configuration versions</h3>" + renderTable(
		[]string{"Path", "SHA-256"}, configRows,
	)
}

func renderReadiness(value *validate_types.Result) string {
	if value == nil {
		return "<p>No structured exact-resource readiness result was collected.</p>"
	}
	upstream := "not run"
	if value.UpstreamHealthCheckRan {
		upstream = "passed"
		if !value.UpstreamHealthCheckPassed {
			upstream = "failed: " + value.UpstreamHealthCheckMessage
		}
	}
	overview := fmt.Sprintf(`<dl><dt>Overall</dt><dd>%s</dd><dt>Upstream health check</dt><dd>%s</dd></dl>`,
		statusText(value.Passed), html.EscapeString(upstream))
	namespaceRows := make([][]string, 0, len(value.Namespaces))
	for _, namespace := range value.Namespaces {
		namespaceRows = append(namespaceRows, []string{
			namespace.Name, fmt.Sprintf("%d / %d", namespace.ReadyPodCount, namespace.PodCount), statusText(namespace.Passed), namespace.Message,
		})
	}
	resourceRows := make([][]string, 0, len(value.Resources))
	for _, resource := range value.Resources {
		resourceRows = append(resourceRows, []string{
			resource.Component, resource.Kind, resource.Namespace, resource.Name,
			fmt.Sprintf("%d / %d", resource.Ready, resource.Desired), statusText(resource.Passed), resource.Message,
		})
	}
	return overview + "<h3>Namespace stability</h3>" + renderTable(
		[]string{"Namespace", "Ready / active pods", "Status", "Evidence"}, namespaceRows,
	) + "<h3>Component resources</h3>" + renderTable(
		[]string{"Component", "Kind", "Namespace", "Name", "Ready / desired", "Status", "Evidence"}, resourceRows,
	)
}

func renderTable(headers []string, rows [][]string) string {
	if len(rows) == 0 {
		return "<p>None recorded.</p>"
	}
	var table strings.Builder
	table.WriteString(`<div class="table-scroll"><table><thead><tr>`)
	for _, header := range headers {
		fmt.Fprintf(&table, "<th>%s</th>", html.EscapeString(header))
	}
	table.WriteString("</tr></thead><tbody>")
	for _, row := range rows {
		table.WriteString("<tr>")
		for _, cell := range row {
			fmt.Fprintf(&table, `<td class="mono">%s</td>`, html.EscapeString(cell))
		}
		table.WriteString("</tr>")
	}
	table.WriteString("</tbody></table></div>")
	return table.String()
}

func statusText(passed bool) string {
	if passed {
		return "PASS"
	}
	return "FAIL"
}

func formatDuration(milliseconds int64) string {
	if milliseconds <= 0 {
		return "0s"
	}
	return (time.Duration(milliseconds) * time.Millisecond).Round(time.Millisecond).String()
}

func formatBytes(value uint64) string {
	const gib = 1024 * 1024 * 1024
	if value >= gib {
		return fmt.Sprintf("%.1f GiB", float64(value)/gib)
	}
	const mib = 1024 * 1024
	return fmt.Sprintf("%.1f MiB", float64(value)/mib)
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode NICo analysis %s: %w", filepath.Base(path), err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("write NICo analysis %s: %w", filepath.Base(path), err)
	}
	return nil
}
