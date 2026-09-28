// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_openshell

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	nemoclawmetrics "github.com/nvidia/dante/src/dante/pkg/nemoclaw/metrics"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_openshell/types"
)

const (
	TaskName                = "deploy-openshell"
	Description             = "Installs the requested OpenShell release on a NemoClaw host in the user, system, and root paths NemoClaw expects"
	defaultStateDir         = "~/.dante/nemoclaw"
	defaultOpenShellVersion = "v0.0.39"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DeployOpenshell,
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
	if strings.TrimSpace(t.conf.OpenShellVersion) == "" {
		t.conf.OpenShellVersion = defaultOpenShellVersion
	}
}

func (t Task) validateOptions() {
	if t.conf.Hostname == "" && !t.workflowRunsTaskBefore("provision-nemoclaw-vm", TaskName) {
		log.Suggestion("hostname is required", &t.workflowConf, &t.workflowConf.SSH.IPAddress, "<nemoclaw-hostname>")
	}
	if t.conf.User == "" {
		log.Suggestion("user is required", &t.workflowConf, &t.workflowConf.SSH.User, "<ssh-user>")
	}
	if strings.TrimSpace(t.conf.OpenShellVersion) == "" {
		log.Suggestion("openshell_version is required", &t.workflowConf, &t.workflowConf.Tasks.DeployOpenshell.OpenShellVersion, defaultOpenShellVersion)
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip, false) {
		log.Notice("OK: DeployOpenShell skipped")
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
		log.Debug("Deploy OpenShell SSH auth selected", "method", sshResult.Method, "key_path", sshResult.KeyPath, "host", t.conf.Hostname, "user", t.conf.User)
	} else {
		log.Debug("Deploy OpenShell SSH auth selected", "method", sshResult.Method, "host", t.conf.Hostname, "user", t.conf.User)
	}

	log.Notice("Installing OpenShell on NemoClaw host", "host", t.conf.Hostname, "user", t.conf.User, "version", t.conf.OpenShellVersion)
	output, err := dante_ssh.RunScriptStreaming(client, t.buildDeployScript())
	if len(output) > 0 {
		log.Info("Remote deploy-openshell output captured", "bytes", len(output))
		log.DebugText("Remote deploy-openshell stdout/stderr", string(output))
	}
	t.publishRemoteMetrics(client)
	if err != nil {
		return r, fmt.Errorf("failed to deploy OpenShell on NemoClaw host: %w", err)
	}

	r.DeployOpenshell = &types.Result{
		Hostname:             t.conf.Hostname,
		User:                 t.conf.User,
		OpenShellVersion:     t.conf.OpenShellVersion,
		InstalledVersion:     parseKVOutput(string(output), "INSTALLED_OPENSHELL_VERSION"),
		InstalledRootVersion: parseKVOutput(string(output), "INSTALLED_ROOT_OPENSHELL_VERSION"),
		UserPath:             "$HOME/.local/bin/openshell",
		SystemPath:           "/usr/local/bin/openshell",
		RootPath:             "/root/.local/bin/openshell",
		Metrics:              t.remoteMetricsPath(),
	}
	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) publishRemoteMetrics(client dante_ssh.Client) {
	output, err := dante_ssh.CombinedOutput(client, remoteReadMetricsCommand(t.remoteMetricsPath()))
	if err != nil {
		log.Warn("Failed to read remote deploy-openshell metrics for stats.json", "path", t.remoteMetricsPath(), "error", err)
		return
	}
	if strings.TrimSpace(string(output)) == "" {
		log.Debug("Remote deploy-openshell metrics file was not present", "path", t.remoteMetricsPath())
		return
	}
	log.DebugText("Remote deploy-openshell metrics JSON", string(output))
	if err := nemoclawmetrics.PublishJSON(TaskName, output); err != nil {
		log.Warn("Failed to publish deploy-openshell metrics to stats.json", "path", t.remoteMetricsPath(), "error", err)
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
	return "", fmt.Errorf("hostname is required; set tasks.deploy-openshell.hostname or ssh.ip_address, or run provision-nemoclaw-vm before deploy-openshell")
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
	return normalizeRemoteStateDir(t.conf.StateDir) + "/deploy-openshell-metrics.json"
}

func (t Task) buildDeployScript() string {
	var script strings.Builder
	script.WriteString("#!/usr/bin/env bash\n")
	script.WriteString("set -euo pipefail\n")
	script.WriteString("export DEBIAN_FRONTEND=noninteractive\n")
	script.WriteString("STATE_DIR=" + shellQuote(normalizeRemoteStateDir(t.conf.StateDir)) + "\n")
	script.WriteString("OPENSHELL_VERSION=" + shellQuote(t.conf.OpenShellVersion) + "\n")
	script.WriteString("SUDO_PASSWORD=" + shellQuote(t.conf.SudoPassword) + "\n")
	script.WriteString(`
sudo_cmd() {
  if [ -n "$SUDO_PASSWORD" ]; then
    printf '%s\n' "$SUDO_PASSWORD" | sudo -S -p '' "$@"
  else
    sudo -n "$@"
  fi
}

log_step() {
  printf '\n==> %s\n' "$1"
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
  failure_phase="${2:-}"
  exit_code="${3:-0}"
  mkdir -p "$(dirname "$METRICS_PATH")" || true
  end_ms="$(now_ms)"
  duration_ms="$(( end_ms - START_MS ))"
  if [ "$duration_ms" -lt 0 ]; then
    duration_ms=0
  fi
  cat > "$METRICS_PATH" <<EOF
{
  "task": "deploy-openshell",
  "status": "$metrics_status",
  "duration_ms": $duration_ms,
  "openshell": {
    "requested_version": "$OPENSHELL_VERSION",
    "installed_version": "${installed_openshell_version:-}",
    "installed_root_version": "${installed_root_openshell_version:-}",
    "user_path": "$HOME/.local/bin/openshell",
    "system_path": "/usr/local/bin/openshell",
    "root_path": "/root/.local/bin/openshell"
  },
  "failure": {
    "phase": "$failure_phase",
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
METRICS_PATH="$STATE_DIR/deploy-openshell-metrics.json"
START_MS="$(now_ms)"
CURRENT_PHASE="init"
mkdir -p "$STATE_DIR"

if command -v apt-get >/dev/null 2>&1; then
  sudo_cmd apt-get update -qq
  sudo_cmd apt-get install -y -qq curl ca-certificates tar
fi

log_step "Installing requested OpenShell version"
CURRENT_PHASE="install_openshell"
printf ' - remove /usr/local/bin/openshell\n'
sudo_cmd rm -f /usr/local/bin/openshell || true
printf ' - remove ~/.local/bin/openshell\n'
rm -f "$HOME/.local/bin/openshell" || true
printf ' - remove /root/.local/bin/openshell\n'
sudo_cmd rm -f /root/.local/bin/openshell || true
export PATH="$HOME/.local/bin:/usr/local/bin:$PATH"

install_openshell_release() {
  local requested_version os arch asset tmpdir checksum_file
  requested_version="${OPENSHELL_VERSION#v}"
  case "$(uname -s)" in
    Linux) os=unknown-linux-musl ;;
    Darwin) os=apple-darwin ;;
    *)
      echo "unsupported OpenShell install OS: $(uname -s)" >&2
      return 1
      ;;
  esac
  case "$(uname -m)" in
    x86_64|amd64) arch=x86_64 ;;
    aarch64|arm64) arch=aarch64 ;;
    *)
      echo "unsupported OpenShell install architecture: $(uname -m)" >&2
      return 1
      ;;
  esac

  asset="openshell-${arch}-${os}.tar.gz"
  checksum_file="openshell-checksums-sha256.txt"
  tmpdir="$(mktemp -d)"
  curl -fsSL --retry 5 --retry-all-errors --retry-delay 5 \
    "https://github.com/NVIDIA/OpenShell/releases/download/v${requested_version}/${asset}" \
    -o "$tmpdir/$asset"
  curl -fsSL --retry 5 --retry-all-errors --retry-delay 5 \
    "https://github.com/NVIDIA/OpenShell/releases/download/v${requested_version}/${checksum_file}" \
    -o "$tmpdir/$checksum_file"
  if command -v sha256sum >/dev/null 2>&1; then
    (cd "$tmpdir" && grep -F "$asset" "$checksum_file" | sha256sum -c -)
  elif command -v shasum >/dev/null 2>&1; then
    (cd "$tmpdir" && grep -F "$asset" "$checksum_file" | shasum -a 256 -c -)
  else
    echo "sha256sum or shasum is required to verify OpenShell release checksums" >&2
    return 1
  fi
  tar xzf "$tmpdir/$asset" -C "$tmpdir"
  mkdir -p "$HOME/.local/bin"
  install -m 755 "$tmpdir/openshell" "$HOME/.local/bin/openshell"
  sudo_cmd install -m 755 "$tmpdir/openshell" /usr/local/bin/openshell
  sudo_cmd mkdir -p /root/.local/bin
  sudo_cmd install -m 755 "$tmpdir/openshell" /root/.local/bin/openshell
  rm -rf "$tmpdir"
}

install_openshell_release
installed_openshell_version="$(openshell --version 2>/dev/null | awk '{print $2}' || true)"
installed_root_openshell_version="$(sudo_cmd env PATH="/root/.local/bin:/usr/local/bin:/usr/bin:/bin:$PATH" openshell --version 2>/dev/null | awk '{print $2}' || true)"
requested_openshell_version="${OPENSHELL_VERSION#v}"
if [ -z "$installed_openshell_version" ]; then
  echo "openshell install did not produce a usable openshell binary" >&2
  exit 1
fi
if [ -z "$installed_root_openshell_version" ]; then
  echo "openshell install did not produce a root-usable openshell binary" >&2
  exit 1
fi
if [ "$installed_openshell_version" != "$requested_openshell_version" ]; then
  echo "openshell version mismatch: requested $OPENSHELL_VERSION but installed $installed_openshell_version" >&2
  exit 1
fi
if [ "$installed_root_openshell_version" != "$requested_openshell_version" ]; then
  echo "root openshell version mismatch: requested $OPENSHELL_VERSION but installed $installed_root_openshell_version" >&2
  exit 1
fi

write_metrics "success" "" "0" || true
printf 'INSTALLED_OPENSHELL_VERSION=%s\n' "$installed_openshell_version"
printf 'INSTALLED_ROOT_OPENSHELL_VERSION=%s\n' "$installed_root_openshell_version"
printf 'OpenShell deploy complete\n'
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
