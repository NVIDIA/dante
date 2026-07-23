// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_openshell

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	nemoclawmetrics "github.com/nvidia/dante/src/dante/pkg/nemoclaw_metrics"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/destroy_openshell/types"
)

const (
	TaskName        = "destroy-openshell"
	Description     = "Removes the OpenShell binaries installed by deploy-openshell from the NemoClaw host"
	defaultStateDir = "~/.dante/nemoclaw"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DestroyOpenshell,
		workflowConf: conf,
	}
	t.applySSHDefaults()
	t.validateOptions()
	return t, nil
}

func (t *Task) applySSHDefaults() {
	if t.conf.Hostname == "" {
		t.conf.Hostname = t.workflowConf.SSH.IPAddress
	}
	if t.conf.User == "" {
		t.conf.User = t.workflowConf.SSH.User
	}
	if t.conf.SudoPassword == "" {
		t.conf.SudoPassword = t.workflowConf.SSH.Password
	}
	t.conf.StateDir = normalizeRemoteStateDir(t.conf.StateDir)
}

func (t Task) validateOptions() {
	if t.conf.Hostname == "" && !t.workflowRunsTaskBefore("provision-nemoclaw-vm", TaskName) {
		log.Suggestion("hostname is required", &t.workflowConf, &t.workflowConf.SSH.IPAddress, "<nemoclaw-hostname>")
	}
	if t.conf.User == "" {
		log.Suggestion("user is required", &t.workflowConf, &t.workflowConf.SSH.User, "<ssh-user>")
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip, false) {
		log.Notice("OK: DestroyOpenShell skipped")
		return r, nil
	}
	hostname, err := t.resolveHostname(r)
	if err != nil {
		return r, err
	}
	t.conf.Hostname = hostname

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
		log.Debug("Destroy OpenShell SSH auth selected", "method", sshResult.Method, "key_path", sshResult.KeyPath, "host", t.conf.Hostname, "user", t.conf.User)
	} else {
		log.Debug("Destroy OpenShell SSH auth selected", "method", sshResult.Method, "host", t.conf.Hostname, "user", t.conf.User)
	}

	log.Notice("Removing OpenShell binaries from NemoClaw host", "host", t.conf.Hostname, "user", t.conf.User)
	// Keep OpenShell cleanup visible in the live task log; the returned buffer is
	// still used below to parse the REMOVED_* result markers.
	output, err := dante_ssh.RunScriptStreaming(client, t.buildDestroyScript())
	if len(output) > 0 {
		log.Info("Remote destroy-openshell output streamed", "bytes", len(output))
	}
	t.publishRemoteMetrics(client)
	if err != nil {
		return r, fmt.Errorf("failed to destroy OpenShell on NemoClaw host: %w", err)
	}

	r.DestroyOpenshell = &types.Result{
		Hostname:            t.conf.Hostname,
		User:                t.conf.User,
		RemovedUserBinary:   parseBoolKVOutput(string(output), "REMOVED_USER_BINARY"),
		RemovedSystemBinary: parseBoolKVOutput(string(output), "REMOVED_SYSTEM_BINARY"),
		RemovedRootBinary:   parseBoolKVOutput(string(output), "REMOVED_ROOT_BINARY"),
		Metrics:             t.remoteMetricsPath(),
	}
	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) publishRemoteMetrics(client dante_ssh.Client) {
	output, err := dante_ssh.CombinedOutput(client, remoteReadMetricsCommand(t.remoteMetricsPath()))
	if err != nil {
		log.Warn("Failed to read remote destroy-openshell metrics for stats.json", "path", t.remoteMetricsPath(), "error", err)
		return
	}
	if strings.TrimSpace(string(output)) == "" {
		log.Debug("Remote destroy-openshell metrics file was not present", "path", t.remoteMetricsPath())
		return
	}
	log.DebugText("Remote destroy-openshell metrics JSON", string(output))
	if err := nemoclawmetrics.PublishJSON(TaskName, output); err != nil {
		log.Warn("Failed to publish destroy-openshell metrics to stats.json", "path", t.remoteMetricsPath(), "error", err)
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
	return "", fmt.Errorf("hostname is required; set tasks.destroy-openshell.hostname or ssh.ip_address, or run provision-nemoclaw-vm before destroy-openshell")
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

func (t Task) remoteMetricsPath() string {
	return normalizeRemoteStateDir(t.conf.StateDir) + "/destroy-openshell-metrics.json"
}

func (t Task) buildDestroyScript() string {
	var script strings.Builder
	script.WriteString("#!/usr/bin/env bash\n")
	script.WriteString("set -euo pipefail\n")
	script.WriteString("STATE_DIR=" + shellQuote(normalizeRemoteStateDir(t.conf.StateDir)) + "\n")
	script.WriteString("SUDO_PASSWORD=" + shellQuote(t.conf.SudoPassword) + "\n")
	script.WriteString(boolShellAssignment("REMOVE_USER_BINARY", boolValue(t.conf.RemoveUserBinary, true)))
	script.WriteString(boolShellAssignment("REMOVE_SYSTEM_BINARY", boolValue(t.conf.RemoveSystemBinary, true)))
	script.WriteString(boolShellAssignment("REMOVE_ROOT_BINARY", boolValue(t.conf.RemoveRootBinary, true)))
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

write_metrics() {
  metrics_status="$1"
  exit_code="${2:-0}"
  mkdir -p "$(dirname "$METRICS_PATH")" || true
  end_ms="$(now_ms)"
  duration_ms="$(( end_ms - START_MS ))"
  if [ "$duration_ms" -lt 0 ]; then
    duration_ms=0
  fi
  cat > "$METRICS_PATH" <<EOF
{
  "task": "destroy-openshell",
  "status": "$metrics_status",
  "duration_ms": $duration_ms,
  "removed": {
    "user_binary": $removed_user_binary,
    "system_binary": $removed_system_binary,
    "root_binary": $removed_root_binary
  },
  "failure": {
    "exit_code": $exit_code
  }
}
EOF
  chmod 644 "$METRICS_PATH" 2>/dev/null || true
}

on_error() {
  exit_code="$?"
  write_metrics "failed" "$exit_code" || true
  exit "$exit_code"
}

trap on_error ERR

STATE_DIR="$(expand_path "$STATE_DIR" "$HOME/.dante/nemoclaw")"
METRICS_PATH="$STATE_DIR/destroy-openshell-metrics.json"
START_MS="$(now_ms)"
mkdir -p "$STATE_DIR"
removed_user_binary=false
removed_system_binary=false
removed_root_binary=false

printf '\n==> Removing OpenShell binaries\n'
if [ "$REMOVE_USER_BINARY" = "true" ]; then
  if [ -e "$HOME/.local/bin/openshell" ] || [ -L "$HOME/.local/bin/openshell" ]; then
    rm -f "$HOME/.local/bin/openshell"
    removed_user_binary=true
  fi
fi
if [ "$REMOVE_SYSTEM_BINARY" = "true" ]; then
  if sudo_cmd test -e /usr/local/bin/openshell || sudo_cmd test -L /usr/local/bin/openshell; then
    sudo_cmd rm -f /usr/local/bin/openshell
    removed_system_binary=true
  fi
fi
if [ "$REMOVE_ROOT_BINARY" = "true" ]; then
  if sudo_cmd test -e /root/.local/bin/openshell || sudo_cmd test -L /root/.local/bin/openshell; then
    sudo_cmd rm -f /root/.local/bin/openshell
    removed_root_binary=true
  fi
fi

write_metrics "success" "0" || true
printf 'REMOVED_USER_BINARY=%s\n' "$removed_user_binary"
printf 'REMOVED_SYSTEM_BINARY=%s\n' "$removed_system_binary"
printf 'REMOVED_ROOT_BINARY=%s\n' "$removed_root_binary"
printf 'OpenShell destroy complete\n'
`)
	return script.String()
}

func remoteReadMetricsCommand(path string) string {
	return nemoclawmetrics.RemoteReadCommand(path)
}

func parseBoolKVOutput(output, key string) bool {
	prefix := key + "="
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix)) == "true"
		}
	}
	return false
}

func boolShellAssignment(name string, value bool) string {
	if value {
		return name + "=true\n"
	}
	return name + "=false\n"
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
