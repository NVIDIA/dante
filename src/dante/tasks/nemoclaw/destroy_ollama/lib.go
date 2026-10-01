// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_ollama

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/destroy_ollama/types"
)

const (
	TaskName             = "destroy-ollama"
	Description          = "Stops and removes the Ollama Docker container from a NemoClaw host over SSH, with optional model volume cleanup"
	defaultStateDir      = "~/.dante/nemoclaw"
	defaultContainerName = "ollama"
	defaultVolumeName    = "ollama"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DestroyOllama,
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
	t.conf.StateDir = normalizeRemoteStateDir(t.conf.StateDir, defaultStateDir)
	if strings.TrimSpace(t.conf.ContainerName) == "" {
		t.conf.ContainerName = defaultContainerName
	}
	if strings.TrimSpace(t.conf.VolumeName) == "" {
		t.conf.VolumeName = defaultVolumeName
	}
}

func (t Task) validateOptions() {
	if t.conf.Hostname == "" && !t.workflowRunsTaskBefore("provision-nemoclaw-vm", TaskName) {
		log.Suggestion("hostname is required", &t.workflowConf, &t.workflowConf.SSH.IPAddress, "<nemoclaw-hostname>")
	}
	if t.conf.User == "" {
		log.Suggestion("user is required", &t.workflowConf, &t.workflowConf.SSH.User, "<ssh-user>")
	}
	if strings.TrimSpace(t.conf.ContainerName) == "" {
		log.Suggestion("container_name is required", &t.workflowConf, &t.workflowConf.Tasks.DestroyOllama.ContainerName, defaultContainerName)
	}
	if strings.TrimSpace(t.conf.VolumeName) == "" {
		log.Suggestion("volume_name is required", &t.workflowConf, &t.workflowConf.Tasks.DestroyOllama.VolumeName, defaultVolumeName)
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip, false) {
		log.Notice("OK: DestroyOllama skipped")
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
		log.Debug("Destroy Ollama SSH auth selected", "method", sshResult.Method, "key_path", sshResult.KeyPath, "host", t.conf.Hostname, "user", t.conf.User)
	} else {
		log.Debug("Destroy Ollama SSH auth selected", "method", sshResult.Method, "host", t.conf.Hostname, "user", t.conf.User)
	}

	log.Notice("Destroying Ollama from NemoClaw host", "host", t.conf.Hostname, "user", t.conf.User)
	// Docker cleanup can block on container shutdown or volume removal, so stream
	// stdout/stderr into the Visualizer instead of waiting for task completion.
	output, err := dante_ssh.RunScriptStreaming(client, t.buildDestroyScript())
	if len(output) > 0 {
		log.Info("Remote destroy-ollama output streamed", "bytes", len(output))
	}
	if err != nil {
		return r, fmt.Errorf("failed to destroy Ollama from NemoClaw host: %w", err)
	}

	r.DestroyOllama = &types.Result{
		Hostname:      t.conf.Hostname,
		User:          t.conf.User,
		ContainerName: t.conf.ContainerName,
		VolumeName:    t.conf.VolumeName,
		RemovedVolume: boolValue(t.conf.RemoveVolume, false),
	}
	return r, nil
}

func (t Task) GetName() string {
	return TaskName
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
	return "", fmt.Errorf("hostname is required; set tasks.destroy-ollama.hostname or ssh.ip_address, or run provision-nemoclaw-vm before destroy-ollama")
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

func (t Task) buildDestroyScript() string {
	t.applySSHDefaults()

	var script strings.Builder
	script.WriteString("#!/usr/bin/env bash\n")
	script.WriteString("set -euo pipefail\n")
	script.WriteString("STATE_DIR=" + shellQuote(t.conf.StateDir) + "\n")
	script.WriteString("CONTAINER_NAME=" + shellQuote(t.conf.ContainerName) + "\n")
	script.WriteString("VOLUME_NAME=" + shellQuote(t.conf.VolumeName) + "\n")
	script.WriteString("SUDO_PASSWORD=" + shellQuote(t.conf.SudoPassword) + "\n")
	script.WriteString("REMOVE_VOLUME=" + boolToShell(t.conf.RemoveVolume, false) + "\n")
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

DOCKER_USE_SUDO=false
docker_cmd() {
  if [ "$DOCKER_USE_SUDO" = "true" ]; then
    sudo_cmd docker "$@"
  else
    docker "$@"
  fi
}

run_cleanup() {
  local description="$1"
  shift
  printf ' - %s\n' "$description"
  "$@" || true
}

run_cleanup_quiet() {
  local description="$1"
  shift
  printf ' - %s\n' "$description"
  "$@" >/dev/null 2>&1 || true
}

expand_path() {
  local raw="$1"
  local fallback="$2"
  local home_tilde_prefix="$HOME/~/"
  case "$raw" in
    "") printf '%s\n' "$fallback"; return ;;
    "~") printf '%s\n' "$HOME"; return ;;
    "~/"*) printf '%s/%s\n' "$HOME" "${raw:2}"; return ;;
  esac
  if [ "${raw#"$home_tilde_prefix"}" != "$raw" ]; then
    printf '%s/%s\n' "$HOME" "${raw#"$home_tilde_prefix"}"
    return
  fi
  case "$raw" in
    */~/*) printf '%s\n' "${raw/\/~\//\/}" ;;
    *) printf '%s\n' "$raw" ;;
  esac
}

STATE_DIR="$(expand_path "$STATE_DIR" "$HOME/.dante/nemoclaw")"
OLLAMA_STATE_DIR="$STATE_DIR/ollama"

log_step "Validating Docker"
if ! command -v docker >/dev/null 2>&1 && ! sudo_cmd sh -c 'command -v docker >/dev/null 2>&1'; then
  echo "docker is not installed on the remote host; nothing to remove"
  exit 0
fi
if command -v docker >/dev/null 2>&1 && docker version >/dev/null 2>&1; then
  DOCKER_USE_SUDO=false
elif sudo_cmd docker version >/dev/null 2>&1; then
  DOCKER_USE_SUDO=true
else
  echo "docker is installed but the daemon is not reachable through docker or sudo docker" >&2
  exit 1
fi
if ! docker_cmd info >/dev/null 2>&1; then
  echo "docker info failed; verify the Docker daemon is running before destroying Ollama" >&2
  exit 1
fi

log_step "Removing Ollama container"
if docker_cmd ps -a --format '{{.Names}}' | grep -Fxq "$CONTAINER_NAME"; then
  run_cleanup "remove container '$CONTAINER_NAME'" docker_cmd rm -f "$CONTAINER_NAME"
else
  printf ' - container %s not present\n' "$CONTAINER_NAME"
fi

if [ "$REMOVE_VOLUME" = "true" ]; then
  log_step "Removing Ollama model volume"
  if docker_cmd volume ls --format '{{.Name}}' | grep -Fxq "$VOLUME_NAME"; then
    run_cleanup "remove volume '$VOLUME_NAME'" docker_cmd volume rm "$VOLUME_NAME"
  else
    printf ' - volume %s not present\n' "$VOLUME_NAME"
  fi
fi

log_step "Removing task-managed Ollama state"
if [ -f "$OLLAMA_STATE_DIR/host-service.enabled" ]; then
  run_cleanup "restore host ollama service enablement" sudo_cmd systemctl enable ollama.service
fi
run_cleanup "remove '$OLLAMA_STATE_DIR'" rm -rf "$OLLAMA_STATE_DIR"

log_step "Remaining Ollama artifacts"
docker_cmd ps -a --filter "name=^/${CONTAINER_NAME}$" || true
docker_cmd volume ls --filter "name=^${VOLUME_NAME}$" || true

echo
echo "Ollama container cleanup completed"
`)
	return script.String()
}

func boolToShell(v *bool, defaultValue bool) string {
	if boolValue(v, defaultValue) {
		return "true"
	}
	return "false"
}

func boolValue(v *bool, defaultValue bool) bool {
	if v == nil {
		return defaultValue
	}
	return *v
}

func normalizeRemoteStateDir(path string, defaultStateDir string) string {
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
