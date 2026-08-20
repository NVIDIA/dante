// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package analyze_nico_run

import (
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
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/analyze_nico_run/types"
	diagnose_types "github.com/nvidia/dante/src/dante/tasks/dsx/diagnose_nico/types"
	validate_types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico/types"
	validate_api_types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico_api/types"
)

const (
	TaskName    = "analyze-nico-run"
	Description = "Builds a NICo-only lifecycle summary for the Visualizer Analysis tab"
)

type Task struct {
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
	Sequence     int      `json:"sequence"`
	Name         string   `json:"name"`
	Phase        string   `json:"phase"`
	Status       string   `json:"status"`
	StartedAt    string   `json:"started_at,omitempty"`
	EndedAt      string   `json:"ended_at,omitempty"`
	DurationMS   int64    `json:"duration_ms"`
	WarningCount int      `json:"warning_count"`
	ErrorCount   int      `json:"error_count"`
	Highlights   []string `json:"highlights,omitempty"`
}

type runSummary struct {
	SchemaVersion   string                         `json:"schema_version"`
	Title           string                         `json:"title"`
	Workflow        string                         `json:"workflow"`
	CreatedAt       string                         `json:"created_at"`
	TaskCount       int                            `json:"task_count"`
	SuccessCount    int                            `json:"success_count"`
	FailureCount    int                            `json:"failure_count"`
	SkippedCount    int                            `json:"skipped_count"`
	UnknownCount    int                            `json:"unknown_count"`
	TotalDurationMS int64                          `json:"total_duration_ms"`
	Tasks           []taskSummary                  `json:"tasks"`
	Inventory       *diagnose_types.Result         `json:"inventory,omitempty"`
	Readiness       *validate_types.Result         `json:"readiness,omitempty"`
	APIValidation   *validate_api_types.Result     `json:"api_validation,omitempty"`
	SystemSnapshot  *nico_lab.SystemSnapshotResult `json:"system_snapshot,omitempty"`
	Findings        []string                       `json:"findings"`
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.AnalyzeNicoRun, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	analysisDir := strings.TrimSpace(t.conf.OutputDir)
	if analysisDir == "" {
		reportDir := strings.TrimSpace(t.workflowConf.Global.Reporter.File.Directory)
		if reportDir == "" {
			return r, fmt.Errorf("%s requires an active file reporter directory or output_dir", TaskName)
		}
		analysisDir = filepath.Join(filepath.Dir(reportDir), "analysis")
	}
	if err := os.MkdirAll(analysisDir, 0755); err != nil {
		return r, fmt.Errorf("create NICo analysis directory: %w", err)
	}

	summary, err := t.buildSummary(r)
	if err != nil {
		return r, err
	}
	includeSnapshot := t.conf.IncludeSystemSnapshot == nil || *t.conf.IncludeSystemSnapshot
	includeArtifacts := t.conf.IncludeSystemArtifacts == nil || *t.conf.IncludeSystemArtifacts
	if includeSnapshot || includeArtifacts {
		sshClient, closeSSH, connectErr := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
		if connectErr != nil {
			return r, connectErr
		}
		client := nico_lab.NewClient(sshClient)
		if includeSnapshot {
			snapshot, snapshotErr := client.CaptureSystemSnapshot(nico_lab.SystemSnapshotRequest{
				RegistryName: t.conf.RegistryName,
			})
			if snapshotErr != nil {
				closeSSH()
				return r, snapshotErr
			}
			summary.SystemSnapshot = &snapshot
		}
		if includeArtifacts {
			artifacts, artifactErr := client.CaptureSystemArtifacts()
			if artifactErr != nil {
				closeSSH()
				return r, artifactErr
			}
			if artifactErr := writeSystemArtifacts(filepath.Join(analysisDir, "system"), artifacts.Files); artifactErr != nil {
				closeSSH()
				return r, artifactErr
			}
		}
		closeSSH()
	}
	summary.Findings = deriveFindings(summary)

	summaryJSON := filepath.Join(analysisDir, "run-summary.json")
	summaryHTML := filepath.Join(analysisDir, "run-summary.html")
	lifecycleEvidence := ""
	if summary.APIValidation != nil && summary.APIValidation.Lifecycle != nil {
		lifecycleEvidence = filepath.Join(analysisDir, "nico-lifecycle-evidence.json")
		if err := writeJSON(lifecycleEvidence, summary.APIValidation); err != nil {
			return r, err
		}
	}
	manifestPath := filepath.Join(analysisDir, "manifest.json")
	if err := writeJSON(summaryJSON, summary); err != nil {
		return r, err
	}
	if err := os.WriteFile(summaryHTML, []byte(renderHTML(summary)), 0644); err != nil {
		return r, fmt.Errorf("write NICo analysis HTML: %w", err)
	}
	manifest := map[string]any{
		"title": summary.Title, "type": "nico-lifecycle-analysis", "html": "run-summary.html",
		"source": TaskName, "created_at": summary.CreatedAt,
	}
	if err := writeJSON(manifestPath, manifest); err != nil {
		return r, err
	}
	systemDir := filepath.Join(analysisDir, "system")
	r.AnalyzeNicoRun = &types.Result{
		AnalysisDirectory: analysisDir, Manifest: manifestPath, SummaryJSON: summaryJSON, SummaryHTML: summaryHTML,
		SystemDirectory: systemDir, SystemArtifactCount: countFiles(systemDir),
		TaskCount: summary.TaskCount, SuccessCount: summary.SuccessCount, FailureCount: summary.FailureCount,
		SkippedCount: summary.SkippedCount, TotalDurationMS: summary.TotalDurationMS,
		LifecycleEvidenceJSON: lifecycleEvidence,
	}
	log.Notice("NICo lifecycle analysis is ready", "analysis_dir", analysisDir, "tasks", summary.TaskCount)
	return r, nil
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

func (t Task) buildSummary(r tasks.WorkflowResults) (runSummary, error) {
	var logs map[string]taskLog
	if err := json.Unmarshal([]byte(log.GetReport()), &logs); err != nil {
		return runSummary{}, fmt.Errorf("decode DANTE action log for NICo analysis: %w", err)
	}
	title := strings.TrimSpace(t.conf.Title)
	if title == "" {
		title = "NICo Full Lifecycle Run Analysis"
	}
	summary := runSummary{
		SchemaVersion: "1.3", Title: title, Workflow: t.workflowConf.WorkflowName,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Tasks: make([]taskSummary, 0),
		Inventory: r.DiagnoseNico, Readiness: r.ValidateNico, APIValidation: r.ValidateNicoApi,
	}
	for _, invocation := range t.workflowConf.Workflows[t.workflowConf.WorkflowName] {
		if invocation.Name == TaskName {
			continue
		}
		entry := summarizeTask(len(summary.Tasks)+1, invocation.Name, logs[invocation.Name])
		summary.Tasks = append(summary.Tasks, entry)
		summary.TotalDurationMS += entry.DurationMS
		switch entry.Status {
		case "success":
			summary.SuccessCount++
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
		fmt.Sprintf("%d of %d lifecycle tasks succeeded; %d failed and %d were skipped.", summary.SuccessCount, summary.TaskCount, summary.FailureCount, summary.SkippedCount),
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
	if summary.APIValidation != nil && summary.APIValidation.Lifecycle != nil {
		lifecycle := summary.APIValidation.Lifecycle
		findings = append(findings, fmt.Sprintf(
			"Authenticated NICo lifecycle: %s; environment: %s; certification: %s; operations: %d; skipped with reasons: %d.",
			statusText(lifecycle.Passed), lifecycle.EnvironmentType, lifecycle.Certification,
			len(lifecycle.Operations), len(lifecycle.Skipped)))
		if deployment := summary.APIValidation.Deployment; deployment != nil {
			findings = append(findings, fmt.Sprintf(
				"Readiness identity correlation: source %s; OpenAPI %s; runtime images: %d; revisions matched: %t.",
				deployment.SourceRevision, deployment.OpenAPIRevision, len(deployment.RuntimeImages),
				deployment.SourceRevisionMatches != nil && *deployment.SourceRevisionMatches))
		}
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
		fmt.Fprintf(&rows, `<tr><td>%d</td><td><code>%s</code></td><td>%s</td><td><span class="status %s">%s</span></td><td class="number">%s</td><td class="number">%d</td><td class="number">%d</td><td>%s</td></tr>`,
			task.Sequence, html.EscapeString(task.Name), html.EscapeString(task.Phase), html.EscapeString(task.Status),
			html.EscapeString(task.Status), formatDuration(task.DurationMS), task.WarningCount, task.ErrorCount, highlights)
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
	lifecycle := renderLifecycle(summary.APIValidation)
	return fmt.Sprintf(`<!doctype html><html><head><meta charset="utf-8"><title>%s</title><style>
:root{color-scheme:light;font-family:Inter,ui-sans-serif,system-ui,-apple-system,sans-serif;color:#1f2937;background:#f8fafc}
body{margin:0;padding:28px}.wrap{max-width:1500px;margin:auto}.cards{display:grid;grid-template-columns:repeat(5,minmax(130px,1fr));gap:12px;margin:20px 0}
.card,section{background:white;border:1px solid #dbe3ec;border-radius:10px;padding:18px;box-shadow:0 1px 2px #0000000d}.value{font-size:28px;font-weight:700}
.label{font-size:12px;text-transform:uppercase;color:#64748b}.success{color:#15803d}.failed{color:#b91c1c}.skipped{color:#a16207}.unknown,.running{color:#475569}
table{border-collapse:collapse;width:100%%;font-size:13px}th,td{border-bottom:1px solid #e2e8f0;padding:10px;text-align:left;vertical-align:top}th{background:#f1f5f9;position:sticky;top:0}.number{text-align:right;white-space:nowrap}.table-scroll{overflow-x:auto;margin:12px 0 22px}.mono{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;overflow-wrap:anywhere}
.status{font-weight:700;text-transform:uppercase;font-size:11px}code{font-size:12px}dl{display:grid;grid-template-columns:180px 1fr;gap:8px}dt{font-weight:700}dd{margin:0}
</style></head><body><div class="wrap"><h1>%s</h1><p>Workflow <code>%s</code> · generated %s</p>
<div class="cards"><div class="card"><div class="label">Tasks</div><div class="value">%d</div></div><div class="card"><div class="label">Succeeded</div><div class="value success">%d</div></div><div class="card"><div class="label">Failed</div><div class="value failed">%d</div></div><div class="card"><div class="label">Skipped</div><div class="value skipped">%d</div></div><div class="card"><div class="label">Recorded task time</div><div class="value">%s</div></div></div>
<section><h2>Run summary</h2><ul>%s</ul></section><section><h2>NICo workload inventory</h2>%s</section><section><h2>NICo exact readiness</h2>%s</section><section><h2>Authenticated NICo lifecycle</h2>%s</section><section><h2>Task timings and status</h2><div class="table-scroll"><table><thead><tr><th>#</th><th>Task</th><th>Phase</th><th>Status</th><th>Duration</th><th>Warnings</th><th>Errors</th><th>Log-derived highlights</th></tr></thead><tbody>%s</tbody></table></div></section><section><h2>Remote system snapshot</h2>%s</section>
</div></body></html>`,
		html.EscapeString(summary.Title), html.EscapeString(summary.Title), html.EscapeString(summary.Workflow),
		html.EscapeString(summary.CreatedAt), summary.TaskCount, summary.SuccessCount, summary.FailureCount,
		summary.SkippedCount, formatDuration(summary.TotalDurationMS), findings.String(), inventory, readiness, lifecycle, rows.String(), snapshot)
}

func renderLifecycle(value *validate_api_types.Result) string {
	if value == nil || value.Lifecycle == nil {
		return "<p>No authenticated NICo lifecycle result was collected.</p>"
	}
	lifecycle := value.Lifecycle
	deployment := value.Deployment
	sourceRevision, openAPIRevision, imageCount, revisionsMatch := "", "", 0, false
	if deployment != nil {
		sourceRevision, openAPIRevision = deployment.SourceRevision, deployment.OpenAPIRevision
		imageCount = len(deployment.RuntimeImages)
		revisionsMatch = deployment.SourceRevisionMatches != nil && *deployment.SourceRevisionMatches
	}
	overview := fmt.Sprintf(
		`<dl><dt>Overall</dt><dd>%s</dd><dt>Authenticated</dt><dd>%t</dd><dt>Environment</dt><dd>%s</dd><dt>Certification</dt><dd>%s</dd><dt>Readiness source revision</dt><dd class="mono">%s</dd><dt>OpenAPI source revision</dt><dd class="mono">%s</dd><dt>Source revisions matched</dt><dd>%t</dd><dt>Runtime image identities</dt><dd>%d</dd><dt>Discovered machines</dt><dd>%d</dd></dl>`,
		statusText(lifecycle.Passed), lifecycle.Authenticated, html.EscapeString(lifecycle.EnvironmentType),
		html.EscapeString(lifecycle.Certification), html.EscapeString(sourceRevision), html.EscapeString(openAPIRevision),
		revisionsMatch, imageCount, lifecycle.MachineCount)
	rows := make([][]string, 0, len(lifecycle.Operations))
	for _, operation := range lifecycle.Operations {
		transitions := make([]string, 0, len(operation.Transitions))
		for _, transition := range operation.Transitions {
			transitions = append(transitions, transition.State+" @ "+transition.ObservedAt)
		}
		rows = append(rows, []string{
			operation.Name, operation.Method, operation.Path, fmt.Sprint(operation.StatusCode),
			operation.ResourceType, operation.ResourceID, operation.TaskID, operation.TaskRunID,
			strings.Join(transitions, " -> "), operation.ActualTerminal, statusText(operation.Passed), operation.Message,
		})
	}
	skips := make([][]string, 0, len(lifecycle.Skipped))
	for _, skipped := range lifecycle.Skipped {
		skips = append(skips, []string{skipped.Operation, skipped.Reason})
	}
	return overview + renderTable(
		[]string{"Operation", "Method", "Path", "HTTP", "Resource", "Resource ID", "Task ID", "Task-run ID", "Transitions", "Terminal", "Status", "Evidence"}, rows,
	) + "<h3>Unsupported operations</h3>" + renderTable([]string{"Operation", "Explicit reason"}, skips)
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
