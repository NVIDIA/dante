// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nemohermes

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	nemoclawmetrics "github.com/nvidia/dante/src/dante/pkg/nemoclaw/metrics"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	deploy_nemoclaw "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nemoclaw"
	deploy_nemoclaw_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nemoclaw/types"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nemohermes/types"
)

const (
	TaskName              = "deploy-nemohermes"
	Description           = "Deploys NemoHermes on an SSH-reachable host"
	defaultStateDir       = "~/.dante/nemoclaw"
	defaultSandboxName    = "nemoclaw"
	defaultDeploymentName = "nemohermes"
	defaultDashboardPort  = 9119
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DeployNemohermes,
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
	if t.conf.HermesDashboardEnabled == nil {
		enabled := true
		t.conf.HermesDashboardEnabled = &enabled
	}
	if t.conf.HermesDashboardPort <= 0 {
		t.conf.HermesDashboardPort = defaultDashboardPort
	}
}

func (t Task) validateOptions() {
	if strings.TrimSpace(t.conf.Hostname) == "" && !t.workflowRunsTaskBefore("provision-nemoclaw-vm", TaskName) {
		log.Suggestion("hostname is required", &t.workflowConf, &t.workflowConf.SSH.IPAddress, "<nemoclaw-hostname>")
	}
	if strings.TrimSpace(t.conf.User) == "" {
		log.Suggestion("user is required", &t.workflowConf, &t.workflowConf.SSH.User, "<ssh-user>")
	}
	if t.conf.HermesDashboardPort > 65535 {
		log.Suggestion("hermes_dashboard_port must be between 1 and 65535", &t.workflowConf, &t.workflowConf.Tasks.DeployNemohermes.HermesDashboardPort, defaultDashboardPort)
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip, false) {
		log.Notice("OK: DeployNemoHermes skipped")
		return r, nil
	}
	t.applyDefaultsFromResults(r)
	hostname, err := t.resolveHostname(r)
	if err != nil {
		return r, err
	}
	t.conf.Hostname = hostname
	if strings.TrimSpace(t.conf.DeployCommand) == "" {
		return t.runHermesInstaller(r)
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
		log.Debug("Deploy NemoHermes SSH auth selected", "method", sshResult.Method, "key_path", sshResult.KeyPath, "host", t.conf.Hostname, "user", t.conf.User)
	} else {
		log.Debug("Deploy NemoHermes SSH auth selected", "method", sshResult.Method, "host", t.conf.Hostname, "user", t.conf.User)
	}

	log.Notice("Deploying NemoHermes through NemoClaw", "host", t.conf.Hostname, "user", t.conf.User, "sandbox", t.sandboxName(), "deployment", t.conf.DeploymentName)
	output, err := dante_ssh.RunScriptStreaming(client, t.buildDeployScript())
	if len(output) > 0 {
		log.Info("Remote deploy-nemohermes output captured", "bytes", len(output))
		log.DebugText("Remote deploy-nemohermes stdout/stderr", string(output))
	}
	t.publishRemoteMetrics(client)
	if err != nil {
		return r, fmt.Errorf("failed to deploy NemoHermes on NemoClaw host: %w", err)
	}

	r.DeployNemohermes = &types.Result{
		Hostname:       t.conf.Hostname,
		User:           t.conf.User,
		StateDir:       normalizeRemoteStateDir(t.conf.StateDir),
		SandboxName:    t.sandboxName(),
		DeploymentName: t.conf.DeploymentName,
		Command:        parseKVOutput(string(output), "NEMOHERMES_DEPLOY_COMMAND"),
		Metrics:        t.remoteMetricsPath(),
	}
	return r, nil
}

func (t Task) runHermesInstaller(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	installerConf := t.workflowConf
	installerConf.Tasks.DeployNemoclaw = t.nemoclawInstallerConfig()

	installerTask, err := deploy_nemoclaw.InitTask(installerConf)
	if err != nil {
		return r, err
	}
	nextResults, err := installerTask.Run(r)
	if err != nil {
		return nextResults, err
	}
	if nextResults.DeployNemoclaw == nil {
		return nextResults, fmt.Errorf("NemoHermes installer completed without a deploy-nemoclaw result")
	}

	nextResults.DeployNemohermes = resultFromNemoclawDeploy(nextResults.DeployNemoclaw, t.conf.DeploymentName)
	nextResults.DeployNemoclaw = nil
	return nextResults, nil
}

func (t Task) nemoclawInstallerConfig() deploy_nemoclaw_types.Config {
	hermesDashboardEnabled := boolValue(t.conf.HermesDashboardEnabled, true)
	return deploy_nemoclaw_types.Config{
		BootRecovery:            t.conf.BootRecovery,
		Hostname:                t.conf.Hostname,
		User:                    t.conf.User,
		SudoPassword:            t.conf.SudoPassword,
		RepoURL:                 t.conf.RepoURL,
		NemoclawRepoRef:         t.conf.NemoclawRepoRef,
		NemoclawCredentialsFile: t.conf.NemoclawCredentialsFile,
		InstallDir:              t.conf.InstallDir,
		StateDir:                t.conf.StateDir,
		SandboxName:             t.conf.SandboxName,
		SandboxGPU:              t.conf.SandboxGPU,
		PolicyAnswer:            t.conf.PolicyAnswer,
		PolicyPresets:           t.conf.PolicyPresets,
		InstallTimeoutSeconds:   t.conf.InstallTimeoutSeconds,
		OnboardSessionMode:      t.conf.OnboardSessionMode,
		InferenceProvider:       t.conf.InferenceProvider,
		InferenceModel:          t.conf.InferenceModel,
		InferenceEndpointURL:    t.conf.InferenceEndpointURL,
		InferencePreferredAPI:   t.conf.InferencePreferredAPI,
		CompatibleAPIKey:        t.conf.CompatibleAPIKey,
		OllamaRequireTools:      t.conf.OllamaRequireTools,
		InferenceProxyEnabled:   t.conf.InferenceProxyEnabled,
		InferenceProxyHost:      t.conf.InferenceProxyHost,
		InferenceProxyBindHost:  t.conf.InferenceProxyBindHost,
		InferenceProxyPort:      t.conf.InferenceProxyPort,
		PublicDashboardForward:  t.conf.PublicDashboardForward,
		AgentName:               "hermes",
		HermesDashboardEnabled:  &hermesDashboardEnabled,
		HermesDashboardPort:     t.hermesDashboardPort(),
		HermesDashboardTUI:      t.conf.HermesDashboardTUI,
		NVIDIAAPIKey:            t.conf.NVIDIAAPIKey,
	}
}

func (t Task) hermesDashboardPort() int {
	if t.conf.HermesDashboardPort > 0 {
		return t.conf.HermesDashboardPort
	}
	return defaultDashboardPort
}

func resultFromNemoclawDeploy(result *deploy_nemoclaw_types.Result, deploymentName string) *types.Result {
	if result == nil {
		return nil
	}
	return &types.Result{
		Hostname:       result.Hostname,
		User:           result.User,
		StateDir:       result.StateDir,
		SandboxName:    result.SandboxName,
		DeploymentName: deploymentName,
		Command:        "NEMOCLAW_AGENT=hermes install.sh",
		Metrics:        result.Metrics,
	}
}

func (t Task) GetName() string {
	return TaskName
}

func (t *Task) applyDefaultsFromResults(r tasks.WorkflowResults) {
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
	if r.DeployNemoclaw != nil && strings.TrimSpace(r.DeployNemoclaw.Hostname) != "" {
		return r.DeployNemoclaw.Hostname, nil
	}
	return "", fmt.Errorf("hostname is required; set tasks.deploy-nemohermes.hostname or ssh.ip_address, or run provision-nemoclaw-vm before deploy-nemohermes")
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
		log.Warn("Failed to read remote deploy-nemohermes metrics for stats.json", "path", t.remoteMetricsPath(), "error", err)
		return
	}
	if strings.TrimSpace(string(output)) == "" {
		log.Debug("Remote deploy-nemohermes metrics file was not present", "path", t.remoteMetricsPath())
		return
	}
	log.DebugText("Remote deploy-nemohermes metrics JSON", string(output))
	if err := nemoclawmetrics.PublishJSON(TaskName, output); err != nil {
		log.Warn("Failed to publish deploy-nemohermes metrics to stats.json", "path", t.remoteMetricsPath(), "error", err)
	}
}

func (t Task) remoteMetricsPath() string {
	return normalizeRemoteStateDir(t.conf.StateDir) + "/deploy-nemohermes-metrics.json"
}

func (t Task) sandboxName() string {
	if strings.TrimSpace(t.conf.SandboxName) == "" {
		return defaultSandboxName
	}
	return strings.TrimSpace(t.conf.SandboxName)
}

func (t Task) buildDeployScript() string {
	var script strings.Builder
	script.WriteString("#!/usr/bin/env bash\n")
	script.WriteString("set -euo pipefail\n")
	script.WriteString("STATE_DIR=" + shellQuote(normalizeRemoteStateDir(t.conf.StateDir)) + "\n")
	script.WriteString("SANDBOX_NAME=" + shellQuote(t.sandboxName()) + "\n")
	script.WriteString("NEMOHERMES_DEPLOYMENT_NAME=" + shellQuote(t.conf.DeploymentName) + "\n")
	script.WriteString("NEMOHERMES_CONFIG_PATH=" + shellQuote(t.conf.ConfigPath) + "\n")
	script.WriteString("DEPLOY_COMMAND=" + shellQuote(t.conf.DeployCommand) + "\n")
	if boolValue(t.conf.HermesDashboardEnabled, true) {
		script.WriteString("NEMOCLAW_HERMES_DASHBOARD=1\n")
	} else {
		script.WriteString("NEMOCLAW_HERMES_DASHBOARD=\n")
	}
	script.WriteString("NEMOCLAW_HERMES_DASHBOARD_PORT=" + strconv.Itoa(t.hermesDashboardPort()) + "\n")
	if boolValue(t.conf.HermesDashboardTUI, false) {
		script.WriteString("NEMOCLAW_HERMES_DASHBOARD_TUI=1\n")
	} else {
		script.WriteString("NEMOCLAW_HERMES_DASHBOARD_TUI=\n")
	}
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
  escaped_config_path="$(json_escape "$NEMOHERMES_CONFIG_PATH")"
  escaped_selected_command="$(json_escape "$selected_command")"
  escaped_failure_phase="$(json_escape "$failure_phase")"
  cat > "$METRICS_PATH" <<EOF
{
  "task": "deploy-nemohermes",
  "status": "$metrics_status",
  "duration_ms": $duration_ms,
  "nemohermes": {
    "sandbox_name": "$escaped_sandbox_name",
    "deployment_name": "$escaped_deployment_name",
    "config_path": "$escaped_config_path",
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
METRICS_PATH="$STATE_DIR/deploy-nemohermes-metrics.json"
START_MS="$(now_ms)"
CURRENT_PHASE="init"
selected_command=""
mkdir -p "$STATE_DIR/nemohermes"

export SANDBOX_NAME NEMOHERMES_DEPLOYMENT_NAME NEMOHERMES_CONFIG_PATH STATE_DIR
export NEMOCLAW_AGENT=hermes
export NEMOCLAW_HERMES_DASHBOARD NEMOCLAW_HERMES_DASHBOARD_PORT NEMOCLAW_HERMES_DASHBOARD_TUI

run_configured_command() {
  selected_command="$DEPLOY_COMMAND"
  if [ -z "$DEPLOY_COMMAND" ]; then
    echo "deploy_command is required for the custom deploy-nemohermes command path" >&2
    return 1
  fi
  bash -lc "$DEPLOY_COMMAND"
}

printf '\n==> Deploying NemoHermes\n'
CURRENT_PHASE="deploy_nemohermes"
run_configured_command

write_metrics "success" "" "0" || true
printf 'NEMOHERMES_DEPLOY_COMMAND=%s\n' "$selected_command"
printf 'NemoHermes deploy complete\n'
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
