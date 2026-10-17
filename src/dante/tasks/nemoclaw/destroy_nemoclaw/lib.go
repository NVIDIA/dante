// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nemoclaw

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/cache"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/dockerdaemon"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/hostcli"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/recovery"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/userservice"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/destroy_nemoclaw/types"
)

const (
	TaskName          = "destroy-nemoclaw"
	Description       = "Removes a NemoClaw install from an SSH-reachable host and restores host state captured by deploy-nemoclaw"
	defaultInstallDir = "/var/lib/dante/nemoclaw"
	defaultStateDir   = "~/.dante/nemoclaw"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// InitTask prepares the NemoClaw destroy task, fills in SSH-derived defaults,
// and validates that the task has the minimum information needed to clean up a
// remote host.
func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DestroyNemoclaw,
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
	t.conf.InstallDir = normalizeRemoteInstallDir(t.conf.InstallDir)
	t.conf.StateDir = normalizeRemoteStateDir(t.conf.StateDir)
}

func (t *Task) validateOptions() {
	if t.conf.Hostname == "" && !t.workflowRunsTaskBefore("provision-nemoclaw-vm", TaskName) {
		log.Suggestion("hostname is required", &t.workflowConf, &t.workflowConf.SSH.IPAddress, "<nemoclaw-hostname>")
	}
	if t.conf.User == "" {
		log.Suggestion("user is required", &t.workflowConf, &t.workflowConf.SSH.User, "<ssh-user>")
	}
	if t.conf.DashboardPort < 0 || t.conf.DashboardPort > 65535 {
		log.Suggestion("dashboard_port must be between 0 and 65535", &t.workflowConf, &t.workflowConf.Tasks.DestroyNemoclaw.DashboardPort, 18789)
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip, false) {
		log.Notice("OK: DestroyNemoClaw skipped")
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
		log.Debug("Destroy NemoClaw SSH auth selected", "method", sshResult.Method, "key_path", sshResult.KeyPath, "host", t.conf.Hostname, "user", t.conf.User)
	} else {
		log.Debug("Destroy NemoClaw SSH auth selected", "method", sshResult.Method, "host", t.conf.Hostname, "user", t.conf.User)
	}

	log.Notice("Cleaning up NemoClaw on host", "host", t.conf.Hostname, "user", t.conf.User)
	// Cleanup can spend time stopping containers and removing Docker artifacts;
	// stream the remote trace so the Visualizer logs show progress before exit.
	output, err := dante_ssh.RunScriptStreaming(client, t.buildDestroyScript())
	if len(output) > 0 {
		log.Info("Remote destroy-nemoclaw output streamed", "bytes", len(output))
	}
	if err != nil {
		return r, fmt.Errorf("failed to destroy NemoClaw on host: %w", err)
	}

	r.DestroyNemoclaw = &types.Result{
		Hostname:             t.conf.Hostname,
		InstallDir:           normalizeRemoteInstallDir(t.conf.InstallDir),
		StateDir:             normalizeRemoteStateDir(t.conf.StateDir),
		SandboxName:          t.conf.SandboxName,
		RemovedInstallDir:    boolValue(t.conf.RemoveInstallDir, false) || boolValue(t.conf.PurgeCache, false),
		RestoredDockerDaemon: true,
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
	return "", fmt.Errorf("hostname is required; set tasks.destroy-nemoclaw.hostname or ssh.ip_address, or run provision-nemoclaw-vm before destroy-nemoclaw")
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
	var script strings.Builder
	script.WriteString("#!/usr/bin/env bash\n")
	script.WriteString("set -euo pipefail\n")
	script.WriteString(userservice.SudoScript)
	script.WriteString(userservice.LifecycleScript)
	script.WriteString(recovery.Script)
	script.WriteString(hostcli.CleanupScript)
	script.WriteString(cache.LifecycleScript)
	script.WriteString(dockerdaemon.ReloadScript)
	// Destroy follows the same serialized-config pattern as deploy so the
	// destructive remote flow is fully transparent in the generated shell.
	script.WriteString("STATE_DIR=" + shellQuote(normalizeRemoteStateDir(t.conf.StateDir)) + "\n")
	script.WriteString("INSTALL_DIR=" + shellQuote(normalizeRemoteInstallDir(t.conf.InstallDir)) + "\n")
	script.WriteString("SANDBOX_NAME=" + shellQuote(t.conf.SandboxName) + "\n")
	script.WriteString("DASHBOARD_PORT_CONFIG=" + fmt.Sprintf("%d", t.conf.DashboardPort) + "\n")
	script.WriteString("TARGET_USER=" + shellQuote(t.conf.User) + "\n")
	script.WriteString("SUDO_PASSWORD=" + shellQuote(t.conf.SudoPassword) + "\n")
	script.WriteString("REMOVE_INSTALL_DIR=" + boolToShell(t.conf.RemoveInstallDir, false) + "\n")
	script.WriteString("REMOVE_DOCKER_ARTIFACTS=" + boolToShell(t.conf.RemoveRelatedDockerArtifacts, true) + "\n")
	script.WriteString("REMOVE_DOCKER_IMAGES=" + boolToShell(t.conf.RemoveDockerImages, false) + "\n")
	script.WriteString("PURGE_CACHE=" + boolToShell(t.conf.PurgeCache, false) + "\n")
	script.WriteString("REMOVE_DOCKER_GROUP=" + boolToShell(t.conf.RemoveDockerGroupMembership, false) + "\n")
	script.WriteString(`

log_step() {
  printf '\n==> %s\n' "$1"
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

read_dashboard_port_from_env() {
  local env_path="$1"
  [ -f "$env_path" ] || return 0
  while IFS= read -r env_line; do
    case "$env_line" in
      DASHBOARD_PORT=*)
        candidate_port="${env_line#DASHBOARD_PORT=}"
        case "$candidate_port" in
          ""|*[!0-9]*) ;;
          *) DASHBOARD_PORT="$candidate_port" ;;
        esac
        ;;
    esac
  done < "$env_path"
}

read_inference_proxy_from_env() {
  local env_path="$1"
  [ -f "$env_path" ] || return 0
  while IFS= read -r env_line; do
    case "$env_line" in
      INFERENCE_PROXY_ENABLED=*)
        INFERENCE_PROXY_ENABLED="${env_line#INFERENCE_PROXY_ENABLED=}"
        ;;
      INFERENCE_PROXY_PORT=*)
        candidate_port="${env_line#INFERENCE_PROXY_PORT=}"
        case "$candidate_port" in
          ""|*[!0-9]*) ;;
          *) INFERENCE_PROXY_PORT="$candidate_port" ;;
        esac
        ;;
    esac
  done < "$env_path"
}

export PATH="$HOME/.local/bin:/usr/local/bin:/usr/bin:/bin:$PATH"

STATE_DIR="$(expand_path "$STATE_DIR" "$HOME/.dante/nemoclaw")"
INSTALL_DIR="$(expand_path "$INSTALL_DIR" "/var/lib/dante/nemoclaw")"
DASHBOARD_PORT=18789
INFERENCE_PROXY_ENABLED=false
INFERENCE_PROXY_PORT=0
if [ "${DASHBOARD_PORT_CONFIG:-0}" -gt 0 ]; then
  DASHBOARD_PORT="$DASHBOARD_PORT_CONFIG"
else
  # deploy-nemoclaw and validate-nemoclaw persist the selected dashboard port.
  # Destroy reads those files so it can remove the exact VM-local forward that
  # validate-nemoclaw may have kept alive for the Visualizer proxy.
  read_dashboard_port_from_env "$STATE_DIR/deploy.env"
  read_dashboard_port_from_env "$STATE_DIR/validate.env"
fi
read_inference_proxy_from_env "$STATE_DIR/deploy.env"

log_step "Destroying NemoClaw resources on host"
printf 'Sandbox: %s\n' "$SANDBOX_NAME"
printf 'Install dir: %s\n' "$INSTALL_DIR"
printf 'State dir: %s\n' "$STATE_DIR"
printf 'Dashboard forward port: %s\n' "$DASHBOARD_PORT"
if [ "$INFERENCE_PROXY_ENABLED" = "true" ] && [ "${INFERENCE_PROXY_PORT:-0}" -gt 0 ]; then
  printf 'Inference proxy port: %s\n' "$INFERENCE_PROXY_PORT"
fi

log_step "Removing DANTE boot recovery before teardown"
if [ -d /run/systemd/system ]; then
  dante_boot_recovery remove "$SANDBOX_NAME"
fi
log_step "Stopping managed NemoClaw gateway service"
stop_nemoclaw_user_service

log_step "Stopping local tunnel and proxy processes"
run_cleanup_quiet "stop root-owned openshell forward on port $DASHBOARD_PORT" sudo_cmd openshell forward stop "$DASHBOARD_PORT"
run_cleanup_quiet "stop user-owned openshell forward on port $DASHBOARD_PORT" openshell forward stop "$DASHBOARD_PORT"
if [ -f "$STATE_DIR/dashboard-forward.pid" ]; then
  dashboard_forward_pid="$(cat "$STATE_DIR/dashboard-forward.pid" 2>/dev/null || true)"
  case "$dashboard_forward_pid" in
    ""|*[!0-9]*) ;;
    *) run_cleanup_quiet "stop Dante dashboard forward pid '$dashboard_forward_pid'" sudo_cmd kill "$dashboard_forward_pid" ;;
  esac
fi
# validate-nemoclaw can leave a root-owned Python TCP proxy in place so the
# OpenClaw dashboard is reachable outside the host. If the state dir or pid
# file is already gone, match the proxy by command line before deleting the
# sandbox; otherwise the dashboard port can keep accepting connections while
# forwarding to a dead container IP.
run_cleanup_quiet "stop stale Dante dashboard forward proxy processes on port $DASHBOARD_PORT" sudo_cmd pkill -f "[d]ashboard-forward-proxy[.]py .*(:| )${DASHBOARD_PORT}( |$)"
pkill -f "[d]ashboard-forward-proxy[.]py .*(:| )${DASHBOARD_PORT}( |$)" >/dev/null 2>&1 || true
if [ -f "$STATE_DIR/inference-forward.pid" ]; then
  inference_forward_pid="$(cat "$STATE_DIR/inference-forward.pid" 2>/dev/null || true)"
  case "$inference_forward_pid" in
    ""|*[!0-9]*) ;;
    *) run_cleanup_quiet "stop Dante inference proxy pid '$inference_forward_pid'" sudo_cmd kill "$inference_forward_pid" ;;
  esac
fi
# deploy-nemoclaw can leave a Dante-owned Python TCP proxy that exposes a
# loopback-bound vLLM or NIM runtime to the OpenShell sandbox. Stop it before
# deleting the sandbox and runtime state; otherwise a later deploy can fail to
# bind the derived sandbox-facing proxy port.
if [ "$INFERENCE_PROXY_ENABLED" = "true" ] && [ "${INFERENCE_PROXY_PORT:-0}" -gt 0 ]; then
  run_cleanup_quiet "stop stale Dante inference proxy processes on port $INFERENCE_PROXY_PORT" sudo_cmd pkill -f "[i]nference-forward-proxy[.]py .*(:| )${INFERENCE_PROXY_PORT}( |$)"
  pkill -f "[i]nference-forward-proxy[.]py .*(:| )${INFERENCE_PROXY_PORT}( |$)" >/dev/null 2>&1 || true
fi
run_cleanup_quiet "stop stale sandbox create processes" sudo_cmd pkill -f "openshell sandbox create .* --name ${SANDBOX_NAME}"
run_cleanup_quiet "stop stale openshell ssh-proxy processes" sudo_cmd pkill -f "openshell ssh-proxy.*--gateway-name ${SANDBOX_NAME}"
run_cleanup_quiet "stop stale dashboard ssh forwards" sudo_cmd pkill -f "ssh .* -L (127[.]0[.]0[.]1|0[.]0[.]0[.]0):[0-9]+:127[.]0[.]0[.]1:[0-9]+ .*openshell-${SANDBOX_NAME}"
run_cleanup_quiet "stop stale OpenShell gateway processes" sudo_cmd pkill -f "[o]penshell-gateway"
run_cleanup_quiet "stop stale NemoClaw onboarding processes" sudo_cmd pkill -f "node /usr/bin/nemoclaw onboard"
run_cleanup_quiet "stop stale NemoHermes forward processes" sudo_cmd pkill -f "[h]ermes-${SANDBOX_NAME}-[0-9]+[.]forward[.]pid[.]js"
run_cleanup_quiet "stop stale Ollama auth proxy processes" sudo_cmd pkill -f "[o]llama-auth-proxy[.](js|mts)( |$)"
pkill -f "openshell ssh-proxy.*$SANDBOX_NAME" >/dev/null 2>&1 || true
pkill -f "ssh .* -L (127[.]0[.]0[.]1|0[.]0[.]0[.]0):[0-9]+:127[.]0[.]0[.]1:[0-9]+ .*openshell-${SANDBOX_NAME}" >/dev/null 2>&1 || true
pkill -f "[h]ermes-${SANDBOX_NAME}-[0-9]+[.]forward[.]pid[.]js" >/dev/null 2>&1 || true
pkill -f "[o]llama-auth-proxy[.](js|mts)( |$)" >/dev/null 2>&1 || true

log_step "Deleting sandbox and gateway"
if command -v openshell >/dev/null 2>&1; then
  run_cleanup_quiet "delete sandbox '$SANDBOX_NAME'" openshell sandbox delete "$SANDBOX_NAME"
  run_cleanup_quiet "destroy gateway '$SANDBOX_NAME'" openshell gateway destroy -g "$SANDBOX_NAME"
  if [ "$SANDBOX_NAME" != "nemoclaw" ]; then
    run_cleanup_quiet "destroy legacy gateway 'nemoclaw'" openshell gateway destroy -g nemoclaw
  fi
fi
if sudo_cmd sh -c 'command -v openshell >/dev/null 2>&1'; then
  run_cleanup_quiet "delete root-owned sandbox '$SANDBOX_NAME'" sudo_cmd openshell sandbox delete "$SANDBOX_NAME"
  run_cleanup_quiet "destroy root-owned gateway '$SANDBOX_NAME'" sudo_cmd openshell gateway destroy -g "$SANDBOX_NAME"
  if [ "$SANDBOX_NAME" != "nemoclaw" ]; then
    run_cleanup_quiet "destroy root-owned legacy gateway 'nemoclaw'" sudo_cmd openshell gateway destroy -g nemoclaw
  fi
fi

log_step "Removing provider registrations"
for provider in nvidia-nim vllm-local ollama-local nvidia-ncp nim-local; do
  if command -v openshell >/dev/null 2>&1; then
    run_cleanup_quiet "delete provider '$provider'" openshell provider delete "$provider"
  fi
  if sudo_cmd sh -c 'command -v openshell >/dev/null 2>&1'; then
    run_cleanup_quiet "delete root-owned provider '$provider'" sudo_cmd openshell provider delete "$provider"
  fi
done

log_step "Uninstalling host CLI packages"
cleanup_nemoclaw_host_cli_wrappers "$HOME/.local/bin" /root/.local/bin
if command -v npm >/dev/null 2>&1; then
  run_cleanup_quiet "npm unlink global nemoclaw package" sudo_cmd npm unlink -g nemoclaw
  run_cleanup_quiet "npm uninstall global nemoclaw package" sudo_cmd npm uninstall -g nemoclaw
fi

log_step "Removing host config and state directories"
run_cleanup "remove ~/.nemoclaw" rm -rf "$HOME/.nemoclaw"
run_cleanup "remove ~/.config/openshell" rm -rf "$HOME/.config/openshell"
run_cleanup "remove ~/.config/nemoclaw" rm -rf "$HOME/.config/nemoclaw"
run_cleanup "remove ~/.openclaw" rm -rf "$HOME/.openclaw"
run_cleanup "remove ~/.cache/nemoclaw" rm -rf "$HOME/.cache/nemoclaw"
run_cleanup "remove ~/.cache/openclaw" rm -rf "$HOME/.cache/openclaw"
run_cleanup "remove /root/.nemoclaw" sudo_cmd rm -rf /root/.nemoclaw
run_cleanup "remove /root/.config/openshell" sudo_cmd rm -rf /root/.config/openshell
run_cleanup "remove /root/.config/nemoclaw" sudo_cmd rm -rf /root/.config/nemoclaw
run_cleanup "remove /root/.openclaw" sudo_cmd rm -rf /root/.openclaw
run_cleanup "remove /root/.cache/nemoclaw" sudo_cmd rm -rf /root/.cache/nemoclaw
run_cleanup "remove /root/.cache/openclaw" sudo_cmd rm -rf /root/.cache/openclaw
run_cleanup "remove NemoClaw temp build directories" sudo_cmd find /tmp -maxdepth 1 -type d -name 'nemoclaw-build-*' -exec rm -rf {} +

if { [ "$REMOVE_DOCKER_ARTIFACTS" = "true" ] || [ "$PURGE_CACHE" = "true" ]; } && command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
  # Restrict Docker cleanup to artifacts whose names/images clearly belong to
  # NemoClaw/OpenClaw/OpenShell so destroy avoids becoming a generic host prune.
  log_step "Removing Docker containers"
  docker ps -a --format '{{.ID}} {{.Image}} {{.Names}}' | awk '
    BEGIN { IGNORECASE=1 }
    {
      ref=$0
      if (ref ~ /openshell/ || ref ~ /openclaw/ || ref ~ /nemoclaw/) {
        print $1
      }
    }
  ' | awk '!seen[$0]++' | while read -r container_id; do
    [ -n "$container_id" ] || continue
    printf ' - remove container %s\n' "$container_id"
    docker rm -f "$container_id" >/dev/null 2>&1 || true
  done

  if [ "$REMOVE_DOCKER_IMAGES" = true ] || [ "$PURGE_CACHE" = true ]; then
  log_step "Removing Docker images"
  docker images --format '{{.ID}} {{.Repository}}:{{.Tag}}' | awk '
    BEGIN { IGNORECASE=1 }
    {
      ref=$0
      if (ref ~ /openshell/ || ref ~ /openclaw/ || ref ~ /nemoclaw/) {
        print $1
      }
    }
  ' | awk '!seen[$0]++' | while read -r image_id; do
    [ -n "$image_id" ] || continue
    printf ' - remove image %s\n' "$image_id"
    docker rmi -f "$image_id" >/dev/null 2>&1 || true
  done

  fi

  log_step "Removing Docker volumes and networks"
  docker volume ls --format '{{.Name}}' | awk '
    BEGIN { IGNORECASE=1 }
    {
      if ($0 ~ /openshell/ || $0 ~ /openclaw/ || $0 ~ /nemoclaw/) {
        print $0
      }
    }
  ' | awk '!seen[$0]++' | while read -r volume_name; do
    [ -n "$volume_name" ] || continue
    printf ' - remove volume %s\n' "$volume_name"
    docker volume rm -f "$volume_name" >/dev/null 2>&1 || true
  done

  docker network ls --format '{{.ID}} {{.Name}}' | awk '
    BEGIN { IGNORECASE=1 }
    {
      if ($0 ~ /openshell/ || $0 ~ /openclaw/ || $0 ~ /nemoclaw/) {
        print $1
      }
    }
  ' | awk '!seen[$0]++' | while read -r network_id; do
    [ -n "$network_id" ] || continue
    printf ' - remove network %s\n' "$network_id"
    docker network rm "$network_id" >/dev/null 2>&1 || true
  done
fi

log_step "Restoring Docker daemon configuration"
if [ -f "$STATE_DIR/docker-daemon.before.json" ]; then
  apply_docker_config "$STATE_DIR/docker-daemon.before.json"
elif [ -f "$STATE_DIR/docker-daemon.was-absent" ]; then
  apply_docker_config absent
else
  printf ' - no docker daemon snapshot found, skipping restore\n'
fi

if [ "$REMOVE_DOCKER_GROUP" = "true" ] && [ -f "$STATE_DIR/docker-group.added" ]; then
  log_step "Removing docker group membership"
  run_cleanup "remove user '$TARGET_USER' from docker group" sudo_cmd gpasswd -d "$TARGET_USER" docker
fi

log_step "Cleaning checkout and installer downloads"
clean_nemoclaw_checkout
clean_nemoclaw_download_cache

restore_nemoclaw_user_service

log_step "Removing task state"
run_cleanup "remove state dir '$STATE_DIR'" rm -rf "$STATE_DIR"

log_step "Remaining related artifacts"
if command -v openshell >/dev/null 2>&1; then
  printf '%s\n' "openshell sandbox list:"
  sudo_cmd openshell sandbox list || true
fi
if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
  printf '%s\n' "related docker containers:"
  docker ps -a --format '{{.ID}} {{.Image}} {{.Names}}' | awk 'BEGIN { IGNORECASE=1 } $0 ~ /openshell|openclaw|nemoclaw/ { print }' || true
  printf '%s\n' "related docker images:"
  docker images --format '{{.ID}} {{.Repository}}:{{.Tag}}' | awk 'BEGIN { IGNORECASE=1 } $0 ~ /openshell|openclaw|nemoclaw/ { print }' || true
fi
printf '%s\n' "related processes:"
ps -ef | grep -E 'openshell|openclaw|nemoclaw' | grep -v grep || true

echo
echo "NemoClaw cleanup completed for sandbox '$SANDBOX_NAME'"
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

func normalizeRemoteInstallDir(_ string) string {
	return defaultInstallDir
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
