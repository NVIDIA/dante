// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nemohermes

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	nemoclawmetrics "github.com/nvidia/dante/src/dante/pkg/nemoclaw/metrics"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	destroy_nemoclaw "github.com/nvidia/dante/src/dante/tasks/nemoclaw/destroy_nemoclaw"
	destroy_nemoclaw_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/destroy_nemoclaw/types"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/destroy_nemohermes/types"
)

const (
	TaskName              = "destroy-nemohermes"
	Description           = "Cleans up a NemoHermes deployment through the NemoClaw destroy flow"
	defaultStateDir       = "~/.dante/nemoclaw"
	defaultSandboxName    = "nemoclaw"
	defaultDeploymentName = "nemohermes"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DestroyNemohermes,
		workflowConf: conf,
	}
	t.applySSHDefaults()
	t.validateOptions()
	return t, nil
}

func (t *Task) applySSHDefaults() {
	if strings.TrimSpace(t.conf.Hostname) == "" {
		t.conf.Hostname = t.workflowConf.SSH.IPAddress
	}
	if strings.TrimSpace(t.conf.User) == "" {
		t.conf.User = t.workflowConf.SSH.User
	}
	if strings.TrimSpace(t.conf.SudoPassword) == "" {
		t.conf.SudoPassword = t.workflowConf.SSH.Password
	}
	t.conf.StateDir = normalizeRemoteStateDir(t.conf.StateDir)
	if strings.TrimSpace(t.conf.SandboxName) == "" {
		t.conf.SandboxName = defaultSandboxName
	}
	if strings.TrimSpace(t.conf.DeploymentName) == "" {
		t.conf.DeploymentName = defaultDeploymentName
	}
}

func (t Task) validateOptions() {
	if strings.TrimSpace(t.conf.Hostname) == "" && !t.workflowRunsTaskBefore("provision-nemoclaw-vm", TaskName) && !t.workflowRunsTaskBefore("deploy-nemoclaw", TaskName) && !t.workflowRunsTaskBefore("deploy-nemohermes", TaskName) {
		log.Suggestion("hostname is required", &t.workflowConf, &t.workflowConf.SSH.IPAddress, "<nemoclaw-hostname>")
	}
	if strings.TrimSpace(t.conf.User) == "" && !t.workflowRunsTaskBefore("deploy-nemoclaw", TaskName) && !t.workflowRunsTaskBefore("deploy-nemohermes", TaskName) {
		log.Suggestion("user is required", &t.workflowConf, &t.workflowConf.SSH.User, "<ssh-user>")
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip, false) {
		log.Notice("OK: DestroyNemoHermes skipped")
		return r, nil
	}
	if boolValue(t.conf.PurgeCache, false) && strings.TrimSpace(t.conf.DestroyCommand) != "" {
		return r, fmt.Errorf("purge_cache requires the default NemoClaw cleanup, not destroy_command")
	}
	t.applyDefaultsFromResults(r)
	hostname, err := t.resolveHostname(r)
	if err != nil {
		return r, err
	}
	t.conf.Hostname = hostname
	if strings.TrimSpace(t.conf.DestroyCommand) == "" {
		return t.runNemoclawDestroy(r)
	}

	sshResult, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
		Base:         t.workflowConf.SSH,
		IPAddress:    t.conf.Hostname,
		User:         t.conf.User,
		WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
	})
	if err != nil {
		return r, fmt.Errorf("failed to connect to NemoClaw host over SSH: %w", err)
	}
	client := sshResult.Client
	if err := dante_ssh.RequireClient(client); err != nil {
		return r, fmt.Errorf("failed to connect to NemoClaw host over SSH: %w", err)
	}
	defer dante_ssh.CloseClient(client)
	if sshResult.KeyPath != "" {
		log.Debug("Destroy NemoHermes SSH auth selected", "method", sshResult.Method, "key_path", sshResult.KeyPath, "host", t.conf.Hostname, "user", t.conf.User)
	} else {
		log.Debug("Destroy NemoHermes SSH auth selected", "method", sshResult.Method, "host", t.conf.Hostname, "user", t.conf.User)
	}

	log.Notice("Destroying NemoHermes deployment", "host", t.conf.Hostname, "user", t.conf.User, "sandbox", t.sandboxName(), "deployment", t.conf.DeploymentName)
	output, err := dante_ssh.RunScriptStreaming(client, t.buildDestroyScript())
	if len(output) > 0 {
		log.Info("Remote destroy-nemohermes output captured", "bytes", len(output))
		log.DebugText("Remote destroy-nemohermes stdout/stderr", string(output))
	}
	t.publishRemoteMetrics(client)
	if err != nil {
		return r, fmt.Errorf("failed to destroy NemoHermes on NemoClaw host: %w", err)
	}

	r.DestroyNemohermes = &types.Result{
		Hostname:       t.conf.Hostname,
		User:           t.conf.User,
		StateDir:       normalizeRemoteStateDir(t.conf.StateDir),
		SandboxName:    t.sandboxName(),
		DeploymentName: t.conf.DeploymentName,
		Command:        parseKVOutput(string(output), "NEMOHERMES_DESTROY_COMMAND"),
		Metrics:        t.remoteMetricsPath(),
	}
	return r, nil
}

func (t Task) runNemoclawDestroy(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	destroyConf := t.workflowConf
	destroyConf.Tasks.DestroyNemoclaw.PurgeCache = t.conf.PurgeCache
	if strings.TrimSpace(t.conf.Hostname) != "" {
		destroyConf.Tasks.DestroyNemoclaw.Hostname = t.conf.Hostname
	}
	if strings.TrimSpace(t.conf.User) != "" {
		destroyConf.Tasks.DestroyNemoclaw.User = t.conf.User
	}
	if strings.TrimSpace(t.conf.SudoPassword) != "" {
		destroyConf.Tasks.DestroyNemoclaw.SudoPassword = t.conf.SudoPassword
	}
	if strings.TrimSpace(t.conf.StateDir) != "" {
		destroyConf.Tasks.DestroyNemoclaw.StateDir = t.conf.StateDir
	}
	if strings.TrimSpace(t.conf.SandboxName) != "" {
		destroyConf.Tasks.DestroyNemoclaw.SandboxName = t.conf.SandboxName
	}

	destroyTask, err := destroy_nemoclaw.InitTask(destroyConf)
	if err != nil {
		return r, err
	}
	nextResults, err := destroyTask.Run(r)
	if err != nil {
		return nextResults, err
	}
	if nextResults.DestroyNemoclaw == nil {
		return nextResults, fmt.Errorf("NemoHermes destroy completed without a destroy-nemoclaw result")
	}

	nextResults.DestroyNemohermes = resultFromNemoclawDestroy(nextResults.DestroyNemoclaw, t.conf.User, t.conf.DeploymentName)
	nextResults.DestroyNemoclaw = nil
	return nextResults, nil
}

func resultFromNemoclawDestroy(result *destroy_nemoclaw_types.Result, user, deploymentName string) *types.Result {
	if result == nil {
		return nil
	}
	return &types.Result{
		Hostname:       result.Hostname,
		User:           user,
		StateDir:       result.StateDir,
		SandboxName:    result.SandboxName,
		DeploymentName: deploymentName,
		Command:        "destroy-nemoclaw cleanup",
		Metrics:        "",
	}
}

func (t Task) GetName() string {
	return TaskName
}

func (t *Task) applyDefaultsFromResults(r tasks.WorkflowResults) {
	if r.DeployNemohermes != nil {
		if strings.TrimSpace(t.conf.Hostname) == "" {
			t.conf.Hostname = r.DeployNemohermes.Hostname
		}
		if strings.TrimSpace(t.conf.User) == "" {
			t.conf.User = r.DeployNemohermes.User
		}
		if strings.TrimSpace(t.conf.SandboxName) == "" {
			t.conf.SandboxName = r.DeployNemohermes.SandboxName
		}
		if strings.TrimSpace(t.conf.DeploymentName) == "" || t.conf.DeploymentName == defaultDeploymentName {
			t.conf.DeploymentName = r.DeployNemohermes.DeploymentName
		}
		if strings.TrimSpace(t.conf.StateDir) == "" || t.conf.StateDir == defaultStateDir {
			t.conf.StateDir = r.DeployNemohermes.StateDir
		}
	}
	if r.DeployNemoclaw == nil {
		return
	}
	if strings.TrimSpace(t.conf.Hostname) == "" {
		t.conf.Hostname = r.DeployNemoclaw.Hostname
	}
	if strings.TrimSpace(t.conf.User) == "" {
		t.conf.User = r.DeployNemoclaw.User
	}
	if strings.TrimSpace(t.conf.SandboxName) == "" {
		t.conf.SandboxName = r.DeployNemoclaw.SandboxName
	}
	if strings.TrimSpace(t.conf.StateDir) == "" || t.conf.StateDir == defaultStateDir {
		t.conf.StateDir = r.DeployNemoclaw.StateDir
	}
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
	if r.DeployNemohermes != nil && strings.TrimSpace(r.DeployNemohermes.Hostname) != "" {
		return r.DeployNemohermes.Hostname, nil
	}
	if r.DeployNemoclaw != nil && strings.TrimSpace(r.DeployNemoclaw.Hostname) != "" {
		return r.DeployNemoclaw.Hostname, nil
	}
	return "", fmt.Errorf("hostname is required; set tasks.destroy-nemohermes.hostname or ssh.ip_address, or run provision-nemoclaw-vm, deploy-nemoclaw, or deploy-nemohermes before destroy-nemohermes")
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

func (t Task) publishRemoteMetrics(client dante_ssh.Client) {
	output, err := dante_ssh.CombinedOutput(client, remoteReadMetricsCommand(t.remoteMetricsPath()))
	if err != nil {
		log.Warn("Failed to read remote destroy-nemohermes metrics for stats.json", "path", t.remoteMetricsPath(), "error", err)
		return
	}
	if strings.TrimSpace(string(output)) == "" {
		log.Debug("Remote destroy-nemohermes metrics file was not present", "path", t.remoteMetricsPath())
		return
	}
	log.DebugText("Remote destroy-nemohermes metrics JSON", string(output))
	if err := nemoclawmetrics.PublishJSON(TaskName, output); err != nil {
		log.Warn("Failed to publish destroy-nemohermes metrics to stats.json", "path", t.remoteMetricsPath(), "error", err)
	}
}

func (t Task) remoteMetricsPath() string {
	return normalizeRemoteStateDir(t.conf.StateDir) + "/destroy-nemohermes-metrics.json"
}

func (t Task) sandboxName() string {
	if strings.TrimSpace(t.conf.SandboxName) == "" {
		return defaultSandboxName
	}
	return strings.TrimSpace(t.conf.SandboxName)
}

func (t Task) buildDestroyScript() string {
	var script strings.Builder
	script.WriteString("#!/usr/bin/env bash\n")
	script.WriteString("set -euo pipefail\n")
	script.WriteString("STATE_DIR=" + shellQuote(normalizeRemoteStateDir(t.conf.StateDir)) + "\n")
	script.WriteString("SANDBOX_NAME=" + shellQuote(t.sandboxName()) + "\n")
	script.WriteString("NEMOHERMES_DEPLOYMENT_NAME=" + shellQuote(t.conf.DeploymentName) + "\n")
	script.WriteString("DESTROY_COMMAND=" + shellQuote(t.conf.DestroyCommand) + "\n")
	script.WriteString("SUDO_PASSWORD=" + shellQuote(t.conf.SudoPassword) + "\n")
	script.WriteString(`
sudo_cmd() {
  if [ -n "$SUDO_PASSWORD" ]; then
    printf '%s\n' "$SUDO_PASSWORD" | sudo -S -p '' "$@"
  else
    sudo -n "$@"
  fi
}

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

now_ms() {
  if command -v python3 >/dev/null 2>&1; then
    python3 - <<'PY'
import time
print(int(time.time() * 1000))
PY
    return
  fi
  printf '%s000\n' "$(date +%s)"
}

json_escape() {
  if command -v python3 >/dev/null 2>&1; then
    JSON_VALUE="$1" python3 - <<'PY'
import json
import os
print(json.dumps(os.environ.get("JSON_VALUE", ""))[1:-1])
PY
    return
  fi
  local value="$1"
  value="${value//\\/\\\\}"
  value="${value//\"/\\\"}"
  value="${value//$'\n'/\\n}"
  value="${value//$'\r'/\\r}"
  value="${value//$'\t'/\\t}"
  printf '%s\n' "$value"
}

write_metrics() {
  metrics_status="$1"
  failure_phase="${2:-}"
  exit_code="${3:-0}"
  mkdir -p "$(dirname "$METRICS_PATH")" || true
  end_ms="$(now_ms)"
  duration_ms="$(( end_ms - START_MS ))"
  if [ "$duration_ms" -lt 0 ]; then
    duration_ms=0
  fi
  escaped_sandbox_name="$(json_escape "$SANDBOX_NAME")"
  escaped_deployment_name="$(json_escape "$NEMOHERMES_DEPLOYMENT_NAME")"
  escaped_selected_command="$(json_escape "$selected_command")"
  escaped_failure_phase="$(json_escape "$failure_phase")"
  cat > "$METRICS_PATH" <<EOF
{
  "task": "destroy-nemohermes",
  "status": "$metrics_status",
  "duration_ms": $duration_ms,
  "nemohermes": {
    "sandbox_name": "$escaped_sandbox_name",
    "deployment_name": "$escaped_deployment_name",
    "command": "$escaped_selected_command"
  },
  "failure": {
    "phase": "$escaped_failure_phase",
    "exit_code": $exit_code
  }
}
EOF
  chmod 644 "$METRICS_PATH" 2>/dev/null || true
}

on_error() {
  exit_code="$?"
  write_metrics "failed" "$CURRENT_PHASE" "$exit_code" || true
  exit "$exit_code"
}

trap on_error ERR

STATE_DIR="$(expand_path "$STATE_DIR" "$HOME/.dante/nemoclaw")"
METRICS_PATH="$STATE_DIR/destroy-nemohermes-metrics.json"
START_MS="$(now_ms)"
CURRENT_PHASE="init"
selected_command=""
mkdir -p "$STATE_DIR/nemohermes"

export SANDBOX_NAME NEMOHERMES_DEPLOYMENT_NAME STATE_DIR

run_configured_command() {
  selected_command="$DESTROY_COMMAND"
  if [ -z "$DESTROY_COMMAND" ]; then
    echo "destroy_command is required for the custom destroy-nemohermes command path" >&2
    return 1
  fi
  bash -lc "$DESTROY_COMMAND"
}

printf '\n==> Destroying NemoHermes\n'
CURRENT_PHASE="destroy_nemohermes"
run_configured_command

write_metrics "success" "" "0" || true
printf 'NEMOHERMES_DESTROY_COMMAND=%s\n' "$selected_command"
printf 'NemoHermes destroy complete\n'
`)
	return script.String()
}

func remoteReadMetricsCommand(path string) string {
	return nemoclawmetrics.RemoteReadCommand(path)
}

func parseKVOutput(output, key string) string {
	prefix := key + "="
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	return ""
}

func normalizeRemoteStateDir(path string) string {
	path = strings.TrimSpace(path)
	switch {
	case path == "":
		return defaultStateDir
	case strings.Contains(path, "/~/"):
		suffix := strings.TrimPrefix(path[strings.Index(path, "/~/")+3:], "/")
		if suffix == "" {
			return "~"
		}
		return "~/" + suffix
	default:
		return path
	}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

func boolValue(value *bool, defaultValue bool) bool {
	if value == nil {
		return defaultValue
	}
	return *value
}
