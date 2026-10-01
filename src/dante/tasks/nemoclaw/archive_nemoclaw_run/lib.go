// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package archive_nemoclaw_run

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/sandbox"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	"github.com/nvidia/dante/src/dante/pkg/utils"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/archive_nemoclaw_run/types"
)

const (
	TaskName    = "archive-nemoclaw-run"
	Description = "Creates a self-contained local NemoClaw run evidence bundle with manifest, timeline, logs, metrics, host snapshots, runtime artifacts, and raw AIPerf outputs"

	defaultStateDir              = "~/.dante/nemoclaw"
	defaultAIPerfArtifactDir     = "~/.dante/nemoclaw/aiperf/artifacts"
	defaultMaxRemoteArchiveBytes = 200 * 1024 * 1024
	defaultMaxAIPerfArtifactMB   = 512

	archiveBeginMarker = "__DANTE_NEMOCLAW_ARCHIVE_BASE64_BEGIN__"
	archiveEndMarker   = "__DANTE_NEMOCLAW_ARCHIVE_BASE64_END__"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

type timelineEvent struct {
	Time       string `json:"time"`
	Phase      string `json:"phase"`
	Status     string `json:"status"`
	Message    string `json:"message,omitempty"`
	Attempt    int    `json:"attempt,omitempty"`
	Occurrence int    `json:"occurrence,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Error      string `json:"error,omitempty"`
}

type metricEntry struct {
	Name       string         `json:"name"`
	Value      any            `json:"value"`
	Attributes map[string]any `json:"attributes"`
}

type lifecycleOccurrence struct {
	Task          string
	Occurrence    int
	Attempt       int
	StartedUnixMS int64
	DurationMS    int64
	State         string
	Status        string
	Reason        string
	Error         string
	Workflow      string
}

type bundleCheckOptions struct {
	RemoteExtracted     bool
	IncludeAgentEval    bool
	IncludeNemoDeepCode bool
	IncludeAIPerf       bool
	Redaction           bool
}

type secretFinding struct {
	Path    string `json:"path"`
	Pattern string `json:"pattern"`
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.ArchiveNemoclawRun,
		workflowConf: conf,
	}
	t.applyDefaults()
	t.validateOptions()
	return t, nil
}

func (t *Task) applyDefaults() {
	if strings.TrimSpace(t.conf.Hostname) == "" {
		t.conf.Hostname = t.workflowConf.SSH.IPAddress
	}
	if strings.TrimSpace(t.conf.User) == "" {
		t.conf.User = t.workflowConf.SSH.User
	}
	t.conf.StateDir = normalizeRemotePath(t.conf.StateDir, defaultStateDir)
	t.conf.AIPerfArtifactDir = normalizeRemotePath(t.conf.AIPerfArtifactDir, defaultAIPerfArtifactDir)
	if t.conf.MaxRemoteArchiveBytes < 0 {
		t.conf.MaxRemoteArchiveBytes = defaultMaxRemoteArchiveBytes
	}
	if t.conf.MaxAIPerfArtifactMB < 0 {
		t.conf.MaxAIPerfArtifactMB = defaultMaxAIPerfArtifactMB
	}
}

func (t Task) validateOptions() {
	if boolValue(t.conf.Skip, false) {
		return
	}
	if strings.TrimSpace(t.conf.Hostname) == "" && boolValue(t.conf.IncludeRemoteArtifacts, true) && !t.workflowRunsTaskBefore("provision-nemoclaw-vm", TaskName) {
		log.Suggestion("hostname is required when include_remote_artifacts is true", &t.workflowConf, &t.workflowConf.SSH.IPAddress, "<nemoclaw-hostname>")
	}
	if strings.TrimSpace(t.conf.User) == "" && boolValue(t.conf.IncludeRemoteArtifacts, true) {
		log.Suggestion("user is required when include_remote_artifacts is true", &t.workflowConf, &t.workflowConf.SSH.User, "<ssh-user>")
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip, false) {
		log.Notice("OK: ArchiveNemoClawRun skipped")
		return r, nil
	}

	if hostname, err := t.resolveHostname(r); err == nil {
		t.conf.Hostname = hostname
	} else if boolValue(t.conf.IncludeRemoteArtifacts, true) {
		return r, err
	}

	bundleDir := t.bundleDir()
	if err := ensureBundleLayout(bundleDir); err != nil {
		return r, err
	}

	warnings := make([]string, 0)
	runID := t.runID(bundleDir)
	exportedStats, err := stats.Export(context.Background())
	if err != nil {
		return r, fmt.Errorf("failed to export local Dante stats snapshot: %w", err)
	}
	manifest := t.buildManifest(r, runID, bundleDir, []byte(exportedStats))
	timeline := t.buildTimeline(r, []byte(exportedStats))

	log.Notice("Archiving NemoClaw run evidence", "bundle_dir", bundleDir, "run_id", runID)
	if err := writeJSON(filepath.Join(bundleDir, "manifest.json"), manifest); err != nil {
		return r, err
	}
	if err := writeJSON(filepath.Join(bundleDir, "timeline.json"), timeline); err != nil {
		return r, err
	}
	if err := t.writeLocalLogs(bundleDir, r, exportedStats); err != nil {
		return r, err
	}

	remoteExtracted := false
	remoteBytes := 0
	var remoteErr error
	if boolValue(t.conf.IncludeRemoteArtifacts, true) {
		extracted, byteCount, remoteWarnings, err := t.collectRemoteArchive(bundleDir, r)
		warnings = append(warnings, remoteWarnings...)
		if err != nil {
			remoteErr = err
			warnings = append(warnings, err.Error())
			log.Warn("Remote NemoClaw archive collection failed; local manifest and logs remain available", "error", err)
		} else {
			remoteExtracted = extracted
			remoteBytes = byteCount
		}
	}

	if remoteExtracted {
		if err := t.applyDeploymentProvenance(bundleDir, manifest); err != nil {
			warnings = append(warnings, err.Error())
			log.Warn("Could not resolve archived deployment provenance", "error", err)
		}
		if err := writeJSON(filepath.Join(bundleDir, "manifest.json"), manifest); err != nil {
			return r, err
		}
	}

	if err := writeRuntimeSummary(bundleDir); err != nil {
		warnings = append(warnings, err.Error())
		log.Warn("Failed to write derived runtime summary", "error", err)
	}
	if err := writeAIPerfAnalysis(bundleDir, manifest); err != nil {
		warnings = append(warnings, err.Error())
		log.Warn("Failed to write AIPerf analysis artifacts", "error", err)
	}
	if err := writeNemoDeepCodeAnalysis(bundleDir, manifest); err != nil {
		warnings = append(warnings, err.Error())
		log.Warn("Failed to write Nemo Deep Code analysis artifacts", "error", err)
	}
	if err := writeFailureSummary(bundleDir, timeline, warnings); err != nil {
		return r, err
	}
	if boolValue(t.conf.RedactSecrets, true) {
		if err := redactBundle(bundleDir, t.workflowConf.GetStringsToMask()); err != nil {
			return r, fmt.Errorf("failed to redact NemoClaw archive bundle: %w", err)
		}
	}
	if err := writeJSON(filepath.Join(bundleDir, "bundle-check.json"), bundleCheck(bundleDir, warnings, bundleCheckOptions{
		RemoteExtracted:     remoteExtracted,
		IncludeAgentEval:    r.AgentEval != nil,
		IncludeNemoDeepCode: r.NemoDeepCode != nil,
		IncludeAIPerf:       boolValue(t.conf.IncludeAIPerfArtifacts, true) && r.Aiperf != nil,
		Redaction:           boolValue(t.conf.RedactSecrets, true),
	})); err != nil {
		return r, err
	}
	if err := writeDeterministicAnalysis(bundleDir); err != nil {
		return r, fmt.Errorf("generate deterministic NemoClaw analysis: %w", err)
	}

	result := &types.Result{
		Hostname:               t.conf.Hostname,
		User:                   t.conf.User,
		RunID:                  runID,
		BundleDir:              bundleDir,
		Manifest:               filepath.Join(bundleDir, "manifest.json"),
		Timeline:               filepath.Join(bundleDir, "timeline.json"),
		RemoteArchiveExtracted: remoteExtracted,
		RemoteArchiveBytes:     remoteBytes,
		Warnings:               warnings,
	}
	r.ArchiveNemoclawRun = result
	if remoteErr != nil {
		return r, fmt.Errorf("archive-nemoclaw-run could not collect required remote artifacts: %w", remoteErr)
	}
	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) bundleDir() string {
	if strings.TrimSpace(t.conf.OutputDir) != "" {
		return t.conf.OutputDir
	}
	reportDir := strings.TrimSpace(t.workflowConf.Global.Reporter.File.Directory)
	if reportDir == "" {
		if strings.TrimSpace(t.workflowConf.Global.WorkspaceDir) == "" {
			return "nemoclaw-run-bundle"
		}
		return filepath.Join(t.workflowConf.Global.WorkspaceDir, "reports", "nemoclaw-run-bundle")
	}
	return filepath.Dir(reportDir)
}

func (t Task) runID(bundleDir string) string {
	if strings.TrimSpace(t.conf.RunID) != "" {
		return strings.TrimSpace(t.conf.RunID)
	}
	base := filepath.Base(bundleDir)
	if base != "." && base != string(filepath.Separator) && base != "" {
		return base
	}
	if t.workflowConf.RunTimestamp != "" {
		return t.workflowConf.RunTimestamp
	}
	return time.Now().UTC().Format(tasks.ReportDirTimeFormat)
}

func (t Task) buildManifest(r tasks.WorkflowResults, runID, bundleDir string, exportedStats []byte) map[string]any {
	backend := t.backend(r)
	agent := t.agent(r)
	model := t.model(r)
	containers := t.containerNames(r)
	startedAt, endedAt := runTimeRange(exportedStats)
	build := danteBuildMetadata()
	images := t.imageArtifacts(r, exportedStats)
	vmReuse := t.vmReuseSummary(r)
	cloud := t.cloudInstanceMetadata(r)

	manifest := map[string]any{
		"schema_version":        "1.0",
		"run_id":                runID,
		"created_at":            time.Now().UTC().Format(time.RFC3339Nano),
		"started_at":            startedAt,
		"ended_at":              endedAt,
		"workflow_name":         t.workflowConf.WorkflowName,
		"run_timestamp":         t.workflowConf.RunTimestamp,
		"workspace_dir":         t.workflowConf.Global.WorkspaceDir,
		"report_dir":            filepath.Dir(t.workflowConf.Global.Reporter.File.Directory),
		"bundle_dir":            bundleDir,
		"backend":               backend,
		"agent":                 agent,
		"model":                 model,
		"benchmark_profile":     strings.TrimSpace(t.conf.BenchmarkProfile),
		"vm_reuse_id":           strings.TrimSpace(t.conf.VMReuseID),
		"hostname":              t.conf.Hostname,
		"user":                  t.conf.User,
		"sandbox_name":          t.sandboxName(r),
		"remote_state_dir":      t.conf.StateDir,
		"aiperf_artifact_dir":   t.conf.AIPerfArtifactDir,
		"container_names":       containers,
		"task_sequence":         workflowTaskNames(t.workflowConf.Workflows[t.workflowConf.WorkflowName]),
		"remote_artifacts":      boolValue(t.conf.IncludeRemoteArtifacts, true),
		"include_aiperf":        boolValue(t.conf.IncludeAIPerfArtifacts, true),
		"include_docker_logs":   boolValue(t.conf.IncludeDockerLogs, true),
		"redaction_enabled":     boolValue(t.conf.RedactSecrets, true),
		"dante":                 build,
		"dante_version":         build["version"],
		"git_commit_sha":        build["git_commit_sha"],
		"git_modified":          build["git_modified"],
		"cloud_instance":        cloud,
		"image_artifacts":       images,
		"vm_reuse":              vmReuse,
		"vm_preserved":          inferVMPreserved(r),
		"provision_result":      r.ProvisionNemoclawVm,
		"runtime_results":       runtimeResults(r),
		"agent_results":         agentResults(r),
		"validation_result":     r.ValidateNemoclaw,
		"agent_eval_result":     r.AgentEval,
		"nemo_deep_code_result": r.NemoDeepCode,
		"aiperf_result":         r.Aiperf,
		"destroy_results":       destroyResults(r),
		"archive_task_name":     TaskName,
		"archive_task_version":  "initial",
	}
	return manifest
}

// Deployment metrics capture the resolved configuration of this provider pass,
// unlike workflow defaults or accumulated results from earlier provider passes.
func (t Task) applyDeploymentProvenance(bundleDir string, manifest map[string]any) error {
	agent := stringMapValue(manifest, "agent")
	metricsName := "deploy-nemoclaw-metrics.json"
	if agent == "nemohermes" {
		metricsName = "deploy-nemohermes-metrics.json"
	} else if agent != "openclaw" {
		return nil
	}
	relative := filepath.Join("deploy", metricsName)
	metrics, err := readOptionalLocalJSONMap(filepath.Join(bundleDir, relative))
	if err != nil {
		return err
	}
	if stringMapValue(metrics, "status") != "success" {
		return nil
	}
	if name := stringMapValue(mapValue(metrics, "sandbox"), "name"); name != "" && name != stringMapValue(manifest, "sandbox_name") {
		return fmt.Errorf("archived deployment sandbox %q does not match this archive", name)
	}
	inference := mapValue(metrics, "inference")
	provider := stringMapValue(inference, "selected_provider")
	model := stringMapValue(inference, "model")
	if provider == "" || model == "" {
		return nil
	}
	manifest["inference_provenance"] = map[string]any{
		"provider": provider,
		"model":    model,
		"source":   filepath.ToSlash(relative),
		"status":   "success",
	}
	if strings.TrimSpace(t.conf.Backend) == "" {
		manifest["backend"] = provider
	}
	if strings.TrimSpace(t.conf.Model) == "" {
		manifest["model"] = model
	}
	return nil
}

func (t Task) buildTimeline(r tasks.WorkflowResults, exportedStats []byte) []timelineEvent {
	events := make([]timelineEvent, 0)
	lifecycle := lifecycleOccurrencesByTask(exportedStats)
	occurrenceIndexes := map[string]int{}
	nowTime := time.Now().UTC()
	now := nowTime.Format(time.RFC3339Nano)
	for _, name := range workflowTaskNames(t.workflowConf.Workflows[t.workflowConf.WorkflowName]) {
		occurrenceIndexes[name]++
		if occurrence, ok := lifecycleOccurrenceFor(lifecycle, name, occurrenceIndexes[name]); ok {
			if occurrence.StartedUnixMS > 0 {
				events = append(events, timelineEvent{
					Time:       unixMillisToTime(occurrence.StartedUnixMS).Format(time.RFC3339Nano),
					Phase:      name,
					Status:     "started",
					Attempt:    occurrence.Attempt,
					Occurrence: occurrence.Occurrence,
				})
			}
			status := timelineTerminalStatus(occurrence)
			if status != "" && status != "started" {
				eventTime := nowTime
				if occurrence.StartedUnixMS > 0 {
					eventTime = unixMillisToTime(occurrence.StartedUnixMS).Add(time.Duration(occurrence.DurationMS) * time.Millisecond)
				}
				events = append(events, timelineEvent{
					Time:       eventTime.UTC().Format(time.RFC3339Nano),
					Phase:      name,
					Status:     status,
					Attempt:    occurrence.Attempt,
					Occurrence: occurrence.Occurrence,
					DurationMS: occurrence.DurationMS,
					Reason:     occurrence.Reason,
					Error:      occurrence.Error,
				})
			}
			continue
		}
		status := "configured"
		if occurrenceIndexes[name] == 1 && taskResultPresent(name, r) {
			status = "completed"
		}
		if name == TaskName {
			status = "running"
		}
		events = append(events, timelineEvent{
			Time:       now,
			Phase:      name,
			Status:     status,
			Occurrence: occurrenceIndexes[name],
		})
	}
	if !workflowIncludesTask(t.workflowConf.Workflows[t.workflowConf.WorkflowName], TaskName) {
		events = append(events, timelineEvent{
			Time:    now,
			Phase:   TaskName,
			Status:  "running",
			Message: "archive task is writing the NemoClaw evidence bundle",
		})
	}
	return events
}

func (t Task) writeLocalLogs(bundleDir string, r tasks.WorkflowResults, exportedStats string) error {
	logDir := filepath.Join(bundleDir, "logs")
	if err := writeJSON(filepath.Join(logDir, "workflow-results-before-archive.json"), r); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(logDir, "log-before-archive.json"), []byte(log.GetReport()), 0644); err != nil {
		return fmt.Errorf("failed to write local Dante log snapshot: %w", err)
	}
	if err := os.WriteFile(filepath.Join(logDir, "stats-before-archive.json"), []byte(exportedStats), 0644); err != nil {
		return fmt.Errorf("failed to write local Dante stats snapshot: %w", err)
	}
	engineDir := strings.TrimSpace(t.workflowConf.Global.Reporter.File.Directory)
	if engineDir == "" {
		return nil
	}
	note := map[string]any{
		"engine_report_dir": engineDir,
		"note":              "Dante writes final engine/report.json, engine/log.json, and engine/stats.json after workflow tasks complete. This archive contains a before-archive snapshot plus final engine files in the sibling engine directory.",
	}
	return writeJSON(filepath.Join(logDir, "engine-report-note.json"), note)
}

func (t Task) collectRemoteArchive(bundleDir string, r tasks.WorkflowResults) (bool, int, []string, error) {
	if strings.TrimSpace(t.conf.Hostname) == "" {
		return false, 0, nil, fmt.Errorf("hostname is required for remote archive collection")
	}
	if strings.TrimSpace(t.conf.User) == "" {
		return false, 0, nil, fmt.Errorf("user is required for remote archive collection")
	}
	sshResult, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
		Base:         t.workflowConf.SSH,
		IPAddress:    t.conf.Hostname,
		User:         t.conf.User,
		WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
	})
	if err != nil {
		return false, 0, nil, fmt.Errorf("failed to connect to NemoClaw host over SSH: %w", err)
	}
	client := sshResult.Client
	if err := dante_ssh.RequireClient(client); err != nil {
		return false, 0, nil, fmt.Errorf("failed to connect to NemoClaw host over SSH: %w", err)
	}
	defer dante_ssh.CloseClient(client)
	output, err := dante_ssh.CombinedOutput(client, bashStdinCommand(t.buildRemoteArchiveScript(r)))
	if err != nil {
		return false, len(output), nil, fmt.Errorf("failed to create remote NemoClaw archive: %w", err)
	}
	payload, err := extractArchivePayload(output)
	if err != nil {
		return false, len(output), nil, err
	}
	if t.conf.MaxRemoteArchiveBytes > 0 && len(payload) > t.conf.MaxRemoteArchiveBytes {
		return false, len(payload), nil, fmt.Errorf("remote archive is %d bytes, exceeding max_remote_archive_bytes=%d", len(payload), t.conf.MaxRemoteArchiveBytes)
	}
	if len(payload) == 0 {
		return false, 0, nil, nil
	}
	if err := extractTarGz(bundleDir, bytes.NewReader(payload)); err != nil {
		return false, len(payload), nil, err
	}
	warnings := readArchiveWarnings(bundleDir)
	return true, len(payload), warnings, nil
}

func (t Task) buildRemoteArchiveScript(r tasks.WorkflowResults) string {
	containerNames := t.containerNames(r)
	containerArray := shellArray(containerNames)
	sandboxName := t.sandboxName(r)
	includeAIPerf := boolToShell(t.conf.IncludeAIPerfArtifacts, true)
	includeDockerLogs := boolToShell(t.conf.IncludeDockerLogs, true)
	maxAIPerfMB := t.conf.MaxAIPerfArtifactMB
	if maxAIPerfMB == 0 {
		maxAIPerfMB = defaultMaxAIPerfArtifactMB
	}

	var script strings.Builder
	script.WriteString("#!/usr/bin/env bash\n")
	script.WriteString("set -euo pipefail\n")
	script.WriteString(sandbox.LookupScript)
	script.WriteString("STATE_DIR_RAW=" + shellQuote(t.conf.StateDir) + "\n")
	script.WriteString("AIPERF_ARTIFACT_DIR_RAW=" + shellQuote(t.conf.AIPerfArtifactDir) + "\n")
	script.WriteString("SANDBOX_NAME=" + shellQuote(sandboxName) + "\n")
	script.WriteString("INCLUDE_AIPERF_ARTIFACTS=" + includeAIPerf + "\n")
	script.WriteString("INCLUDE_DOCKER_LOGS=" + includeDockerLogs + "\n")
	script.WriteString(fmt.Sprintf("MAX_AIPERF_ARTIFACT_MB=%d\n", maxAIPerfMB))
	script.WriteString("CONTAINER_NAMES=(" + containerArray + ")\n")
	script.WriteString("ARCHIVE_AGENT=" + shellQuote(t.agent(r)) + "\n")
	script.WriteString(fmt.Sprintf("BEGIN_MARKER=%s\n", shellQuote(archiveBeginMarker)))
	script.WriteString(fmt.Sprintf("END_MARKER=%s\n", shellQuote(archiveEndMarker)))
	script.WriteString(`
expand_path() {
  local raw="$1"
  local fallback="$2"
  case "$raw" in
    "") printf '%s\n' "$fallback"; return ;;
    "~") printf '%s\n' "$HOME"; return ;;
    "~/"*) printf '%s/%s\n' "$HOME" "${raw:2}"; return ;;
    *) printf '%s\n' "$raw"; return ;;
  esac
}

capture_cmd() {
  local path="$1"
  shift
  mkdir -p "$(dirname "$ARCHIVE_ROOT/$path")"
  {
    printf '$'
    printf ' %q' "$@"
    printf '\n\n'
    "$@"
  } >"$ARCHIVE_ROOT/$path" 2>&1 || true
}

capture_json_cmd() {
  local path="$1"
  shift
  mkdir -p "$(dirname "$ARCHIVE_ROOT/$path")"
  if ! "$@" >"$ARCHIVE_ROOT/$path" 2>"$ARCHIVE_ROOT/$path.stderr"; then
    warn "failed to capture JSON artifact $path"
    printf 'null\n' >"$ARCHIVE_ROOT/$path"
  fi
}

capture_json_lines_array() {
  local path="$1"
  shift
  local tmp
  tmp="$(mktemp)"
  mkdir -p "$(dirname "$ARCHIVE_ROOT/$path")"
  if "$@" >"$tmp" 2>"$ARCHIVE_ROOT/$path.stderr"; then
    {
      printf '['
      local first=true
      while IFS= read -r line; do
        [ -n "$line" ] || continue
        if [ "$first" = true ]; then
          first=false
        else
          printf ','
        fi
        printf '%s' "$line"
      done <"$tmp"
      printf ']\n'
    } >"$ARCHIVE_ROOT/$path"
  else
    warn "failed to capture JSON-lines artifact $path"
    printf '[]\n' >"$ARCHIVE_ROOT/$path"
  fi
  rm -f "$tmp"
}

copy_if_present() {
  local src="$1"
  local dest="$2"
  if [ -f "$src" ]; then
    mkdir -p "$(dirname "$ARCHIVE_ROOT/$dest")"
    cp "$src" "$ARCHIVE_ROOT/$dest" 2>/dev/null || true
  fi
}

docker_cmd() {
  if command -v docker >/dev/null 2>&1 && docker version >/dev/null 2>&1; then
    docker "$@"
    return
  fi
  if command -v sudo >/dev/null 2>&1 && sudo -n docker version >/dev/null 2>&1; then
    sudo -n docker "$@"
    return
  fi
  return 127
}

warn() {
  printf '%s\n' "$1" >>"$ARCHIVE_ROOT/telemetry/archive-warnings.txt"
}

write_host_snapshot() {
  local path="$ARCHIVE_ROOT/$1"
  mkdir -p "$(dirname "$path")"
  if command -v python3 >/dev/null 2>&1; then
    python3 - "$path" <<'PY'
import json
import os
import platform
import shutil
import subprocess
import sys
from datetime import datetime, timezone

def run(cmd):
    try:
        return subprocess.check_output(cmd, stderr=subprocess.DEVNULL, text=True).strip()
    except Exception:
        return ""

def int_run(cmd):
    value = run(cmd)
    try:
        return int(value)
    except Exception:
        return None

data = {
    "captured_at": datetime.now(timezone.utc).isoformat(),
    "hostname": platform.node(),
    "kernel": platform.release(),
    "machine": platform.machine(),
    "cpu_count": os.cpu_count(),
    "mem_total_kb": int_run(["sh", "-c", "awk '/MemTotal/ {print $2}' /proc/meminfo 2>/dev/null"]),
    "root_disk_available_kb": int_run(["sh", "-c", "df -Pk / | awk 'NR==2 {print $4}'"]),
    "docker_version": run(["sh", "-c", "docker --version 2>/dev/null || sudo -n docker --version 2>/dev/null || true"]),
    "running_container_count": int_run(["sh", "-c", "(docker ps -q 2>/dev/null || sudo -n docker ps -q 2>/dev/null || true) | wc -l"]),
    "image_count": int_run(["sh", "-c", "(docker images -q 2>/dev/null || sudo -n docker images -q 2>/dev/null || true) | sort -u | wc -l"]),
    "volume_count": int_run(["sh", "-c", "(docker volume ls -q 2>/dev/null || sudo -n docker volume ls -q 2>/dev/null || true) | wc -l"]),
    "gpu_count": int_run(["sh", "-c", "nvidia-smi --query-gpu=name --format=csv,noheader 2>/dev/null | wc -l"]),
    "cuda_driver_summary": run(["sh", "-c", "nvidia-smi 2>/dev/null | sed -n '1,3p' | tr '\\n' ' '"]),
}
with open(sys.argv[1], "w", encoding="utf-8") as fh:
    json.dump(data, fh, indent=2, sort_keys=True)
    fh.write("\n")
PY
  else
    warn "python3 unavailable; host snapshot $1 contains only an error marker"
    printf '{"error":"python3 unavailable"}\n' >"$path"
  fi
}

capture_openclaw_gateway_artifacts() {
  local sandbox_name="$1"
  if [ -z "$sandbox_name" ]; then
    warn "skipped OpenClaw gateway log capture because sandbox name is unknown"
    return
  fi

  local container_id
  container_id="$(sandbox_container_id_with_docker "$sandbox_name" docker_cmd 2>"$ARCHIVE_ROOT/telemetry/sandbox-discovery.stderr" || true)"
  if [ -z "$container_id" ]; then
    warn "skipped OpenClaw gateway log capture because no unique running OpenShell sandbox matched ${sandbox_name}; see telemetry/sandbox-discovery.stderr"
    capture_cmd runtime/openclaw/sandbox-containers.txt docker_cmd ps -a --no-trunc --format '{{.ID}}\t{{.Names}}\t{{.Status}}\t{{.Image}}'
    return
  fi

  mkdir -p "$ARCHIVE_ROOT/runtime/openclaw"
  printf '%s\n' "$sandbox_name" >"$ARCHIVE_ROOT/runtime/openclaw/sandbox-name.txt"
  printf '%s\n' "$container_id" >"$ARCHIVE_ROOT/runtime/openclaw/sandbox-container-id.txt"
  capture_json_cmd runtime/openclaw/sandbox-container-inspect.json docker_cmd inspect "$container_id"
  capture_cmd runtime/openclaw/processes.txt docker_cmd exec "$container_id" sh -c 'ps -ef | grep -E "[o]penclaw|[g]ateway" || true'
  capture_cmd runtime/openclaw/gateway-pid.txt docker_cmd exec "$container_id" sh -c 'cat /tmp/gateway.pid 2>/dev/null || true'

  local log_path log_name captured=false
  # Current native startup still writes /tmp/gateway.log and mirrors it into
  # the persistent state volume. Preserve both current and pre-restart history.
  for log_path in /tmp/gateway.log /sandbox/.openclaw/logs/gateway-persistent.log; do
    if ! docker_cmd exec "$container_id" test -f "$log_path" >/dev/null 2>&1; then
      continue
    fi
    log_name="${log_path##*/}"
    if docker_cmd exec "$container_id" cat "$log_path" >"$ARCHIVE_ROOT/runtime/openclaw/$log_name" 2>"$ARCHIVE_ROOT/runtime/openclaw/${log_name}-capture.stderr"; then
      captured=true
    else
      warn "failed to copy OpenClaw gateway log ${log_path} from sandbox ${sandbox_name}"
    fi
  done
  if [ "$captured" != true ]; then
    warn "no readable OpenClaw gateway logs were present in sandbox ${sandbox_name}"
  fi
}

selected_runtime_container() {
  command -v python3 >/dev/null 2>&1 || return 0
  python3 - "$STATE_DIR" "$ARCHIVE_AGENT" <<'PY'
import json
import re
import sys
from pathlib import Path

state = Path(sys.argv[1])
agent = sys.argv[2]
metric_file = {"openclaw": "deploy-nemoclaw-metrics.json", "nemohermes": "deploy-nemohermes-metrics.json"}.get(agent)
if not metric_file:
    raise SystemExit(0)
try:
    metrics = json.loads((state / metric_file).read_text())
    provider = metrics.get("inference", {}).get("selected_provider")
    if provider not in {"ollama", "vllm", "nim"}:
        raise SystemExit(0)
    name = (state / provider / "container-name").read_text().strip()
except (OSError, ValueError, AttributeError):
    raise SystemExit(0)
if re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]*", name):
    print(name)
PY
}

STATE_DIR="$(expand_path "$STATE_DIR_RAW" "$HOME/.dante/nemoclaw")"
AIPERF_ARTIFACT_DIR="$(expand_path "$AIPERF_ARTIFACT_DIR_RAW" "$STATE_DIR/aiperf/artifacts")"
ARCHIVE_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/dante-nemoclaw-archive.XXXXXX")"
trap 'rm -rf "$ARCHIVE_ROOT"' EXIT
mkdir -p "$ARCHIVE_ROOT"/{environment,deploy,validation,agent-eval,nemo-deep-code,benchmark,telemetry,destroy,logs,runtime,failure}

write_host_snapshot environment/host-snapshot-before.json
capture_cmd environment/uname.txt uname -a
copy_if_present /etc/os-release environment/os-release
capture_cmd environment/id.txt id
capture_cmd environment/date.txt date -u '+%Y-%m-%dT%H:%M:%SZ'
capture_cmd environment/lscpu.txt lscpu
capture_cmd environment/free.txt free -h
capture_cmd environment/df.txt df -h
capture_cmd telemetry/nvidia-smi.txt nvidia-smi
capture_cmd telemetry/nvidia-smi-query.csv nvidia-smi --query-gpu=name,driver_version,memory.total,memory.used,utilization.gpu,utilization.memory,power.draw,temperature.gpu --format=csv
capture_cmd telemetry/ports.txt sh -c 'ss -lntup 2>/dev/null || netstat -lntup 2>/dev/null || true'

capture_cmd runtime/docker-version.txt docker_cmd version
capture_cmd runtime/docker-info.txt docker_cmd info
capture_json_lines_array runtime/docker-ps.json docker_cmd ps -a --no-trunc --format '{{json .}}'
capture_cmd runtime/docker-images.txt docker_cmd images --digests
capture_cmd runtime/docker-volumes.txt docker_cmd volume ls
capture_openclaw_gateway_artifacts "$SANDBOX_NAME"

# A resumed workflow may use an existing provider without a deploy-runtime
# result. Recover only that selected provider's task-owned container name.
while IFS= read -r name; do
  [ -n "$name" ] || continue
  found=false
  for existing in "${CONTAINER_NAMES[@]}"; do
    [ "$existing" != "$name" ] || found=true
  done
  [ "$found" = true ] || CONTAINER_NAMES+=("$name")
done < <(selected_runtime_container)

for name in "${CONTAINER_NAMES[@]}"; do
  [ -n "$name" ] || continue
  safe="$(printf '%s' "$name" | tr -c 'A-Za-z0-9_.-' '_')"
  capture_json_cmd "runtime/containers/${safe}/inspect.json" docker_cmd inspect "$name"
  if [ "$INCLUDE_DOCKER_LOGS" = "true" ]; then
    capture_cmd "runtime/containers/${safe}/logs.txt" docker_cmd logs --timestamps "$name"
  fi
done

copy_if_present "$STATE_DIR/provision/metrics.json" environment/provision-metrics.json
copy_if_present "$STATE_DIR/ollama/metrics.json" deploy/ollama-metrics.json
copy_if_present "$STATE_DIR/ollama/model-metrics.json" deploy/ollama-model-metrics.json
copy_if_present "$STATE_DIR/ollama/smoke-test-metrics.json" deploy/ollama-smoke-test-metrics.json
copy_if_present "$STATE_DIR/ollama/model-cache.tsv" deploy/ollama-model-cache.tsv
copy_if_present "$STATE_DIR/vllm/metrics.json" deploy/vllm-metrics.json
copy_if_present "$STATE_DIR/vllm/model-metrics.json" deploy/vllm-model-metrics.json
copy_if_present "$STATE_DIR/vllm/smoke-test-metrics.json" deploy/vllm-smoke-test-metrics.json
copy_if_present "$STATE_DIR/vllm/capacity-after-load.json" deploy/vllm-capacity-after-load.json
copy_if_present "$STATE_DIR/nim/metrics.json" deploy/nim-metrics.json
copy_if_present "$STATE_DIR/nim/model-metrics.json" deploy/nim-model-metrics.json
copy_if_present "$STATE_DIR/nim/smoke-test-metrics.json" deploy/nim-smoke-test-metrics.json
copy_if_present "$STATE_DIR/nim/capacity-after-load.json" deploy/nim-capacity-after-load.json
copy_if_present "$STATE_DIR/otel/metrics.json" telemetry/openclaw-otel-collector-metrics.json
copy_if_present "$STATE_DIR/deploy-nemoclaw-metrics.json" deploy/deploy-nemoclaw-metrics.json
copy_if_present "$STATE_DIR/deploy-nemohermes-metrics.json" deploy/deploy-nemohermes-metrics.json
copy_if_present "$STATE_DIR/validate-nemoclaw-metrics.json" validation/validate-nemoclaw-metrics.json
if [ -d "$STATE_DIR/agent-eval" ]; then
  mkdir -p "$ARCHIVE_ROOT/agent-eval"
  tar -C "$STATE_DIR/agent-eval" -cf - . 2>>"$ARCHIVE_ROOT/telemetry/archive-warnings.txt" | tar -C "$ARCHIVE_ROOT/agent-eval" -xf - 2>>"$ARCHIVE_ROOT/telemetry/archive-warnings.txt" || warn "failed to copy agent-eval artifacts from $STATE_DIR/agent-eval"
fi
if [ -d "$STATE_DIR/nemo-deep-code" ]; then
  mkdir -p "$ARCHIVE_ROOT/nemo-deep-code"
  tar -C "$STATE_DIR/nemo-deep-code" -cf - . 2>>"$ARCHIVE_ROOT/telemetry/archive-warnings.txt" | tar -C "$ARCHIVE_ROOT/nemo-deep-code" -xf - 2>>"$ARCHIVE_ROOT/telemetry/archive-warnings.txt" || warn "failed to copy nemo-deep-code artifacts from $STATE_DIR/nemo-deep-code"
fi
copy_if_present "$STATE_DIR/aiperf/metrics.json" benchmark/aiperf-metrics.json
copy_if_present "$STATE_DIR/aiperf/summary.json" benchmark/aiperf-summary.json
copy_if_present "$STATE_DIR/destroy-nemoclaw-metrics.json" destroy/destroy-nemoclaw-metrics.json
copy_if_present "$STATE_DIR/destroy-nemohermes-metrics.json" destroy/destroy-nemohermes-metrics.json

if [ "$INCLUDE_AIPERF_ARTIFACTS" = "true" ] && [ -d "$AIPERF_ARTIFACT_DIR" ]; then
  artifact_kb="$(du -sk "$AIPERF_ARTIFACT_DIR" 2>/dev/null | awk '{print $1}' || printf '0')"
  artifact_mb=$(( (artifact_kb + 1023) / 1024 ))
  if [ "$MAX_AIPERF_ARTIFACT_MB" -gt 0 ] && [ "$artifact_mb" -gt "$MAX_AIPERF_ARTIFACT_MB" ]; then
    warn "skipped AIPerf artifacts at $AIPERF_ARTIFACT_DIR because size ${artifact_mb}MiB exceeds max ${MAX_AIPERF_ARTIFACT_MB}MiB"
  else
    mkdir -p "$ARCHIVE_ROOT/benchmark/aiperf-artifacts"
    tar -C "$AIPERF_ARTIFACT_DIR" -cf - . 2>>"$ARCHIVE_ROOT/telemetry/archive-warnings.txt" | tar -C "$ARCHIVE_ROOT/benchmark/aiperf-artifacts" -xf - 2>>"$ARCHIVE_ROOT/telemetry/archive-warnings.txt" || warn "failed to copy AIPerf artifacts from $AIPERF_ARTIFACT_DIR"
  fi
fi

if [ -d "$STATE_DIR/otel" ]; then
  mkdir -p "$ARCHIVE_ROOT/telemetry/openclaw-otel"
  tar -C "$STATE_DIR/otel" -cf - . 2>>"$ARCHIVE_ROOT/telemetry/archive-warnings.txt" | tar -C "$ARCHIVE_ROOT/telemetry/openclaw-otel" -xf - 2>>"$ARCHIVE_ROOT/telemetry/archive-warnings.txt" || warn "failed to copy OpenClaw OTEL artifacts from $STATE_DIR/otel"
fi

write_host_snapshot environment/host-snapshot-after.json

printf '%s\n' "$BEGIN_MARKER"
tar -C "$ARCHIVE_ROOT" -czf - . 2>/dev/null | base64
printf '\n%s\n' "$END_MARKER"
`)
	return script.String()
}

func (t Task) resolveHostname(r tasks.WorkflowResults) (string, error) {
	if strings.TrimSpace(t.conf.Hostname) != "" {
		return t.conf.Hostname, nil
	}
	if r.ProvisionNemoclawVm != nil {
		if strings.TrimSpace(r.ProvisionNemoclawVm.Hostname) != "" {
			return r.ProvisionNemoclawVm.Hostname, nil
		}
		if strings.TrimSpace(r.ProvisionNemoclawVm.PublicIP) != "" {
			return r.ProvisionNemoclawVm.PublicIP, nil
		}
	}
	return "", fmt.Errorf("hostname is required; set tasks.archive-nemoclaw-run.hostname or ssh.ip_address, or run provision-nemoclaw-vm before archive-nemoclaw-run")
}

func (t Task) workflowRunsTaskBefore(taskName, currentTaskName string) bool {
	workflowName := strings.TrimSpace(t.workflowConf.WorkflowName)
	if workflowName == "" {
		return false
	}
	for _, invocation := range t.workflowConf.Workflows[workflowName] {
		if invocation.Name == currentTaskName {
			return false
		}
		if invocation.Name == taskName {
			return true
		}
	}
	return false
}

func (t Task) backend(r tasks.WorkflowResults) string {
	if strings.TrimSpace(t.conf.Backend) != "" {
		return strings.TrimSpace(t.conf.Backend)
	}
	backends := make([]string, 0, 3)
	if r.DeployOllama != nil {
		backends = append(backends, "ollama")
	}
	if r.DeployVllm != nil {
		backends = append(backends, "vllm")
	}
	if r.DeployNim != nil {
		backends = append(backends, "nim")
	}
	if len(backends) == 1 {
		return backends[0]
	}
	return strings.Join(backends, ",")
}

func (t Task) agent(r tasks.WorkflowResults) string {
	if strings.TrimSpace(t.conf.Agent) != "" {
		return strings.TrimSpace(t.conf.Agent)
	}
	if r.DeployNemohermes != nil {
		return "nemohermes"
	}
	if r.DeployNemoclaw != nil {
		return "openclaw"
	}
	return ""
}

func (t Task) model(r tasks.WorkflowResults) string {
	if strings.TrimSpace(t.conf.Model) != "" {
		return strings.TrimSpace(t.conf.Model)
	}
	backend := t.backend(r)
	if backend == "nim" && r.DeployNim != nil && strings.TrimSpace(r.DeployNim.ModelName) != "" {
		return r.DeployNim.ModelName
	}
	if backend == "vllm" && r.DeployVllm != nil {
		if value := stringMapValue(r.DeployVllm.VLLMArgs, "model"); value != "" {
			return value
		}
	}
	if backend == "ollama" && r.DeployOllama != nil && len(r.DeployOllama.PreloadModels) > 0 {
		return r.DeployOllama.PreloadModels[0]
	}
	return ""
}

func (t Task) containerNames(r tasks.WorkflowResults) []string {
	seen := map[string]struct{}{}
	values := make([]string, 0)
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		if _, ok := seen[value]; ok {
			return
		}
		seen[value] = struct{}{}
		values = append(values, value)
	}
	if r.DeployOllama != nil {
		add(r.DeployOllama.ContainerName)
	}
	if r.DeployVllm != nil {
		add(r.DeployVllm.ContainerName)
	}
	if r.DeployNim != nil {
		add(r.DeployNim.ContainerName)
	}
	for _, value := range t.conf.ContainerNames {
		add(value)
	}
	sort.Strings(values)
	return values
}

func (t Task) sandboxName(r tasks.WorkflowResults) string {
	if r.ValidateNemoclaw != nil && strings.TrimSpace(r.ValidateNemoclaw.SandboxName) != "" {
		return strings.TrimSpace(r.ValidateNemoclaw.SandboxName)
	}
	if r.DeployNemoclaw != nil && strings.TrimSpace(r.DeployNemoclaw.SandboxName) != "" {
		return strings.TrimSpace(r.DeployNemoclaw.SandboxName)
	}
	if r.DeployNemohermes != nil && strings.TrimSpace(r.DeployNemohermes.SandboxName) != "" {
		return strings.TrimSpace(r.DeployNemohermes.SandboxName)
	}
	if r.DestroyNemoclaw != nil && strings.TrimSpace(r.DestroyNemoclaw.SandboxName) != "" {
		return strings.TrimSpace(r.DestroyNemoclaw.SandboxName)
	}
	if r.DestroyNemohermes != nil && strings.TrimSpace(r.DestroyNemohermes.SandboxName) != "" {
		return strings.TrimSpace(r.DestroyNemohermes.SandboxName)
	}
	if strings.TrimSpace(t.workflowConf.Tasks.ValidateNemoclaw.SandboxName) != "" {
		return strings.TrimSpace(t.workflowConf.Tasks.ValidateNemoclaw.SandboxName)
	}
	if strings.TrimSpace(t.workflowConf.Tasks.DeployNemoclaw.SandboxName) != "" {
		return strings.TrimSpace(t.workflowConf.Tasks.DeployNemoclaw.SandboxName)
	}
	if strings.TrimSpace(t.workflowConf.Tasks.DeployNemohermes.SandboxName) != "" {
		return strings.TrimSpace(t.workflowConf.Tasks.DeployNemohermes.SandboxName)
	}
	return ""
}

func runtimeResults(r tasks.WorkflowResults) map[string]any {
	out := map[string]any{}
	if r.DeployOllama != nil {
		out["ollama"] = r.DeployOllama
	}
	if r.DeployVllm != nil {
		out["vllm"] = r.DeployVllm
	}
	if r.DeployNim != nil {
		out["nim"] = r.DeployNim
	}
	return out
}

func agentResults(r tasks.WorkflowResults) map[string]any {
	out := map[string]any{}
	if r.DeployNemoclaw != nil {
		out["openclaw"] = r.DeployNemoclaw
	}
	if r.DeployNemohermes != nil {
		out["nemohermes"] = r.DeployNemohermes
	}
	return out
}

func destroyResults(r tasks.WorkflowResults) map[string]any {
	out := map[string]any{}
	if r.DestroyOllama != nil {
		out["ollama"] = r.DestroyOllama
	}
	if r.DestroyVllm != nil {
		out["vllm"] = r.DestroyVllm
	}
	if r.DestroyNim != nil {
		out["nim"] = r.DestroyNim
	}
	if r.DestroyNemoclaw != nil {
		out["openclaw"] = r.DestroyNemoclaw
	}
	if r.DestroyNemohermes != nil {
		out["nemohermes"] = r.DestroyNemohermes
	}
	return out
}

func inferVMPreserved(r tasks.WorkflowResults) bool {
	return r.ProvisionNemoclawVm != nil && r.DeprovisionNemoclawVm == nil
}

func taskResultPresent(name string, r tasks.WorkflowResults) bool {
	switch name {
	case "provision-nemoclaw-vm":
		return r.ProvisionNemoclawVm != nil
	case "connect-nemoclaw-vm":
		return r.ConnectNemoclawVm != nil
	case "deploy-openshell":
		return r.DeployOpenshell != nil
	case "deploy-ollama":
		return r.DeployOllama != nil
	case "deploy-vllm":
		return r.DeployVllm != nil
	case "deploy-nim":
		return r.DeployNim != nil
	case "deploy-nemoclaw":
		return r.DeployNemoclaw != nil
	case "deploy-nemohermes":
		return r.DeployNemohermes != nil
	case "validate-nemoclaw":
		return r.ValidateNemoclaw != nil
	case "agent-eval":
		return r.AgentEval != nil
	case "validate-nemo-deep-code":
		return r.NemoDeepCode != nil
	case "aiperf":
		return r.Aiperf != nil
	case "destroy-ollama":
		return r.DestroyOllama != nil
	case "destroy-vllm":
		return r.DestroyVllm != nil
	case "destroy-nim":
		return r.DestroyNim != nil
	case "destroy-nemoclaw":
		return r.DestroyNemoclaw != nil
	case "destroy-nemohermes":
		return r.DestroyNemohermes != nil
	case "destroy-openshell":
		return r.DestroyOpenshell != nil
	case "deprovision-nemoclaw-vm":
		return r.DeprovisionNemoclawVm != nil
	case TaskName:
		return r.ArchiveNemoclawRun != nil
	default:
		return false
	}
}

func workflowTaskNames(invocations []tasks.TaskInvocation) []string {
	values := make([]string, 0, len(invocations))
	for _, invocation := range invocations {
		values = append(values, invocation.Name)
	}
	return values
}

func workflowIncludesTask(invocations []tasks.TaskInvocation, taskName string) bool {
	for _, invocation := range invocations {
		if invocation.Name == taskName {
			return true
		}
	}
	return false
}

func lifecycleOccurrencesByTask(exportedStats []byte) map[string][]lifecycleOccurrence {
	var entries []metricEntry
	if err := json.Unmarshal(bytes.TrimSpace(exportedStats), &entries); err != nil {
		return nil
	}

	index := map[string]map[int]*lifecycleOccurrence{}
	for _, entry := range entries {
		taskName := attrString(entry.Attributes, "task")
		if taskName == "" {
			continue
		}
		path := attrString(entry.Attributes, "path")
		if path == "" {
			continue
		}
		occurrenceID := attrInt(entry.Attributes, "task_occurrence")
		if occurrenceID <= 0 {
			occurrenceID = 1
		}
		if index[taskName] == nil {
			index[taskName] = map[int]*lifecycleOccurrence{}
		}
		occurrence := index[taskName][occurrenceID]
		if occurrence == nil {
			occurrence = &lifecycleOccurrence{
				Task:       taskName,
				Occurrence: occurrenceID,
			}
			index[taskName][occurrenceID] = occurrence
		}
		switch path {
		case "dante_attempt":
			occurrence.Attempt = int(numberValue(entry.Value))
		case "dante_started_unix_ms":
			occurrence.StartedUnixMS = int64(numberValue(entry.Value))
		case "dante_duration_ms":
			occurrence.DurationMS = int64(numberValue(entry.Value))
		case "dante_task_state":
			state := attrString(entry.Attributes, "value")
			if state != "running" || occurrence.State == "" {
				occurrence.State = state
			}
		case "status":
			status := attrString(entry.Attributes, "value")
			if status != "" {
				occurrence.Status = status
			}
		case "dante_reason":
			occurrence.Reason = attrString(entry.Attributes, "value")
		case "dante_error":
			occurrence.Error = attrString(entry.Attributes, "value")
		case "dante_workflow":
			occurrence.Workflow = attrString(entry.Attributes, "value")
		}
	}

	out := map[string][]lifecycleOccurrence{}
	for taskName, byOccurrence := range index {
		ids := make([]int, 0, len(byOccurrence))
		for id := range byOccurrence {
			ids = append(ids, id)
		}
		sort.Ints(ids)
		for _, id := range ids {
			out[taskName] = append(out[taskName], *byOccurrence[id])
		}
	}
	return out
}

func lifecycleOccurrenceFor(values map[string][]lifecycleOccurrence, taskName string, ordinal int) (lifecycleOccurrence, bool) {
	if ordinal <= 0 {
		ordinal = 1
	}
	occurrences := values[taskName]
	if ordinal > len(occurrences) {
		return lifecycleOccurrence{}, false
	}
	return occurrences[ordinal-1], true
}

func timelineTerminalStatus(occurrence lifecycleOccurrence) string {
	state := strings.TrimSpace(occurrence.State)
	if state == "" {
		state = strings.TrimSpace(occurrence.Status)
	}
	switch state {
	case "success":
		return "completed"
	case "failed":
		return "failed"
	case "skipped":
		return "skipped"
	case "running":
		if occurrence.DurationMS > 0 {
			return "completed"
		}
		return ""
	case "":
		return ""
	default:
		return state
	}
}

func unixMillisToTime(value int64) time.Time {
	return time.Unix(0, value*int64(time.Millisecond)).UTC()
}

func runTimeRange(exportedStats []byte) (string, string) {
	lifecycle := lifecycleOccurrencesByTask(exportedStats)
	var started int64
	var ended int64
	for _, occurrences := range lifecycle {
		for _, occurrence := range occurrences {
			if occurrence.StartedUnixMS <= 0 {
				continue
			}
			if started == 0 || occurrence.StartedUnixMS < started {
				started = occurrence.StartedUnixMS
			}
			candidateEnd := occurrence.StartedUnixMS + occurrence.DurationMS
			if candidateEnd > ended {
				ended = candidateEnd
			}
		}
	}
	if started == 0 {
		return "", ""
	}
	return unixMillisToTime(started).Format(time.RFC3339Nano), unixMillisToTime(ended).Format(time.RFC3339Nano)
}

func danteBuildMetadata() map[string]any {
	out := map[string]any{
		"version":        firstNonEmpty(os.Getenv("DANTE_VERSION"), "unknown"),
		"git_commit_sha": firstNonEmpty(os.Getenv("DANTE_GIT_COMMIT"), os.Getenv("GIT_COMMIT"), os.Getenv("CI_COMMIT_SHA")),
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if info.Main.Version != "" && info.Main.Version != "(devel)" && out["version"] == "unknown" {
			out["version"] = info.Main.Version
		}
		out["module_path"] = info.Main.Path
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				if strings.TrimSpace(fmt.Sprint(out["git_commit_sha"])) == "" {
					out["git_commit_sha"] = setting.Value
				}
			case "vcs.modified":
				out["git_modified"] = setting.Value == "true"
			case "vcs.time":
				out["git_commit_time"] = setting.Value
			}
		}
	}
	return out
}

func (t Task) cloudInstanceMetadata(r tasks.WorkflowResults) map[string]any {
	out := map[string]any{}
	if r.ProvisionNemoclawVm != nil {
		out["provider"] = r.ProvisionNemoclawVm.Provider
		out["instance_id"] = r.ProvisionNemoclawVm.InstanceID
		out["region"] = r.ProvisionNemoclawVm.Region
		out["public_ip"] = r.ProvisionNemoclawVm.PublicIP
		out["private_ip"] = r.ProvisionNemoclawVm.PrivateIP
		out["hostname"] = r.ProvisionNemoclawVm.Hostname
		out["ssm_target"] = r.ProvisionNemoclawVm.SSMTarget
		if value := strings.TrimSpace(r.ProvisionNemoclawVm.TFVars["instance_type"]); value != "" {
			out["instance_type"] = value
		}
		if value := strings.TrimSpace(t.workflowConf.Tasks.ProvisionNemoclawVm.InstanceType); value != "" {
			out["instance_type"] = value
		}
		if metrics := readProvisionMetricsMetadata(r.ProvisionNemoclawVm.Metrics); len(metrics) > 0 {
			for key, value := range metrics {
				if _, exists := out[key]; !exists || fmt.Sprint(out[key]) == "" {
					out[key] = value
				}
			}
		}
		return compactMap(out)
	}
	out["hostname"] = t.conf.Hostname
	out["provider"] = "external"
	return compactMap(out)
}

func readProvisionMetricsMetadata(path string) map[string]any {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var metrics map[string]any
	if err := json.Unmarshal(content, &metrics); err != nil {
		return nil
	}
	out := map[string]any{}
	if requested, ok := metrics["requested_capacity"].(map[string]any); ok {
		for _, key := range []string{"instance_type", "gpu_type", "gpu_count", "vcpu", "ram", "disk_size", "region"} {
			if value := requested[key]; value != nil && fmt.Sprint(value) != "" {
				out[key] = value
			}
		}
	}
	if placement, ok := metrics["cost_placement"].(map[string]any); ok {
		for _, key := range []string{"availability_zone", "instance_id"} {
			if value := placement[key]; value != nil && fmt.Sprint(value) != "" {
				out[key] = value
			}
		}
	}
	return out
}

func (t Task) imageArtifacts(r tasks.WorkflowResults, exportedStats []byte) map[string]any {
	out := map[string]any{}
	add := func(key, image, container string) {
		image = strings.TrimSpace(image)
		if image == "" {
			return
		}
		out[key] = compactMap(map[string]any{
			"image":           image,
			"container_name":  container,
			"resolved_digest": resolvedDigestForTask(exportedStats, "deploy-"+key),
		})
	}
	if r.DeployOllama != nil {
		add("ollama", r.DeployOllama.Image, r.DeployOllama.ContainerName)
	}
	if r.DeployVllm != nil {
		add("vllm", r.DeployVllm.Image, r.DeployVllm.ContainerName)
	}
	if r.DeployNim != nil {
		add("nim", r.DeployNim.Image, r.DeployNim.ContainerName)
	}
	return out
}

func resolvedDigestForTask(exportedStats []byte, taskName string) string {
	var entries []metricEntry
	if err := json.Unmarshal(bytes.TrimSpace(exportedStats), &entries); err != nil {
		return ""
	}
	for _, entry := range entries {
		if attrString(entry.Attributes, "task") != taskName {
			continue
		}
		if attrString(entry.Attributes, "path") != "image_pull.resolved_digest" {
			continue
		}
		return attrString(entry.Attributes, "value")
	}
	return ""
}

func (t Task) vmReuseSummary(r tasks.WorkflowResults) map[string]any {
	instanceID := ""
	if r.ProvisionNemoclawVm != nil {
		instanceID = strings.TrimSpace(r.ProvisionNemoclawVm.InstanceID)
	}
	reuseID := strings.TrimSpace(t.conf.VMReuseID)
	if reuseID == "" {
		reuseID = firstNonEmpty(instanceID, strings.TrimSpace(t.conf.Hostname), strings.TrimSpace(t.workflowConf.SSH.IPAddress))
	}
	destroyed := map[string]any{}
	preserved := map[string]any{}
	if r.DestroyOllama != nil {
		destroyed["ollama_container"] = r.DestroyOllama.ContainerName
		preserved["ollama_volume"] = !r.DestroyOllama.RemovedVolume
	}
	if r.DestroyVllm != nil {
		destroyed["vllm_container"] = r.DestroyVllm.ContainerName
		preserved["vllm_cache_volume"] = !r.DestroyVllm.RemovedCacheVolume
	}
	if r.DestroyNim != nil {
		destroyed["nim_container"] = r.DestroyNim.ContainerName
		preserved["nim_cache_volume"] = !r.DestroyNim.RemovedCacheVolume
	}
	if r.DestroyNemoclaw != nil {
		destroyed["openclaw_sandbox"] = r.DestroyNemoclaw.SandboxName
	}
	if r.DestroyNemohermes != nil {
		destroyed["nemohermes_sandbox"] = r.DestroyNemohermes.SandboxName
	}
	return compactMap(map[string]any{
		"id":                   reuseID,
		"instance_id":          instanceID,
		"same_instance_source": map[bool]string{true: "provision_result", false: ""}[instanceID != ""],
		"vm_preserved":         inferVMPreserved(r),
		"destroyed_components": compactMap(destroyed),
		"preserved_state":      compactMap(preserved),
	})
}

func writeFailureSummary(bundleDir string, timeline []timelineEvent, warnings []string) error {
	failures := make([]timelineEvent, 0)
	for _, event := range timeline {
		if event.Status == "failed" {
			failures = append(failures, event)
		}
	}
	if len(failures) == 0 && len(warnings) == 0 {
		return nil
	}
	return writeJSON(filepath.Join(bundleDir, "failure", "failure-summary.json"), map[string]any{
		"failed_events": failures,
		"warnings":      warnings,
	})
}

func writeRuntimeSummary(bundleDir string) error {
	containerRoot := filepath.Join(bundleDir, "runtime", "containers")
	entries, err := os.ReadDir(containerRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	summaries := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(containerRoot, entry.Name(), "inspect.json")
		content, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		summary := containerInspectSummary(content)
		if len(summary) == 0 {
			continue
		}
		summary["artifact_dir"] = filepath.ToSlash(filepath.Join("runtime", "containers", entry.Name()))
		summaries = append(summaries, summary)
	}
	if len(summaries) == 0 {
		return nil
	}
	sort.Slice(summaries, func(i, j int) bool {
		return fmt.Sprint(summaries[i]["name"]) < fmt.Sprint(summaries[j]["name"])
	})
	return writeJSON(filepath.Join(bundleDir, "runtime", "container-summary.json"), summaries)
}

func containerInspectSummary(content []byte) map[string]any {
	var containers []map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(content), &containers); err != nil || len(containers) == 0 {
		return nil
	}
	container := containers[0]
	config, _ := container["Config"].(map[string]any)
	state, _ := container["State"].(map[string]any)
	network, _ := container["NetworkSettings"].(map[string]any)
	return compactMap(map[string]any{
		"id":            shortID(fmt.Sprint(container["Id"])),
		"name":          strings.TrimPrefix(fmt.Sprint(container["Name"]), "/"),
		"image":         firstNonEmpty(fmt.Sprint(config["Image"]), fmt.Sprint(container["Image"])),
		"image_id":      fmt.Sprint(container["Image"]),
		"status":        fmt.Sprint(state["Status"]),
		"running":       state["Running"],
		"restart_count": container["RestartCount"],
		"oom_killed":    state["OOMKilled"],
		"exit_code":     state["ExitCode"],
		"error":         state["Error"],
		"ports":         network["Ports"],
	})
}

func writeAIPerfAnalysis(bundleDir string, manifest map[string]any) error {
	metricsPath := filepath.Join(bundleDir, "benchmark", "aiperf-summary.json")
	if !localFileExists(metricsPath) {
		return nil
	}
	metrics, err := readLocalJSONMap(metricsPath)
	if err != nil {
		return fmt.Errorf("failed to read AIPerf summary for analysis: %w", err)
	}
	analysisDir := filepath.Join(bundleDir, "analysis")
	previous, err := readOptionalLocalJSONMap(filepath.Join(analysisDir, "aiperf-summary.json"))
	if err != nil {
		return fmt.Errorf("failed to read existing AIPerf analysis: %w", err)
	}
	metrics = mergeAIPerfSummaries(mapValue(previous, "aiperf_summary"), metrics)
	rows := aiperfSummaryRows(nemoClawAnalysisLabel(manifest), metrics)
	if len(rows) == 0 {
		return nil
	}

	createdAt := stringMapValue(manifest, "created_at")
	runID := stringMapValue(manifest, "run_id")
	label := nemoClawAnalysisLabel(manifest)
	title := fmt.Sprintf("%s NemoClaw Perf Analysis", label)
	summary := map[string]any{
		"label":          label,
		"run_id":         runID,
		"created_at":     createdAt,
		"source_report":  bundleDir,
		"manifest":       manifest,
		"aiperf_summary": metrics,
		"summary_rows":   rows,
	}

	if err := writeJSON(filepath.Join(analysisDir, "aiperf-summary.json"), summary); err != nil {
		return err
	}
	if err := writeTextFile(filepath.Join(analysisDir, "aiperf-summary.html"), renderAIPerfAnalysisHTML(title, runID, createdAt, metrics, rows)); err != nil {
		return err
	}
	return publishAnalysisIndex(analysisDir, title, createdAt)
}

func mergeAIPerfSummaries(previous, current map[string]any) map[string]any {
	merged := map[string]any{}
	for key, value := range previous {
		merged[key] = value
	}
	for key, value := range current {
		merged[key] = value
	}

	mergedRuns := mergeAIPerfObjects(anySlice(previous["runs"]), anySlice(current["runs"]), aiperfRunKey)
	mergedTargets := mergeAIPerfObjects(anySlice(previous["targets"]), anySlice(current["targets"]), aiperfTargetKey)
	merged["runs"] = mergedRuns
	merged["targets"] = mergedTargets

	successful := 0
	primarySuccessful := 0
	primaryRuns := 0
	models := []string{}
	runtimes := []string{}
	for _, item := range mergedRuns {
		run, _ := item.(map[string]any)
		if run == nil {
			continue
		}
		status := stringMapValue(run, "status")
		if status == "success" {
			successful++
		}
		if firstNonEmpty(stringMapValue(run, "benchmark_role"), "primary") == "primary" {
			primaryRuns++
			if status == "success" {
				primarySuccessful++
			}
		}
		models = appendUniqueString(models, stringMapValue(run, "model"))
		runtimes = appendUniqueString(runtimes, stringMapValue(run, "runtime"))
	}
	merged["run_count"] = len(mergedRuns)
	merged["successful_runs"] = successful
	merged["failed_runs"] = len(mergedRuns) - successful
	merged["primary_run_count"] = primaryRuns
	merged["primary_successful_runs"] = primarySuccessful
	merged["primary_failed_runs"] = primaryRuns - primarySuccessful
	merged["models"] = models
	merged["runtimes"] = runtimes
	return merged
}

func mergeAIPerfObjects(previous, current []any, keyFunc func(map[string]any) string) []any {
	merged := make([]any, 0, len(previous)+len(current))
	indexes := map[string]int{}
	for _, items := range [][]any{previous, current} {
		for _, item := range items {
			value, _ := item.(map[string]any)
			if value == nil {
				continue
			}
			key := keyFunc(value)
			if index, ok := indexes[key]; ok {
				merged[index] = value
				continue
			}
			indexes[key] = len(merged)
			merged = append(merged, value)
		}
	}
	return merged
}

func aiperfRunKey(run map[string]any) string {
	return strings.Join([]string{
		stringMapValue(run, "provider"),
		firstNonEmpty(stringMapValue(run, "target"), stringMapValue(run, "runtime"), stringMapValue(run, "name")),
		stringMapValue(run, "model"),
		fmt.Sprint(run["concurrency"]),
		fmt.Sprint(run["input_tokens_mean"]),
		fmt.Sprint(run["output_tokens_mean"]),
		fmt.Sprint(run["streaming"]),
	}, "|")
}

func aiperfTargetKey(target map[string]any) string {
	return strings.Join([]string{
		stringMapValue(target, "provider"),
		firstNonEmpty(stringMapValue(target, "name"), stringMapValue(target, "runtime")),
		strings.Join(stringSliceFromAny(target["models"]), ","),
	}, "|")
}

func appendUniqueString(values []string, value string) []string {
	if value == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func aiperfSummaryRows(label string, metrics map[string]any) []map[string]any {
	var rows []map[string]any
	seenTargets := map[string]bool{}
	for _, item := range anySlice(metrics["runs"]) {
		run, _ := item.(map[string]any)
		if run == nil {
			continue
		}
		target := firstNonEmpty(stringMapValue(run, "target"), stringMapValue(run, "runtime"), stringMapValue(run, "name"))
		if target == "" {
			continue
		}
		status := stringMapValue(run, "status")
		if status == "" {
			if run["exit_code"] == nil {
				status = "unknown"
			} else if intMapValue(run, "exit_code") == 0 {
				status = "success"
			} else {
				status = "failed"
			}
		}
		failedRequests := intMapValue(run, "failed_requests")
		if failedRequests == 0 {
			failedRequests = intMapValue(run, "errors")
		}
		rows = append(rows, compactMap(map[string]any{
			"run":                    label,
			"target":                 target,
			"runtime":                stringMapValue(run, "runtime"),
			"provider":               stringMapValue(run, "provider"),
			"group":                  stringMapValue(run, "group"),
			"benchmark_role":         stringMapValue(run, "benchmark_role"),
			"model":                  stringMapValue(run, "model"),
			"tokenizer":              stringMapValue(run, "tokenizer"),
			"concurrency":            intMapValue(run, "concurrency"),
			"status":                 status,
			"failed_requests":        failedRequests,
			"requests_per_second":    run["requests_per_second"],
			"output_tokens_per_sec":  run["output_tokens_per_second"],
			"tokens_per_sec_user":    run["tokens_per_second_per_user"],
			"request_latency_p50_ms": run["request_latency_p50"],
			"request_latency_p90_ms": run["request_latency_p90"],
			"ttft_p50_ms":            run["ttft_p50"],
			"ttft_p90_ms":            run["ttft_p90"],
			"duration_ms":            run["duration_ms"],
			"input_tokens_mean":      run["input_tokens_mean"],
			"output_tokens_mean":     run["output_tokens_mean"],
		}))
		seenTargets[stringMapValue(run, "provider")+"|"+target] = true
	}

	for _, item := range anySlice(metrics["targets"]) {
		target, _ := item.(map[string]any)
		if target == nil {
			continue
		}
		name := stringMapValue(target, "name")
		if name == "" || seenTargets[stringMapValue(target, "provider")+"|"+name] {
			continue
		}
		rows = append(rows, compactMap(map[string]any{
			"run":             label,
			"target":          name,
			"runtime":         stringMapValue(target, "runtime"),
			"provider":        stringMapValue(target, "provider"),
			"group":           stringMapValue(target, "group"),
			"benchmark_role":  stringMapValue(target, "benchmark_role"),
			"model":           strings.Join(stringSliceFromAny(target["models"]), ", "),
			"concurrency":     firstIntFromAnySlice(mapValue(metrics, "matrix")["concurrency"]),
			"status":          "not run",
			"failed_requests": 0,
		}))
	}
	return rows
}

func renderAIPerfAnalysisHTML(title, runID, createdAt string, metrics map[string]any, rows []map[string]any) string {
	streaming := boolMapValue(mapValue(metrics, "matrix"), "streaming")
	primaryTitle := "Primary AIPerf Cells"
	if streaming {
		primaryTitle = "Primary Streaming AIPerf Cells"
	}

	var b strings.Builder
	b.WriteString("<!doctype html><html><head><meta charset=\"utf-8\"><style>")
	b.WriteString("body{font-family:Arial,NVIDIA Sans,sans-serif;margin:0;background:#fff;color:#1f2937}.card{border:1px solid #d8dee6;border-radius:8px;margin:0;padding:28px 24px}.subtle{color:#667085;font-size:14px;margin:4px 0 18px}h2{font-size:22px;margin:0 0 10px}table{border-collapse:collapse;width:100%;font-size:14px}th{background:#eef1f5;color:#667085;text-align:left;font-weight:700;padding:10px 12px;border-bottom:1px solid #d8dee6}td{padding:10px 12px;border-bottom:1px solid #d8dee6;font-weight:600}.pill{border-radius:999px;padding:3px 10px;font-weight:700}.success{background:#dff5e7;color:#13824d}.warning{background:#fff0cc;color:#9a6700}.failed{background:#ffe0e0;color:#b42318}.section{margin-top:24px}.nowrap{white-space:nowrap}.muted{color:#667085}")
	b.WriteString("</style></head><body><div class=\"card\">")
	b.WriteString("<h2>")
	b.WriteString(html.EscapeString(primaryTitle))
	b.WriteString("</h2><p class=\"subtle\">")
	b.WriteString(html.EscapeString(aiperfSubtitle(metrics)))
	b.WriteString("</p>")
	b.WriteString("<table><thead><tr><th>Run</th><th>Target</th><th>Conc.</th><th>Status</th><th>Failed req.</th><th>Req/s</th><th>Out tok/s</th><th>Tok/s/user</th><th>p50 latency</th><th>p90 latency</th><th>p50 TTFT</th><th>p90 TTFT</th></tr></thead><tbody>")
	for _, row := range rows {
		status := stringMapValue(row, "status")
		b.WriteString("<tr><td>")
		b.WriteString(html.EscapeString(stringMapValue(row, "run")))
		b.WriteString("</td><td>")
		b.WriteString(html.EscapeString(stringMapValue(row, "target")))
		b.WriteString("</td><td>")
		b.WriteString(formatAIPerfInt(row, "concurrency"))
		b.WriteString("</td><td><span class=\"pill ")
		b.WriteString(html.EscapeString(statusClass(status)))
		b.WriteString("\">")
		b.WriteString(html.EscapeString(status))
		b.WriteString("</span></td><td>")
		b.WriteString(formatAIPerfInt(row, "failed_requests"))
		b.WriteString("</td><td>")
		b.WriteString(formatAIPerfFloat(row, "requests_per_second", "%.3f"))
		b.WriteString("</td><td>")
		b.WriteString(formatAIPerfFloat(row, "output_tokens_per_sec", "%.2f"))
		b.WriteString("</td><td>")
		b.WriteString(formatAIPerfFloat(row, "tokens_per_sec_user", "%.2f"))
		b.WriteString("</td><td>")
		b.WriteString(formatAIPerfMillis(row, "request_latency_p50_ms"))
		b.WriteString("</td><td>")
		b.WriteString(formatAIPerfMillis(row, "request_latency_p90_ms"))
		b.WriteString("</td><td>")
		b.WriteString(formatAIPerfMillis(row, "ttft_p50_ms"))
		b.WriteString("</td><td>")
		b.WriteString(formatAIPerfMillis(row, "ttft_p90_ms"))
		b.WriteString("</td></tr>")
	}
	b.WriteString("</tbody></table>")
	b.WriteString("<div class=\"section\"><h2>Raw AIPerf Minutiae</h2><table><thead><tr><th>Target</th><th>Runtime</th><th>Provider</th><th>Group</th><th>Role</th><th>Model</th><th>Tokenizer</th><th>Duration</th><th>Input</th><th>Output</th></tr></thead><tbody>")
	for _, row := range rows {
		b.WriteString("<tr><td>")
		b.WriteString(html.EscapeString(stringMapValue(row, "target")))
		b.WriteString("</td><td>")
		b.WriteString(html.EscapeString(stringMapValue(row, "runtime")))
		b.WriteString("</td><td>")
		b.WriteString(html.EscapeString(stringMapValue(row, "provider")))
		b.WriteString("</td><td>")
		b.WriteString(html.EscapeString(stringMapValue(row, "group")))
		b.WriteString("</td><td>")
		b.WriteString(html.EscapeString(stringMapValue(row, "benchmark_role")))
		b.WriteString("</td><td>")
		b.WriteString(html.EscapeString(stringMapValue(row, "model")))
		b.WriteString("</td><td>")
		b.WriteString(html.EscapeString(stringMapValue(row, "tokenizer")))
		b.WriteString("</td><td>")
		b.WriteString(formatAIPerfMillis(row, "duration_ms"))
		b.WriteString("</td><td>")
		b.WriteString(formatAIPerfFloat(row, "input_tokens_mean", "%.0f"))
		b.WriteString("</td><td>")
		b.WriteString(formatAIPerfFloat(row, "output_tokens_mean", "%.0f"))
		b.WriteString("</td></tr>")
	}
	b.WriteString("</tbody></table><p class=\"subtle\">Analysis generated from ")
	b.WriteString(html.EscapeString(firstNonEmpty(runID, title)))
	b.WriteString(" at ")
	b.WriteString(html.EscapeString(createdAt))
	b.WriteString("</p></div></div></body></html>\n")
	return b.String()
}

func aiperfSubtitle(metrics map[string]any) string {
	matrix := mapValue(metrics, "matrix")
	input := anyListText(matrix["input_tokens"])
	output := anyListText(matrix["output_tokens"])
	requestCount := formatAIPerfInt(matrix, "request_count")
	endpointType := firstNonEmpty(stringMapValue(matrix, "endpoint_type"), "chat")
	streaming := "Non-streaming"
	if boolMapValue(matrix, "streaming") {
		streaming = "Streaming"
	}
	return fmt.Sprintf("Input tokens: %s. Output tokens: %s. Request count: %s. %s %s endpoint.", input, output, requestCount, streaming, endpointType)
}

func nemoClawAnalysisLabel(manifest map[string]any) string {
	host := strings.ToLower(stringMapValue(manifest, "hostname"))
	switch {
	case strings.Contains(host, "spark-1"), strings.Contains(host, "spark1"):
		return "Spark1"
	case strings.Contains(host, "spark-2"), strings.Contains(host, "spark2"):
		return "Spark2"
	case strings.TrimSpace(host) != "":
		return stringMapValue(manifest, "hostname")
	default:
		return "NemoClaw"
	}
}

func writeNemoDeepCodeAnalysis(bundleDir string, manifest map[string]any) error {
	metricsPath := filepath.Join(bundleDir, "nemo-deep-code", "metrics.json")
	if !localFileExists(metricsPath) {
		return nil
	}
	metrics, err := readLocalJSONMap(metricsPath)
	if err != nil {
		return fmt.Errorf("failed to read Nemo Deep Code metrics for analysis: %w", err)
	}
	deployMetrics, err := readOptionalLocalJSONMap(filepath.Join(bundleDir, "deploy", "deploy-nemoclaw-metrics.json"))
	if err != nil {
		return err
	}
	checks, err := readOptionalLocalJSONMap(filepath.Join(bundleDir, "nemo-deep-code", "checks.json"))
	if err != nil {
		return err
	}
	config, err := readOptionalLocalJSONMap(filepath.Join(bundleDir, "nemo-deep-code", "config.json"))
	if err != nil {
		return err
	}

	createdAt := stringMapValue(manifest, "created_at")
	runID := stringMapValue(manifest, "run_id")
	label := nemoDeepCodeAnalysisLabel(manifest)
	title := fmt.Sprintf("%s Nemo Deep Code Perf Analysis", label)
	summaryRows := nemoDeepCodeSummaryRows(label, manifest, deployMetrics, metrics)
	summary := map[string]any{
		"label":                  label,
		"run_id":                 runID,
		"created_at":             createdAt,
		"source_report":          bundleDir,
		"manifest":               manifest,
		"deploy_metrics":         deployMetrics,
		"nemo_deep_code_metrics": metrics,
		"checks":                 checks,
		"config":                 config,
		"summary_rows":           summaryRows,
	}

	analysisDir := filepath.Join(bundleDir, "analysis")
	if err := writeJSON(filepath.Join(analysisDir, "nemo-deep-code-summary.json"), summary); err != nil {
		return err
	}
	if err := writeTextFile(filepath.Join(analysisDir, "nemo-deep-code-summary.html"), renderNemoDeepCodeAnalysisHTML(title, runID, createdAt, summaryRows, metrics)); err != nil {
		return err
	}
	return publishAnalysisIndex(analysisDir, title, createdAt)
}

func publishAnalysisIndex(analysisDir, singleTitle, createdAt string) error {
	type artifact struct {
		base string
	}
	candidates := []artifact{
		{base: "aiperf-summary"},
		{base: "nemo-deep-code-summary"},
	}
	available := make([]artifact, 0, len(candidates))
	for _, candidate := range candidates {
		if localFileExists(filepath.Join(analysisDir, candidate.base+".html")) && localFileExists(filepath.Join(analysisDir, candidate.base+".json")) {
			available = append(available, candidate)
		}
	}
	if len(available) == 0 {
		return nil
	}

	title := singleTitle
	if len(available) == 1 {
		if err := copyLocalFile(filepath.Join(analysisDir, available[0].base+".html"), filepath.Join(analysisDir, "perf-summary.html")); err != nil {
			return err
		}
		if err := copyLocalFile(filepath.Join(analysisDir, available[0].base+".json"), filepath.Join(analysisDir, "perf-summary.json")); err != nil {
			return err
		}
	} else {
		title = "NemoClaw Performance Analysis"
		combined := map[string]any{"created_at": createdAt, "analyses": map[string]any{}}
		analysisMap := combined["analyses"].(map[string]any)
		documents := make([]string, 0, len(available))
		for _, item := range available {
			summary, err := readLocalJSONMap(filepath.Join(analysisDir, item.base+".json"))
			if err != nil {
				return err
			}
			analysisMap[item.base] = summary
			document, err := os.ReadFile(filepath.Join(analysisDir, item.base+".html"))
			if err != nil {
				return err
			}
			documents = append(documents, string(document))
		}
		if err := writeJSON(filepath.Join(analysisDir, "perf-summary.json"), combined); err != nil {
			return err
		}
		if err := writeTextFile(filepath.Join(analysisDir, "perf-summary.html"), combineAnalysisHTML(documents)); err != nil {
			return err
		}
	}
	return writeJSON(filepath.Join(analysisDir, "manifest.json"), map[string]any{
		"title": title, "type": "perf-summary", "html": "perf-summary.html", "json": "perf-summary.json",
		"source": "archive-nemoclaw-run", "created_at": createdAt,
	})
}

func copyLocalFile(source, destination string) error {
	content, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return os.WriteFile(destination, content, 0o644)
}

func combineAnalysisHTML(documents []string) string {
	var styles strings.Builder
	var bodies strings.Builder
	for index, document := range documents {
		if start, end := strings.Index(document, "<style>"), strings.Index(document, "</style>"); start >= 0 && end > start {
			styles.WriteString(document[start+len("<style>") : end])
		}
		if start, end := strings.Index(document, "<body>"), strings.LastIndex(document, "</body>"); start >= 0 && end > start {
			if index > 0 {
				bodies.WriteString("<div style=\"height:24px\"></div>")
			}
			bodies.WriteString(document[start+len("<body>") : end])
		}
	}
	return "<!doctype html><html><head><meta charset=\"utf-8\"><style>" + styles.String() + "</style></head><body>" + bodies.String() + "</body></html>"
}

func nemoDeepCodeSummaryRows(label string, manifest, deployMetrics, metrics map[string]any) []map[string]any {
	provider := stringMapValue(mapValue(deployMetrics, "inference"), "selected_provider")
	if provider == "" {
		provider = stringMapValue(mapValue(deployMetrics, "inference"), "installer_provider")
	}
	model := firstNonEmpty(
		stringMapValue(manifest, "model"),
		stringMapValue(mapValue(deployMetrics, "inference"), "model"),
	)
	totalRuns := intMapValue(metrics, "total_runs")
	if totalRuns == 0 {
		totalRuns = intMapValue(metrics, "prompt_count")
	}
	successes := intMapValue(metrics, "successful_runs")
	failures := intMapValue(metrics, "failed_runs")
	passRate := floatMapValue(metrics, "pass_rate")
	if passRate == 0 && totalRuns > 0 {
		passRate = float64(successes) / float64(totalRuns)
	}
	status := stringMapValue(metrics, "status")
	if status == "" {
		if failures == 0 && totalRuns > 0 {
			status = "success"
		} else {
			status = "warning"
		}
	}
	return []map[string]any{compactMap(map[string]any{
		"run":               label,
		"workflow":          stringMapValue(manifest, "workflow_name"),
		"provider":          provider,
		"model":             model,
		"status":            status,
		"total_runs":        totalRuns,
		"successes":         successes,
		"failures":          failures,
		"pass_rate":         passRate,
		"repetitions":       intMapValue(metrics, "repetitions"),
		"parallel_workers":  intMapValue(metrics, "parallel_workers"),
		"prompt_wall_p50_s": floatMapValue(metrics, "prompt_wall_clock_p50_seconds"),
		"prompt_wall_p90_s": floatMapValue(metrics, "prompt_wall_clock_p90_seconds"),
		"deepcode_task_s":   floatMapValue(metrics, "wall_clock_seconds"),
		"install_deploy_s":  deployDurationSeconds(deployMetrics),
		"dcode_available":   boolMapValue(metrics, "dcode_available"),
		"config_present":    boolMapValue(metrics, "deepagents_config_present"),
		"quality_status":    status,
		"quality_note":      nemoDeepCodeQualityNote(metrics),
	})}
}

func renderNemoDeepCodeAnalysisHTML(title, runID, createdAt string, rows []map[string]any, metrics map[string]any) string {
	var b strings.Builder
	b.WriteString("<!doctype html><html><head><meta charset=\"utf-8\"><style>")
	b.WriteString("body{font-family:Arial,NVIDIA Sans,sans-serif;margin:0;background:#fff;color:#1f2937}.card{border:1px solid #d8dee6;border-radius:8px;margin:0;padding:28px 24px}.subtle{color:#667085;font-size:14px;margin:4px 0 18px}h2{font-size:22px;margin:0 0 10px}table{border-collapse:collapse;width:100%;font-size:14px}th{background:#eef1f5;color:#667085;text-align:left;font-weight:700;padding:10px 12px;border-bottom:1px solid #d8dee6}td{padding:10px 12px;border-bottom:1px solid #d8dee6;font-weight:600}.pill{border-radius:999px;padding:3px 10px;font-weight:700}.success{background:#dff5e7;color:#13824d}.warning{background:#fff0cc;color:#9a6700}.failed{background:#ffe0e0;color:#b42318}.section{margin-top:24px}")
	b.WriteString("</style></head><body><div class=\"card\">")
	b.WriteString("<h2>")
	b.WriteString(html.EscapeString(title))
	b.WriteString("</h2><p class=\"subtle\">Run ")
	b.WriteString(html.EscapeString(runID))
	b.WriteString(" | generated ")
	b.WriteString(html.EscapeString(createdAt))
	b.WriteString("</p>")
	b.WriteString("<table><thead><tr><th>Run</th><th>Workflow</th><th>Provider</th><th>Model</th><th>Status</th><th>Runs</th><th>Success</th><th>Failed</th><th>Pass rate</th><th>p50 wall</th><th>p90 wall</th><th>Workers</th><th>Total task</th></tr></thead><tbody>")
	for _, row := range rows {
		status := stringMapValue(row, "status")
		b.WriteString("<tr><td>")
		b.WriteString(html.EscapeString(stringMapValue(row, "run")))
		b.WriteString("</td><td>")
		b.WriteString(html.EscapeString(stringMapValue(row, "workflow")))
		b.WriteString("</td><td>")
		b.WriteString(html.EscapeString(stringMapValue(row, "provider")))
		b.WriteString("</td><td>")
		b.WriteString(html.EscapeString(stringMapValue(row, "model")))
		b.WriteString("</td><td><span class=\"pill ")
		b.WriteString(html.EscapeString(statusClass(status)))
		b.WriteString("\">")
		b.WriteString(html.EscapeString(status))
		b.WriteString("</span></td><td>")
		b.WriteString(strconv.Itoa(intMapValue(row, "total_runs")))
		b.WriteString("</td><td>")
		b.WriteString(strconv.Itoa(intMapValue(row, "successes")))
		b.WriteString("</td><td>")
		b.WriteString(strconv.Itoa(intMapValue(row, "failures")))
		b.WriteString("</td><td>")
		b.WriteString(formatRatio(floatMapValue(row, "pass_rate")))
		b.WriteString("</td><td>")
		b.WriteString(formatSeconds(floatMapValue(row, "prompt_wall_p50_s")))
		b.WriteString("</td><td>")
		b.WriteString(formatSeconds(floatMapValue(row, "prompt_wall_p90_s")))
		b.WriteString("</td><td>")
		b.WriteString(strconv.Itoa(intMapValue(row, "parallel_workers")))
		b.WriteString("</td><td>")
		b.WriteString(formatSeconds(floatMapValue(row, "deepcode_task_s")))
		b.WriteString("</td></tr>")
	}
	b.WriteString("</tbody></table>")
	if promptRows, ok := metrics["summary_rows"].([]any); ok && len(promptRows) > 0 {
		b.WriteString("<div class=\"section\"><h2>Prompt Rows</h2><table><thead><tr><th>Prompt</th><th>Runs</th><th>Success</th><th>Failed</th><th>Pass rate</th><th>p50 wall</th><th>p90 wall</th></tr></thead><tbody>")
		for _, promptRow := range promptRows {
			rowMap, _ := promptRow.(map[string]any)
			b.WriteString("<tr><td>")
			b.WriteString(html.EscapeString(stringMapValue(rowMap, "name")))
			b.WriteString("</td><td>")
			b.WriteString(strconv.Itoa(intMapValue(rowMap, "total_runs")))
			b.WriteString("</td><td>")
			b.WriteString(strconv.Itoa(intMapValue(rowMap, "successful_runs")))
			b.WriteString("</td><td>")
			b.WriteString(strconv.Itoa(intMapValue(rowMap, "failed_runs")))
			b.WriteString("</td><td>")
			b.WriteString(formatRatio(floatMapValue(rowMap, "pass_rate")))
			b.WriteString("</td><td>")
			b.WriteString(formatSeconds(floatMapValue(rowMap, "wall_clock_p50_seconds")))
			b.WriteString("</td><td>")
			b.WriteString(formatSeconds(floatMapValue(rowMap, "wall_clock_p90_seconds")))
			b.WriteString("</td></tr>")
		}
		b.WriteString("</tbody></table></div>")
	}
	b.WriteString("</div></body></html>\n")
	return b.String()
}

func nemoDeepCodeAnalysisLabel(manifest map[string]any) string {
	host := strings.ToLower(stringMapValue(manifest, "hostname"))
	switch {
	case strings.Contains(host, "spark-1"), strings.Contains(host, "spark1"):
		return "Spark1"
	case strings.Contains(host, "spark-2"), strings.Contains(host, "spark2"):
		return "Spark2"
	case strings.TrimSpace(host) != "":
		return stringMapValue(manifest, "hostname")
	default:
		return "Nemo Deep Code"
	}
}

func nemoDeepCodeQualityNote(metrics map[string]any) string {
	failures := intMapValue(metrics, "failed_runs")
	total := intMapValue(metrics, "total_runs")
	if total == 0 {
		total = intMapValue(metrics, "prompt_count")
	}
	if failures == 0 && total > 0 {
		return "dcode exited successfully and all configured output checks passed."
	}
	return "One or more dcode prompt runs failed or missed expected output checks."
}

func deployDurationSeconds(deployMetrics map[string]any) float64 {
	ms := floatMapValue(deployMetrics, "duration_ms")
	if ms == 0 {
		return 0
	}
	return ms / 1000
}

func readOptionalLocalJSONMap(path string) (map[string]any, error) {
	if !localFileExists(path) {
		return nil, nil
	}
	return readLocalJSONMap(path)
}

func readLocalJSONMap(path string) (map[string]any, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var value map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(content), &value); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return value, nil
}

func writeTextFile(path, content string) error {
	if err := utils.MkdirAllWorldReadable(filepath.Dir(path)); err != nil {
		return fmt.Errorf("failed to create directory for %s: %w", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return nil
}

func localFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func mapValue(values map[string]any, key string) map[string]any {
	if values == nil {
		return nil
	}
	result, _ := values[key].(map[string]any)
	return result
}

func intMapValue(values map[string]any, key string) int {
	if values == nil {
		return 0
	}
	switch value := values[key].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	case json.Number:
		i, _ := value.Int64()
		return int(i)
	case string:
		i, _ := strconv.Atoi(value)
		return i
	default:
		return 0
	}
}

func floatMapValue(values map[string]any, key string) float64 {
	if values == nil {
		return 0
	}
	switch value := values[key].(type) {
	case float64:
		return value
	case float32:
		return float64(value)
	case int:
		return float64(value)
	case int64:
		return float64(value)
	case json.Number:
		f, _ := value.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(value, 64)
		return f
	default:
		return 0
	}
}

func boolMapValue(values map[string]any, key string) bool {
	if values == nil {
		return false
	}
	value, _ := values[key].(bool)
	return value
}

func statusClass(status string) string {
	switch strings.ToLower(status) {
	case "success", "ok", "passed", "valid":
		return "success"
	case "warning", "not run", "limited", "unknown":
		return "warning"
	default:
		return "failed"
	}
}

func formatSeconds(value float64) string {
	if value == 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.2f s", value)
}

func formatRatio(value float64) string {
	return fmt.Sprintf("%.3f", value)
}

func anySlice(value any) []any {
	switch typed := value.(type) {
	case []any:
		return typed
	case []map[string]any:
		result := make([]any, 0, len(typed))
		for _, item := range typed {
			result = append(result, item)
		}
		return result
	default:
		return nil
	}
}

func stringSliceFromAny(value any) []string {
	var result []string
	for _, item := range anySlice(value) {
		text := strings.TrimSpace(fmt.Sprint(item))
		if text != "" {
			result = append(result, text)
		}
	}
	return result
}

func firstIntFromAnySlice(value any) int {
	for _, item := range anySlice(value) {
		switch typed := item.(type) {
		case int:
			return typed
		case int64:
			return int(typed)
		case float64:
			return int(typed)
		case json.Number:
			i, _ := typed.Int64()
			return int(i)
		case string:
			i, _ := strconv.Atoi(typed)
			return i
		}
	}
	return 0
}

func anyListText(value any) string {
	items := stringSliceFromAny(value)
	if len(items) == 0 {
		text := strings.TrimSpace(fmt.Sprint(value))
		if text == "" || text == "<nil>" {
			return "n/a"
		}
		return text
	}
	return strings.Join(items, ", ")
}

func formatAIPerfInt(values map[string]any, key string) string {
	if !mapHasValue(values, key) {
		return "n/a"
	}
	return strconv.Itoa(intMapValue(values, key))
}

func formatAIPerfFloat(values map[string]any, key, format string) string {
	if !mapHasValue(values, key) {
		return "n/a"
	}
	return fmt.Sprintf(format, floatMapValue(values, key))
}

func formatAIPerfMillis(values map[string]any, key string) string {
	if !mapHasValue(values, key) {
		return "n/a"
	}
	return fmt.Sprintf("%.2f s", floatMapValue(values, key)/1000)
}

func mapHasValue(values map[string]any, key string) bool {
	if values == nil {
		return false
	}
	normalizedKey := strings.ReplaceAll(key, "-", "_")
	for k, v := range values {
		if strings.EqualFold(strings.ReplaceAll(k, "-", "_"), normalizedKey) {
			return v != nil
		}
	}
	return false
}

func ensureBundleLayout(bundleDir string) error {
	for _, dir := range []string{
		"",
		"analysis",
		"environment",
		"deploy",
		"validation",
		"agent-eval",
		"validate-nemo-deep-code",
		"benchmark",
		"telemetry",
		"destroy",
		"logs",
		"runtime",
		"failure",
	} {
		path := bundleDir
		if dir != "" {
			path = filepath.Join(bundleDir, dir)
		}
		if err := utils.MkdirAllWorldReadable(path); err != nil {
			return fmt.Errorf("failed to create NemoClaw archive directory %s: %w", path, err)
		}
	}
	return nil
}

func writeJSON(path string, value any) error {
	if err := utils.MkdirAllWorldReadable(filepath.Dir(path)); err != nil {
		return fmt.Errorf("failed to create directory for %s: %w", path, err)
	}
	content, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal %s: %w", path, err)
	}
	content = append(content, '\n')
	if err := os.WriteFile(path, content, 0644); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return nil
}

func bundleCheck(bundleDir string, warnings []string, opts bundleCheckOptions) map[string]any {
	required := []string{
		"manifest.json",
		"timeline.json",
		"logs/workflow-results-before-archive.json",
		"logs/log-before-archive.json",
		"logs/stats-before-archive.json",
	}
	if opts.RemoteExtracted {
		required = append(required,
			"environment/host-snapshot-after.json",
			"environment/host-snapshot-before.json",
			"runtime/docker-ps.json",
			"telemetry/ports.txt",
		)
		if opts.IncludeAgentEval {
			required = append(required, "agent-eval/metrics.json")
		}
		if opts.IncludeNemoDeepCode {
			required = append(required, "nemo-deep-code/metrics.json")
		}
		if opts.IncludeAIPerf {
			required = append(required, "benchmark/aiperf-artifacts")
		}
	}
	files := map[string]bool{}
	ok := true
	for _, relative := range required {
		_, err := os.Stat(filepath.Join(bundleDir, relative))
		present := err == nil
		files[relative] = present
		if !present {
			ok = false
		}
	}
	parseErrors := jsonParseErrors(bundleDir)
	if len(parseErrors) > 0 {
		ok = false
	}
	secretFindings := scanSecretFindings(bundleDir)
	if len(secretFindings) > 0 {
		ok = false
	}
	status := "ok"
	if !ok {
		status = "incomplete"
	}
	if len(secretFindings) > 0 {
		status = "unsafe"
	}
	return map[string]any{
		"status":         status,
		"required_files": files,
		"parseable_json": map[string]any{
			"status": map[bool]string{true: "ok", false: "failed"}[len(parseErrors) == 0],
			"errors": parseErrors,
		},
		"secret_scan": map[string]any{
			"status":            map[bool]string{true: "ok", false: "failed"}[len(secretFindings) == 0],
			"redaction_enabled": opts.Redaction,
			"findings":          secretFindings,
		},
		"warnings": warnings,
	}
}

func jsonParseErrors(root string) map[string]string {
	errors := map[string]string{}
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Base(path) == "bundle-check.json" {
			return nil
		}
		if filepath.Ext(path) != ".json" {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			relative, _ := filepath.Rel(root, path)
			errors[filepath.ToSlash(relative)] = err.Error()
			return nil
		}
		var decoded any
		decoder := json.NewDecoder(bytes.NewReader(content))
		decoder.UseNumber()
		if err := decoder.Decode(&decoded); err != nil {
			relative, _ := filepath.Rel(root, path)
			errors[filepath.ToSlash(relative)] = err.Error()
		}
		return nil
	})
	return errors
}

func scanSecretFindings(root string) []secretFinding {
	patterns := []struct {
		name    string
		pattern *regexp.Regexp
	}{
		{"private_key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
		{"aws_access_key", regexp.MustCompile(`\bA(KIA|SIA)[A-Z0-9]{16}\b`)},
		{"nvidia_api_key", regexp.MustCompile(`\bnvapi-[A-Za-z0-9_-]{20,}\b`)},
		{"huggingface_token", regexp.MustCompile(`\bhf_[A-Za-z0-9]{20,}\b`)},
		{"github_token", regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9_]{20,}\b`)},
		{"bearer_token", regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]{12,}`)},
		{"secret_assignment", regexp.MustCompile(`(?i)\b(api[_-]?key|token|password|secret|session[_-]?token|authorization)\b["'\s:=]+([^"',\s}\]]{8,})`)},
	}
	findings := make([]secretFinding, 0)
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Base(path) == "bundle-check.json" {
			return nil
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 20*1024*1024 {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil || bytes.Contains(content, []byte{0}) || !utf8.Valid(content) {
			return nil
		}
		text := string(content)
		relative, _ := filepath.Rel(root, path)
		relative = filepath.ToSlash(relative)
		for _, candidate := range patterns {
			if hasUnredactedSecretMatch(candidate.pattern, text) {
				findings = append(findings, secretFinding{Path: relative, Pattern: candidate.name})
				if len(findings) >= 50 {
					return filepath.SkipAll
				}
			}
		}
		return nil
	})
	return findings
}

func hasUnredactedSecretMatch(pattern *regexp.Regexp, text string) bool {
	for _, match := range pattern.FindAllString(text, -1) {
		if !strings.Contains(strings.ToLower(match), "<redacted>") {
			return true
		}
	}
	return false
}

func extractArchivePayload(output []byte) ([]byte, error) {
	text := string(output)
	start := strings.Index(text, archiveBeginMarker)
	end := strings.Index(text, archiveEndMarker)
	if start < 0 || end < 0 || end <= start {
		if strings.TrimSpace(text) == "" {
			return nil, nil
		}
		return nil, fmt.Errorf("remote archive output did not contain expected archive markers")
	}
	encoded := text[start+len(archiveBeginMarker) : end]
	encoded = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' || r == ' ' {
			return -1
		}
		return r
	}, encoded)
	if encoded == "" {
		return nil, nil
	}
	payload, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("failed to decode remote archive payload: %w", err)
	}
	return payload, nil
}

func extractTarGz(dest string, reader io.Reader) error {
	gzipReader, err := gzip.NewReader(reader)
	if err != nil {
		return fmt.Errorf("failed to read remote archive gzip stream: %w", err)
	}
	defer gzipReader.Close()

	tarReader := tar.NewReader(gzipReader)
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("failed to read remote archive tar entry: %w", err)
		}
		target, err := safeJoin(dest, header.Name)
		if err != nil {
			return err
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := utils.MkdirAllWorldReadable(target); err != nil {
				return fmt.Errorf("failed to create archive directory %s: %w", target, err)
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := utils.MkdirAllWorldReadable(filepath.Dir(target)); err != nil {
				return fmt.Errorf("failed to create archive parent directory %s: %w", filepath.Dir(target), err)
			}
			file, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
			if err != nil {
				return fmt.Errorf("failed to create archive file %s: %w", target, err)
			}
			_, copyErr := io.Copy(file, tarReader)
			closeErr := file.Close()
			if copyErr != nil {
				return fmt.Errorf("failed to write archive file %s: %w", target, copyErr)
			}
			if closeErr != nil {
				return fmt.Errorf("failed to close archive file %s: %w", target, closeErr)
			}
		}
	}
}

func safeJoin(root, name string) (string, error) {
	cleaned := filepath.Clean(name)
	if cleaned == "." {
		return root, nil
	}
	if filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) || cleaned == ".." {
		return "", fmt.Errorf("unsafe archive path %q", name)
	}
	target := filepath.Join(root, cleaned)
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe archive path %q", name)
	}
	return target, nil
}

func readArchiveWarnings(bundleDir string) []string {
	path := filepath.Join(bundleDir, "telemetry", "archive-warnings.txt")
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	lines := strings.Split(string(content), "\n")
	warnings := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			warnings = append(warnings, line)
		}
	}
	return warnings
}

func redactBundle(root string, configuredSecrets []string) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > 20*1024*1024 {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Contains(content, []byte{0}) || !utf8.Valid(content) {
			return nil
		}
		redacted := redactText(string(content), configuredSecrets)
		if redacted == string(content) {
			return nil
		}
		return os.WriteFile(path, []byte(redacted), info.Mode())
	})
}

var (
	secretAssignmentPattern = regexp.MustCompile(`(?i)\b(api[_-]?key|token|password|secret|session[_-]?token|authorization)\b(["'\s:=]+)([^"',\s}\]]+)`)
	bearerPattern           = regexp.MustCompile(`(?i)\b(authorization["'\s:=]+bearer\s+)([^"',\s}\]]+)`)
	urlTokenPattern         = regexp.MustCompile(`(?i)([?&](?:token|api_key|key)=)([^&\s"']+)`)
)

func redactText(value string, configuredSecrets []string) string {
	for _, secret := range configuredSecrets {
		secret = strings.TrimSpace(secret)
		if len(secret) < 4 {
			continue
		}
		value = strings.ReplaceAll(value, secret, "<redacted>")
	}
	value = bearerPattern.ReplaceAllString(value, `${1}<redacted>`)
	value = secretAssignmentPattern.ReplaceAllString(value, `${1}${2}<redacted>`)
	value = urlTokenPattern.ReplaceAllString(value, `${1}<redacted>`)
	return value
}

func attrString(attrs map[string]any, key string) string {
	if attrs == nil {
		return ""
	}
	value, ok := attrs[key]
	if !ok || value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func attrInt(attrs map[string]any, key string) int {
	value := numberValue(attrs[key])
	return int(value)
}

func numberValue(value any) float64 {
	switch typed := value.(type) {
	case json.Number:
		out, _ := typed.Float64()
		return out
	case float64:
		return typed
	case float32:
		return float64(typed)
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	case int32:
		return float64(typed)
	case string:
		out, _ := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return out
	default:
		return 0
	}
}

func compactMap(values map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range values {
		if strings.TrimSpace(key) == "" || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) == "" || typed == "<nil>" {
				continue
			}
		case map[string]any:
			typed = compactMap(typed)
			if len(typed) == 0 {
				continue
			}
			value = typed
		}
		out[key] = value
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func shortID(value string) string {
	value = strings.TrimSpace(value)
	if len(value) <= 12 {
		return value
	}
	return value[:12]
}

func stringMapValue(values map[string]any, key string) string {
	if values == nil {
		return ""
	}
	for k, v := range values {
		if strings.EqualFold(strings.ReplaceAll(k, "-", "_"), strings.ReplaceAll(key, "-", "_")) {
			if v == nil {
				return ""
			}
			return strings.TrimSpace(fmt.Sprint(v))
		}
	}
	return ""
}

func boolValue(v *bool, defaultValue bool) bool {
	if v == nil {
		return defaultValue
	}
	return *v
}

func boolToShell(v *bool, defaultValue bool) string {
	if boolValue(v, defaultValue) {
		return "true"
	}
	return "false"
}

func normalizeRemotePath(path string, fallback string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return fallback
	}
	if strings.Contains(path, "/~/") {
		suffix := strings.TrimPrefix(path[strings.Index(path, "/~/")+3:], "/")
		if suffix == "" {
			return "~"
		}
		return "~/" + suffix
	}
	return path
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func shellArray(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, shellQuote(value))
	}
	return strings.Join(quoted, " ")
}

func bashStdinCommand(script string) string {
	return "bash -s <<'DANTE_NEMOCLAW_ARCHIVE_SCRIPT'\n" + script + "\nDANTE_NEMOCLAW_ARCHIVE_SCRIPT\n"
}
