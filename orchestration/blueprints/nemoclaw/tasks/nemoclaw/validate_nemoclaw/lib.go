// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nemoclaw

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	nemoclawmetrics "github.com/nvidia/dante/src/dante/pkg/nemoclaw_metrics"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/validate_nemoclaw/types"
)

const (
	TaskName                        = "validate-nemoclaw"
	Description                     = "Runs Dante-owned post-install NemoClaw validation checks separately from the raw upstream NemoClaw deploy"
	defaultStateDir                 = "~/.dante/nemoclaw"
	defaultSandboxName              = "my-assistant"
	defaultDashboardPort            = 18789
	defaultHermesAPIPort            = 8642
	defaultHermesDashboardPort      = 9119
	defaultValidationTimeoutSeconds = 300
)

type Task struct {
	conf                    types.Config
	workflowConf            tasks.WorkflowConfig
	nemoclawCredentialsJSON string
	validationAgent         string
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.ValidateNemoclaw,
		workflowConf: conf,
	}
	t.applySSHDefaults()
	t.validateOptions()

	credentialsJSON, err := t.loadNemoclawCredentialsJSON()
	if err != nil {
		return nil, err
	}
	t.nemoclawCredentialsJSON = credentialsJSON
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
	if strings.TrimSpace(t.conf.SandboxName) == "" {
		t.conf.SandboxName = defaultSandboxName
	}
	if t.conf.ValidationTimeoutSeconds <= 0 {
		t.conf.ValidationTimeoutSeconds = defaultValidationTimeoutSeconds
	}
	if t.conf.HermesAPIPort <= 0 {
		t.conf.HermesAPIPort = defaultHermesAPIPort
	}
	if t.conf.HermesDashboardPort <= 0 {
		t.conf.HermesDashboardPort = defaultHermesDashboardPort
	}
}

func (t Task) validateOptions() {
	hostnameProvidedByWorkflow := t.workflowRunsTaskBefore("provision-nemoclaw-vm", TaskName) ||
		t.workflowRunsTaskBefore("deploy-nemoclaw", TaskName) ||
		t.workflowRunsTaskBefore("deploy-nemohermes", TaskName)
	if t.conf.Hostname == "" && !hostnameProvidedByWorkflow {
		log.Suggestion("hostname is required", &t.workflowConf, &t.workflowConf.SSH.IPAddress, "<nemoclaw-hostname>")
	}
	if t.conf.User == "" {
		log.Suggestion("user is required", &t.workflowConf, &t.workflowConf.SSH.User, "<ssh-user>")
	}
	if t.conf.DashboardPort < 0 || t.conf.DashboardPort > 65535 {
		log.Suggestion("dashboard_port must be between 0 and 65535", &t.workflowConf, &t.workflowConf.Tasks.ValidateNemoclaw.DashboardPort, defaultDashboardPort)
	}
	if t.conf.HermesAPIPort > 65535 {
		log.Suggestion("hermes_api_port must be between 1 and 65535", &t.workflowConf, &t.workflowConf.Tasks.ValidateNemoclaw.HermesAPIPort, defaultHermesAPIPort)
	}
	if t.conf.HermesDashboardPort > 65535 {
		log.Suggestion("hermes_dashboard_port must be between 1 and 65535", &t.workflowConf, &t.workflowConf.Tasks.ValidateNemoclaw.HermesDashboardPort, defaultHermesDashboardPort)
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip, false) {
		log.Notice("OK: ValidateNemoClaw skipped")
		return r, nil
	}
	t.applyDefaultsFromDeployResult(r)
	hostname, err := t.resolveHostname(r)
	if err != nil {
		return r, err
	}
	t.conf.Hostname = hostname
	t.validationAgent = t.resolveValidationAgent(r)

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
		log.Debug("Validate NemoClaw SSH auth selected", "method", sshResult.Method, "key_path", sshResult.KeyPath, "host", t.conf.Hostname, "user", t.conf.User)
	} else {
		log.Debug("Validate NemoClaw SSH auth selected", "method", sshResult.Method, "host", t.conf.Hostname, "user", t.conf.User)
	}

	log.Notice("Running Dante NemoClaw validation", "host", t.conf.Hostname, "user", t.conf.User, "sandbox", t.conf.SandboxName)
	output, err := dante_ssh.RunScriptStreaming(client, t.buildValidateScript())
	if len(output) > 0 {
		log.Info("Remote validate-nemoclaw output captured", "bytes", len(output))
		log.DebugText("Remote validate-nemoclaw stdout/stderr", string(output))
	}
	t.publishRemoteMetrics(client)
	if err != nil {
		t.publishRemoteValidationDiagnostics(client)
		return r, fmt.Errorf("failed to validate NemoClaw on host: %w", err)
	}

	outputText := string(output)
	validatedAgent := parseKVOutput(outputText, "VALIDATED_AGENT")
	if strings.TrimSpace(validatedAgent) == "" {
		validatedAgent = t.validationAgent
	}
	if strings.TrimSpace(validatedAgent) == "" || strings.TrimSpace(validatedAgent) == "auto" {
		validatedAgent = "openclaw"
	}
	dashboardURL := parseKVOutput(outputText, "DASHBOARD_URL")
	dashboardLinkURL := parseKVOutput(outputText, "OPENCLAW_DASHBOARD_URL")
	dashboardURL, dashboardLinkURL = t.dashboardURLsForAgent(validatedAgent, dashboardURL, dashboardLinkURL)
	apiBaseURL := parseKVOutput(outputText, "OPENCLAW_API_BASE_URL")
	r.ValidateNemoclaw = &types.Result{
		Hostname:           t.conf.Hostname,
		User:               t.conf.User,
		StateDir:           normalizeRemoteStateDir(t.conf.StateDir),
		SandboxName:        t.conf.SandboxName,
		AgentName:          validatedAgent,
		DashboardURL:       dashboardURL,
		OpenClawAPIBaseURL: apiBaseURL,
		Metrics:            t.remoteMetricsPath(),
	}
	if dashboardLinkURL != "" {
		log.LogLink(t.dashboardLinkForAgent(validatedAgent, dashboardLinkURL))
	}
	return r, nil
}

func (t Task) dashboardLinkForAgent(validatedAgent, dashboardLinkURL string) log.Link {
	if normalizeValidationAgent(validatedAgent) == "hermes" {
		return log.Link{
			Name:        "NemoHermes Dashboard",
			URL:         dashboardLinkURL,
			Description: "NemoHermes dashboard for sandbox " + t.conf.SandboxName,
		}
	}
	return log.Link{
		Name:        "OpenClaw Dashboard",
		URL:         dashboardLinkURL,
		Description: "NemoClaw OpenClaw dashboard for sandbox " + t.conf.SandboxName,
	}
}

func (t Task) dashboardURLsForAgent(validatedAgent, dashboardURL, dashboardLinkURL string) (string, string) {
	if normalizeValidationAgent(validatedAgent) == "hermes" {
		return t.hermesProxyURLs(dashboardURL)
	}
	if strings.TrimSpace(dashboardLinkURL) == "" {
		dashboardLinkURL = dashboardURL
	}
	return t.dashboardProxyURLs(dashboardURL, dashboardLinkURL)
}

func (t Task) resolveValidationAgent(r tasks.WorkflowResults) string {
	agentName := strings.ToLower(strings.TrimSpace(t.conf.AgentName))
	if agentName != "" && agentName != "auto" {
		return normalizeValidationAgent(agentName)
	}
	if r.DeployNemohermes != nil {
		return "hermes"
	}
	return "auto"
}

func normalizeValidationAgent(agentName string) string {
	switch strings.ToLower(strings.TrimSpace(agentName)) {
	case "hermes", "nemohermes":
		return "hermes"
	case "", "auto":
		return "auto"
	default:
		return "openclaw"
	}
}

func (t Task) dashboardProxyURLs(dashboardURL, dashboardLinkURL string) (string, string) {
	if !t.visualizerEnabled() || !t.openClawProxyEnabled() {
		return dashboardURL, dashboardLinkURL
	}

	token := dashboardTokenFromURL(dashboardLinkURL)
	return report_visualizer.OpenClawProxyURL(t.workflowConf, ""), report_visualizer.OpenClawProxyURL(t.workflowConf, token)
}

func (t Task) hermesProxyURLs(dashboardURL string) (string, string) {
	if !t.visualizerEnabled() || !t.hermesProxyEnabled() {
		return dashboardURL, dashboardURL
	}

	proxyURL := report_visualizer.HermesProxyURL(t.workflowConf)
	return proxyURL, proxyURL
}

func (t Task) visualizerEnabled() bool {
	return t.workflowConf.Global.Visualizer.Enabled == nil || *t.workflowConf.Global.Visualizer.Enabled
}

func (t Task) openClawProxyEnabled() bool {
	proxyConf := report_visualizer.NormalizeOpenClawProxyConfig(t.workflowConf.Global.Visualizer.OpenClawProxy)
	return proxyConf.Enabled == nil || *proxyConf.Enabled
}

func (t Task) hermesProxyEnabled() bool {
	proxyConf := report_visualizer.NormalizeHermesProxyConfig(t.workflowConf.Global.Visualizer.HermesProxy)
	return proxyConf.Enabled == nil || *proxyConf.Enabled
}

func (t Task) GetName() string {
	return TaskName
}

func (t *Task) applyDefaultsFromDeployResult(r tasks.WorkflowResults) {
	// If both deploy results exist in a custom workflow, the existing OpenClaw
	// result wins. Standard generated workflows produce only one deploy result.
	if r.DeployNemoclaw != nil && strings.TrimSpace(t.conf.Hostname) == "" {
		t.conf.Hostname = r.DeployNemoclaw.Hostname
	}
	if r.DeployNemoclaw != nil && strings.TrimSpace(t.conf.User) == "" {
		t.conf.User = r.DeployNemoclaw.User
	}
	if r.DeployNemoclaw != nil && (strings.TrimSpace(t.conf.StateDir) == "" || strings.TrimSpace(t.conf.StateDir) == defaultStateDir) {
		t.conf.StateDir = r.DeployNemoclaw.StateDir
	}
	if r.DeployNemoclaw != nil && (strings.TrimSpace(t.conf.SandboxName) == "" || strings.TrimSpace(t.conf.SandboxName) == defaultSandboxName) {
		t.conf.SandboxName = r.DeployNemoclaw.SandboxName
	}
	if r.DeployNemohermes != nil && strings.TrimSpace(t.conf.Hostname) == "" {
		t.conf.Hostname = r.DeployNemohermes.Hostname
	}
	if r.DeployNemohermes != nil && strings.TrimSpace(t.conf.User) == "" {
		t.conf.User = r.DeployNemohermes.User
	}
	if r.DeployNemohermes != nil && (strings.TrimSpace(t.conf.StateDir) == "" || strings.TrimSpace(t.conf.StateDir) == defaultStateDir) {
		t.conf.StateDir = r.DeployNemohermes.StateDir
	}
	if r.DeployNemohermes != nil && (strings.TrimSpace(t.conf.SandboxName) == "" || strings.TrimSpace(t.conf.SandboxName) == defaultSandboxName) {
		t.conf.SandboxName = r.DeployNemohermes.SandboxName
	}
}

func (t Task) publishRemoteMetrics(client dante_ssh.Client) {
	output, err := dante_ssh.CombinedOutput(client, remoteReadMetricsCommand(t.remoteMetricsPath()))
	if err != nil {
		log.Warn("Failed to read remote validate-nemoclaw metrics for stats.json", "path", t.remoteMetricsPath(), "error", err)
		return
	}
	if strings.TrimSpace(string(output)) == "" {
		log.Debug("Remote validate-nemoclaw metrics file was not present", "path", t.remoteMetricsPath())
		return
	}
	log.DebugText("Remote validate-nemoclaw metrics JSON", string(output))
	if err := nemoclawmetrics.PublishJSON(TaskName, output); err != nil {
		log.Warn("Failed to publish validate-nemoclaw metrics to stats.json", "path", t.remoteMetricsPath(), "error", err)
	}
}

func (t Task) publishRemoteValidationDiagnostics(client dante_ssh.Client) {
	output, err := dante_ssh.CombinedOutput(client, remoteReadValidationDiagnosticsCommand(normalizeRemoteStateDir(t.conf.StateDir)))
	if err != nil {
		log.Warn("Failed to read remote validate-nemoclaw diagnostics for log.json", "state_dir", normalizeRemoteStateDir(t.conf.StateDir), "error", err)
		if len(output) == 0 {
			return
		}
	}
	if strings.TrimSpace(string(output)) == "" {
		log.Debug("Remote validate-nemoclaw diagnostics were not present", "state_dir", normalizeRemoteStateDir(t.conf.StateDir))
		return
	}
	log.DebugText("Remote validate-nemoclaw diagnostics", string(output))
}

func (t Task) resolveHostname(r tasks.WorkflowResults) (string, error) {
	if strings.TrimSpace(t.conf.Hostname) != "" {
		return t.conf.Hostname, nil
	}
	if r.DeployNemoclaw != nil && strings.TrimSpace(r.DeployNemoclaw.Hostname) != "" {
		return r.DeployNemoclaw.Hostname, nil
	}
	if r.DeployNemohermes != nil && strings.TrimSpace(r.DeployNemohermes.Hostname) != "" {
		return r.DeployNemohermes.Hostname, nil
	}
	if r.ProvisionNemoclawVm != nil {
		if strings.TrimSpace(r.ProvisionNemoclawVm.Hostname) != "" {
			return r.ProvisionNemoclawVm.Hostname, nil
		}
		if strings.TrimSpace(r.ProvisionNemoclawVm.PublicIP) != "" {
			return r.ProvisionNemoclawVm.PublicIP, nil
		}
	}
	return "", fmt.Errorf("hostname is required; set tasks.validate-nemoclaw.hostname or ssh.ip_address, or run deploy-nemoclaw or deploy-nemohermes before validate-nemoclaw")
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
	return normalizeRemoteStateDir(t.conf.StateDir) + "/validate-nemoclaw-metrics.json"
}

func (t Task) buildValidateScript() string {
	expectedKeys := expectedCredentialKeys(t.nemoclawCredentialsJSON)
	keysPayload := base64.StdEncoding.EncodeToString([]byte(strings.Join(expectedKeys, "\n")))

	var script strings.Builder
	script.WriteString("#!/usr/bin/env bash\n")
	script.WriteString("set -euo pipefail\n")
	script.WriteString("STATE_DIR=" + shellQuote(normalizeRemoteStateDir(t.conf.StateDir)) + "\n")
	script.WriteString("SANDBOX_NAME=" + shellQuote(t.conf.SandboxName) + "\n")
	script.WriteString("ACCESS_HOST=" + shellQuote(t.conf.Hostname) + "\n")
	script.WriteString("DASHBOARD_PORT_CONFIG=" + strconv.Itoa(t.conf.DashboardPort) + "\n")
	script.WriteString("HERMES_API_PORT_CONFIG=" + strconv.Itoa(t.conf.HermesAPIPort) + "\n")
	script.WriteString("HERMES_DASHBOARD_PORT_CONFIG=" + strconv.Itoa(t.conf.HermesDashboardPort) + "\n")
	script.WriteString("VALIDATION_TIMEOUT_SECONDS=" + strconv.Itoa(t.conf.ValidationTimeoutSeconds) + "\n")
	script.WriteString("VALIDATION_AGENT_CONFIG=" + shellQuote(t.validationAgent) + "\n")
	script.WriteString("EXPECTED_CREDENTIAL_KEYS_B64=" + shellQuote(keysPayload) + "\n")
	if boolValue(t.conf.PublicDashboardForward, false) {
		script.WriteString("PUBLIC_DASHBOARD_FORWARD_CONFIG=true\n")
	} else {
		script.WriteString("PUBLIC_DASHBOARD_FORWARD_CONFIG=false\n")
	}
	if boolValue(t.conf.KeepDashboardForward, false) {
		script.WriteString("KEEP_DASHBOARD_FORWARD_CONFIG=true\n")
	} else {
		script.WriteString("KEEP_DASHBOARD_FORWARD_CONFIG=false\n")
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

log_step() {
  printf '\n==> %s\n' "$1"
}

log_detail() {
  printf '%s\n' " - $1"
}

require_cmd() {
  command -v "$1" >/dev/null 2>&1 || {
    echo "required command not found: $1" >&2
    exit 1
  }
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

resolve_user_nemoclaw_cli() {
  if command -v nemoclaw >/dev/null 2>&1; then
    NEMOCLAW_CLI_MODE="user"
    NEMOCLAW_CLI_BIN="$(command -v nemoclaw)"
    return 0
  fi
  for candidate in "$HOME/.local/bin/nemoclaw" /usr/local/bin/nemoclaw /usr/bin/nemoclaw; do
    if [ -x "$candidate" ]; then
      NEMOCLAW_CLI_MODE="user"
      NEMOCLAW_CLI_BIN="$candidate"
      return 0
    fi
  done
  return 1
}

resolve_sudo_nemoclaw_cli() {
  # Keep NemoClaw state aligned with the root/sudo OpenShell state created by
  # deploy-nemoclaw. The user-level nemoclaw CLI can exist while the active
  # sandbox registry and gateway metadata live under root.
  for candidate in /root/.local/bin/nemoclaw /usr/local/bin/nemoclaw /usr/bin/nemoclaw; do
    if sudo_cmd test -x "$candidate"; then
      NEMOCLAW_CLI_MODE="sudo"
      NEMOCLAW_CLI_BIN="$candidate"
      return 0
    fi
  done
  if sudo_cmd env PATH="/root/.local/bin:/usr/local/bin:/usr/bin:/bin:$PATH" sh -c 'command -v nemoclaw >/dev/null 2>&1'; then
    sudo_nemoclaw_bin="$(sudo_cmd env PATH="/root/.local/bin:/usr/local/bin:/usr/bin:/bin:$PATH" sh -c 'command -v nemoclaw' 2>/dev/null | sed -n '1p')"
    NEMOCLAW_CLI_MODE="sudo"
    NEMOCLAW_CLI_BIN="${sudo_nemoclaw_bin:-nemoclaw}"
    return 0
  fi
  return 1
}

resolve_nemoclaw_cli() {
  NEMOCLAW_CLI_MODE=""
  NEMOCLAW_CLI_BIN=""
  if [ "${OPENSHELL_CLI_MODE:-}" = "sudo" ] && resolve_sudo_nemoclaw_cli; then
    return 0
  fi
  if resolve_user_nemoclaw_cli; then
    return 0
  fi
  if resolve_sudo_nemoclaw_cli; then
    return 0
  fi
  return 1
}

resolve_openshell_cli() {
  OPENSHELL_CLI_MODE=""
  OPENSHELL_CLI_BIN=""
  # Prefer the root/system OpenShell binary because OpenShell gateway and
  # sandbox state are normally created under sudo/root by deploy-nemoclaw.
  # Some hosts install the binary in /root/.local/bin or /usr/local/bin, but
  # sudo's secure_path may not include those directories, so resolve the
  # absolute path instead of assuming sudo openshell works.
  for candidate in /root/.local/bin/openshell /usr/local/bin/openshell /usr/bin/openshell; do
    if sudo_cmd test -x "$candidate"; then
      OPENSHELL_CLI_MODE="sudo"
      OPENSHELL_CLI_BIN="$candidate"
      return 0
    fi
  done
  if sudo_cmd env PATH="/root/.local/bin:/usr/local/bin:/usr/bin:/bin:$PATH" sh -c 'command -v openshell >/dev/null 2>&1'; then
    OPENSHELL_CLI_MODE="sudo"
    OPENSHELL_CLI_BIN="openshell"
    return 0
  fi
  if command -v openshell >/dev/null 2>&1; then
    OPENSHELL_CLI_MODE="user"
    OPENSHELL_CLI_BIN="$(command -v openshell)"
    return 0
  fi
  for candidate in "$HOME/.local/bin/openshell" /usr/local/bin/openshell /usr/bin/openshell; do
    if [ -x "$candidate" ]; then
      OPENSHELL_CLI_MODE="user"
      OPENSHELL_CLI_BIN="$candidate"
      return 0
    fi
  done
  return 1
}

nemoclaw_cmd() {
  case "$NEMOCLAW_CLI_MODE" in
    user)
      "$NEMOCLAW_CLI_BIN" "$@"
      ;;
    sudo)
      sudo_cmd env PATH="/root/.local/bin:/usr/local/bin:/usr/bin:/bin:$PATH" "$NEMOCLAW_CLI_BIN" "$@"
      ;;
    *)
      echo "required command not found: nemoclaw" >&2
      return 127
      ;;
  esac
}

openshell_cmd() {
  case "$OPENSHELL_CLI_MODE" in
    user)
      "$OPENSHELL_CLI_BIN" "$@"
      ;;
    sudo)
      sudo_cmd env PATH="/root/.local/bin:/usr/local/bin:/usr/bin:/bin:$PATH" "$OPENSHELL_CLI_BIN" "$@"
      ;;
    *)
      echo "required command not found: openshell" >&2
      return 127
      ;;
  esac
}

http_endpoint_responds() {
  endpoint_url="$1"
  http_code="$(http_endpoint_status "$endpoint_url")"
  case "$http_code" in
    2*|3*|4*) return 0 ;;
    *) return 1 ;;
  esac
}

http_endpoint_status() {
  endpoint_url="$1"
  curl -sS -o /dev/null -w '%{http_code}' "$endpoint_url" 2>/dev/null || true
}

sandbox_container_id() {
  sandbox_name="${1:-$SANDBOX_NAME}"
  sudo_cmd docker ps --format '{{.ID}}\t{{.Names}}' | awk -v prefix="openshell-${sandbox_name}-" '$2 ~ "^" prefix { print $1; exit }' || true
}

docker_sandbox_running() {
  sandbox_name="${1:-$SANDBOX_NAME}"
  container_id="$(sandbox_container_id "$sandbox_name")"
  if [ -z "$container_id" ]; then
    return 1
  fi
  sudo_cmd docker inspect -f '{{.State.Running}}' "$container_id" 2>/dev/null | grep -q '^true$'
}

sandbox_http_code() {
  endpoint_path="${1:-/}"
  target_port="${2:-${DASHBOARD_TARGET_PORT:-18789}}"
  container_id="$(sandbox_container_id "$SANDBOX_NAME")"
  if [ -z "$container_id" ]; then
    printf '000\n'
    return
  fi
  sudo_cmd docker exec "$container_id" sh -c 'curl -sS -o /dev/null -w "%{http_code}" "http://127.0.0.1:$1$2" 2>/dev/null || true' sh "$target_port" "$endpoint_path" 2>/dev/null || true
}

openclaw_api_route_status_ok() {
  probe="$1"
  status_code="$(printf '%s\n' "$probe" | awk -F '\t' 'NR == 1 { print $1 }')"
  content_type="$(printf '%s\n' "$probe" | awk -F '\t' 'NR == 1 { print $2 }')"
  body_head="$(printf '%s\n' "$probe" | cut -f3-)"
  case "$status_code" in
    2*|3*|401|403|405) ;;
    *) return 1 ;;
  esac
  if printf '%s\n' "$content_type" | grep -qi 'application/json'; then
    return 0
  fi
  if printf '%s\n' "$body_head" | grep -Eq '"(data|error)"'; then
    return 0
  fi
  return 1
}

openclaw_api_route_probe() {
  container_id="$1"
  target_port="${2:-18789}"
  sudo_cmd docker exec "$container_id" sh -c '
tmp_body="$(mktemp)"
curl_status="$(curl -sS -o "$tmp_body" -w "%{http_code}\t%{content_type}" "http://127.0.0.1:$1/v1/models" 2>/dev/null || true)"
body_head="$(head -c 512 "$tmp_body" 2>/dev/null | tr "\n\r\t" "   ")"
rm -f "$tmp_body"
printf "%s\t%s\n" "$curl_status" "$body_head"
' sh "$target_port" 2>/dev/null || true
}

openclaw_api_route_summary() {
  probe="$1"
  status_code="$(printf '%s\n' "$probe" | awk -F '\t' 'NR == 1 { print $1 }')"
  content_type="$(printf '%s\n' "$probe" | awk -F '\t' 'NR == 1 { print $2 }')"
  if [ -z "$status_code" ]; then
    status_code="none"
  fi
  if [ -z "$content_type" ]; then
    content_type="unknown"
  fi
  printf 'status %s, content-type %s' "$status_code" "$content_type"
}

sandbox_curl_get() {
  endpoint_path="$1"
  target_port="${DASHBOARD_TARGET_PORT:-18789}"
  container_id="$(sandbox_container_id "$SANDBOX_NAME")"
  if [ -z "$container_id" ]; then
    echo "no OpenShell sandbox container found for $SANDBOX_NAME" >&2
    return 1
  fi
  sudo_cmd docker exec "$container_id" sh -c 'curl -fsS "http://127.0.0.1:$1$2" -H "Authorization: Bearer $3" -H "x-openclaw-agent-id: main"' sh "$target_port" "$endpoint_path" "$openclaw_token"
}

sandbox_curl_chat() {
  endpoint_path="$1"
  target_port="${DASHBOARD_TARGET_PORT:-18789}"
  container_id="$(sandbox_container_id "$SANDBOX_NAME")"
  if [ -z "$container_id" ]; then
    echo "no OpenShell sandbox container found for $SANDBOX_NAME" >&2
    return 1
  fi
  sudo_cmd docker exec "$container_id" sh -c 'curl --max-time 30 -fsS "http://127.0.0.1:$1$2" -H "Authorization: Bearer $3" -H "Content-Type: application/json" -H "x-openclaw-agent-id: main" -d "$4"' sh "$target_port" "$endpoint_path" "$openclaw_token" '{"model":"openclaw/default","messages":[{"role":"user","content":"Reply exactly: OPENCLAW_OK"}],"stream":false,"max_tokens":8,"reasoning_effort":"none"}'
}

container_endpoint_status() {
  container_ip="$1"
  target_port="$2"
  curl -sS -o /dev/null -w '%{http_code}' "http://$container_ip:$target_port/" 2>/dev/null || true
}

stop_dashboard_forward() {
  forward_port="$1"
  log_detail "stopping any existing dashboard forwards on port $forward_port"
  sudo_cmd pkill -f "[s]sh .*127[.]0[.]0[.]1:${forward_port}:127[.]0[.]0[.]1:[0-9]+" >/dev/null 2>&1 || true
  sudo_cmd pkill -f "[s]sh .*0[.]0[.]0:${forward_port}:127[.]0[.]0[.]1:[0-9]+" >/dev/null 2>&1 || true
  sudo_cmd pkill -f "[p]ython3 .*dashboard-forward-proxy.py .* ${forward_port} " >/dev/null 2>&1 || true
  container_id="$(sandbox_container_id "$SANDBOX_NAME")"
  if [ -n "$container_id" ]; then
    sudo_cmd docker exec "$container_id" sh -c 'pkill -f "[p]ython.* /tmp/dashboard-bridge-proxy.py" >/dev/null 2>&1 || true' >/dev/null 2>&1 || true
  fi
  if [ -n "${OPENSHELL_CLI_MODE:-}" ]; then
    openshell_cmd forward stop "$forward_port" "$SANDBOX_NAME" >/dev/null 2>&1 || openshell_cmd forward stop "$forward_port" >/dev/null 2>&1 || true
  fi
}

probe_dashboard_forward() {
  bind_address="$1"
  forward_port="$2"
  probe_url="http://127.0.0.1:$forward_port/"
  for probe_attempt in $(seq 1 12); do
    http_code="$(http_endpoint_status "$probe_url")"
    case "$http_code" in
      2*|3*|4*)
        log_detail "dashboard forward answered HTTP at $probe_url with status $http_code"
        return 0
        ;;
    esac
    if [ "$probe_attempt" = "1" ] || [ "$probe_attempt" = "12" ]; then
      log_detail "dashboard forward on $bind_address:$forward_port is not ready yet (attempt $probe_attempt/12, status ${http_code:-none})"
    fi
    sleep 1
  done
  return 1
}

start_container_dashboard_bridge() {
  container_id="$1"
  container_ip="$2"
  target_port="$3"
  bridge_port="$4"
  bridge_log="$STATE_DIR/dashboard-container-bridge.log"
  bridge_script="$STATE_DIR/dashboard-container-bridge-proxy.py"

  log_detail "starting container-side dashboard bridge $container_ip:$bridge_port -> 127.0.0.1:$target_port"
  cat > "$bridge_script" <<'PY'
import socket
import sys
import threading

bind_host, bind_port, target_host, target_port = sys.argv[1], int(sys.argv[2]), sys.argv[3], int(sys.argv[4])

def pipe(src, dst):
    try:
        while True:
            data = src.recv(65536)
            if not data:
                break
            dst.sendall(data)
    except OSError:
        pass
    finally:
        for sock, how in ((dst, socket.SHUT_WR), (src, socket.SHUT_RD)):
            try:
                sock.shutdown(how)
            except OSError:
                pass

server = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
server.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
server.bind((bind_host, bind_port))
server.listen(128)
print(f"dashboard bridge listening on {bind_host}:{bind_port} -> {target_host}:{target_port}", flush=True)

while True:
    client, _ = server.accept()
    try:
        upstream = socket.create_connection((target_host, target_port), timeout=10)
    except OSError:
        client.close()
        continue
    threading.Thread(target=pipe, args=(client, upstream), daemon=True).start()
    threading.Thread(target=pipe, args=(upstream, client), daemon=True).start()
PY
  chmod 700 "$bridge_script" 2>/dev/null || true
  sudo_cmd docker cp "$bridge_script" "$container_id:/tmp/dashboard-bridge-proxy.py" >"$bridge_log" 2>&1 || {
    cat "$bridge_log" >&2 || true
    return 1
  }

  sudo_cmd docker exec "$container_id" sh -c '
set -eu
python_bin=""
for candidate in python3 python; do
  if command -v "$candidate" >/dev/null 2>&1; then
    python_bin="$candidate"
    break
  fi
done
if [ -z "$python_bin" ]; then
  echo "python3/python is required inside the sandbox for dashboard bridge" >&2
  exit 127
fi
pkill -f "[p]ython.* /tmp/dashboard-bridge-proxy.py .* $2 " >/dev/null 2>&1 || true
nohup "$python_bin" /tmp/dashboard-bridge-proxy.py "$1" "$2" 127.0.0.1 "$3" >/tmp/dashboard-bridge-proxy.log 2>&1 &
' sh "$container_ip" "$bridge_port" "$target_port" >"$bridge_log" 2>&1 || {
    cat "$bridge_log" >&2 || true
    return 1
  }

  for bridge_attempt in $(seq 1 12); do
    bridge_code="$(container_endpoint_status "$container_ip" "$bridge_port")"
    case "$bridge_code" in
      2*|3*|4*)
        log_detail "container-side dashboard bridge answered HTTP with status $bridge_code"
        return 0
        ;;
    esac
    if [ "$bridge_attempt" = "1" ] || [ "$bridge_attempt" = "12" ]; then
      log_detail "container-side dashboard bridge is not ready yet (attempt $bridge_attempt/12, status ${bridge_code:-none})"
    fi
    sleep 1
  done

  sudo_cmd docker exec "$container_id" sh -c 'cat /tmp/dashboard-bridge-proxy.log 2>/dev/null || true' >&2 || true
  return 1
}

start_docker_dashboard_proxy() {
  bind_port="$1"
  sandbox_name="$2"
  target_port="${3:-${bind_port##*:}}"
  forward_port="${bind_port##*:}"
  container_id="$(sandbox_container_id "$sandbox_name")"
  if [ -z "$container_id" ]; then
    echo "could not find OpenShell sandbox container for '$sandbox_name' before starting Docker dashboard proxy" >&2
    return 1
  fi
  container_ip="$(sudo_cmd docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$container_id" 2>/dev/null | awk 'NF { print $1; exit }' || true)"
  if [ -z "$container_ip" ]; then
    echo "could not determine Docker bridge IP for sandbox container '$container_id'" >&2
    return 1
  fi
  if ! command -v python3 >/dev/null 2>&1; then
    echo "python3 is required for Docker dashboard proxy fallback" >&2
    return 1
  fi
  container_target_port="$target_port"
  container_code="$(container_endpoint_status "$container_ip" "$container_target_port")"
  case "$container_code" in
    2*|3*|4*)
      log_detail "host can reach sandbox container dashboard at $container_ip:$container_target_port (status $container_code)"
      ;;
    *)
      # Some OpenClaw gateway builds bind only to 127.0.0.1 inside the
      # OpenShell container. In that case a host proxy cannot connect to the
      # container IP directly, so install a tiny bridge inside the container
      # that exposes the loopback-only gateway on the container's Docker IP.
      container_target_port=""
      for bridge_candidate_port in "$(( target_port + 1 ))" "$(( target_port + 2 ))" 28789 38789; do
        if start_container_dashboard_bridge "$container_id" "$container_ip" "$target_port" "$bridge_candidate_port"; then
          container_target_port="$bridge_candidate_port"
          break
        fi
      done
      if [ -z "$container_target_port" ]; then
        echo "could not expose sandbox-local OpenClaw gateway on the container Docker IP" >&2
        return 1
      fi
      ;;
  esac
  proxy_script="$STATE_DIR/dashboard-forward-proxy.py"
  proxy_log="$STATE_DIR/dashboard-forward-proxy.log"
  cat > "$proxy_script" <<'PY'
import select
import socket
import sys
import threading

bind_host, bind_port, target_host, target_port = sys.argv[1], int(sys.argv[2]), sys.argv[3], int(sys.argv[4])

def pipe(src, dst):
    try:
        while True:
            data = src.recv(65536)
            if not data:
                break
            dst.sendall(data)
    except OSError:
        pass
    finally:
        for sock, how in ((dst, socket.SHUT_WR), (src, socket.SHUT_RD)):
            try:
                sock.shutdown(how)
            except OSError:
                pass

server = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
server.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
server.bind((bind_host, bind_port))
server.listen(128)
print(f"dashboard proxy listening on {bind_host}:{bind_port} -> {target_host}:{target_port}", flush=True)

while True:
    client, _ = server.accept()
    try:
        upstream = socket.create_connection((target_host, target_port), timeout=10)
    except OSError:
        client.close()
        continue
    threading.Thread(target=pipe, args=(client, upstream), daemon=True).start()
    threading.Thread(target=pipe, args=(upstream, client), daemon=True).start()
PY
  chmod 700 "$proxy_script" 2>/dev/null || true
  log_detail "starting Docker dashboard proxy $bind_address:$forward_port -> $container_ip:$container_target_port"
  sudo_cmd python3 "$proxy_script" "$bind_address" "$forward_port" "$container_ip" "$container_target_port" >"$proxy_log" 2>&1 &
  dashboard_forward_pid="$!"
  sleep 2
  if ! kill -0 "$dashboard_forward_pid" >/dev/null 2>&1; then
    cat "$proxy_log" >&2 || true
    return 1
  fi
  printf '%s\n' "$dashboard_forward_pid" > "$STATE_DIR/dashboard-forward.pid"
  printf 'docker-proxy %s:%s -> %s:%s\n' "$bind_address" "$forward_port" "$container_ip" "$container_target_port" > "$STATE_DIR/dashboard-forward.ssh-host"
  if probe_dashboard_forward "$bind_address" "$forward_port"; then
    log_detail "Docker dashboard proxy is healthy as pid $dashboard_forward_pid"
    return 0
  fi
  cat "$proxy_log" >&2 || true
  sudo_cmd kill "$dashboard_forward_pid" >/dev/null 2>&1 || kill "$dashboard_forward_pid" >/dev/null 2>&1 || true
  return 1
}

start_openshell_dashboard_forward() {
  bind_port="$1"
  sandbox_name="$2"
  target_port="${3:-${bind_port##*:}}"
  bind_address="${bind_port%:*}"
  forward_port="${bind_port##*:}"
  if [ -z "${OPENSHELL_CLI_MODE:-}" ]; then
    echo "OpenShell CLI is not available for SSH local forwarding" >&2
    return 1
  fi
  log_detail "selecting OpenShell gateway before dashboard forward for sandbox '$sandbox_name'"
  openshell_cmd gateway select "$sandbox_name" >/dev/null 2>&1 || openshell_cmd gateway select nemoclaw >/dev/null 2>&1 || {
    echo "failed to select openshell gateway '$sandbox_name' before starting dashboard forward" >&2
    return 1
  }
  dashboard_forward_log="$(mktemp)"
  sandbox_ssh_config="$(mktemp)"
  log_detail "requesting OpenShell SSH config for sandbox '$sandbox_name'"
  if ! openshell_cmd sandbox ssh-config "$sandbox_name" >"$sandbox_ssh_config" 2>"$dashboard_forward_log"; then
    cat "$dashboard_forward_log" >&2 || true
    rm -f "$dashboard_forward_log" "$sandbox_ssh_config"
    return 1
  fi
  sandbox_ssh_host="$(awk '/^Host[[:space:]]+/ {print $2; exit}' "$sandbox_ssh_config")"
  if [ -z "$sandbox_ssh_host" ]; then
    echo "failed to determine sandbox SSH host from openshell ssh-config output" >&2
    cat "$sandbox_ssh_config" >&2 || true
    rm -f "$dashboard_forward_log" "$sandbox_ssh_config"
    return 1
  fi
  log_detail "starting SSH forward $bind_address:$forward_port -> sandbox $sandbox_ssh_host:127.0.0.1:$target_port"
  stop_dashboard_forward "$forward_port"
  ssh_gateway_flag=""
  if [ "$bind_address" = "0.0.0.0" ]; then
    ssh_gateway_flag="-g"
  fi
  sudo_cmd ssh -n -N -F "$sandbox_ssh_config" \
    -o ExitOnForwardFailure=yes \
    -o StrictHostKeyChecking=no \
    -o UserKnownHostsFile=/dev/null \
    -o LogLevel=ERROR \
    $ssh_gateway_flag \
    -L "$bind_address:$forward_port:127.0.0.1:$target_port" \
    "$sandbox_ssh_host" >"$dashboard_forward_log" 2>&1 &
  dashboard_forward_pid="$!"
  sleep 2
  if ! kill -0 "$dashboard_forward_pid" >/dev/null 2>&1; then
    cat "$dashboard_forward_log" >&2 || true
    rm -f "$dashboard_forward_log" "$sandbox_ssh_config"
    return 1
  fi
  log_detail "dashboard forward process is running as pid $dashboard_forward_pid"
  cp "$sandbox_ssh_config" "$STATE_DIR/dashboard-forward.ssh-config"
  chmod 600 "$STATE_DIR/dashboard-forward.ssh-config"
  printf '%s\n' "$sandbox_ssh_host" > "$STATE_DIR/dashboard-forward.ssh-host"
  printf '%s\n' "$dashboard_forward_pid" > "$STATE_DIR/dashboard-forward.pid"
  rm -f "$dashboard_forward_log" "$sandbox_ssh_config"
  if probe_dashboard_forward "$bind_address" "$forward_port"; then
    dashboard_forward_method="ssh-local-forward"
    return 0
  fi
  echo "SSH dashboard forward started but did not return HTTP from $bind_address:$forward_port" >&2
  sudo_cmd kill "$dashboard_forward_pid" >/dev/null 2>&1 || kill "$dashboard_forward_pid" >/dev/null 2>&1 || true
  return 1
}

start_dashboard_forward() {
  bind_port="$1"
  sandbox_name="$2"
  target_port="${3:-${bind_port##*:}}"
  forward_port="${bind_port##*:}"
  stop_dashboard_forward "$forward_port"
  if [ -n "${OPENSHELL_CLI_MODE:-}" ]; then
    log_detail "trying OpenShell SSH local dashboard forward before Docker proxy fallback"
    if start_openshell_dashboard_forward "$bind_port" "$sandbox_name" "$target_port"; then
      dashboard_forward_method="ssh-local-forward"
      return 0
    fi
    log_detail "OpenShell SSH local dashboard forward did not become healthy; falling back to Docker dashboard proxy"
  else
    log_detail "OpenShell CLI is not available for SSH local forwarding; trying Docker dashboard proxy fallback"
  fi
  stop_dashboard_forward "$forward_port"
  if start_docker_dashboard_proxy "$bind_port" "$sandbox_name" "$target_port"; then
    dashboard_forward_method="docker-proxy"
    return 0
  fi
  return 1
}

start_openclaw_gateway_in_sandbox() {
  sandbox_name="$1"
  gateway_port="${2:-18789}"
  openclaw_start_log="$(mktemp)"
  container_id="$(sudo_cmd docker ps --format '{{.ID}}\t{{.Names}}' | awk -v prefix="openshell-${sandbox_name}-" '$2 ~ "^" prefix { print $1; exit }' || true)"
  if [ -z "$container_id" ]; then
    echo "could not find OpenShell sandbox container for '$sandbox_name'" >&2
    rm -f "$openclaw_start_log"
    return 1
  fi
  log_detail "OpenShell sandbox container for '$sandbox_name' is $container_id"

  # Start the gateway as a detached Docker exec process, not as a descendant of
  # a short-lived OpenShell SSH session. OpenShell may clean up SSH session
  # descendants when the command returns, which leaves validation with a stale
  # host-side port forward and no gateway process inside the sandbox.
  # Run as sandbox with HOME=/sandbox so OpenClaw loads the generated
  # /sandbox/.openclaw configuration instead of looking under /root.
  existing_http_code="$(sudo_cmd docker exec "$container_id" sh -c 'curl -sS -o /dev/null -w "%{http_code}" "http://127.0.0.1:'"$gateway_port"'/" 2>/dev/null || true' 2>/dev/null || true)"
  case "$existing_http_code" in
    2*|3*|4*)
      existing_api_probe="$(openclaw_api_route_probe "$container_id" "$gateway_port")"
      existing_api_summary="$(openclaw_api_route_summary "$existing_api_probe")"
      if openclaw_api_route_status_ok "$existing_api_probe"; then
        log_detail "OpenClaw gateway already answers HTTP and JSON /v1/models inside the sandbox on port $gateway_port (root status $existing_http_code, API $existing_api_summary)"
        rm -f "$openclaw_start_log"
        return 0
      fi
      log_detail "OpenClaw gateway root answers inside the sandbox (status $existing_http_code), but /v1/models is not ready ($existing_api_summary); restarting gateway"
      ;;
  esac

  log_detail "stopping stale OpenClaw gateway processes inside the sandbox"
  if ! sudo_cmd docker exec -e DANTE_OPENCLAW_GATEWAY_PORT="$gateway_port" "$container_id" sh -c '
set +e
gateway_port="${DANTE_OPENCLAW_GATEWAY_PORT:-18789}"
if command -v ss >/dev/null 2>&1; then
  ss -ltnp "sport = :${gateway_port}" 2>/dev/null | sed -n "s/.*pid=\([0-9][0-9]*\).*/\1/p" | sort -u | while read -r listener_pid; do
    case "$listener_pid" in
      ""|*[!0-9]*) ;;
      *) kill "$listener_pid" >/dev/null 2>&1 || true ;;
    esac
  done
fi
if [ -s /tmp/gateway.pid ]; then
  gateway_pid="$(cat /tmp/gateway.pid 2>/dev/null || true)"
  case "$gateway_pid" in
    ""|*[!0-9]*) ;;
    *)
      gateway_cmd="$(ps -p "$gateway_pid" -o args= 2>/dev/null || true)"
      if printf "%s\n" "$gateway_cmd" | grep -Eq "openclaw.*gateway.*run"; then
        kill "$gateway_pid" >/dev/null 2>&1 || true
      fi
      ;;
  esac
fi
ps -ef | grep -E "[o]penclaw-gateway|[o]penclaw([[:space:]].*)?[[:space:]]gateway[[:space:]]run([[:space:]]|$)" | while read -r _ pid _; do
  case "$pid" in
    ""|*[!0-9]*) ;;
    *) kill "$pid" >/dev/null 2>&1 || true ;;
  esac
done || true
sleep 2
rm -f /tmp/gateway.log /tmp/gateway.pid
exit 0
' >"$openclaw_start_log" 2>&1; then
    cat "$openclaw_start_log" >&2 || true
    rm -f "$openclaw_start_log"
    return 1
  fi

  log_detail "launching OpenClaw gateway inside the sandbox on port $gateway_port"
  set +e
  sudo_cmd docker exec -d -u sandbox -e HOME=/sandbox -w /sandbox "$container_id" sh -c '
set -eu
export PATH="/usr/local/bin:/usr/bin:/bin:$PATH"
if ! command -v openclaw >/dev/null 2>&1; then
  echo "openclaw CLI not found in sandbox PATH: $PATH" > /tmp/gateway.log
  exit 127
fi
echo "$$" >/tmp/gateway.pid
exec openclaw gateway run >/tmp/gateway.log 2>&1
' >>"$openclaw_start_log" 2>&1
  start_status="$?"
  set -e
  if [ "$start_status" -ne 0 ]; then
    echo "failed to refresh OpenClaw gateway inside sandbox (docker exec exit $start_status)" >&2
    cat "$openclaw_start_log" >&2 || true
    rm -f "$openclaw_start_log"
    return 1
  fi

  sleep 1
  gateway_url="http://127.0.0.1:$gateway_port/"
log_detail "waiting for sandbox-local OpenClaw gateway HTTP at $gateway_url"
for gateway_attempt in $(seq 1 24); do
  http_code="$(sudo_cmd docker exec "$container_id" sh -c 'curl -sS -o /dev/null -w "%{http_code}" "'"$gateway_url"'" 2>/dev/null || true' 2>/dev/null || true)"
  case "$http_code" in
    2*|3*|4*)
      api_probe="$(openclaw_api_route_probe "$container_id" "$gateway_port")"
      api_summary="$(openclaw_api_route_summary "$api_probe")"
      if openclaw_api_route_status_ok "$api_probe"; then
        log_detail "sandbox-local OpenClaw gateway answered HTTP and JSON /v1/models (root status $http_code, API $api_summary)"
        rm -f "$openclaw_start_log"
        return 0
      fi
      if [ "$gateway_attempt" = "1" ] || [ $((gateway_attempt % 6)) -eq 0 ]; then
        log_detail "sandbox-local gateway root answered, but /v1/models is still waiting (attempt $gateway_attempt/24, API $api_summary)"
      fi
      ;;
  esac
  if [ "$gateway_attempt" = "1" ] || [ $((gateway_attempt % 6)) -eq 0 ]; then
    log_detail "sandbox-local gateway still waiting (attempt $gateway_attempt/24, last status ${http_code:-none})"
  fi
  if ! sudo_cmd docker exec "$container_id" sh -c 'gateway_pid="$(cat /tmp/gateway.pid 2>/dev/null || true)"; case "$gateway_pid" in ""|*[!0-9]*) exit 1 ;; esac; kill -0 "$gateway_pid"' >/dev/null 2>&1; then
    echo "OpenClaw gateway exited before it answered HTTP" >&2
    sudo_cmd docker exec "$container_id" sh -c 'tail -n 80 /tmp/gateway.log 2>/dev/null || true' >&2 || true
    rm -f "$openclaw_start_log"
    return 1
  fi
  sleep 5
done
echo "OpenClaw gateway did not answer HTTP after restart" >&2
sudo_cmd docker exec "$container_id" sh -c 'tail -n 80 /tmp/gateway.log 2>/dev/null || true' >&2 || true
rm -f "$openclaw_start_log"
return 1
}

wait_for_hermes_api_health() {
  forward_port="${1:-8642}"
  for health_attempt in $(seq 1 "$VALIDATION_TIMEOUT_SECONDS"); do
    health_url="http://127.0.0.1:$forward_port/v1/health"
    health_code="$(http_endpoint_status "$health_url")"
    case "$health_code" in
      2*)
        log_detail "NemoHermes API health answered through the VM-local OpenShell forward on port $forward_port (status $health_code)"
        return 0
        ;;
    esac
    if [ "$health_attempt" = "1" ] || [ $((health_attempt % 30)) -eq 0 ]; then
      log_detail "NemoHermes API health still waiting on VM-local OpenShell forward port $forward_port (attempt $health_attempt/$VALIDATION_TIMEOUT_SECONDS, status ${health_code:-none})"
    fi
    sleep 1
  done
  return 1
}

wait_for_hermes_dashboard() {
  dashboard_port="${1:-9119}"
  dashboard_url="http://127.0.0.1:$dashboard_port/"
  dashboard_timeout="${HERMES_DASHBOARD_TIMEOUT_SECONDS:-15}"
  for dashboard_attempt in $(seq 1 "$dashboard_timeout"); do
    dashboard_code="$(http_endpoint_status "$dashboard_url")"
    case "$dashboard_code" in
      2*|3*|4*)
        log_detail "NemoHermes dashboard answered through the VM-local OpenShell forward on port $dashboard_port (status $dashboard_code)"
        return 0
        ;;
    esac
    if [ "$dashboard_attempt" = "1" ] || [ $((dashboard_attempt % 5)) -eq 0 ]; then
      log_detail "NemoHermes dashboard still waiting on VM-local OpenShell forward port $dashboard_port (attempt $dashboard_attempt/$dashboard_timeout, status ${dashboard_code:-none})"
    fi
    sleep 1
  done
  return 1
}

print_openclaw_gateway_log() {
  sandbox_name="$1"
  if [ -z "${OPENSHELL_CLI_MODE:-}" ]; then
    return 0
  fi
  sandbox_ssh_config="$(mktemp)"
  if ! openshell_cmd sandbox ssh-config "$sandbox_name" >"$sandbox_ssh_config" 2>/dev/null; then
    rm -f "$sandbox_ssh_config"
    return 0
  fi
  sandbox_ssh_host="$(awk '/^Host[[:space:]]+/ {print $2; exit}' "$sandbox_ssh_config")"
  if [ -z "$sandbox_ssh_host" ]; then
    rm -f "$sandbox_ssh_config"
    return 0
  fi
  echo "OpenClaw gateway log tail:" >&2
  sudo_cmd ssh -n -F "$sandbox_ssh_config" \
    -o StrictHostKeyChecking=no \
    -o UserKnownHostsFile=/dev/null \
    -o LogLevel=ERROR \
    "$sandbox_ssh_host" '
if [ -f /tmp/gateway.log ]; then
  tail -n 80 /tmp/gateway.log
else
  echo "no /tmp/gateway.log found"
fi
' >&2 || true
  rm -f "$sandbox_ssh_config"
}

collect_dashboard_forward_snapshot() {
  snapshot_path="$1"
  forward_port="${2:-${DASHBOARD_PORT:-18789}}"
  dashboard_probe_url="${3:-http://127.0.0.1:${forward_port}/}"
  mkdir -p "$(dirname "$snapshot_path")" || true
  {
    printf 'dashboard_forward_active=%s\n' "${dashboard_forward_active:-false}"
    printf 'dashboard_port=%s\n' "$forward_port"
    printf 'dashboard_target_port=%s\n' "${DASHBOARD_TARGET_PORT:-}"
    printf 'dashboard_probe_url=%s\n' "$dashboard_probe_url"
    printf '\n== dashboard forward pid ==\n'
    if [ -f "$STATE_DIR/dashboard-forward.pid" ]; then
      cat "$STATE_DIR/dashboard-forward.pid"
    else
      echo "no $STATE_DIR/dashboard-forward.pid file"
    fi
    printf '\n== dashboard forward ssh host ==\n'
    if [ -f "$STATE_DIR/dashboard-forward.ssh-host" ]; then
      cat "$STATE_DIR/dashboard-forward.ssh-host"
    else
      echo "no $STATE_DIR/dashboard-forward.ssh-host file"
    fi
    printf '\n== local listeners matching port %s ==\n' "$forward_port"
    if command -v ss >/dev/null 2>&1; then
      sudo_cmd ss -ltnp 2>/dev/null | grep -E "[:.]${forward_port}[[:space:]]" || true
    elif command -v netstat >/dev/null 2>&1; then
      sudo_cmd netstat -ltnp 2>/dev/null | grep -E "[:.]${forward_port}[[:space:]]" || true
    else
      echo "neither ss nor netstat is available"
    fi
    printf '\n== lsof listeners matching port %s ==\n' "$forward_port"
    if command -v lsof >/dev/null 2>&1; then
      sudo_cmd lsof -nP -iTCP:"$forward_port" -sTCP:LISTEN 2>/dev/null || true
    else
      echo "lsof is not available"
    fi
    printf '\n== ssh forward processes matching port %s ==\n' "$forward_port"
    ps -ef | grep -E "[s]sh .*:${forward_port}:127[.]0[.]0[.]1:" || true
    printf '\n== OpenShell forward list ==\n'
    if [ -n "${OPENSHELL_CLI_MODE:-}" ]; then
      openshell_cmd forward list "$SANDBOX_NAME" 2>&1 || openshell_cmd forward list 2>&1 || true
    else
      echo "openshell CLI was not resolved"
    fi
    printf '\n== VM-local dashboard curl probe ==\n'
    curl -sS -v --max-time 8 -o /dev/null "$dashboard_probe_url" 2>&1 || true
    printf '\n== sandbox-local gateway curl probe ==\n'
    container_id="$(sudo_cmd docker ps --format '{{.ID}}\t{{.Names}}' | awk -v prefix="openshell-${SANDBOX_NAME}-" '$2 ~ "^" prefix { print $1; exit }' || true)"
    if [ -n "$container_id" ]; then
      sudo_cmd docker exec "$container_id" sh -c 'curl -sS -v --max-time 8 -o /dev/null "http://127.0.0.1:'"${DASHBOARD_TARGET_PORT:-$forward_port}"'/"' 2>&1 || true
    else
      echo "no OpenShell sandbox container found for $SANDBOX_NAME"
    fi
  } > "$snapshot_path" 2>&1
}

print_dashboard_forward_diagnostics() {
  forward_port="${1:-${DASHBOARD_PORT:-18789}}"
  dashboard_probe_url="${2:-http://127.0.0.1:${forward_port}/}"
  snapshot_path="$(mktemp)"
  collect_dashboard_forward_snapshot "$snapshot_path" "$forward_port" "$dashboard_probe_url" || true
  echo "OpenClaw dashboard forward diagnostics:" >&2
  cat "$snapshot_path" >&2 || true
  rm -f "$snapshot_path"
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

write_openai_chat_probe() {
  artifact_path="$1"
  env_path="$2"
  label="$3"
  probe_url="$4"
  model="$5"
  stream_value="${6:-false}"
  authorization_value="${7:-}"
  agent_id_value="${8:-}"
  body_path="${9:-}"
  status_value="${10:-0}"
  mkdir -p "$(dirname "$artifact_path")" || true
  if ! command -v python3 >/dev/null 2>&1; then
    cat > "$artifact_path" <<EOF
{
  "label": "$label",
  "url": "$probe_url",
  "model": "$model",
  "status_code": ${status_value:-0},
  "error": "python3 is required for structured OpenAI chat probe diagnostics"
}
EOF
    {
      printf 'OPENAI_OBJECT_PRESENT=false\n'
      printf 'OPENAI_OBJECT=\n'
      printf 'STATUS_CODE=%s\n' "${status_value:-0}"
      printf 'ARTIFACT=%s\n' "$artifact_path"
    } > "$env_path"
    return 0
  fi
  PROBE_ARTIFACT_PATH="$artifact_path" \
  PROBE_ENV_PATH="$env_path" \
  PROBE_LABEL="$label" \
  PROBE_URL="$probe_url" \
  PROBE_MODEL="$model" \
  PROBE_STREAM="$stream_value" \
  PROBE_AUTHORIZATION="$authorization_value" \
  PROBE_AGENT_ID="$agent_id_value" \
  PROBE_BODY_PATH="$body_path" \
  PROBE_STATUS="$status_value" \
  python3 - <<'PY' || true
import json
import os
from pathlib import Path
import time
import urllib.error
import urllib.request

artifact_path = Path(os.environ["PROBE_ARTIFACT_PATH"])
env_path = Path(os.environ["PROBE_ENV_PATH"])
label = os.environ.get("PROBE_LABEL") or "probe"
url = os.environ.get("PROBE_URL") or ""
model = os.environ.get("PROBE_MODEL") or ""
streaming = (os.environ.get("PROBE_STREAM") or "false").lower() == "true"
authorization = os.environ.get("PROBE_AUTHORIZATION") or ""
agent_id = os.environ.get("PROBE_AGENT_ID") or ""
body_path = os.environ.get("PROBE_BODY_PATH") or ""
status = int(os.environ.get("PROBE_STATUS") or "0")

def sanitized_headers(headers):
    sensitive = {"authorization", "cookie", "set-cookie", "x-api-key", "x-openclaw-token"}
    out = {}
    for key, value in (headers or {}).items():
        out[str(key)] = "<redacted>" if str(key).lower() in sensitive else str(value)
    return out

def parse_stream_objects(body_text):
    events = []
    objects = []
    for line in str(body_text or "").replace("\r", "\n").split("\n"):
        text = line.strip()
        if not text.startswith("data:"):
            continue
        data = text[5:].strip()
        if not data or data == "[DONE]":
            continue
        event = {"raw_preview": data[:500]}
        try:
            payload = json.loads(data)
        except Exception as exc:
            event["parse_error"] = str(exc)
            events.append(event)
            continue
        event.pop("raw_preview", None)
        if isinstance(payload, dict):
            object_type = payload.get("object")
            if object_type and object_type not in objects:
                objects.append(object_type)
            event["object"] = object_type
            event["keys"] = sorted(payload.keys())
            choices = payload.get("choices") if isinstance(payload.get("choices"), list) else []
            event["choices_count"] = len(choices)
            if choices and isinstance(choices[0], dict):
                event["choice_keys"] = sorted(choices[0].keys())
                delta = choices[0].get("delta")
                if isinstance(delta, dict):
                    event["delta_keys"] = sorted(delta.keys())
        events.append(event)
        if len(events) >= 8:
            break
    return events, objects

headers = {"Content-Type": "application/json"}
if authorization:
    headers["Authorization"] = authorization
if agent_id:
    headers["x-openclaw-agent-id"] = agent_id

payload = {
    "model": model,
    "messages": [{"role": "user", "content": "Reply with one short word."}],
    "max_tokens": 8,
    "temperature": 0,
    "stream": streaming,
}
result = {
    "label": label,
    "url": url,
    "model": model,
    "streaming": streaming,
    "request": {"headers": sanitized_headers(headers), "body": payload},
}
started = int(time.time() * 1000)
raw_body = b""
if body_path and Path(body_path).exists():
    raw_body = Path(body_path).read_bytes()[:65537]
    result["status_code"] = status
    result["source"] = "captured-body"
elif url.startswith("http://") or url.startswith("https://"):
    try:
        request = urllib.request.Request(url, data=json.dumps(payload).encode("utf-8"), headers=headers, method="POST")
        with urllib.request.urlopen(request, timeout=90) as response:
            raw_body = response.read(65537)
            result["status_code"] = response.status
            result["response_headers"] = sanitized_headers(dict(response.getheaders()))
    except urllib.error.HTTPError as exc:
        raw_body = exc.read(65537)
        result["status_code"] = exc.code
        result["response_headers"] = sanitized_headers(dict(exc.headers.items()))
        result["error"] = "HTTP %s from chat completions probe" % exc.code
    except Exception as exc:
        result["status_code"] = status
        result["error"] = str(exc)
else:
    result["status_code"] = status
    result["error"] = "probe URL is not directly reachable from host Python"

body_text = raw_body.decode("utf-8", errors="replace")
result["duration_ms"] = max(0, int(time.time() * 1000) - started)
result["body_truncated"] = len(raw_body) > 65536
result["body_preview"] = body_text[:65536]
object_type = None
if streaming:
    stream_events, stream_objects = parse_stream_objects(body_text)
    result["stream_events"] = stream_events
    result["stream_object_values"] = stream_objects
    object_type = stream_objects[0] if stream_objects else None
else:
    try:
        parsed = json.loads(body_text)
        result["response_json"] = parsed
        if isinstance(parsed, dict):
            object_type = parsed.get("object")
    except Exception as exc:
        if body_text:
            result["json_parse_error"] = str(exc)
result["object"] = object_type
result["openai_object_present"] = bool(object_type)

artifact_path.parent.mkdir(parents=True, exist_ok=True)
artifact_path.write_text(json.dumps(result, indent=2, sort_keys=True) + "\n", encoding="utf-8")
env_path.write_text(
    "OPENAI_OBJECT_PRESENT=%s\nOPENAI_OBJECT=%s\nSTATUS_CODE=%s\nARTIFACT=%s\n" % (
        "true" if object_type else "false",
        object_type or "",
        result.get("status_code") or 0,
        artifact_path,
    ),
    encoding="utf-8",
)
PY
}

resolve_direct_backend_base_url() {
  direct_host="${INFERENCE_PROXY_TARGET_HOST:-}"
  direct_port="${INFERENCE_PROXY_TARGET_PORT:-}"
  direct_path="/v1"
  case "${INFERENCE_PROXY_ENDPOINT_URL:-}" in
    */v1) direct_path="/v1" ;;
    */api/v1) direct_path="/api/v1" ;;
  esac
  case "$direct_port" in
    ""|0|*[!0-9]*) direct_port="" ;;
  esac
  if [ -n "$direct_host" ] && [ -n "$direct_port" ]; then
    printf 'http://%s:%s%s\n' "$direct_host" "$direct_port" "$direct_path"
    return 0
  fi
  for state_file in "$STATE_DIR/nim/nim-host" "$STATE_DIR/vllm/vllm-host" "$STATE_DIR/ollama/ollama-host"; do
    [ -f "$state_file" ] || continue
    host_port="$(sed -n '1p' "$state_file" 2>/dev/null | tr -d '\r' || true)"
    case "$host_port" in
      *:*)
        port="${host_port##*:}"
        case "$port" in
          ""|0|*[!0-9]*) ;;
          *) printf 'http://127.0.0.1:%s/v1\n' "$port"; return 0 ;;
        esac
        ;;
    esac
  done
  return 1
}

discover_openai_model() {
  base_url="$1"
  curl -fsS "${base_url%/}/models" 2>/dev/null | python3 -c 'import json,sys; data=json.load(sys.stdin).get("data") or []; first=data[0] if data else {}; print(first.get("id","") if isinstance(first,dict) else "")' 2>/dev/null || true
}

resolve_direct_backend_model() {
  provider="$(printf '%s' "${INFERENCE_PROXY_PROVIDER:-}" | tr '[:upper:]' '[:lower:]')"
  base_url="$1"
  model="$(discover_openai_model "$base_url")"
  if [ -n "$model" ]; then
    printf '%s\n' "$model"
    return 0
  fi
  case "$provider" in
    nim)
      [ -f "$STATE_DIR/nim/model-name" ] && sed -n '1p' "$STATE_DIR/nim/model-name" && return 0
      ;;
    vllm)
      [ -f "$STATE_DIR/vllm/models-response.json" ] && python3 -c 'import json,sys; data=json.load(open(sys.argv[1])).get("data") or []; first=data[0] if data else {}; print(first.get("id","") if isinstance(first,dict) else "")' "$STATE_DIR/vllm/models-response.json" 2>/dev/null && return 0
      ;;
    ollama)
      [ -f "$STATE_DIR/ollama/preload-models" ] && sed -n '1p' "$STATE_DIR/ollama/preload-models" && return 0
      ;;
  esac
  printf '%s\n' "openclaw/default"
}

write_validate_metrics() {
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
  "task": "validate-nemoclaw",
  "agent": "${VALIDATION_AGENT:-openclaw}",
  "status": "$metrics_status",
  "duration_ms": $duration_ms,
  "sandbox": {
    "name": "$SANDBOX_NAME",
    "id": "${sandbox_id:-}",
    "dashboard_port": ${DASHBOARD_PORT:-0},
    "dashboard_target_port": ${DASHBOARD_TARGET_PORT:-0}
  },
  "dashboard": {
    "url": "${dashboard_url:-}",
    "forward_active": ${dashboard_forward_active:-false},
    "public_forward": ${PUBLIC_DASHBOARD_FORWARD:-false},
    "keep_forward": ${KEEP_DASHBOARD_FORWARD:-false},
    "forward_method": "${dashboard_forward_method:-}",
    "probe_mode": "${control_probe_mode:-}"
  },
  "openclaw_token_extracted": ${token_extracted:-false},
  "credentials_checked": ${credentials_checked:-false},
  "api_probes": {
    "models": {
      "url": "${models_url:-}",
      "status": ${models_probe_status:-0},
      "latency_ms": ${models_probe_latency_ms:-0}
    },
    "chat_completion": {
      "url": "${completion_url:-}",
      "status": ${chat_probe_status:-0},
      "latency_ms": ${chat_probe_latency_ms:-0},
      "openai_object_present": ${chat_openai_object_present:-false},
      "object": "${chat_openai_object:-}",
      "artifact": "${chat_probe_artifact:-}"
    },
    "direct_backend_chat_completion": {
      "url": "${direct_backend_url:-}",
      "provider": "${direct_backend_provider:-}",
      "model": "${direct_backend_model:-}",
      "status": ${direct_backend_probe_status:-0},
      "latency_ms": ${direct_backend_probe_latency_ms:-0},
      "openai_object_present": ${direct_backend_openai_object_present:-false},
      "object": "${direct_backend_openai_object:-}",
      "artifact": "${direct_backend_probe_artifact:-}"
    },
    "base_path": "${openclaw_api_base_path:-}"
  },
  "failure": {
    "phase": "$failure_phase",
    "exit_code": $exit_code,
    "artifacts_dir": "$VALIDATION_ARTIFACTS_DIR"
  }
}
EOF
  chmod 644 "$METRICS_PATH" 2>/dev/null || true
}

collect_validation_artifacts() {
  mkdir -p "$VALIDATION_ARTIFACTS_DIR" || true
  date -Is > "$VALIDATION_ARTIFACTS_DIR/captured-at.txt" 2>/dev/null || true
  printf '%s\n' "$CURRENT_PHASE" > "$VALIDATION_ARTIFACTS_DIR/failure-phase.txt" 2>/dev/null || true
  sudo_cmd docker ps -a --no-trunc > "$VALIDATION_ARTIFACTS_DIR/docker-ps-a.txt" 2>&1 || true
  if [ -n "${OPENSHELL_CLI_MODE:-}" ]; then
    openshell_cmd sandbox list > "$VALIDATION_ARTIFACTS_DIR/openshell-sandbox-list.txt" 2>&1 || true
    openshell_cmd sandbox get "$SANDBOX_NAME" > "$VALIDATION_ARTIFACTS_DIR/openshell-sandbox-get.txt" 2>&1 || true
  else
    echo "openshell CLI was not resolved" > "$VALIDATION_ARTIFACTS_DIR/openshell-sandbox-list.txt" 2>&1 || true
    echo "openshell CLI was not resolved" > "$VALIDATION_ARTIFACTS_DIR/openshell-sandbox-get.txt" 2>&1 || true
  fi
  sudo_cmd sh -c 'if [ -f /root/.local/state/nemoclaw/openshell-docker-gateway/openshell-gateway.log ]; then tail -n 500 /root/.local/state/nemoclaw/openshell-docker-gateway/openshell-gateway.log; else echo "gateway log not found"; fi' > "$VALIDATION_ARTIFACTS_DIR/openshell-gateway.tail.log" 2>&1 || true
  collect_dashboard_forward_snapshot "$VALIDATION_ARTIFACTS_DIR/dashboard-forward-snapshot.txt" "${DASHBOARD_PORT:-18789}" "${dashboard_local_url:-http://127.0.0.1:${DASHBOARD_PORT:-18789}/}" || true
  [ -f "$STATE_DIR/dashboard-forward.pid" ] && cp "$STATE_DIR/dashboard-forward.pid" "$VALIDATION_ARTIFACTS_DIR/dashboard-forward.pid" 2>/dev/null || true
  [ -f "$STATE_DIR/dashboard-forward.ssh-host" ] && cp "$STATE_DIR/dashboard-forward.ssh-host" "$VALIDATION_ARTIFACTS_DIR/dashboard-forward.ssh-host" 2>/dev/null || true
  [ -f "$STATE_DIR/dashboard-forward.ssh-config" ] && cp "$STATE_DIR/dashboard-forward.ssh-config" "$VALIDATION_ARTIFACTS_DIR/dashboard-forward.ssh-config" 2>/dev/null || true
  [ -f "$STATE_DIR/nemoclaw-status.txt" ] && cp "$STATE_DIR/nemoclaw-status.txt" "$VALIDATION_ARTIFACTS_DIR/nemoclaw-status.txt" 2>/dev/null || true
  [ -f "$STATE_DIR/openclaw-models.json" ] && cp "$STATE_DIR/openclaw-models.json" "$VALIDATION_ARTIFACTS_DIR/openclaw-models.json" 2>/dev/null || true
  [ -f "$STATE_DIR/openclaw-chat-completion.json" ] && cp "$STATE_DIR/openclaw-chat-completion.json" "$VALIDATION_ARTIFACTS_DIR/openclaw-chat-completion.json" 2>/dev/null || true
  [ -f "$STATE_DIR/openclaw-chat-completion-probe.json" ] && cp "$STATE_DIR/openclaw-chat-completion-probe.json" "$VALIDATION_ARTIFACTS_DIR/openclaw-chat-completion-probe.json" 2>/dev/null || true
  [ -f "$STATE_DIR/direct-backend-chat-completion-probe.json" ] && cp "$STATE_DIR/direct-backend-chat-completion-probe.json" "$VALIDATION_ARTIFACTS_DIR/direct-backend-chat-completion-probe.json" 2>/dev/null || true
  find "$VALIDATION_ARTIFACTS_DIR" -maxdepth 1 -type f | sort > "$VALIDATION_ARTIFACTS_DIR/files.txt" 2>/dev/null || true
  printf '\n==> Validate NemoClaw failure diagnostics\n'
  printf '%s\n' " - artifacts directory: $VALIDATION_ARTIFACTS_DIR"
  if [ -s "$VALIDATION_ARTIFACTS_DIR/openshell-gateway.tail.log" ]; then
    printf '%s\n' " - OpenShell gateway log tail:"
    tail -n 80 "$VALIDATION_ARTIFACTS_DIR/openshell-gateway.tail.log" | sed 's/^/   | /'
  fi
  if [ -s "$VALIDATION_ARTIFACTS_DIR/dashboard-forward-snapshot.txt" ]; then
    printf '%s\n' " - dashboard forward snapshot:"
    sed -n '1,160p' "$VALIDATION_ARTIFACTS_DIR/dashboard-forward-snapshot.txt" | sed 's/^/   | /'
  fi
}

on_error() {
  exit_code="$?"
  cleanup_failed_validation "$exit_code"
  exit "$exit_code"
}

cleanup_failed_validation() {
  exit_code="${1:-1}"
  set +e
  collect_validation_artifacts || true
  # Failed validations should not leave a local or public SSH forward behind.
  # Successful public-dashboard runs intentionally keep their forward alive
  # later in the script; this trap only runs on the error path.
  if [ "${VALIDATION_AGENT:-openclaw}" != "hermes" ] && [ "${dashboard_forward_active:-false}" = "true" ]; then
    stop_dashboard_forward "${DASHBOARD_PORT:-18789}" || true
    dashboard_forward_active=false
  fi
  write_validate_metrics "failed" "$CURRENT_PHASE" "$exit_code" || true
}

fail_validation() {
  message="$1"
  exit_code="${2:-1}"
  printf '%s\n' "$message" >&2
  cleanup_failed_validation "$exit_code"
  exit "$exit_code"
}

trap on_error ERR

STATE_DIR="$(expand_path "$STATE_DIR" "$HOME/.dante/nemoclaw")"
METRICS_PATH="$STATE_DIR/validate-nemoclaw-metrics.json"
VALIDATION_ARTIFACTS_DIR="$STATE_DIR/validation-artifacts"
START_MS="$(now_ms)"
CURRENT_PHASE="init"
mkdir -p "$STATE_DIR"
dashboard_forward_active=false
dashboard_forward_method=""
control_probe_mode=""
OPENSHELL_CLI_MODE=""
OPENSHELL_CLI_BIN=""
token_extracted=false
credentials_checked=false
models_probe_status=0
models_probe_latency_ms=0
chat_probe_status=0
chat_probe_latency_ms=0
models_url=""
completion_url=""
openclaw_api_base_path=""
chat_openai_object_present=false
chat_openai_object=""
chat_probe_artifact=""
direct_backend_url=""
direct_backend_provider=""
direct_backend_model=""
direct_backend_probe_status=0
direct_backend_probe_latency_ms=0
direct_backend_openai_object_present=false
direct_backend_openai_object=""
direct_backend_probe_artifact=""
validation_agent=""
hermes_api_forward_port=""

if [ -f "$STATE_DIR/deploy.env" ]; then
  # deploy.env is written by deploy-nemoclaw and contains simple KEY=value lines.
  # shellcheck disable=SC1090
  . "$STATE_DIR/deploy.env"
fi

if [ "$DASHBOARD_PORT_CONFIG" -gt 0 ]; then
  DASHBOARD_PORT="$DASHBOARD_PORT_CONFIG"
fi
DASHBOARD_PORT="${DASHBOARD_PORT:-18789}"
DASHBOARD_TARGET_PORT="${DASHBOARD_TARGET_PORT:-$DASHBOARD_PORT}"
# deploy.env may contain values from older runs or from deploy-nemoclaw's raw
# installer setup. Keep validate-nemoclaw's YAML booleans authoritative so a
# stale public-dashboard flag cannot reopen 0.0.0.0 when the static Visualizer
# proxy path is configured.
PUBLIC_DASHBOARD_FORWARD="$PUBLIC_DASHBOARD_FORWARD_CONFIG"
KEEP_DASHBOARD_FORWARD="$KEEP_DASHBOARD_FORWARD_CONFIG"
validation_agent="$(printf '%s' "${VALIDATION_AGENT_CONFIG:-auto}" | tr '[:upper:]' '[:lower:]')"
if [ -z "$validation_agent" ] || [ "$validation_agent" = "auto" ]; then
  validation_agent="$(printf '%s' "${NEMOCLAW_AGENT:-openclaw}" | tr '[:upper:]' '[:lower:]')"
fi
case "$validation_agent" in
  hermes|nemohermes) VALIDATION_AGENT="hermes" ;;
  ""|auto|openclaw) VALIDATION_AGENT="openclaw" ;;
  *)
    log_detail "warning: unsupported validation agent '$validation_agent'; defaulting to openclaw"
    VALIDATION_AGENT="openclaw"
    ;;
esac
if [ "$VALIDATION_AGENT" = "hermes" ]; then
  case "${HERMES_API_PORT_CONFIG:-}" in
    ""|0|*[!0-9]*)
      case "${HERMES_API_FORWARD_PORT:-}" in
        ""|0|*[!0-9]*) hermes_api_forward_port=8642 ;;
        *) hermes_api_forward_port="$HERMES_API_FORWARD_PORT" ;;
      esac
      ;;
    *) hermes_api_forward_port="$HERMES_API_PORT_CONFIG" ;;
  esac
  case "${HERMES_DASHBOARD_PORT_CONFIG:-}" in
    ""|0|*[!0-9]*) hermes_dashboard_port=9119 ;;
    *) hermes_dashboard_port="$HERMES_DASHBOARD_PORT_CONFIG" ;;
  esac
  DASHBOARD_PORT="$hermes_dashboard_port"
  DASHBOARD_TARGET_PORT="$hermes_dashboard_port"
fi
CHAT_UI_URL="${CHAT_UI_URL:-http://127.0.0.1:$DASHBOARD_TARGET_PORT}"
log_step "Preparing NemoClaw validation"
log_detail "state directory: $STATE_DIR"
log_detail "sandbox: $SANDBOX_NAME"
log_detail "agent/runtime: $VALIDATION_AGENT"
log_detail "access host: $ACCESS_HOST"
log_detail "dashboard port: $DASHBOARD_PORT"
log_detail "dashboard target port inside sandbox: $DASHBOARD_TARGET_PORT"
if [ "$VALIDATION_AGENT" = "hermes" ]; then
  log_detail "NemoHermes API VM-local OpenShell forward port: $hermes_api_forward_port"
fi
log_detail "public dashboard forward requested: $PUBLIC_DASHBOARD_FORWARD"
log_detail "keep VM-local dashboard forward requested: $KEEP_DASHBOARD_FORWARD"
log_detail "validation timeout: ${VALIDATION_TIMEOUT_SECONDS}s"

log_step "Validating OpenShell sandbox readiness"
CURRENT_PHASE="sandbox_readiness"
require_cmd curl
if resolve_openshell_cli; then
  log_detail "OpenShell CLI resolved via $OPENSHELL_CLI_MODE path: $OPENSHELL_CLI_BIN"
else
  log_detail "warning: openshell CLI was not found in root/system/user install paths; trying Docker-based sandbox validation"
fi
if [ -n "${OPENSHELL_CLI_MODE:-}" ]; then
  log_detail "selecting OpenShell gateway for sandbox '$SANDBOX_NAME'"
  openshell_cmd gateway select "$SANDBOX_NAME" >/dev/null 2>&1 || openshell_cmd gateway select nemoclaw >/dev/null 2>&1 || true
  log_detail "listing OpenShell sandboxes"
  if ! openshell_cmd sandbox list; then
    log_detail "warning: failed to list OpenShell sandboxes; trying Docker-based sandbox discovery"
  fi
else
  log_detail "skipping OpenShell sandbox list because the CLI is unavailable"
fi

if [ -n "${OPENSHELL_CLI_MODE:-}" ]; then
  openshell_has_sandbox=false
  if openshell_cmd sandbox list 2>/dev/null | grep -q "$SANDBOX_NAME"; then
    openshell_has_sandbox=true
  fi
else
  openshell_has_sandbox=false
fi
docker_container_id="$(sandbox_container_id "$SANDBOX_NAME")"
if [ "$openshell_has_sandbox" != "true" ] && [ -z "$docker_container_id" ]; then
  fail_validation "sandbox '$SANDBOX_NAME' was not found through OpenShell or Docker after deploy"
fi

ready=0
log_detail "waiting for sandbox '$SANDBOX_NAME' to report Ready"
for readiness_attempt in $(seq 1 "$VALIDATION_TIMEOUT_SECONDS"); do
  if [ -n "${OPENSHELL_CLI_MODE:-}" ]; then
    sandbox_status="$(openshell_cmd sandbox get "$SANDBOX_NAME" 2>/dev/null || true)"
    sandbox_id="$(printf '%s\n' "$sandbox_status" | sed -n 's/.*ID:[[:space:]]*//p' | head -n1 || true)"
    if printf '%s\n' "$sandbox_status" | grep -Eq 'Phase:[[:space:]]*Ready|[[:space:]]Ready$'; then
      ready=1
      break
    fi
  fi
  docker_container_id="$(sandbox_container_id "$SANDBOX_NAME")"
  if [ -n "$docker_container_id" ] && docker_sandbox_running "$SANDBOX_NAME"; then
    sandbox_id="$docker_container_id"
    ready=1
    break
  fi
  if [ "$readiness_attempt" = "1" ] || [ $((readiness_attempt % 30)) -eq 0 ]; then
    log_detail "sandbox readiness still waiting (attempt $readiness_attempt/$VALIDATION_TIMEOUT_SECONDS)"
  fi
  sleep 1
done

if [ "$ready" != "1" ]; then
  fail_validation "sandbox '$SANDBOX_NAME' did not reach Ready state during Dante validation"
fi
log_detail "sandbox '$SANDBOX_NAME' is Ready"

if [ "$VALIDATION_AGENT" = "hermes" ]; then
  CURRENT_PHASE="hermes_api_health"
  log_detail "Hermes validation selected; validating NemoHermes API health through VM-local OpenShell forward port $hermes_api_forward_port"
  if wait_for_hermes_api_health "$hermes_api_forward_port"; then
    printf '%s\n' " - NemoHermes API health check succeeded"
  else
    fail_validation "NemoHermes API health did not answer on VM-local OpenShell forward port $hermes_api_forward_port"
  fi
  CURRENT_PHASE="hermes_dashboard_health"
  log_detail "Hermes validation selected; validating NemoHermes dashboard through VM-local OpenShell forward port $DASHBOARD_PORT"
  if wait_for_hermes_dashboard "$DASHBOARD_PORT"; then
    printf '%s\n' " - NemoHermes dashboard check succeeded"
  else
    printf '%s\n' " - warning: NemoHermes dashboard did not answer on VM-local OpenShell forward port $DASHBOARD_PORT; continuing because API health succeeded"
  fi
else
  log_detail "refreshing OpenClaw gateway inside sandbox '$SANDBOX_NAME'"
  if start_openclaw_gateway_in_sandbox "$SANDBOX_NAME" "$DASHBOARD_TARGET_PORT"; then
    printf '%s\n' " - refreshed OpenClaw gateway inside sandbox"
  else
    printf '%s\n' " - warning: could not refresh OpenClaw gateway inside sandbox; continuing to endpoint smoke tests"
  fi
fi

dashboard_local_url="http://127.0.0.1:$DASHBOARD_PORT/"
control_base_url="http://127.0.0.1:$DASHBOARD_PORT"

if [ "$VALIDATION_AGENT" = "hermes" ]; then
  dashboard_forward_active=true
  dashboard_forward_method="native-openshell-forward"
  control_probe_mode="host-forward"
else
  log_detail "creating VM-local dashboard forward on 127.0.0.1:$DASHBOARD_PORT"
  if start_dashboard_forward 127.0.0.1:$DASHBOARD_PORT "$SANDBOX_NAME" "$DASHBOARD_TARGET_PORT"; then
    dashboard_forward_active=true
    control_probe_mode="host-forward"
  else
    printf '%s\n' " - warning: could not create a healthy VM-local OpenClaw dashboard forward; validation will fall back to sandbox-local probes"
    print_dashboard_forward_diagnostics "$DASHBOARD_PORT" "http://127.0.0.1:$DASHBOARD_PORT/"
    dashboard_forward_active=false
    control_probe_mode="sandbox-local"
  fi
fi

log_step "Running Dante post-install smoke tests"
if [ "$VALIDATION_AGENT" = "hermes" ]; then
  CURRENT_PHASE="hermes_smoke_tests"
  control_label="NemoHermes API"
else
  CURRENT_PHASE="openclaw_smoke_tests"
  control_label="OpenClaw dashboard"
fi
log_detail "resolving NemoClaw CLI"
if ! resolve_nemoclaw_cli; then
  fail_validation "required command not found: nemoclaw"
fi
printf '%s\n' " - using NemoClaw CLI via $NEMOCLAW_CLI_MODE path: $NEMOCLAW_CLI_BIN"

control_port_ready=0
control_port_http_code=""
if [ "$VALIDATION_AGENT" = "hermes" ]; then
  control_port_ready=1
  control_port_http_code="200"
  control_probe_mode="vm-local-api-health"
  log_detail "Hermes validation selected; using NemoHermes API health as the post-install smoke gate"
elif [ "$dashboard_forward_active" = "true" ]; then
  log_detail "probing $control_label root through host forward at $dashboard_local_url"
  for control_attempt in $(seq 1 "$VALIDATION_TIMEOUT_SECONDS"); do
    if http_endpoint_responds "$dashboard_local_url"; then
      control_port_http_code="$(http_endpoint_status "$dashboard_local_url")"
      control_port_ready=1
      control_probe_mode="host-forward"
      break
    fi
    if [ "$control_attempt" = "1" ] || [ $((control_attempt % 30)) -eq 0 ]; then
      control_port_http_code="$(http_endpoint_status "$dashboard_local_url")"
      log_detail "$control_label root through host forward still waiting (attempt $control_attempt/$VALIDATION_TIMEOUT_SECONDS, last status ${control_port_http_code:-none})"
    fi
    sleep 1
  done
fi

if [ "$control_port_ready" != "1" ]; then
  if [ "$dashboard_forward_active" = "true" ]; then
    if [ "$VALIDATION_AGENT" = "hermes" ]; then
      printf '%s\n' " - warning: NemoHermes dashboard did not answer through the VM-local OpenShell forward"
    else
      printf '%s\n' " - warning: host dashboard forward did not answer HTTP; trying sandbox-local gateway probe"
    fi
    print_dashboard_forward_diagnostics "$DASHBOARD_PORT" "$dashboard_local_url"
  fi
  if [ "$VALIDATION_AGENT" != "hermes" ]; then
    log_detail "probing $control_label root from inside sandbox on port $DASHBOARD_TARGET_PORT"
    for control_attempt in $(seq 1 "$VALIDATION_TIMEOUT_SECONDS"); do
      control_port_http_code="$(sandbox_http_code "/" "$DASHBOARD_TARGET_PORT")"
      case "$control_port_http_code" in
        2*|3*|4*)
          control_port_ready=1
          control_probe_mode="sandbox-local"
          break
          ;;
      esac
      if [ "$control_attempt" = "1" ] || [ $((control_attempt % 30)) -eq 0 ]; then
        log_detail "$control_label sandbox-local root still waiting (attempt $control_attempt/$VALIDATION_TIMEOUT_SECONDS, last status ${control_port_http_code:-none})"
      fi
      sleep 1
    done
  fi
fi

if [ "$control_port_ready" != "1" ]; then
  if [ "$dashboard_forward_active" = "true" ]; then
    print_dashboard_forward_diagnostics "$DASHBOARD_PORT" "$dashboard_local_url"
  fi
  if [ "$VALIDATION_AGENT" != "hermes" ]; then
    print_openclaw_gateway_log "$SANDBOX_NAME"
  fi
  if [ "$VALIDATION_AGENT" = "hermes" ]; then
    fail_validation "$control_label did not answer HTTP through the VM-local OpenShell forward"
  fi
  fail_validation "$control_label did not answer HTTP through the host forward or sandbox-local gateway"
fi
printf '%s\n' " - $control_label answered HTTP using $control_probe_mode (root status $control_port_http_code)"

status_needs_retry() {
  printf '%s\n' "$1" | grep -Eiq '(^Unknown command:|^[[:space:]]*Unexpected argument:|does not take a sandbox name|For more information, try)'
}

status_looks_healthy() {
  if printf '%s\n' "$1" | grep -Eiq 'Ready|running|connected|healthy|telegram-bridge|cloudflared|●'; then
    return 0
  fi
  # NemoClaw v0.0.77 reports global status through JSON instead of accepting a
  # sandbox argument. The OpenShell sandbox and dashboard probes above are the
  # authoritative health gates; a JSON status document here confirms the CLI is
  # responsive without depending on a specific human-readable table shape.
  printf '%s\n' "$1" | grep -Eq '^[[:space:]]*[\{\[]'
}

log_detail "running nemoclaw global JSON status"
status_output="$(nemoclaw_cmd status --json 2>&1 || true)"
if ! status_looks_healthy "$status_output" || status_needs_retry "$status_output"; then
  log_detail "retrying nemoclaw status without JSON"
  status_output="$(nemoclaw_cmd status 2>&1 || true)"
fi
if ! status_looks_healthy "$status_output" || status_needs_retry "$status_output"; then
  log_detail "retrying nemoclaw status using sandbox-first form"
  status_output="$(nemoclaw_cmd "$SANDBOX_NAME" status 2>&1 || true)"
fi
if ! status_looks_healthy "$status_output" || status_needs_retry "$status_output"; then
  log_detail "retrying nemoclaw status using legacy status-first form"
  status_output="$(nemoclaw_cmd status "$SANDBOX_NAME" 2>&1 || true)"
fi
printf '%s\n' "$status_output" > "$STATE_DIR/nemoclaw-status.txt"
status_ok=0
if status_looks_healthy "$status_output" && ! status_needs_retry "$status_output"; then
  status_ok=1
fi
if [ "$status_ok" != "1" ]; then
  printf '%s\n' "$status_output" >&2
  fail_validation "nemoclaw status did not report a healthy sandbox state"
fi
printf '%s\n' " - nemoclaw status succeeded"

dashboard_url="$dashboard_local_url"
openclaw_dashboard_url=""

if [ "$VALIDATION_AGENT" = "hermes" ]; then
  log_detail "Hermes validation selected; skipping OpenClaw gateway-token and OpenClaw API probes"
else
extract_openclaw_token() {
  printf '%s\n' "$1" | grep -Eo '[A-Za-z0-9._-]{16,}' | tail -n 1 || true
}

openclaw_token=""
log_detail "requesting OpenClaw gateway token from NemoClaw CLI"
token_output="$(nemoclaw_cmd gateway-token --quiet "$SANDBOX_NAME" 2>/dev/null || true)"
openclaw_token="$(extract_openclaw_token "$token_output")"
if [ -z "$openclaw_token" ]; then
  log_detail "retrying gateway-token using legacy sandbox-first form"
  token_output="$(nemoclaw_cmd "$SANDBOX_NAME" gateway-token --quiet 2>/dev/null || true)"
  openclaw_token="$(extract_openclaw_token "$token_output")"
fi
if [ -z "$openclaw_token" ]; then
  fail_validation "failed to extract OpenClaw token from NemoClaw CLI"
fi
token_extracted=true
log_detail "OpenClaw token extracted successfully (value redacted)"

if [ "$PUBLIC_DASHBOARD_FORWARD" = "true" ]; then
  log_detail "restarting dashboard forward on 0.0.0.0:$DASHBOARD_PORT for browser access"
  if start_dashboard_forward 0.0.0.0:$DASHBOARD_PORT "$SANDBOX_NAME" "$DASHBOARD_TARGET_PORT"; then
    dashboard_forward_active=true
    control_probe_mode="host-forward"
  else
    printf '%s\n' " - warning: public dashboard forward could not be started; keeping sandbox-local validation path"
    print_dashboard_forward_diagnostics "$DASHBOARD_PORT" "$dashboard_local_url"
    dashboard_forward_active=false
    control_probe_mode="sandbox-local"
  fi
  public_forward_local_ready=0
  public_forward_http_code=""
  if [ "$dashboard_forward_active" = "true" ]; then
    for public_forward_attempt in $(seq 1 30); do
      if http_endpoint_responds "$dashboard_local_url"; then
        public_forward_http_code="$(http_endpoint_status "$dashboard_local_url")"
        public_forward_local_ready=1
        break
      fi
      if [ "$public_forward_attempt" = "1" ] || [ $((public_forward_attempt % 10)) -eq 0 ]; then
        log_detail "public dashboard forward still waiting locally (attempt $public_forward_attempt/30)"
      fi
      sleep 2
    done
    if [ "$public_forward_local_ready" = "1" ]; then
      printf '%s\n' " - public dashboard forward started on 0.0.0.0:$DASHBOARD_PORT (VM-local status $public_forward_http_code)"
      dashboard_url="http://$ACCESS_HOST:$DASHBOARD_PORT/"
    else
      printf '%s\n' " - warning: dashboard forward did not answer on the VM-local URL $dashboard_local_url after restart; browser link will not be published"
      print_dashboard_forward_diagnostics "$DASHBOARD_PORT" "$dashboard_local_url"
      dashboard_forward_active=false
      control_probe_mode="sandbox-local"
    fi
  fi
fi

openclaw_dashboard_url="$dashboard_url"
if [ -n "$openclaw_token" ]; then
  openclaw_dashboard_url="${dashboard_url}#token=$openclaw_token"
  printf '%s\n' " - OpenClaw UI URL: $openclaw_dashboard_url"
else
  printf '%s\n' " - warning: could not build an OpenClaw dashboard token URL"
fi

models_response=""
models_path=""
models_probe_start_ms="$(now_ms)"
log_detail "probing OpenClaw models API using $control_probe_mode"
for models_attempt in $(seq 1 12); do
  for candidate_path in \
    "/v1/models" \
    "/api/v1/models"
  do
    if [ "$control_probe_mode" = "host-forward" ]; then
      candidate_url="$control_base_url$candidate_path"
      log_detail "calling models API candidate $candidate_url (attempt $models_attempt/12)"
      candidate_response="$(curl -fsS "$candidate_url" \
        -H "Authorization: Bearer $openclaw_token" \
        -H "x-openclaw-agent-id: main" 2>&1 || true)"
    else
      candidate_url="sandbox://127.0.0.1:$DASHBOARD_TARGET_PORT$candidate_path"
      log_detail "calling models API candidate $candidate_url (attempt $models_attempt/12)"
      candidate_response="$(sandbox_curl_get "$candidate_path" 2>&1 || true)"
    fi
    models_response="$candidate_response"
    if printf '%s\n' "$candidate_response" | grep -q '"data"'; then
      models_url="$candidate_url"
      models_path="$candidate_path"
      models_probe_status=200
      break
    fi
  done
  if [ -n "$models_url" ]; then
    break
  fi
  sleep 5
done
models_probe_latency_ms="$(( $(now_ms) - models_probe_start_ms ))"
printf '%s\n' "$models_response" > "$STATE_DIR/openclaw-models.json"

if [ -z "$models_url" ]; then
  printf '%s\n' " - warning: OpenClaw models API did not return model data from the forwarded control port"
  if [ -n "$models_response" ]; then
    printf '%s\n' "$models_response" >&2
  fi
else
  printf '%s\n' " - models API returned model data from $models_url"
  openclaw_api_base_path="${models_path%/models}"
fi

completion_response=""
completion_path=""
chat_probe_start_ms="$(now_ms)"
log_detail "probing OpenClaw chat completion API using $control_probe_mode"
completion_candidate_paths="/v1/chat/completions /api/v1/chat/completions"
if [ -n "$openclaw_api_base_path" ]; then
  completion_candidate_paths="$openclaw_api_base_path/chat/completions"
fi
for candidate_path in $completion_candidate_paths; do
  if [ "$control_probe_mode" = "host-forward" ]; then
    candidate_url="$control_base_url$candidate_path"
    log_detail "calling chat completion API candidate $candidate_url"
    candidate_response="$(curl --max-time 30 -fsS "$candidate_url" \
      -H "Authorization: Bearer $openclaw_token" \
      -H "Content-Type: application/json" \
      -H "x-openclaw-agent-id: main" \
      -d '{"model":"openclaw/default","messages":[{"role":"user","content":"Reply exactly: OPENCLAW_OK"}],"stream":false,"max_tokens":8,"reasoning_effort":"none"}' 2>&1 || true)"
  else
    candidate_url="sandbox://127.0.0.1:$DASHBOARD_TARGET_PORT$candidate_path"
    log_detail "calling chat completion API candidate $candidate_url"
    candidate_response="$(sandbox_curl_chat "$candidate_path" 2>&1 || true)"
  fi
  completion_response="$candidate_response"
  if printf '%s\n' "$candidate_response" | grep -q 'OPENCLAW_OK'; then
    completion_url="$candidate_url"
    completion_path="$candidate_path"
    chat_probe_status=200
    break
  fi
done
chat_probe_latency_ms="$(( $(now_ms) - chat_probe_start_ms ))"
printf '%s\n' "$completion_response" > "$STATE_DIR/openclaw-chat-completion.json"
chat_probe_artifact="$STATE_DIR/openclaw-chat-completion-probe.json"
chat_probe_env="$STATE_DIR/openclaw-chat-completion-probe.env"
if [ -n "$completion_url" ] && { [ "${completion_url#http://}" != "$completion_url" ] || [ "${completion_url#https://}" != "$completion_url" ]; }; then
  write_openai_chat_probe "$chat_probe_artifact" "$chat_probe_env" "openclaw-agent" "$completion_url" "openclaw/default" "false" "Bearer $openclaw_token" "main" "" "$chat_probe_status" || true
else
  write_openai_chat_probe "$chat_probe_artifact" "$chat_probe_env" "openclaw-agent" "${completion_url:-sandbox://127.0.0.1:$DASHBOARD_TARGET_PORT${completion_path:-/v1/chat/completions}}" "openclaw/default" "false" "Bearer $openclaw_token" "main" "$STATE_DIR/openclaw-chat-completion.json" "$chat_probe_status" || true
fi
if [ -f "$chat_probe_env" ]; then
  # shellcheck disable=SC1090
  . "$chat_probe_env"
  chat_openai_object_present="${OPENAI_OBJECT_PRESENT:-false}"
  chat_openai_object="${OPENAI_OBJECT:-}"
fi
if [ -z "$completion_url" ]; then
  printf '%s\n' " - warning: OpenClaw chat completion API did not return OPENCLAW_OK from the forwarded control port"
  if [ -n "$completion_response" ]; then
    printf '%s\n' "$completion_response" >&2
  fi
else
  printf '%s\n' " - chat completion returned OPENCLAW_OK from $completion_url"
  if [ "$chat_openai_object_present" != "true" ]; then
    printf '%s\n' " - warning: OpenClaw chat completion response did not expose an OpenAI object field; see $chat_probe_artifact"
  else
    printf '%s\n' " - OpenClaw chat completion response exposed OpenAI object $chat_openai_object"
  fi
  if [ -z "$openclaw_api_base_path" ]; then
    openclaw_api_base_path="${completion_path%/chat/completions}"
  fi
fi

direct_backend_url="$(resolve_direct_backend_base_url 2>/dev/null || true)"
if [ -n "$direct_backend_url" ]; then
  direct_backend_provider="${INFERENCE_PROXY_PROVIDER:-direct-backend}"
  direct_backend_model="$(resolve_direct_backend_model "$direct_backend_url" | sed -n '1p')"
  if [ -z "$direct_backend_model" ]; then
    direct_backend_model="openclaw/default"
  fi
  direct_backend_probe_artifact="$STATE_DIR/direct-backend-chat-completion-probe.json"
  direct_backend_probe_env="$STATE_DIR/direct-backend-chat-completion-probe.env"
  direct_backend_probe_start_ms="$(now_ms)"
  log_detail "probing direct backend chat completion API at $direct_backend_url with model $direct_backend_model"
  write_openai_chat_probe "$direct_backend_probe_artifact" "$direct_backend_probe_env" "direct-backend" "${direct_backend_url%/}/chat/completions" "$direct_backend_model" "false" "" "" "" "0" || true
  direct_backend_probe_latency_ms="$(( $(now_ms) - direct_backend_probe_start_ms ))"
  if [ -f "$direct_backend_probe_env" ]; then
    # shellcheck disable=SC1090
    . "$direct_backend_probe_env"
    direct_backend_openai_object_present="${OPENAI_OBJECT_PRESENT:-false}"
    direct_backend_openai_object="${OPENAI_OBJECT:-}"
    direct_backend_probe_status="${STATUS_CODE:-0}"
  fi
  if [ "$direct_backend_openai_object_present" = "true" ]; then
    printf '%s\n' " - direct backend response exposed OpenAI object $direct_backend_openai_object"
  else
    printf '%s\n' " - warning: direct backend response did not expose an OpenAI object field; see $direct_backend_probe_artifact"
  fi
else
  printf '%s\n' " - warning: could not infer a direct backend endpoint for OpenClaw comparison"
fi
fi

verify_credentials_file() {
  credentials_path="$1"
  credentials_contents="$(cat "$credentials_path")"
  while IFS= read -r expected_key; do
    [ -n "$expected_key" ] || continue
    printf '%s' "$credentials_contents" | grep -F "\"$expected_key\"" >/dev/null 2>&1 || {
      fail_validation "missing credential key '$expected_key' in $credentials_path"
    }
  done <<EOF
$(printf '%s' "$EXPECTED_CREDENTIAL_KEYS_B64" | base64 --decode)
EOF
}

verify_root_credentials_file() {
  credentials_path="$1"
  credentials_contents="$(sudo_cmd cat "$credentials_path")"
  while IFS= read -r expected_key; do
    [ -n "$expected_key" ] || continue
    printf '%s' "$credentials_contents" | grep -F "\"$expected_key\"" >/dev/null 2>&1 || {
      fail_validation "missing credential key '$expected_key' in $credentials_path"
    }
  done <<EOF
$(printf '%s' "$EXPECTED_CREDENTIAL_KEYS_B64" | base64 --decode)
EOF
}

if [ -n "$(printf '%s' "$EXPECTED_CREDENTIAL_KEYS_B64" | base64 --decode)" ]; then
  CURRENT_PHASE="credential_validation"
  log_step "Validating NemoClaw credential stores"
  log_detail "checking user NemoClaw credentials file"
  verify_credentials_file "$HOME/.nemoclaw/credentials.json"
  log_detail "checking user OpenClaw credentials file"
  verify_credentials_file "$HOME/.openclaw/credentials.json"
  log_detail "checking root NemoClaw credentials file"
  verify_root_credentials_file "/root/.nemoclaw/credentials.json"
  log_detail "checking root OpenClaw credentials file"
  verify_root_credentials_file "/root/.openclaw/credentials.json"
  credentials_checked=true
  printf 'verified credentials keys in NemoClaw and OpenClaw stores\n'
fi

log_detail "writing validate.env to $STATE_DIR/validate.env"
cat > "$STATE_DIR/validate.env" <<EOF
SANDBOX_NAME=$SANDBOX_NAME
NEMOCLAW_AGENT=$VALIDATION_AGENT
DASHBOARD_PORT=$DASHBOARD_PORT
DASHBOARD_TARGET_PORT=$DASHBOARD_TARGET_PORT
PUBLIC_DASHBOARD_FORWARD=$PUBLIC_DASHBOARD_FORWARD
KEEP_DASHBOARD_FORWARD=$KEEP_DASHBOARD_FORWARD
DASHBOARD_URL=$dashboard_url
OPENCLAW_DASHBOARD_URL=$openclaw_dashboard_url
HERMES_API_FORWARD_PORT=$hermes_api_forward_port
OPENCLAW_API_BASE_PATH=$openclaw_api_base_path
EOF

if [ -f "$STATE_DIR/deploy.env" ]; then
  log_detail "updating deploy.env with discovered OpenClaw API base path"
  { grep -v '^OPENCLAW_API_BASE_PATH=' "$STATE_DIR/deploy.env" 2>/dev/null || true; printf 'OPENCLAW_API_BASE_PATH=%s\n' "$openclaw_api_base_path"; } > "$STATE_DIR/deploy.env.tmp"
  mv "$STATE_DIR/deploy.env.tmp" "$STATE_DIR/deploy.env"
fi

if [ "$VALIDATION_AGENT" != "hermes" ] && [ "$PUBLIC_DASHBOARD_FORWARD" != "true" ] && [ "$KEEP_DASHBOARD_FORWARD" != "true" ] && [ "$dashboard_forward_active" = "true" ]; then
  log_detail "stopping temporary VM-local dashboard forward"
  stop_dashboard_forward "$DASHBOARD_PORT"
  dashboard_forward_active=false
fi
if [ "$VALIDATION_AGENT" != "hermes" ] && [ "$PUBLIC_DASHBOARD_FORWARD" != "true" ] && [ "$KEEP_DASHBOARD_FORWARD" = "true" ] && [ "$dashboard_forward_active" = "true" ]; then
  log_detail "leaving VM-local dashboard forward active for the DANTE Visualizer proxy"
fi
if [ "$VALIDATION_AGENT" = "hermes" ]; then
  log_detail "leaving native NemoHermes OpenShell dashboard forward managed by NemoClaw"
fi

if [ "$VALIDATION_AGENT" = "hermes" ]; then
  openclaw_api_base_url=""
else
  openclaw_api_base_url="${dashboard_url%/}${openclaw_api_base_path}"
fi
log_detail "writing validate-nemoclaw metrics to $METRICS_PATH"
write_validate_metrics "success" "" "0" || true
printf 'VALIDATED_AGENT=%s\n' "$VALIDATION_AGENT"
printf 'DASHBOARD_URL=%s\n' "$dashboard_url"
printf 'OPENCLAW_DASHBOARD_URL=%s\n' "$openclaw_dashboard_url"
printf 'OPENCLAW_API_BASE_URL=%s\n' "$openclaw_api_base_url"
printf 'NemoClaw Dante validation completed for %s sandbox %s at %s\n' "$VALIDATION_AGENT" "$SANDBOX_NAME" "$dashboard_url"
`)
	return script.String()
}

func remoteReadMetricsCommand(path string) string {
	return nemoclawmetrics.RemoteReadCommand(path)
}

func remoteReadValidationDiagnosticsCommand(stateDir string) string {
	return fmt.Sprintf(`state_dir=%s
case "$state_dir" in
  "~") state_dir="$HOME" ;;
  "~/"*) state_dir="$HOME/${state_dir#~/}" ;;
esac
diagnostics_dir="$state_dir/validation-artifacts"
if [ -d "$diagnostics_dir" ]; then
  printf 'DANTE_VALIDATE_NEMOCLAW_DIAGNOSTICS_ROOT=%%s\n' "$diagnostics_dir"
  find "$diagnostics_dir" -type f | LC_ALL=C sort | while IFS= read -r diagnostic_file; do
    printf '\n===== DANTE_VALIDATE_NEMOCLAW_DIAGNOSTIC_FILE %%s =====\n' "$diagnostic_file"
    cat "$diagnostic_file" 2>&1 || true
  done
fi`, shellQuote(stateDir))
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

func dashboardTokenFromURL(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed == nil {
		return ""
	}
	values, err := url.ParseQuery(parsed.Fragment)
	if err != nil {
		return ""
	}
	return values.Get("token")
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

func expectedCredentialKeys(credentialsJSON string) []string {
	if strings.TrimSpace(credentialsJSON) == "" {
		return nil
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(credentialsJSON), &raw); err != nil {
		return nil
	}
	keys := make([]string, 0, len(raw))
	for key := range raw {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (t Task) loadNemoclawCredentialsJSON() (string, error) {
	if strings.TrimSpace(t.conf.NemoclawCredentialsFile) == "" {
		return "", nil
	}

	path := t.conf.NemoclawCredentialsFile
	if !filepath.IsAbs(path) && t.workflowConf.Global.WorkspaceDir != "" {
		path = filepath.Join(t.workflowConf.Global.WorkspaceDir, path)
	}

	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("failed to open nemoclaw_credentials_file %q: %w", path, err)
	}
	defer file.Close()

	creds := make(map[string]string)
	scanner := bufio.NewScanner(file)
	for lineNum := 1; scanner.Scan(); lineNum++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}

		key, rawValue, ok := strings.Cut(line, "=")
		if !ok {
			return "", fmt.Errorf("failed to parse nemoclaw_credentials_file %q: line %d is not KEY=VALUE", path, lineNum)
		}

		key = strings.TrimSpace(key)
		if key == "" {
			return "", fmt.Errorf("failed to parse nemoclaw_credentials_file %q: line %d is missing a key name", path, lineNum)
		}

		value, err := parseEnvValue(strings.TrimSpace(rawValue))
		if err != nil {
			return "", fmt.Errorf("failed to parse value for %s in nemoclaw_credentials_file %q: %w", key, path, err)
		}
		if value != "" {
			creds[key] = value
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("failed to read nemoclaw_credentials_file %q: %w", path, err)
	}
	if len(creds) == 0 {
		return "", fmt.Errorf("nemoclaw_credentials_file %q did not contain any key-value pairs", path)
	}

	payload, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to encode NemoClaw credentials JSON: %w", err)
	}
	return string(payload), nil
}

func parseEnvValue(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		value, err := strconv.Unquote(raw)
		if err != nil {
			return "", err
		}
		return value, nil
	}
	if len(raw) >= 2 && raw[0] == '\'' && raw[len(raw)-1] == '\'' {
		return raw[1 : len(raw)-1], nil
	}
	return raw, nil
}
