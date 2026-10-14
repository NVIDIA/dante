// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nemoclaw

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/cache"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/dashboard"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/dockerdaemon"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/gateway"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/hostcli"
	nemoclawmetrics "github.com/nvidia/dante/src/dante/pkg/nemoclaw/metrics"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/recovery"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/sandbox"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/userservice"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nemoclaw/types"
)

const (
	TaskName                              = "deploy-nemoclaw"
	Description                           = "Clones NemoClaw onto an SSH-reachable host and runs the upstream NemoClaw install flow"
	defaultInstallDir                     = "/var/lib/dante/nemoclaw"
	defaultStateDir                       = "~/.dante/nemoclaw"
	defaultInstallTimeoutSeconds          = 1200
	defaultCompatibleAPIKey               = "dummy"
	defaultOllamaEndpointURL              = "http://localhost:11434"
	defaultCompatibleAPI                  = "openai-completions"
	defaultInferenceProxyHost             = "host.openshell.internal"
	defaultInferenceProxyBindHost         = "0.0.0.0"
	defaultHermesDashboardPort            = 9119
	defaultPolicyPresets                  = "local-inference,npm,pypi,brew,github,huggingface,brave,weather,public-reference,slack,discord,telegram,wechat,whatsapp,jira,outlook,openclaw-pricing,openclaw-diagnostics-otel-local"
	defaultOpenClawOTELEndpoint           = "http://host.openshell.internal:4318"
	defaultOpenClawOTELService            = "openclaw-gateway"
	defaultOpenClawOTELSampleRate         = 1.0
	defaultOpenClawOTELOutputDir          = "~/.dante/nemoclaw/otel"
	defaultOpenClawOTELImage              = "otel/opentelemetry-collector-contrib@sha256:125bdbeb7590cc1952c5b3430ecf14063568980c2c93d5b38676cc0446ed8108"
	defaultOpenClawOTELContainer          = "openclaw-otel-collector"
	defaultOpenClawOTELListenHost         = "0.0.0.0"
	defaultOpenClawOTELListenPort         = 4318
	defaultOpenClawOTELTracesFile         = "openclaw-traces.jsonl"
	defaultOpenClawProviderTimeoutSeconds = 300
)

type Task struct {
	conf                    types.Config
	workflowConf            tasks.WorkflowConfig
	nemoclawCredentialsJSON string
	inferenceEndpointSource string
	inferenceProxy          inferenceProxyConfig
	inferencePolicyOverride inferencePolicyOverrideConfig
}

type nemoclawInferenceEnv struct {
	provider         string
	model            string
	endpointURL      string
	compatibleAPIKey string
	preferredAPI     string
	experimental     string
	yes              string
	configError      string
}

type inferenceProxyConfig struct {
	Enabled     bool
	Provider    string
	BindHost    string
	EndpointURL string
	TargetHost  string
	TargetPort  int
	ProxyHost   string
	ProxyPort   int
}

type inferencePolicyOverrideConfig struct {
	Enabled bool
	Host    string
	Port    int
}

var dashboardURLPattern = regexp.MustCompile(`https?://[^\s]+`)

// InitTask prepares the NemoClaw deploy task, fills in SSH-derived defaults,
// and validates that the task has the minimum information needed to install on
// a remote host.
func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DeployNemoclaw,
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

// applySSHDefaults keeps the task config self-contained by pulling common SSH
// defaults from the top-level workflow config and normalizing task-managed paths.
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
	if strings.TrimSpace(t.conf.InferenceProxyHost) == "" {
		t.conf.InferenceProxyHost = defaultInferenceProxyHost
	}
	if strings.TrimSpace(t.conf.InferenceProxyBindHost) == "" {
		t.conf.InferenceProxyBindHost = defaultInferenceProxyBindHost
	}
	if t.conf.HermesDashboardPort <= 0 {
		t.conf.HermesDashboardPort = defaultHermesDashboardPort
	}
	if t.conf.OpenClawOTELCollectorListenPort == 0 {
		t.conf.OpenClawOTELCollectorListenPort = defaultOpenClawOTELListenPort
	}
	if strings.TrimSpace(t.conf.OpenClawOTELEndpoint) == "" {
		t.conf.OpenClawOTELEndpoint = defaultOpenClawOTELEndpointForPort(t.conf.OpenClawOTELCollectorListenPort)
	}
	if strings.TrimSpace(t.conf.OpenClawOTELServiceName) == "" {
		t.conf.OpenClawOTELServiceName = defaultOpenClawOTELService
	}
	if t.conf.OpenClawOTELSampleRate == nil {
		sampleRate := defaultOpenClawOTELSampleRate
		t.conf.OpenClawOTELSampleRate = &sampleRate
	}
	t.conf.OpenClawOTELCollectorOutputDir = normalizeRemotePath(t.conf.OpenClawOTELCollectorOutputDir, defaultOpenClawOTELOutputDir)
	if strings.TrimSpace(t.conf.OpenClawOTELCollectorImage) == "" {
		t.conf.OpenClawOTELCollectorImage = defaultOpenClawOTELImage
	}
	if strings.TrimSpace(t.conf.OpenClawOTELCollectorContainerName) == "" {
		t.conf.OpenClawOTELCollectorContainerName = defaultOpenClawOTELContainer
	}
	if strings.TrimSpace(t.conf.OpenClawOTELCollectorListenHost) == "" {
		t.conf.OpenClawOTELCollectorListenHost = defaultOpenClawOTELListenHost
	}
	if strings.TrimSpace(t.conf.OpenClawOTELTracesFile) == "" {
		t.conf.OpenClawOTELTracesFile = defaultOpenClawOTELTracesFile
	}
}

// validateOptions surfaces actionable configuration suggestions before we try
// to open an SSH connection or execute any remote install steps.
func (t *Task) validateOptions() {
	if t.conf.Hostname == "" && !t.workflowRunsTaskBefore("provision-nemoclaw-vm", TaskName) {
		log.Suggestion("hostname is required", &t.workflowConf, &t.workflowConf.SSH.IPAddress, "<nemoclaw-hostname>")
	}
	if t.conf.User == "" {
		log.Suggestion("user is required", &t.workflowConf, &t.workflowConf.SSH.User, "<ssh-user>")
	}
	if t.requiresNVIDIAAPIKey() && t.conf.NVIDIAAPIKey == "" {
		log.Suggestion("NVIDIA_API_KEY is required in the workspace .env file for non-interactive NemoClaw install", &t.workflowConf, &t.workflowConf.Tasks.DeployNemoclaw.NVIDIAAPIKey, "<nvidia-api-key>")
	}
	if !t.inferenceProviderSupported() {
		log.Suggestion("inference_provider must be one of auto, nvidia, ollama, vllm, native-vllm, custom, routed, nim, or install-vllm", &t.workflowConf, &t.workflowConf.Tasks.DeployNemoclaw.InferenceProvider, "auto")
	}
	if !onboardSessionModeSupported(t.conf.OnboardSessionMode) {
		log.Suggestion("onboard_session_mode must be one of auto, fresh, resume, or none", &t.workflowConf, &t.workflowConf.Tasks.DeployNemoclaw.OnboardSessionMode, "auto")
	}
	if seconds := t.openClawRestartApprovalTimeoutSeconds(); seconds < 0 || seconds > 300 {
		log.Suggestion("openclaw_restart_approval_timeout_seconds must be between 0 and 300", &t.workflowConf, &t.workflowConf.Tasks.DeployNemoclaw.OpenClawRestartApprovalTimeoutSeconds, 300)
	}
	if !gateway.CLIAdminPolicySupported(t.conf.OpenClawCLIAdminPolicy) {
		log.Suggestion("openclaw_cli_admin_policy must be manual or managed-local-cli", &t.workflowConf, &t.workflowConf.Tasks.DeployNemoclaw.OpenClawCLIAdminPolicy, "manual")
	}
	if t.conf.InferenceProxyPort < 0 || t.conf.InferenceProxyPort > 65535 {
		log.Suggestion("inference_proxy_port must be between 0 and 65535", &t.workflowConf, &t.workflowConf.Tasks.DeployNemoclaw.InferenceProxyPort, 18000)
	}
	if t.conf.HermesDashboardPort <= 0 || t.conf.HermesDashboardPort > 65535 {
		log.Suggestion("hermes_dashboard_port must be between 1 and 65535", &t.workflowConf, &t.workflowConf.Tasks.DeployNemoclaw.HermesDashboardPort, defaultHermesDashboardPort)
	}
	if t.openClawOTELEnabled() {
		if err := validateOpenClawOTELEndpoint(t.conf.OpenClawOTELEndpoint); err != nil {
			log.Suggestion(err.Error(), &t.workflowConf, &t.workflowConf.Tasks.DeployNemoclaw.OpenClawOTELEndpoint, defaultOpenClawOTELEndpoint)
		}
		if t.conf.OpenClawOTELSampleRate != nil && (*t.conf.OpenClawOTELSampleRate < 0 || *t.conf.OpenClawOTELSampleRate > 1) {
			log.Suggestion("openclaw_otel_sample_rate must be between 0.0 and 1.0", &t.workflowConf, &t.workflowConf.Tasks.DeployNemoclaw.OpenClawOTELSampleRate, defaultOpenClawOTELSampleRate)
		}
		if t.conf.OpenClawOTELCollectorListenPort < 1 || t.conf.OpenClawOTELCollectorListenPort > 65535 {
			log.Suggestion("openclaw_otel_listen_port must be between 1 and 65535", &t.workflowConf, &t.workflowConf.Tasks.DeployNemoclaw.OpenClawOTELCollectorListenPort, defaultOpenClawOTELListenPort)
		}
		if strings.ContainsAny(t.conf.OpenClawOTELTracesFile, `/\`) {
			log.Suggestion("openclaw_otel_traces_file must be a file name, not a path", &t.workflowConf, &t.workflowConf.Tasks.DeployNemoclaw.OpenClawOTELTracesFile, defaultOpenClawOTELTracesFile)
		}
	}
	if t.normalizedInferenceProvider() == "custom" {
		if strings.TrimSpace(t.conf.InferenceEndpointURL) == "" {
			log.Suggestion("inference_endpoint_url is required when inference_provider is custom", &t.workflowConf, &t.workflowConf.Tasks.DeployNemoclaw.InferenceEndpointURL, "http://localhost:8000/v1")
		}
		if strings.TrimSpace(t.conf.InferenceModel) == "" {
			log.Suggestion("inference_model is required when inference_provider is custom", &t.workflowConf, &t.workflowConf.Tasks.DeployNemoclaw.InferenceModel, "nvidia/nemotron-3-ultra-550b-a55b")
		}
	}
}

// Run connects to the remote NemoClaw host, streams the generated shell script,
// and records only the stable, user-facing deploy outputs in workflow results.
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip) {
		log.Notice("OK: DeployNemoClaw skipped")
		return r, nil
	}
	hostname, err := t.resolveHostname(r)
	if err != nil {
		return r, err
	}
	t.conf.Hostname = hostname
	t.applyAutoInferenceProviderFromResults(r)
	t.inferenceEndpointSource = t.resolveInferenceEndpointSource(r)
	t.applyInferenceDefaultsFromResults(r)

	client, err := t.connectSSH()
	if err != nil {
		return r, fmt.Errorf("failed to connect to NemoClaw host over SSH: %w", err)
	}
	defer func() {
		dante_ssh.CloseClient(client)
	}()

	output, err := t.runDeployScriptWithReconnect(&client)
	if len(output) > 0 {
		log.Info("Remote deploy-nemoclaw output captured", "bytes", len(output))
	}
	if err != nil && client != nil {
		t.publishRemoteFailureDiagnostics(client)
	}
	if client != nil {
		t.publishRemoteMetrics(client)
	}
	if err != nil {
		return r, fmt.Errorf("failed to deploy NemoClaw on host: %w", err)
	}
	dashboardURL := t.dashboardURLFromOutput(string(output))
	dashboardLinkURL := t.dashboardLinkURLFromOutput(string(output))
	dashboardURL, dashboardLinkURL = t.dashboardProxyURLs(dashboardURL, dashboardLinkURL)
	r.DeployNemoclaw = &types.Result{
		Hostname:        t.conf.Hostname,
		User:            t.conf.User,
		InstallDir:      normalizeRemoteInstallDir(t.conf.InstallDir),
		StateDir:        normalizeRemoteStateDir(t.conf.StateDir),
		SandboxName:     t.conf.SandboxName,
		NemoclawRepoRef: t.conf.NemoclawRepoRef,
		DashboardURL:    dashboardURL,
		Metrics:         normalizeRemoteStateDir(t.conf.StateDir) + "/deploy-nemoclaw-metrics.json",
	}
	if !isHermesAgentName(t.normalizedAgentName()) && strings.TrimSpace(dashboardLinkURL) != "" {
		dashboardLink := log.Link{
			Name:        "OpenClaw Dashboard",
			URL:         dashboardLinkURL,
			Description: "NemoClaw OpenClaw dashboard for sandbox " + t.conf.SandboxName,
		}
		log.LogLink(dashboardLink)
	}
	return r, nil
}

// connectSSH opens an SSH session to the NemoClaw host using the workspace key
// or password fallback. For private VMs reached over SSM this connects to the
// local end of the SSM tunnel, which the tunnel monitor keeps alive across
// session-manager-plugin restarts.
func (t Task) connectSSH() (dante_ssh.Client, error) {
	sshResult, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
		Base:         t.workflowConf.SSH,
		IPAddress:    t.conf.Hostname,
		User:         t.conf.User,
		WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
	})
	if err != nil {
		return nil, err
	}
	if err := dante_ssh.RequireClient(sshResult.Client); err != nil {
		return nil, err
	}
	if sshResult.KeyPath != "" {
		log.Debug("Deploy NemoClaw SSH auth selected", "method", sshResult.Method, "key_path", sshResult.KeyPath, "host", t.conf.Hostname, "user", t.conf.User)
	} else {
		log.Debug("Deploy NemoClaw SSH auth selected", "method", sshResult.Method, "host", t.conf.Hostname, "user", t.conf.User)
	}
	return sshResult.Client, nil
}

// runDeployScriptWithReconnect streams the install flow over SSH and, when the
// connection drops mid-run (for example an SSM tunnel restart during a long
// sandbox image build), reconnects and re-runs in resume mode. Re-runs reuse
// the remote Docker layer cache and resume the recorded onboarding session, so
// they converge quickly instead of failing the whole pass on a transient drop.
// clientRef is updated to point at the live client so the caller can still read
// remote metrics and failure diagnostics after a reconnect.
func (t Task) runDeployScriptWithReconnect(clientRef *dante_ssh.Client) ([]byte, error) {
	maxAttempts := t.connectRetries() + 1
	var (
		output []byte
		err    error
	)
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		// First attempt honors the configured onboard session mode. Reconnect
		// attempts force resume so the install picks up the recorded session
		// instead of discarding it with --fresh.
		attemptTask := t
		if attempt > 1 {
			attemptTask.conf.OnboardSessionMode = "resume"
			log.Notice("Re-running NemoClaw install flow after reconnect (resume mode)", "host", t.conf.Hostname, "user", t.conf.User, "attempt", attempt, "max_attempts", maxAttempts)
		} else {
			log.Notice("Running NemoClaw install flow on host", "host", t.conf.Hostname, "user", t.conf.User)
		}

		output, err = dante_ssh.RunScriptStreaming(*clientRef, attemptTask.buildDeployScript())
		if err == nil {
			return output, nil
		}
		if attempt >= maxAttempts || !isSSHConnectionDropError(err) {
			return output, err
		}

		log.Warn("deploy-nemoclaw SSH connection dropped mid-run; reconnecting to resume", "host", t.conf.Hostname, "attempt", attempt, "error", err)
		if *clientRef != nil {
			(*clientRef).Close()
			*clientRef = nil
		}
		client, reconnectErr := t.reconnectSSHWithBackoff()
		if reconnectErr != nil {
			log.Warn("deploy-nemoclaw could not reconnect after SSH connection drop", "host", t.conf.Hostname, "attempt", attempt, "error", reconnectErr)
			return output, err
		}
		*clientRef = client
	}
	return output, err
}

// reconnectSSHWithBackoff retries the SSH connect while the SSM tunnel monitor
// rebuilds the local listener. The delays bound the wait to a couple of minutes,
// comfortably longer than the tunnel restart backoff and startup probe.
func (t Task) reconnectSSHWithBackoff() (dante_ssh.Client, error) {
	delays := []time.Duration{5 * time.Second, 10 * time.Second, 15 * time.Second, 30 * time.Second, 30 * time.Second, 30 * time.Second}
	var lastErr error
	for i, delay := range delays {
		time.Sleep(delay)
		client, err := t.connectSSH()
		if err == nil {
			log.Notice("deploy-nemoclaw reconnected over SSH", "host", t.conf.Hostname, "reconnect_attempt", i+1)
			return client, nil
		}
		lastErr = err
		log.Debug("deploy-nemoclaw SSH reconnect attempt failed; will retry", "host", t.conf.Hostname, "reconnect_attempt", i+1, "error", err)
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("exhausted SSH reconnect attempts")
	}
	return nil, lastErr
}

// isSSHConnectionDropError reports whether err looks like a dropped transport
// (tunnel restart, peer reset, EOF) rather than a non-zero remote exit. The
// golang.org/x/crypto/ssh client surfaces a channel that closed without an
// exit-status message as "exited without exit status or exit signal"; other
// transport failures surface as EOF/reset/broken-pipe style errors.
func isSSHConnectionDropError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	dropMarkers := []string{
		"exited without exit status or exit signal",
		"connection lost",
		"connection reset",
		"broken pipe",
		"use of closed network connection",
		"unexpected eof",
		"eof",
	}
	for _, marker := range dropMarkers {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

func (t Task) connectRetries() int {
	if t.conf.ConnectRetries < 0 {
		return 0
	}
	return t.conf.ConnectRetries
}

func (t Task) dashboardProxyURLs(dashboardURL, dashboardLinkURL string) (string, string) {
	if isHermesAgentName(t.normalizedAgentName()) {
		return dashboardURL, dashboardLinkURL
	}
	if !t.visualizerEnabled() || !t.openClawProxyEnabled() {
		return dashboardURL, dashboardLinkURL
	}

	token := dashboardTokenFromURL(dashboardLinkURL)
	return dashboard.OpenClawProxyURL(t.workflowConf.Global.Visualizer.Host, t.workflowConf.Global.Visualizer.Port, t.workflowConf.Global.Visualizer.OpenClawProxy, ""), dashboard.OpenClawProxyURL(t.workflowConf.Global.Visualizer.Host, t.workflowConf.Global.Visualizer.Port, t.workflowConf.Global.Visualizer.OpenClawProxy, token)
}

func (t Task) visualizerEnabled() bool {
	return t.workflowConf.Global.Visualizer.Enabled == nil || *t.workflowConf.Global.Visualizer.Enabled
}

func (t Task) openClawProxyEnabled() bool {
	proxyConf := dashboard.NormalizeOpenClawProxyConfig(t.workflowConf.Global.Visualizer.OpenClawProxy)
	return proxyConf.Enabled == nil || *proxyConf.Enabled
}

func (t Task) openClawAllowedOrigins() []string {
	if !t.visualizerEnabled() || !t.openClawProxyEnabled() || t.workflowConf.Global.Visualizer.Port <= 0 {
		return nil
	}

	proxyURL := dashboard.OpenClawProxyURL(t.workflowConf.Global.Visualizer.Host, t.workflowConf.Global.Visualizer.Port, t.workflowConf.Global.Visualizer.OpenClawProxy, "")
	parsed, err := url.Parse(proxyURL)
	if err != nil || parsed == nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil
	}

	origins := []string{parsed.Scheme + "://" + parsed.Host}
	host := parsed.Hostname()
	port := parsed.Port()
	if port != "" {
		switch host {
		case "127.0.0.1":
			origins = append(origins, parsed.Scheme+"://localhost:"+port)
		case "localhost":
			origins = append(origins, parsed.Scheme+"://127.0.0.1:"+port)
		}
	}
	return uniqueNonEmptyStrings(origins)
}

func uniqueNonEmptyStrings(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) publishRemoteMetrics(client dante_ssh.Client) {
	path := normalizeRemoteStateDir(t.conf.StateDir) + "/deploy-nemoclaw-metrics.json"
	output, err := dante_ssh.CombinedOutput(client, remoteReadMetricsCommand(path))
	if err != nil {
		log.Warn("Failed to read remote deploy-nemoclaw metrics for stats.json", "path", path, "error", err)
		return
	}
	if strings.TrimSpace(string(output)) == "" {
		log.Debug("Remote deploy-nemoclaw metrics file was not present", "path", path)
		return
	}
	log.DebugText("Remote deploy-nemoclaw metrics JSON", string(output))
	if err := nemoclawmetrics.PublishJSON(TaskName, output); err != nil {
		log.Warn("Failed to publish deploy-nemoclaw metrics to stats.json", "path", path, "error", err)
	}
}

func (t Task) publishRemoteFailureDiagnostics(client dante_ssh.Client) {
	output, err := dante_ssh.CombinedOutput(client, remoteReadFailureDiagnosticsCommand(normalizeRemoteStateDir(t.conf.StateDir)))
	if err != nil {
		log.Warn("Failed to read remote deploy-nemoclaw failure diagnostics for log.json", "state_dir", normalizeRemoteStateDir(t.conf.StateDir), "error", err)
		if len(output) == 0 {
			return
		}
	}
	if strings.TrimSpace(string(output)) == "" {
		log.Debug("Remote deploy-nemoclaw failure diagnostics were not present", "state_dir", normalizeRemoteStateDir(t.conf.StateDir))
		return
	}
	log.DebugText("Remote deploy-nemoclaw failure diagnostics", string(output))
}

func remoteReadMetricsCommand(path string) string {
	return nemoclawmetrics.RemoteReadCommand(path)
}

func remoteReadFailureDiagnosticsCommand(stateDir string) string {
	return fmt.Sprintf(`state_dir=%s
case "$state_dir" in
  "~") state_dir="$HOME" ;;
  "~/"*) state_dir="$HOME/${state_dir#~/}" ;;
esac
failure_dir=""
try_failure_dir() {
  candidate_state_dir="$1"
  [ -n "$candidate_state_dir" ] || return 0
  case "$candidate_state_dir" in
    "~") candidate_state_dir="$HOME" ;;
    "~/"*) candidate_state_dir="$HOME/${candidate_state_dir#~/}" ;;
  esac
  if [ -d "$candidate_state_dir/failure-artifacts" ]; then
    failure_dir="$candidate_state_dir/failure-artifacts"
  fi
}
try_failure_dir "$state_dir"
try_failure_dir "$HOME/.dante/nemoclaw"
try_failure_dir "/home/$(id -un 2>/dev/null || true)/.dante/nemoclaw"
try_failure_dir "/root/.dante/nemoclaw"
if [ -z "$failure_dir" ]; then
  for candidate_failure_dir in /home/*/.dante/nemoclaw/failure-artifacts /root/.dante/nemoclaw/failure-artifacts; do
    if [ -d "$candidate_failure_dir" ]; then
      failure_dir="$candidate_failure_dir"
      break
    fi
  done
fi
if [ ! -d "$failure_dir" ]; then
  exit 0
fi
printf 'DANTE_FAILURE_DIAGNOSTICS_ROOT=%%s\n' "$failure_dir"
find "$failure_dir" -type f | LC_ALL=C sort | while IFS= read -r diagnostic_file; do
  printf '\n===== DANTE_DIAGNOSTIC_FILE %%s =====\n' "$diagnostic_file"
  cat "$diagnostic_file" 2>&1 || true
  printf '\n===== END_DANTE_DIAGNOSTIC_FILE %%s =====\n' "$diagnostic_file"
done
rm -rf "$failure_dir" 2>/dev/null || true`, shellQuote(stateDir))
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
	return "", fmt.Errorf("hostname is required; set tasks.deploy-nemoclaw.hostname or ssh.ip_address, or run provision-nemoclaw-vm before deploy-nemoclaw")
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

func (t Task) normalizedInferenceProvider() string {
	provider := strings.ToLower(strings.TrimSpace(t.conf.InferenceProvider))
	switch provider {
	case "auto", "runtime", "runtime-auto":
		return "auto"
	case "", "nvidia", "nvidia-endpoints", "nvidia-prod":
		return "nvidia"
	case "ollama", "local-ollama":
		return "ollama"
	case "vllm", "local-vllm":
		return "vllm"
	case "custom", "compatible", "compatible-endpoint", "openai-compatible":
		return "custom"
	case "routed", "router", "model-router":
		return "routed"
	case "nim", "local-nim":
		return "nim"
	case "install-vllm", "managed-vllm":
		return "install-vllm"
	case "native-vllm", "experimental-vllm":
		return "native-vllm"
	default:
		return provider
	}
}

func (t Task) inferenceProviderSupported() bool {
	switch t.normalizedInferenceProvider() {
	case "auto", "nvidia", "ollama", "vllm", "custom", "routed", "nim", "install-vllm", "native-vllm":
		return true
	default:
		return false
	}
}

func (t Task) requiresNVIDIAAPIKey() bool {
	switch t.normalizedInferenceProvider() {
	case "nvidia", "routed":
		return true
	default:
		return false
	}
}

func (t Task) ollamaRequireToolsEnvValue() string {
	if t.normalizedInferenceProvider() != "ollama" {
		return ""
	}
	if boolValueWithDefault(t.conf.OllamaRequireTools, true) {
		return "1"
	}
	return "0"
}

func (t *Task) applyAutoInferenceProviderFromResults(r tasks.WorkflowResults) {
	if t.normalizedInferenceProvider() != "auto" {
		return
	}
	provider, source := t.inferRuntimeProviderForAuto(r)
	if provider == "" {
		// Auto mode is meant to make provider-specific workflows self-contained,
		// but a raw deploy-nemoclaw workflow has no preceding runtime task to
		// inspect. Keep the workspace default practical by falling back to
		// Ollama, which matches the lightweight local-provider path used by the
		// NemoClaw workspaces.
		provider = "ollama"
		source = "default"
	}
	t.conf.InferenceProvider = provider
	log.Notice("Auto-selected NemoClaw inference provider", "provider", provider, "source", source)
}

func (t Task) inferRuntimeProviderForAuto(r tasks.WorkflowResults) (string, string) {
	if provider := t.runtimeProviderBeforeDeployNemoclaw(); provider != "" {
		return provider, "workflow"
	}
	if r.DeployOllama != nil && r.DeployVllm == nil && r.DeployNim == nil {
		return "ollama", "deploy-ollama result"
	}
	if r.DeployVllm != nil && r.DeployOllama == nil && r.DeployNim == nil {
		return "vllm", "deploy-vllm result"
	}
	if r.DeployNim != nil && r.DeployOllama == nil && r.DeployVllm == nil {
		return "nim", "deploy-nim result"
	}
	return "", ""
}

func (t Task) runtimeProviderBeforeDeployNemoclaw() string {
	workflowName := strings.TrimSpace(t.workflowConf.WorkflowName)
	if workflowName == "" {
		return ""
	}
	var provider string
	for _, invocation := range t.workflowConf.Workflows[workflowName] {
		if invocation.Name == TaskName {
			return provider
		}
		switch invocation.Name {
		case "deploy-ollama":
			provider = "ollama"
		case "deploy-vllm":
			provider = "vllm"
		case "deploy-nim":
			provider = "nim"
		}
	}
	return ""
}

func (t *Task) applyInferenceDefaultsFromResults(r tasks.WorkflowResults) {
	switch t.normalizedInferenceProvider() {
	case "vllm":
		if r.DeployVllm == nil {
			return
		}
		endpointURL := strings.TrimSpace(t.conf.InferenceEndpointURL)
		if endpointURL == "" {
			if isWildcardListenHost(r.DeployVllm.ListenHost) {
				t.conf.InferenceEndpointURL = t.localSandboxOpenAIBaseURL(r.DeployVllm.Port, r.DeployVllm.OpenAIBaseURL)
			} else {
				// vLLM can remain bound to host loopback for older configs. In
				// that case OpenClaw needs a sandbox-reachable Dante proxy URL.
				t.conf.InferenceEndpointURL = t.configureLocalInferenceProxy("vllm", r.DeployVllm.OpenAIBaseURL, r.DeployVllm.Port)
			}
		} else if shouldRewriteLocalEndpointForSandbox(endpointURL, r.DeployVllm.ListenHost, r.DeployVllm.Port) {
			t.conf.InferenceEndpointURL = t.localSandboxOpenAIBaseURL(endpointPort(endpointURL, r.DeployVllm.Port), endpointURL)
		}
		if strings.TrimSpace(t.conf.InferenceModel) == "" {
			t.conf.InferenceModel = stringProviderArg(r.DeployVllm.VLLMArgs, "model")
		}
	case "nim":
		if r.DeployNim == nil {
			return
		}
		endpointURL := strings.TrimSpace(t.conf.InferenceEndpointURL)
		if endpointURL == "" {
			if isWildcardListenHost(r.DeployNim.ListenHost) {
				t.conf.InferenceEndpointURL = t.localSandboxOpenAIBaseURL(r.DeployNim.Port, r.DeployNim.OpenAIBaseURL)
			} else {
				// deploy-nim reports the host-facing URL used by host-side smoke
				// tests and AIPerf. When NIM is loopback-bound, use a Dante proxy
				// so OpenClaw's sandbox-side provider can still reach it.
				t.conf.InferenceEndpointURL = t.configureLocalInferenceProxy("nim", r.DeployNim.OpenAIBaseURL, r.DeployNim.Port)
			}
		} else if shouldRewriteLocalEndpointForSandbox(endpointURL, r.DeployNim.ListenHost, r.DeployNim.Port) {
			t.conf.InferenceEndpointURL = t.localSandboxOpenAIBaseURL(endpointPort(endpointURL, r.DeployNim.Port), endpointURL)
		}
		if strings.TrimSpace(t.conf.InferenceModel) == "" {
			t.conf.InferenceModel = r.DeployNim.ModelName
		}
	case "ollama":
		if r.DeployOllama == nil {
			return
		}
		endpointURL := strings.TrimSpace(t.conf.InferenceEndpointURL)
		if endpointURL == "" {
			if isWildcardListenHost(r.DeployOllama.ListenHost) {
				t.conf.InferenceEndpointURL = t.localSandboxBaseURL(r.DeployOllama.Port, r.DeployOllama.NativeBaseURL)
			} else {
				t.conf.InferenceEndpointURL = r.DeployOllama.NativeBaseURL
			}
		} else if shouldRewriteLocalEndpointForSandbox(endpointURL, r.DeployOllama.ListenHost, r.DeployOllama.Port) {
			t.conf.InferenceEndpointURL = t.localSandboxBaseURL(endpointPort(endpointURL, r.DeployOllama.Port), endpointURL)
		}
		if strings.TrimSpace(t.conf.InferenceModel) == "" && len(r.DeployOllama.PreloadModels) > 0 {
			t.conf.InferenceModel = r.DeployOllama.PreloadModels[0]
		}
	}
}

func (t *Task) configureLocalInferenceProxy(provider, targetBaseURL string, fallbackPort int) string {
	targetBaseURL = strings.TrimSpace(targetBaseURL)
	if targetBaseURL == "" {
		return t.localSandboxOpenAIBaseURL(fallbackPort, targetBaseURL)
	}
	if !boolValueWithDefault(t.conf.InferenceProxyEnabled, true) {
		return targetBaseURL
	}
	targetHost, targetPort, endpointPath, ok := localInferenceTarget(targetBaseURL, fallbackPort)
	if !ok {
		return t.localSandboxOpenAIBaseURL(fallbackPort, targetBaseURL)
	}
	proxyPort := t.conf.InferenceProxyPort
	if proxyPort <= 0 {
		proxyPort = derivedInferenceProxyPort(targetPort)
	}
	if proxyPort <= 0 || proxyPort > 65535 {
		return targetBaseURL
	}
	proxyHost := firstNonEmpty(t.conf.InferenceProxyHost, defaultInferenceProxyHost)
	bindHost := firstNonEmpty(t.conf.InferenceProxyBindHost, defaultInferenceProxyBindHost)
	endpointURL := sandboxProxyURL(proxyHost, proxyPort, endpointPath, targetBaseURL)
	t.inferenceProxy = inferenceProxyConfig{
		Enabled:     true,
		Provider:    provider,
		BindHost:    bindHost,
		EndpointURL: endpointURL,
		TargetHost:  targetHost,
		TargetPort:  targetPort,
		ProxyHost:   proxyHost,
		ProxyPort:   proxyPort,
	}
	t.setLocalInferencePolicyOverride(proxyHost, proxyPort)
	return endpointURL
}

func (t *Task) localSandboxBaseURL(port int, fallback string) string {
	port = endpointPort(fallback, port)
	endpointURL := sandboxHostBaseURLWithHost(firstNonEmpty(t.conf.InferenceProxyHost, defaultInferenceProxyHost), port, fallback)
	t.setLocalInferencePolicyOverride(firstNonEmpty(t.conf.InferenceProxyHost, defaultInferenceProxyHost), port)
	return endpointURL
}

func (t *Task) localSandboxOpenAIBaseURL(port int, fallback string) string {
	port = endpointPort(fallback, port)
	endpointURL := sandboxHostOpenAIBaseURLWithHost(firstNonEmpty(t.conf.InferenceProxyHost, defaultInferenceProxyHost), port, fallback)
	t.setLocalInferencePolicyOverride(firstNonEmpty(t.conf.InferenceProxyHost, defaultInferenceProxyHost), port)
	return endpointURL
}

func (t *Task) setLocalInferencePolicyOverride(host string, port int) {
	if port <= 0 || port > 65535 {
		return
	}
	t.inferencePolicyOverride = inferencePolicyOverrideConfig{
		Enabled: true,
		Host:    firstNonEmpty(host, defaultInferenceProxyHost),
		Port:    port,
	}
}

func (t *Task) applyLocalInferencePolicyOverrideFromEndpoint(rawURL string) {
	host, port, _, ok := localInferenceTarget(rawURL, 0)
	if !ok {
		return
	}
	policyHost := firstNonEmpty(t.conf.InferenceProxyHost, defaultInferenceProxyHost)
	if !strings.EqualFold(host, policyHost) {
		return
	}
	t.setLocalInferencePolicyOverride(policyHost, port)
}

func (t Task) resolveInferenceEndpointSource(r tasks.WorkflowResults) string {
	if strings.TrimSpace(t.conf.InferenceEndpointURL) != "" {
		return "explicit_config"
	}
	switch t.normalizedInferenceProvider() {
	case "vllm":
		if r.DeployVllm != nil {
			return "local-vllm provider"
		}
		return "provider_default"
	case "nim":
		if r.DeployNim != nil && strings.TrimSpace(r.DeployNim.OpenAIBaseURL) != "" {
			return "deploy-nim result"
		}
		return "provider_default"
	case "ollama":
		if r.DeployOllama != nil && strings.TrimSpace(r.DeployOllama.NativeBaseURL) != "" {
			return "deploy-ollama result"
		}
		return "provider_default"
	case "custom":
		return "missing_explicit_config"
	default:
		return "provider_default"
	}
}

func (t Task) nemoclawInferenceEnv() nemoclawInferenceEnv {
	provider := t.normalizedInferenceProvider()
	env := nemoclawInferenceEnv{
		model:        strings.TrimSpace(t.conf.InferenceModel),
		endpointURL:  strings.TrimSpace(t.conf.InferenceEndpointURL),
		preferredAPI: strings.TrimSpace(t.conf.InferencePreferredAPI),
	}

	switch provider {
	case "auto":
		env.configError = "inference_provider auto could not be resolved before rendering deploy script"
	case "nvidia":
		// Preserve the upstream installer's default NVIDIA Endpoints behavior.
	case "ollama":
		env.provider = "ollama"
		if env.endpointURL == "" {
			env.endpointURL = defaultOllamaEndpointURL
		}
		env.yes = "1"
		if env.model == "" {
			env.configError = "inference_model is required when inference_provider is ollama"
		}
	case "vllm":
		if env.endpointURL == "" {
			env.provider = "vllm"
			env.experimental = "1"
		} else {
			env.provider = "custom"
			env.compatibleAPIKey = compatibleAPIKeyOrDefault(t.conf.CompatibleAPIKey)
			if env.preferredAPI == "" {
				env.preferredAPI = defaultCompatibleAPI
			}
			if env.model == "" {
				env.configError = "inference_model is required when inference_provider is vllm with an explicit endpoint"
			}
		}
	case "custom":
		env.provider = "custom"
		env.compatibleAPIKey = compatibleAPIKeyOrDefault(t.conf.CompatibleAPIKey)
		if env.preferredAPI == "" {
			env.preferredAPI = defaultCompatibleAPI
		}
		if env.endpointURL == "" {
			env.configError = "inference_endpoint_url is required when inference_provider is custom"
		} else if env.model == "" {
			env.configError = "inference_model is required when inference_provider is custom"
		}
	case "routed":
		env.provider = "routed"
	case "nim":
		if env.endpointURL != "" {
			env.provider = "custom"
			env.compatibleAPIKey = compatibleAPIKeyOrDefault(t.conf.CompatibleAPIKey)
			if env.preferredAPI == "" {
				env.preferredAPI = defaultCompatibleAPI
			}
			if env.model == "" {
				env.configError = "inference_model is required when inference_provider is nim with a local endpoint"
			}
		} else {
			env.provider = "nim"
			env.experimental = "1"
		}
	case "install-vllm":
		env.provider = "install-vllm"
		env.experimental = "1"
	case "native-vllm":
		env.provider = "vllm"
		env.experimental = "1"
	default:
		env.configError = fmt.Sprintf("unsupported inference_provider %q", strings.TrimSpace(t.conf.InferenceProvider))
	}

	return env
}

func sandboxHostOpenAIBaseURL(port int, fallback string) string {
	return sandboxHostOpenAIBaseURLWithHost(defaultInferenceProxyHost, port, fallback)
}

func sandboxHostBaseURLWithHost(host string, port int, fallback string) string {
	if port > 0 && port <= 65535 {
		return fmt.Sprintf("http://%s:%d", firstNonEmpty(host, defaultInferenceProxyHost), port)
	}
	return strings.TrimSpace(fallback)
}

func sandboxHostOpenAIBaseURLWithHost(host string, port int, fallback string) string {
	if port > 0 && port <= 65535 {
		return fmt.Sprintf("http://%s:%d/v1", firstNonEmpty(host, defaultInferenceProxyHost), port)
	}
	return strings.TrimSpace(fallback)
}

func endpointPort(rawURL string, fallbackPort int) int {
	if fallbackPort > 0 && fallbackPort <= 65535 {
		return fallbackPort
	}
	_, port, _, ok := localInferenceTarget(rawURL, fallbackPort)
	if !ok {
		return fallbackPort
	}
	return port
}

func shouldRewriteLocalEndpointForSandbox(rawURL, listenHost string, runtimePort int) bool {
	if !isWildcardListenHost(listenHost) {
		return false
	}
	host, port, _, ok := localInferenceTarget(rawURL, runtimePort)
	if !ok || !isLoopbackHost(host) {
		return false
	}
	return runtimePort <= 0 || port == runtimePort
}

func isWildcardListenHost(host string) bool {
	switch strings.TrimSpace(host) {
	case "0.0.0.0", "::", "[::]":
		return true
	default:
		return false
	}
}

func isLoopbackHost(host string) bool {
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func localInferenceTarget(rawURL string, fallbackPort int) (string, int, string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed == nil {
		return "", 0, "", false
	}
	host := parsed.Hostname()
	if host == "" {
		return "", 0, "", false
	}
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	port := fallbackPort
	if parsed.Port() != "" {
		parsedPort, err := strconv.Atoi(parsed.Port())
		if err != nil {
			return "", 0, "", false
		}
		port = parsedPort
	}
	if port <= 0 || port > 65535 {
		return "", 0, "", false
	}
	path := parsed.EscapedPath()
	if path == "" {
		path = "/"
	}
	return host, port, path, true
}

func derivedInferenceProxyPort(targetPort int) int {
	if targetPort > 0 && targetPort+10000 <= 65535 {
		return targetPort + 10000
	}
	return targetPort
}

func sandboxProxyURL(host string, port int, path string, fallback string) string {
	host = firstNonEmpty(host, defaultInferenceProxyHost)
	if port <= 0 || port > 65535 {
		return strings.TrimSpace(fallback)
	}
	if strings.TrimSpace(path) == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return fmt.Sprintf("http://%s:%d%s", host, port, path)
}

func stringProviderArg(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	value, ok := args[key]
	if !ok {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

// publicDashboardForwardEnabled keeps nil config pointers distinct from an explicit false value.
func (t Task) publicDashboardForwardEnabled() bool {
	return t.conf.PublicDashboardForward != nil && *t.conf.PublicDashboardForward
}

func (t Task) sandboxGPUEnvValue() string {
	if t.conf.SandboxGPU != nil && !*t.conf.SandboxGPU {
		return "0"
	}
	return ""
}

// dashboardURL reports the URL Dante should surface after deploy based on the forwarding mode.
func (t Task) dashboardURL() string {
	if t.publicDashboardForwardEnabled() {
		return "http://" + t.conf.Hostname + ":18789/"
	}
	return "http://127.0.0.1:18789/"
}

func (t Task) dashboardURLFromOutput(output string) string {
	lines := strings.Split(output, "\n")
	for _, marker := range []string{"NemoClaw install completed", "NemoClaw deploy completed", "OpenClaw UI URL:"} {
		for i := len(lines) - 1; i >= 0; i-- {
			line := lines[i]
			if !strings.Contains(line, marker) {
				continue
			}
			if url, ok := extractDashboardURL(line); ok {
				return url
			}
		}
	}
	return t.dashboardURL()
}

func (t Task) dashboardLinkURLFromOutput(output string) string {
	lines := strings.Split(output, "\n")
	for _, marker := range []string{"OpenClaw UI URL:", "NemoClaw install completed", "NemoClaw deploy completed"} {
		for i := len(lines) - 1; i >= 0; i-- {
			line := lines[i]
			if !strings.Contains(line, marker) {
				continue
			}
			if url, ok := extractDashboardURLWithFragment(line); ok {
				return url
			}
		}
	}
	return t.dashboardURLFromOutput(output)
}

func extractDashboardURL(line string) (string, bool) {
	return extractDashboardURLValue(line, false)
}

func extractDashboardURLWithFragment(line string) (string, bool) {
	return extractDashboardURLValue(line, true)
}

func extractDashboardURLValue(line string, keepFragment bool) (string, bool) {
	url := dashboardURLPattern.FindString(line)
	if url == "" {
		return "", false
	}
	url = strings.TrimRight(url, ".,;")
	fragment := ""
	if tokenIndex := strings.Index(url, "#"); tokenIndex >= 0 {
		if keepFragment {
			fragment = url[tokenIndex:]
		}
		url = url[:tokenIndex]
	}
	if !strings.HasSuffix(url, "/") {
		url += "/"
	}
	return url + fragment, true
}

func dashboardPortFromURL(rawURL string) int {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed == nil {
		return 0
	}
	if parsed.Port() != "" {
		port, err := strconv.Atoi(parsed.Port())
		if err == nil && port > 0 && port <= 65535 {
			return port
		}
		return 0
	}
	_, portString, err := net.SplitHostPort(parsed.Host)
	if err == nil {
		port, err := strconv.Atoi(portString)
		if err == nil && port > 0 && port <= 65535 {
			return port
		}
	}
	switch parsed.Scheme {
	case "http":
		return 80
	case "https":
		return 443
	default:
		return 0
	}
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

func (t Task) policyPresets() string {
	presets := strings.TrimSpace(t.conf.PolicyPresets)
	if presets == "" {
		return defaultPolicyPresets
	}
	return presets
}

// buildDeployScript renders the remote NemoClaw host install transaction that runs over SSH.
func (t Task) buildDeployScript() string {
	inferenceEnv := t.nemoclawInferenceEnv()
	t.applyLocalInferencePolicyOverrideFromEndpoint(inferenceEnv.endpointURL)
	openClawOTELCollectorConfigB64 := base64.StdEncoding.EncodeToString([]byte(t.openClawOTELCollectorConfig()))
	var script strings.Builder
	script.WriteString("#!/usr/bin/env bash\n")
	script.WriteString("set -euo pipefail\n")
	script.WriteString(userservice.SudoScript)
	script.WriteString(sandbox.LookupScript)
	script.WriteString(gateway.RestartScript)
	script.WriteString(gateway.ManagedRestartScript)
	script.WriteString(hostcli.CleanupScript)
	script.WriteString(cache.LifecycleScript)
	script.WriteString(userservice.LifecycleScript)
	script.WriteString(recovery.Script)
	script.WriteString(dockerdaemon.ReloadScript)
	script.WriteString("export DEBIAN_FRONTEND=noninteractive\n")
	script.WriteString("BOOT_RECOVERY=" + boolToShell(t.conf.BootRecovery, true) + "\n")
	// Serialize the resolved configuration into the remote shell transaction up
	// front so every later branch reads from explicit shell variables instead of
	// re-embedding Go values throughout the script.
	script.WriteString("STATE_DIR=" + shellQuote(normalizeRemoteStateDir(t.conf.StateDir)) + "\n")
	script.WriteString("INSTALL_DIR=" + shellQuote(normalizeRemoteInstallDir(t.conf.InstallDir)) + "\n")
	script.WriteString("REPO_URL=" + shellQuote(t.conf.RepoURL) + "\n")
	script.WriteString("REPO_REF=" + shellQuote(t.conf.NemoclawRepoRef) + "\n")
	script.WriteString("NEMOCLAW_CREDENTIALS_JSON_B64=" + shellQuote(base64.StdEncoding.EncodeToString([]byte(t.nemoclawCredentialsJSON))) + "\n")
	script.WriteString("SANDBOX_NAME=" + shellQuote(t.conf.SandboxName) + "\n")
	script.WriteString("POLICY_ANSWER=" + shellQuote(t.conf.PolicyAnswer) + "\n")
	script.WriteString("NEMOCLAW_POLICY_PRESETS_VALUE=" + shellQuote(t.policyPresets()) + "\n")
	script.WriteString("OPENCLAW_RESTART_APPROVAL_TIMEOUT_SECONDS=" + strconv.Itoa(t.openClawRestartApprovalTimeoutSeconds()) + "\n")
	script.WriteString("OPENCLAW_CLI_ADMIN_POLICY=" + shellQuote(t.conf.OpenClawCLIAdminPolicy) + "\n")
	script.WriteString("INSTALL_TIMEOUT_SECONDS=" + strconv.Itoa(t.installTimeoutSeconds()) + "\n")
	script.WriteString("ONBOARD_SESSION_MODE=" + shellQuote(t.onboardSessionMode()) + "\n")
	script.WriteString("TARGET_USER=" + shellQuote(t.conf.User) + "\n")
	script.WriteString("ACCESS_HOST=" + shellQuote(t.conf.Hostname) + "\n")
	script.WriteString("DASHBOARD_TARGET_PORT=18789\n")
	if t.publicDashboardForwardEnabled() {
		script.WriteString("PUBLIC_DASHBOARD_FORWARD=true\n")
	} else {
		script.WriteString("PUBLIC_DASHBOARD_FORWARD=false\n")
	}
	script.WriteString("SUDO_PASSWORD=" + shellQuote(t.conf.SudoPassword) + "\n")
	script.WriteString("NVIDIA_API_KEY=" + shellQuote(t.conf.NVIDIAAPIKey) + "\n")
	script.WriteString("NEMOCLAW_PROVIDER_VALUE=" + shellQuote(inferenceEnv.provider) + "\n")
	script.WriteString("NEMOCLAW_PROVIDER_SELECTED=" + shellQuote(t.normalizedInferenceProvider()) + "\n")
	script.WriteString("NEMOCLAW_AGENT_VALUE=" + shellQuote(t.normalizedAgentName()) + "\n")
	script.WriteString("NEMOCLAW_MODEL_VALUE=" + shellQuote(inferenceEnv.model) + "\n")
	script.WriteString("NEMOCLAW_ENDPOINT_URL_VALUE=" + shellQuote(inferenceEnv.endpointURL) + "\n")
	script.WriteString("NEMOCLAW_ENDPOINT_SOURCE=" + shellQuote(t.inferenceEndpointSource) + "\n")
	script.WriteString("NEMOCLAW_SANDBOX_GPU_VALUE=" + shellQuote(t.sandboxGPUEnvValue()) + "\n")
	script.WriteString("NEMOCLAW_OLLAMA_REQUIRE_TOOLS_VALUE=" + shellQuote(t.ollamaRequireToolsEnvValue()) + "\n")
	script.WriteString("COMPATIBLE_API_KEY_VALUE=" + shellQuote(inferenceEnv.compatibleAPIKey) + "\n")
	script.WriteString("NEMOCLAW_PREFERRED_API_VALUE=" + shellQuote(inferenceEnv.preferredAPI) + "\n")
	script.WriteString("NEMOCLAW_EXPERIMENTAL_VALUE=" + shellQuote(inferenceEnv.experimental) + "\n")
	script.WriteString("NEMOCLAW_YES_VALUE=" + shellQuote(inferenceEnv.yes) + "\n")
	if t.openClawOTELEnabled() {
		script.WriteString("OPENCLAW_OTEL_ENABLED=true\n")
	} else {
		script.WriteString("OPENCLAW_OTEL_ENABLED=false\n")
	}
	script.WriteString("OPENCLAW_OTEL_ENDPOINT=" + shellQuote(t.openClawOTELEndpoint()) + "\n")
	script.WriteString("OPENCLAW_OTEL_SERVICE_NAME=" + shellQuote(t.openClawOTELServiceName()) + "\n")
	script.WriteString("OPENCLAW_OTEL_SAMPLE_RATE=" + shellQuote(t.openClawOTELSampleRate()) + "\n")
	script.WriteString("OPENCLAW_OTEL_OUTPUT_DIR_RAW=" + shellQuote(t.openClawOTELCollectorOutputDir()) + "\n")
	script.WriteString("OPENCLAW_OTEL_COLLECTOR_IMAGE=" + shellQuote(t.openClawOTELCollectorImage()) + "\n")
	script.WriteString("OPENCLAW_OTEL_COLLECTOR_CONTAINER_NAME=" + shellQuote(t.openClawOTELCollectorContainerName()) + "\n")
	script.WriteString("OPENCLAW_OTEL_COLLECTOR_LISTEN_HOST=" + shellQuote(t.openClawOTELCollectorListenHost()) + "\n")
	script.WriteString("OPENCLAW_OTEL_COLLECTOR_LISTEN_PORT=" + strconv.Itoa(t.openClawOTELCollectorListenPort()) + "\n")
	script.WriteString("OPENCLAW_OTEL_TRACES_FILE=" + shellQuote(t.openClawOTELTracesFile()) + "\n")
	script.WriteString("OPENCLAW_OTEL_PULL_IMAGE=" + boolToShell(t.conf.OpenClawOTELCollectorPullImage, true) + "\n")
	script.WriteString("OPENCLAW_OTEL_COLLECTOR_CONFIG_B64=" + shellQuote(openClawOTELCollectorConfigB64) + "\n")
	script.WriteString("OPENCLAW_PROVIDER_TIMEOUT_SECONDS=" + strconv.Itoa(t.openClawProviderTimeoutSeconds()) + "\n")
	script.WriteString("OPENCLAW_CONTEXT_WINDOW=" + strconv.Itoa(t.conf.OpenClawContextWindow) + "\n")
	if t.hermesDashboardEnabled() {
		script.WriteString("NEMOCLAW_HERMES_DASHBOARD_VALUE=1\n")
	} else {
		script.WriteString("NEMOCLAW_HERMES_DASHBOARD_VALUE=\n")
	}
	script.WriteString("NEMOCLAW_HERMES_DASHBOARD_PORT_VALUE=" + strconv.Itoa(t.hermesDashboardPort()) + "\n")
	if boolValue(t.conf.HermesDashboardTUI) {
		script.WriteString("NEMOCLAW_HERMES_DASHBOARD_TUI_VALUE=1\n")
	} else {
		script.WriteString("NEMOCLAW_HERMES_DASHBOARD_TUI_VALUE=\n")
	}
	script.WriteString("INFERENCE_CONFIG_ERROR=" + shellQuote(inferenceEnv.configError) + "\n")
	script.WriteString("OPENCLAW_ALLOWED_ORIGINS=" + shellQuote(strings.Join(t.openClawAllowedOrigins(), ",")) + "\n")
	if t.inferenceProxy.Enabled {
		script.WriteString("INFERENCE_PROXY_ENABLED=true\n")
	} else {
		script.WriteString("INFERENCE_PROXY_ENABLED=false\n")
	}
	script.WriteString("INFERENCE_PROXY_PROVIDER=" + shellQuote(t.inferenceProxy.Provider) + "\n")
	script.WriteString("INFERENCE_PROXY_BIND_HOST=" + shellQuote(t.inferenceProxy.BindHost) + "\n")
	script.WriteString("INFERENCE_PROXY_HOST=" + shellQuote(t.inferenceProxy.ProxyHost) + "\n")
	script.WriteString("INFERENCE_PROXY_PORT=" + strconv.Itoa(t.inferenceProxy.ProxyPort) + "\n")
	script.WriteString("INFERENCE_PROXY_TARGET_HOST=" + shellQuote(t.inferenceProxy.TargetHost) + "\n")
	script.WriteString("INFERENCE_PROXY_TARGET_PORT=" + strconv.Itoa(t.inferenceProxy.TargetPort) + "\n")
	script.WriteString("INFERENCE_PROXY_ENDPOINT_URL=" + shellQuote(t.inferenceProxy.EndpointURL) + "\n")
	if t.inferencePolicyOverride.Enabled {
		script.WriteString("LOCAL_INFERENCE_POLICY_OVERRIDE_ENABLED=true\n")
	} else {
		script.WriteString("LOCAL_INFERENCE_POLICY_OVERRIDE_ENABLED=false\n")
	}
	script.WriteString("LOCAL_INFERENCE_POLICY_HOST=" + shellQuote(t.inferencePolicyOverride.Host) + "\n")
	script.WriteString("LOCAL_INFERENCE_POLICY_PORT=" + strconv.Itoa(t.inferencePolicyOverride.Port) + "\n")
	script.WriteString(`
# Remote helpers keep the main flow readable: sudo_cmd centralizes passworded
# and passwordless sudo usage, while require_cmd gates smoke-test prerequisites.

log_step() {
  printf '\n==> %s\n' "$1"
}

require_cmd() {
  command -v "$1" >/dev/null 2>&1 || {
    echo "required command not found: $1" >&2
    exit 1
  }
}

prepare_nemoclaw_checkout() {
  if [ -d "$INSTALL_DIR/.git" ] && [ "$(git -C "$INSTALL_DIR" config --get remote.origin.url)" = "$REPO_URL" ]; then
    # Keep ignored build/dependency artifacts until upstream has verified its
    # installed CLI shims. Removing dist first leaves npm's global links dangling.
    # npm may have created root-owned files during the previous source build.
    sudo_cmd chown -R "$TARGET_USER" "$INSTALL_DIR"
  else
    sudo_cmd rm -rf "$INSTALL_DIR"
    sudo_cmd mkdir -p "$INSTALL_DIR"
    sudo_cmd chown "$TARGET_USER" "$INSTALL_DIR"
    git clone --no-checkout "$REPO_URL" "$INSTALL_DIR"
  fi
  # Fetch explicitly on both paths: clone --branch does not accept commit IDs.
  git -C "$INSTALL_DIR" fetch --force origin "$REPO_REF"
  git -C "$INSTALL_DIR" reset --hard FETCH_HEAD
  git -C "$INSTALL_DIR" clean -fd
}

resolve_nemoclaw_cli() {
  NEMOCLAW_CLI_MODE=""
  NEMOCLAW_CLI_BIN=""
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
  if sudo_cmd sh -c 'command -v nemoclaw >/dev/null 2>&1'; then
    NEMOCLAW_CLI_MODE="sudo"
    NEMOCLAW_CLI_BIN="nemoclaw"
    return 0
  fi
  for candidate in /usr/local/bin/nemoclaw /usr/bin/nemoclaw /root/.local/bin/nemoclaw; do
    if sudo_cmd test -x "$candidate"; then
      NEMOCLAW_CLI_MODE="sudo"
      NEMOCLAW_CLI_BIN="$candidate"
      return 0
    fi
  done
  return 1
}

resolve_root_nemoclaw_cli() {
  NEMOCLAW_CLI_MODE="sudo"
  NEMOCLAW_CLI_BIN=""
  for candidate in /root/.local/bin/nemoclaw /usr/local/bin/nemoclaw /usr/bin/nemoclaw; do
    if sudo_cmd test -x "$candidate"; then
      NEMOCLAW_CLI_BIN="$candidate"
      return 0
    fi
  done
  if sudo_cmd sh -c 'command -v nemoclaw >/dev/null 2>&1'; then
    NEMOCLAW_CLI_BIN="nemoclaw"
    return 0
  fi
  return 1
}

nemoclaw_cmd() {
  case "$NEMOCLAW_CLI_MODE" in
    user)
      "$NEMOCLAW_CLI_BIN" "$@"
      ;;
    sudo)
      sudo_cmd "$NEMOCLAW_CLI_BIN" "$@"
      ;;
    *)
      echo "required command not found: nemoclaw" >&2
      return 127
      ;;
  esac
}

detect_dashboard_port() {
  install_log_path="$1"
  dashboard_port="$(grep -Eo 'Dashboard: http://127[.]0[.]0[.]1:[0-9]+/' "$install_log_path" | tail -n 1 | sed -E 's#.*:([0-9]+)/#\1#' || true)"
  if [ -z "$dashboard_port" ]; then
    dashboard_port="$(grep -Eo 'Port [0-9]+ must be forwarded' "$install_log_path" | tail -n 1 | awk '{print $2}' || true)"
  fi
  case "$dashboard_port" in
    ""|*[!0-9]*) printf '%s\n' "$DASHBOARD_TARGET_PORT" ;;
    *) printf '%s\n' "$dashboard_port" ;;
  esac
}

extract_openclaw_token() {
  printf '%s\n' "$1" | grep -Eo '[A-Za-z0-9._-]{16,}' | tail -n 1 || true
}

onboard_session_file_exists() {
  [ -f "$HOME/.nemoclaw/onboard-session.json" ] && return 0
  sudo_cmd test -f /root/.nemoclaw/onboard-session.json >/dev/null 2>&1
}

should_resume_onboard_after_install_failure() {
  install_log_path="$1"
  case "$ONBOARD_SESSION_MODE" in
    resume)
      ;;
    *)
      return 1
      ;;
  esac

  if grep -Eq 'Previous onboarding session failed|onboard --resume' "$install_log_path" 2>/dev/null; then
    return 0
  fi

  if [ "$ONBOARD_SESSION_MODE" = "resume" ] && onboard_session_file_exists; then
    return 0
  fi

  return 1
}

run_nemoclaw_onboard_resume() {
  resume_log_path="$1"
  {
    printf '\n==> Resuming previous NemoClaw onboarding session\n'
    printf '%s\n' " - installer found a recorded onboarding session; running nemoclaw onboard --resume"
  } | tee -a "$resume_log_path"

  if sudo_cmd test -f /root/.nemoclaw/onboard-session.json >/dev/null 2>&1; then
    if ! resolve_root_nemoclaw_cli; then
      echo "required command not found: root-owned nemoclaw" | tee -a "$resume_log_path" >&2
      return 127
    fi
  elif ! resolve_nemoclaw_cli; then
    echo "required command not found: nemoclaw" | tee -a "$resume_log_path" >&2
    return 127
  fi
  printf '%s\n' " - using NemoClaw CLI via $NEMOCLAW_CLI_MODE path: $NEMOCLAW_CLI_BIN" | tee -a "$resume_log_path"

  case "$NEMOCLAW_CLI_MODE" in
    user)
      env PATH="$HOME/.local/bin:/usr/local/bin:/usr/bin:/bin:$PATH" "${nemoclaw_install_env[@]}" "$NEMOCLAW_CLI_BIN" onboard --resume --non-interactive --yes-i-accept-third-party-software --yes >>"$resume_log_path" 2>&1
      ;;
    sudo)
      sudo_cmd env PATH="/root/.local/bin:/usr/local/bin:/usr/bin:/bin:$PATH" "${nemoclaw_install_env[@]}" "$NEMOCLAW_CLI_BIN" onboard --resume --non-interactive --yes-i-accept-third-party-software --yes >>"$resume_log_path" 2>&1
      ;;
    *)
      echo "required command not found: nemoclaw" | tee -a "$resume_log_path" >&2
      return 127
      ;;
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

capture_openclaw_otel_collector_logs() {
  if [ "${OPENCLAW_OTEL_ENABLED:-false}" != "true" ]; then
    return 0
  fi
  mkdir -p "$OPENCLAW_OTEL_OUTPUT_DIR" || true
  sudo_cmd docker logs "$OPENCLAW_OTEL_COLLECTOR_CONTAINER_NAME" > "$OPENCLAW_OTEL_COLLECTOR_LOG_PATH" 2>&1 || true
  chmod 644 "$OPENCLAW_OTEL_COLLECTOR_LOG_PATH" 2>/dev/null || true
}

openclaw_otel_collector_running() {
  [ "$(sudo_cmd docker inspect -f '{{.State.Running}}' "$OPENCLAW_OTEL_COLLECTOR_CONTAINER_NAME" 2>/dev/null || true)" = "true" ]
}

openclaw_otel_collector_accepts_tcp() {
  if ! command -v python3 >/dev/null 2>&1; then
    return 0
  fi
  python3 - "$OPENCLAW_OTEL_COLLECTOR_LISTEN_HOST" "$OPENCLAW_OTEL_COLLECTOR_LISTEN_PORT" <<'PY'
import socket
import sys

host = sys.argv[1] or "127.0.0.1"
if host in ("0.0.0.0", "::", "[::]"):
    host = "127.0.0.1"
try:
    port = int(sys.argv[2])
except Exception:
    raise SystemExit(1)

try:
    with socket.create_connection((host, port), timeout=2):
        pass
except Exception:
    raise SystemExit(1)
PY
}

write_openclaw_otel_collector_metrics() {
  local status="$1"
  local failure_phase="${2:-}"
  local exit_code="${3:-0}"
  local end_ms
  end_ms="$(now_ms)"
  mkdir -p "$(dirname "$OPENCLAW_OTEL_COLLECTOR_METRICS_PATH")" || true
  if command -v python3 >/dev/null 2>&1; then
    OTEL_METRICS_STATUS="$status" \
    OTEL_FAILURE_PHASE="$failure_phase" \
    OTEL_METRICS_EXIT_CODE="$exit_code" \
    OTEL_START_MS="${OPENCLAW_OTEL_COLLECTOR_START_MS:-$end_ms}" \
    OTEL_END_MS="$end_ms" \
    OTEL_IMAGE="$OPENCLAW_OTEL_COLLECTOR_IMAGE" \
    OTEL_CONTAINER_NAME="$OPENCLAW_OTEL_COLLECTOR_CONTAINER_NAME" \
    OTEL_LISTEN_HOST="$OPENCLAW_OTEL_COLLECTOR_LISTEN_HOST" \
    OTEL_LISTEN_PORT="$OPENCLAW_OTEL_COLLECTOR_LISTEN_PORT" \
    OTEL_ENDPOINT="$OPENCLAW_OTEL_ENDPOINT" \
    OTEL_OUTPUT_DIR="$OPENCLAW_OTEL_OUTPUT_DIR" \
    OTEL_TRACES_FILE="$OPENCLAW_OTEL_TRACES_FILE" \
    OTEL_CONFIG_PATH="$OPENCLAW_OTEL_COLLECTOR_CONFIG_PATH" \
    OTEL_LOG_PATH="$OPENCLAW_OTEL_COLLECTOR_LOG_PATH" \
    python3 - "$OPENCLAW_OTEL_COLLECTOR_METRICS_PATH" <<'PY'
import json
import os
import sys
from pathlib import Path

def as_int(value):
    try:
        return int(value)
    except Exception:
        return 0

status = os.environ.get("OTEL_METRICS_STATUS") or "unknown"
output_dir = Path(os.environ.get("OTEL_OUTPUT_DIR") or "")
metrics = {
    "task": "deploy-nemoclaw",
    "component": "openclaw-otel-collector",
    "status": status,
    "duration_ms": max(0, as_int(os.environ.get("OTEL_END_MS")) - as_int(os.environ.get("OTEL_START_MS"))),
    "collector": {
        "image": os.environ.get("OTEL_IMAGE"),
        "container_name": os.environ.get("OTEL_CONTAINER_NAME"),
        "endpoint": os.environ.get("OTEL_ENDPOINT"),
        "listen_host": os.environ.get("OTEL_LISTEN_HOST"),
        "listen_port": as_int(os.environ.get("OTEL_LISTEN_PORT")),
        "output_dir": str(output_dir),
        "traces_file": str(output_dir / (os.environ.get("OTEL_TRACES_FILE") or "")),
        "config_path": os.environ.get("OTEL_CONFIG_PATH"),
        "logs_file": os.environ.get("OTEL_LOG_PATH"),
    },
}
if status != "success":
    metrics["failure"] = {
        "phase": os.environ.get("OTEL_FAILURE_PHASE"),
        "exit_code": as_int(os.environ.get("OTEL_METRICS_EXIT_CODE")),
    }
with open(sys.argv[1], "w", encoding="utf-8") as fh:
    json.dump(metrics, fh, indent=2, sort_keys=True)
    fh.write("\n")
PY
    chmod 644 "$OPENCLAW_OTEL_COLLECTOR_METRICS_PATH" 2>/dev/null || true
    return
  fi
  cat > "$OPENCLAW_OTEL_COLLECTOR_METRICS_PATH" <<EOF
{"task":"deploy-nemoclaw","component":"openclaw-otel-collector","status":"$status","duration_ms":$(( end_ms - ${OPENCLAW_OTEL_COLLECTOR_START_MS:-$end_ms} ))}
EOF
  chmod 644 "$OPENCLAW_OTEL_COLLECTOR_METRICS_PATH" 2>/dev/null || true
}

start_openclaw_otel_collector() {
  if [ "$OPENCLAW_OTEL_ENABLED" != "true" ]; then
    return 0
  fi
  if [ "${OPENCLAW_OTEL_COLLECTOR_LISTEN_PORT:-0}" -le 0 ]; then
    echo "openclaw_otel_listen_port must be greater than zero" >&2
    write_openclaw_otel_collector_metrics "failed" "validate_config" 1 || true
    return 1
  fi
  require_cmd base64
  mkdir -p "$OPENCLAW_OTEL_OUTPUT_DIR"
  OPENCLAW_OTEL_COLLECTOR_START_MS="$(now_ms)"
  printf '%s\n' " - writing OpenClaw OTEL collector config: $OPENCLAW_OTEL_COLLECTOR_CONFIG_PATH"
  if ! printf '%s' "$OPENCLAW_OTEL_COLLECTOR_CONFIG_B64" | base64 --decode > "$OPENCLAW_OTEL_COLLECTOR_CONFIG_PATH"; then
    write_openclaw_otel_collector_metrics "failed" "write_config" 1 || true
    return 1
  fi
  chmod 644 "$OPENCLAW_OTEL_COLLECTOR_CONFIG_PATH" 2>/dev/null || true
  touch "$OPENCLAW_OTEL_OUTPUT_DIR/$OPENCLAW_OTEL_TRACES_FILE"
  chmod 664 "$OPENCLAW_OTEL_OUTPUT_DIR/$OPENCLAW_OTEL_TRACES_FILE" 2>/dev/null || true

  if ! sudo_cmd docker version >/dev/null 2>&1; then
    echo "docker is required to run the OpenClaw OTEL collector" >&2
    write_openclaw_otel_collector_metrics "failed" "docker_access" 1 || true
    return 1
  fi

  if [ "$OPENCLAW_OTEL_PULL_IMAGE" = "true" ]; then
    printf '%s\n' " - pulling OpenTelemetry collector image: $OPENCLAW_OTEL_COLLECTOR_IMAGE"
    if ! sudo_cmd docker pull "$OPENCLAW_OTEL_COLLECTOR_IMAGE"; then
      write_openclaw_otel_collector_metrics "failed" "pull_image" 1 || true
      return 1
    fi
  fi

  printf '%s\n' " - starting OpenClaw OTEL collector: $OPENCLAW_OTEL_COLLECTOR_LISTEN_HOST:$OPENCLAW_OTEL_COLLECTOR_LISTEN_PORT -> $OPENCLAW_OTEL_OUTPUT_DIR/$OPENCLAW_OTEL_TRACES_FILE"
  sudo_cmd docker rm -f "$OPENCLAW_OTEL_COLLECTOR_CONTAINER_NAME" >/dev/null 2>&1 || true
  collector_uid="$(id -u)"
  collector_gid="$(id -g)"
  if ! sudo_cmd docker run -d \
    --restart unless-stopped \
    --name "$OPENCLAW_OTEL_COLLECTOR_CONTAINER_NAME" \
    --user "${collector_uid}:${collector_gid}" \
    -p "${OPENCLAW_OTEL_COLLECTOR_LISTEN_HOST}:${OPENCLAW_OTEL_COLLECTOR_LISTEN_PORT}:4318" \
    -v "$OPENCLAW_OTEL_OUTPUT_DIR:/otel-output" \
    -v "$OPENCLAW_OTEL_COLLECTOR_CONFIG_PATH:/etc/otelcol-contrib/config.yaml:ro" \
    "$OPENCLAW_OTEL_COLLECTOR_IMAGE" --config /etc/otelcol-contrib/config.yaml >/tmp/openclaw-otel-collector.cid; then
    capture_openclaw_otel_collector_logs
    write_openclaw_otel_collector_metrics "failed" "start_container" 1 || true
    return 1
  fi

  for _ in 1 2 3 4 5 6 7 8 9 10; do
    if ! openclaw_otel_collector_running; then
      capture_openclaw_otel_collector_logs
      write_openclaw_otel_collector_metrics "failed" "container_readiness" 1 || true
      return 1
    fi
    if openclaw_otel_collector_accepts_tcp; then
      capture_openclaw_otel_collector_logs
      write_openclaw_otel_collector_metrics "success" "" 0 || true
      printf '%s\n' " - OpenClaw OTEL collector endpoint for OpenShell: $OPENCLAW_OTEL_ENDPOINT"
      return 0
    fi
    sleep 1
  done

  capture_openclaw_otel_collector_logs
  sudo_cmd docker logs "$OPENCLAW_OTEL_COLLECTOR_CONTAINER_NAME" 2>&1 || true
  write_openclaw_otel_collector_metrics "failed" "container_readiness" 1 || true
  return 1
}

write_deploy_metrics() {
  metrics_status="$1"
  failure_phase="${2:-}"
  exit_code="${3:-0}"
  mkdir -p "$(dirname "$METRICS_PATH")" || true
  if ! command -v python3 >/dev/null 2>&1; then
    deploy_end_ms="$(now_ms)"
    deploy_duration_ms="$(( deploy_end_ms - DEPLOY_START_MS ))"
    if [ "$deploy_duration_ms" -lt 0 ]; then
      deploy_duration_ms=0
    fi
    if [ "$metrics_status" = "success" ]; then
      cat > "$METRICS_PATH" <<EOF
{
  "task": "deploy-nemoclaw",
  "status": "$metrics_status",
  "duration_ms": $deploy_duration_ms,
  "inference": {
    "selected_provider": "$NEMOCLAW_PROVIDER_SELECTED",
    "installer_provider": "${NEMOCLAW_PROVIDER_VALUE:-nvidia-default}",
    "model": "$NEMOCLAW_MODEL_VALUE",
    "endpoint_url": "$NEMOCLAW_ENDPOINT_URL_VALUE",
    "preferred_api": "$NEMOCLAW_PREFERRED_API_VALUE",
    "endpoint_source": "$NEMOCLAW_ENDPOINT_SOURCE",
    "proxy": {
      "enabled": ${INFERENCE_PROXY_ENABLED:-false},
      "provider": "$INFERENCE_PROXY_PROVIDER",
      "endpoint_url": "$INFERENCE_PROXY_ENDPOINT_URL",
      "bind": "$INFERENCE_PROXY_BIND_HOST:$INFERENCE_PROXY_PORT",
      "target": "$INFERENCE_PROXY_TARGET_HOST:$INFERENCE_PROXY_TARGET_PORT"
    },
    "policy_override": {
      "enabled": ${LOCAL_INFERENCE_POLICY_OVERRIDE_ENABLED:-false},
      "host": "$LOCAL_INFERENCE_POLICY_HOST",
      "port": ${LOCAL_INFERENCE_POLICY_PORT:-0}
    }
  },
  "openclaw_otel": {
    "enabled": ${OPENCLAW_OTEL_ENABLED:-false},
    "endpoint": "$OPENCLAW_OTEL_ENDPOINT",
    "service_name": "$OPENCLAW_OTEL_SERVICE_NAME",
    "sample_rate": "$OPENCLAW_OTEL_SAMPLE_RATE",
    "collector": {
      "image": "$OPENCLAW_OTEL_COLLECTOR_IMAGE",
      "container_name": "$OPENCLAW_OTEL_COLLECTOR_CONTAINER_NAME",
      "listen_host": "$OPENCLAW_OTEL_COLLECTOR_LISTEN_HOST",
      "listen_port": ${OPENCLAW_OTEL_COLLECTOR_LISTEN_PORT:-0},
      "output_dir": "$OPENCLAW_OTEL_OUTPUT_DIR",
      "traces_file": "$OPENCLAW_OTEL_OUTPUT_DIR/$OPENCLAW_OTEL_TRACES_FILE",
      "metrics": "$OPENCLAW_OTEL_COLLECTOR_METRICS_PATH",
      "logs_file": "$OPENCLAW_OTEL_COLLECTOR_LOG_PATH"
    }
  },
  "sandbox": {
    "name": "$SANDBOX_NAME",
    "sandbox_gpu": "${NEMOCLAW_SANDBOX_GPU_VALUE:-auto}",
    "dashboard_port": ${DASHBOARD_PORT:-0},
    "dashboard_target_port": ${DASHBOARD_TARGET_PORT:-0},
    "allowed_browser_origin": "${CHAT_UI_URL:-}",
    "installer_verified_dashboard": ${installer_verified_dashboard:-false},
    "dashboard_url": "${dashboard_url:-}"
  }
}
EOF
    else
      cat > "$METRICS_PATH" <<EOF
{
  "task": "deploy-nemoclaw",
  "status": "$metrics_status",
  "duration_ms": $deploy_duration_ms,
  "inference": {
    "selected_provider": "$NEMOCLAW_PROVIDER_SELECTED",
    "installer_provider": "${NEMOCLAW_PROVIDER_VALUE:-nvidia-default}",
    "model": "$NEMOCLAW_MODEL_VALUE",
    "endpoint_url": "$NEMOCLAW_ENDPOINT_URL_VALUE",
    "preferred_api": "$NEMOCLAW_PREFERRED_API_VALUE",
    "endpoint_source": "$NEMOCLAW_ENDPOINT_SOURCE",
    "proxy": {
      "enabled": ${INFERENCE_PROXY_ENABLED:-false},
      "provider": "$INFERENCE_PROXY_PROVIDER",
      "endpoint_url": "$INFERENCE_PROXY_ENDPOINT_URL",
      "bind": "$INFERENCE_PROXY_BIND_HOST:$INFERENCE_PROXY_PORT",
      "target": "$INFERENCE_PROXY_TARGET_HOST:$INFERENCE_PROXY_TARGET_PORT"
    }
  },
  "openclaw_otel": {
    "enabled": ${OPENCLAW_OTEL_ENABLED:-false},
    "endpoint": "$OPENCLAW_OTEL_ENDPOINT",
    "service_name": "$OPENCLAW_OTEL_SERVICE_NAME",
    "sample_rate": "$OPENCLAW_OTEL_SAMPLE_RATE",
    "collector": {
      "image": "$OPENCLAW_OTEL_COLLECTOR_IMAGE",
      "container_name": "$OPENCLAW_OTEL_COLLECTOR_CONTAINER_NAME",
      "listen_host": "$OPENCLAW_OTEL_COLLECTOR_LISTEN_HOST",
      "listen_port": ${OPENCLAW_OTEL_COLLECTOR_LISTEN_PORT:-0},
      "output_dir": "$OPENCLAW_OTEL_OUTPUT_DIR",
      "traces_file": "$OPENCLAW_OTEL_OUTPUT_DIR/$OPENCLAW_OTEL_TRACES_FILE",
      "metrics": "$OPENCLAW_OTEL_COLLECTOR_METRICS_PATH",
      "logs_file": "$OPENCLAW_OTEL_COLLECTOR_LOG_PATH"
    }
  },
  "sandbox": {
    "name": "$SANDBOX_NAME",
    "sandbox_gpu": "${NEMOCLAW_SANDBOX_GPU_VALUE:-auto}",
    "dashboard_port": ${DASHBOARD_PORT:-0},
    "dashboard_target_port": ${DASHBOARD_TARGET_PORT:-0},
    "allowed_browser_origin": "${CHAT_UI_URL:-}",
    "installer_verified_dashboard": ${installer_verified_dashboard:-false},
    "dashboard_url": "${dashboard_url:-}"
  },
  "failure": {
    "phase": "$failure_phase",
    "exit_code": $exit_code,
    "artifacts": {
      "install_log": "$STATE_DIR/failure-artifacts/install.log",
      "install_tail": "$STATE_DIR/failure-artifacts/install.tail.log",
      "openshell_gateway_log_tail": "$STATE_DIR/failure-artifacts/openshell-gateway.tail.log",
      "docker_ps": "$STATE_DIR/failure-artifacts/docker-ps-a.txt",
      "docker_images": "$STATE_DIR/failure-artifacts/docker-images.txt",
      "openshell_sandbox_list": "$STATE_DIR/failure-artifacts/openshell-sandbox-list.txt",
      "openshell_sandbox_get": "$STATE_DIR/failure-artifacts/openshell-sandbox-get.txt",
      "live_sandbox_dir": "$STATE_DIR/failure-artifacts/live-sandbox",
      "live_sandbox_files": "$STATE_DIR/failure-artifacts/live-sandbox-files.txt"
    },
    "recoverability": "Inspect deploy logs and rerun deploy-nemoclaw; the task recreates the checkout and reruns the upstream NemoClaw installer."
  }
}
EOF
    fi
    chmod 644 "$METRICS_PATH" 2>/dev/null || true
    return
  fi
  METRICS_STATUS="$metrics_status" \
  FAILURE_PHASE="$failure_phase" \
  METRICS_EXIT_CODE="$exit_code" \
  DEPLOY_START_MS="$DEPLOY_START_MS" \
  DEPLOY_END_MS="$(now_ms)" \
  NEMOCLAW_PROVIDER_SELECTED="$NEMOCLAW_PROVIDER_SELECTED" \
  NEMOCLAW_PROVIDER_VALUE="$NEMOCLAW_PROVIDER_VALUE" \
  NEMOCLAW_MODEL_VALUE="$NEMOCLAW_MODEL_VALUE" \
  NEMOCLAW_ENDPOINT_URL_VALUE="$NEMOCLAW_ENDPOINT_URL_VALUE" \
  NEMOCLAW_PREFERRED_API_VALUE="$NEMOCLAW_PREFERRED_API_VALUE" \
  NEMOCLAW_ENDPOINT_SOURCE="$NEMOCLAW_ENDPOINT_SOURCE" \
  INFERENCE_PROXY_ENABLED="$INFERENCE_PROXY_ENABLED" \
  INFERENCE_PROXY_PROVIDER="$INFERENCE_PROXY_PROVIDER" \
  INFERENCE_PROXY_ENDPOINT_URL="$INFERENCE_PROXY_ENDPOINT_URL" \
  INFERENCE_PROXY_BIND_HOST="$INFERENCE_PROXY_BIND_HOST" \
  INFERENCE_PROXY_PORT="$INFERENCE_PROXY_PORT" \
  INFERENCE_PROXY_TARGET_HOST="$INFERENCE_PROXY_TARGET_HOST" \
  INFERENCE_PROXY_TARGET_PORT="$INFERENCE_PROXY_TARGET_PORT" \
  LOCAL_INFERENCE_POLICY_OVERRIDE_ENABLED="$LOCAL_INFERENCE_POLICY_OVERRIDE_ENABLED" \
  LOCAL_INFERENCE_POLICY_HOST="$LOCAL_INFERENCE_POLICY_HOST" \
  LOCAL_INFERENCE_POLICY_PORT="$LOCAL_INFERENCE_POLICY_PORT" \
  OPENCLAW_OTEL_ENABLED="$OPENCLAW_OTEL_ENABLED" \
  OPENCLAW_OTEL_ENDPOINT="$OPENCLAW_OTEL_ENDPOINT" \
  OPENCLAW_OTEL_SERVICE_NAME="$OPENCLAW_OTEL_SERVICE_NAME" \
  OPENCLAW_OTEL_SAMPLE_RATE="$OPENCLAW_OTEL_SAMPLE_RATE" \
  OPENCLAW_OTEL_COLLECTOR_IMAGE="$OPENCLAW_OTEL_COLLECTOR_IMAGE" \
  OPENCLAW_OTEL_COLLECTOR_CONTAINER_NAME="$OPENCLAW_OTEL_COLLECTOR_CONTAINER_NAME" \
  OPENCLAW_OTEL_COLLECTOR_LISTEN_HOST="$OPENCLAW_OTEL_COLLECTOR_LISTEN_HOST" \
  OPENCLAW_OTEL_COLLECTOR_LISTEN_PORT="$OPENCLAW_OTEL_COLLECTOR_LISTEN_PORT" \
  OPENCLAW_OTEL_OUTPUT_DIR="$OPENCLAW_OTEL_OUTPUT_DIR" \
  OPENCLAW_OTEL_TRACES_FILE="$OPENCLAW_OTEL_TRACES_FILE" \
  OPENCLAW_OTEL_COLLECTOR_METRICS_PATH="$OPENCLAW_OTEL_COLLECTOR_METRICS_PATH" \
  OPENCLAW_OTEL_COLLECTOR_LOG_PATH="$OPENCLAW_OTEL_COLLECTOR_LOG_PATH" \
  NEMOCLAW_SANDBOX_GPU_VALUE="$NEMOCLAW_SANDBOX_GPU_VALUE" \
  SANDBOX_NAME="$SANDBOX_NAME" \
  SANDBOX_ID="${sandbox_id:-}" \
  DASHBOARD_PORT="${DASHBOARD_PORT:-}" \
  DASHBOARD_TARGET_PORT="${DASHBOARD_TARGET_PORT:-}" \
  CHAT_UI_URL="${CHAT_UI_URL:-}" \
  INSTALLER_VERIFIED_DASHBOARD="${installer_verified_dashboard:-false}" \
  DASHBOARD_URL="${dashboard_url:-}" \
  STATE_DIR="$STATE_DIR" \
  python3 - "$METRICS_PATH" <<'PY'
import json
import os
import sys
from pathlib import Path

def as_int(value):
    try:
        return int(value)
    except Exception:
        return 0

start = as_int(os.environ.get("DEPLOY_START_MS"))
end = as_int(os.environ.get("DEPLOY_END_MS"))
status = os.environ.get("METRICS_STATUS")
state_dir = Path(os.environ.get("STATE_DIR") or "")
failure_dir = state_dir / "failure-artifacts"
metrics = {
    "task": "deploy-nemoclaw",
    "status": status,
    "duration_ms": max(0, end - start),
    "inference": {
        "selected_provider": os.environ.get("NEMOCLAW_PROVIDER_SELECTED"),
        "installer_provider": os.environ.get("NEMOCLAW_PROVIDER_VALUE") or "nvidia-default",
        "model": os.environ.get("NEMOCLAW_MODEL_VALUE"),
        "endpoint_url": os.environ.get("NEMOCLAW_ENDPOINT_URL_VALUE"),
        "preferred_api": os.environ.get("NEMOCLAW_PREFERRED_API_VALUE"),
        "endpoint_source": os.environ.get("NEMOCLAW_ENDPOINT_SOURCE"),
        "proxy": {
            "enabled": os.environ.get("INFERENCE_PROXY_ENABLED") == "true",
            "provider": os.environ.get("INFERENCE_PROXY_PROVIDER"),
            "endpoint_url": os.environ.get("INFERENCE_PROXY_ENDPOINT_URL"),
            "bind": "%s:%s" % (os.environ.get("INFERENCE_PROXY_BIND_HOST") or "", os.environ.get("INFERENCE_PROXY_PORT") or ""),
            "target": "%s:%s" % (os.environ.get("INFERENCE_PROXY_TARGET_HOST") or "", os.environ.get("INFERENCE_PROXY_TARGET_PORT") or ""),
        },
        "policy_override": {
            "enabled": os.environ.get("LOCAL_INFERENCE_POLICY_OVERRIDE_ENABLED") == "true",
            "host": os.environ.get("LOCAL_INFERENCE_POLICY_HOST"),
            "port": as_int(os.environ.get("LOCAL_INFERENCE_POLICY_PORT")),
        },
    },
    "openclaw_otel": {
        "enabled": os.environ.get("OPENCLAW_OTEL_ENABLED") == "true",
        "endpoint": os.environ.get("OPENCLAW_OTEL_ENDPOINT"),
        "service_name": os.environ.get("OPENCLAW_OTEL_SERVICE_NAME"),
        "sample_rate": os.environ.get("OPENCLAW_OTEL_SAMPLE_RATE"),
        "collector": {
            "image": os.environ.get("OPENCLAW_OTEL_COLLECTOR_IMAGE"),
            "container_name": os.environ.get("OPENCLAW_OTEL_COLLECTOR_CONTAINER_NAME"),
            "listen_host": os.environ.get("OPENCLAW_OTEL_COLLECTOR_LISTEN_HOST"),
            "listen_port": as_int(os.environ.get("OPENCLAW_OTEL_COLLECTOR_LISTEN_PORT")),
            "output_dir": os.environ.get("OPENCLAW_OTEL_OUTPUT_DIR"),
            "traces_file": str(Path(os.environ.get("OPENCLAW_OTEL_OUTPUT_DIR") or "") / (os.environ.get("OPENCLAW_OTEL_TRACES_FILE") or "")),
            "metrics": os.environ.get("OPENCLAW_OTEL_COLLECTOR_METRICS_PATH"),
            "logs_file": os.environ.get("OPENCLAW_OTEL_COLLECTOR_LOG_PATH"),
        },
    },
    "sandbox": {
        "name": os.environ.get("SANDBOX_NAME"),
        "id": os.environ.get("SANDBOX_ID") or None,
        "sandbox_gpu": os.environ.get("NEMOCLAW_SANDBOX_GPU_VALUE") or "auto",
        "dashboard_port": as_int(os.environ.get("DASHBOARD_PORT")),
        "dashboard_target_port": as_int(os.environ.get("DASHBOARD_TARGET_PORT")),
        "allowed_browser_origin": os.environ.get("CHAT_UI_URL"),
        "installer_verified_dashboard": os.environ.get("INSTALLER_VERIFIED_DASHBOARD") == "true",
        "dashboard_url": os.environ.get("DASHBOARD_URL") or None,
    },
}
if status != "success":
    artifacts = {}
    for key, filename in {
        "install_log": "install.log",
        "install_tail": "install.tail.log",
        "openshell_gateway_log_tail": "openshell-gateway.tail.log",
        "docker_ps": "docker-ps-a.txt",
        "docker_images": "docker-images.txt",
        "openshell_sandbox_list": "openshell-sandbox-list.txt",
        "openshell_sandbox_get": "openshell-sandbox-get.txt",
        "live_sandbox_dir": "live-sandbox",
        "live_sandbox_files": "live-sandbox-files.txt",
    }.items():
        path = failure_dir / filename
        if path.exists():
            artifacts[key] = str(path)
    metrics["failure"] = {
        "phase": os.environ.get("FAILURE_PHASE"),
        "exit_code": as_int(os.environ.get("METRICS_EXIT_CODE")),
        "artifacts": artifacts,
        "recoverability": "Inspect deploy logs and rerun deploy-nemoclaw; the task recreates the checkout and reruns the upstream NemoClaw installer.",
    }
with open(sys.argv[1], "w", encoding="utf-8") as fh:
    json.dump(metrics, fh, indent=2, sort_keys=True)
    fh.write("\n")
PY
  chmod 644 "$METRICS_PATH" 2>/dev/null || true
}

write_minimal_failure_metrics() {
  exit_code="${1:-1}"
  mkdir -p "$(dirname "$METRICS_PATH")" || true
  cat > "$METRICS_PATH" <<EOF
{
  "task": "deploy-nemoclaw",
  "status": "failed",
  "duration_ms": 0,
  "failure": {
    "phase": "$CURRENT_PHASE",
    "exit_code": $exit_code,
    "artifacts": {
      "failure_dir": "$STATE_DIR/failure-artifacts",
      "live_sandbox_dir": "$STATE_DIR/failure-artifacts/live-sandbox"
    },
    "recoverability": "Inspect deploy logs and rerun deploy-nemoclaw; the task recreates the checkout and reruns the upstream NemoClaw installer."
  }
}
EOF
  chmod 644 "$METRICS_PATH" 2>/dev/null || true
}

sanitize_artifact_name() {
  printf '%s' "$1" | tr -c 'A-Za-z0-9_.-' '_'
}

collect_live_sandbox_artifacts() {
  capture_reason="${1:-sandbox-not-ready}"
  live_dir="$STATE_DIR/failure-artifacts/live-sandbox"
  mkdir -p "$live_dir" || true
  printf '%s\n' "$capture_reason" > "$live_dir/reason.txt" 2>/dev/null || true
  date -Is > "$live_dir/captured-at.txt" 2>/dev/null || true
  sudo_cmd docker ps -a --no-trunc > "$live_dir/docker-ps-a.txt" 2>&1 || true
  sudo_cmd docker ps -a --no-trunc --format '{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Status}}' > "$live_dir/docker-containers.tsv" 2>&1 || true
  sudo_cmd openshell sandbox list > "$live_dir/openshell-sandbox-list.txt" 2>&1 || true
  sudo_cmd openshell sandbox get "$SANDBOX_NAME" > "$live_dir/openshell-sandbox-get.txt" 2>&1 || true
  sudo_cmd sh -c 'if [ -f /root/.local/state/nemoclaw/openshell-docker-gateway/openshell-gateway.log ]; then tail -n 500 /root/.local/state/nemoclaw/openshell-docker-gateway/openshell-gateway.log; else echo "gateway log not found"; fi' > "$live_dir/openshell-gateway.tail.log" 2>&1 || true

  container_table="$live_dir/docker-containers.tsv"
  if [ -s "$container_table" ]; then
    while IFS="$(printf '\t')" read -r container_id container_name container_image container_status; do
      [ -z "$container_id" ] && continue
      container_fingerprint="$(printf '%s %s %s' "$container_name" "$container_image" "$container_status" | tr '[:upper:]' '[:lower:]')"
      case "$container_fingerprint" in
        *nemoclaw*|*openclaw*|*openshell*|*sandbox-from*|*restarting*)
          artifact_label="$(sanitize_artifact_name "${container_name:-$container_id}")"
          sudo_cmd docker inspect "$container_id" > "$live_dir/container-${artifact_label}.inspect.json" 2>&1 || true
          sudo_cmd docker logs --tail 500 "$container_id" > "$live_dir/container-${artifact_label}.logs.txt" 2>&1 || true
          ;;
      esac
    done < "$container_table"
  fi

  find "$live_dir" -maxdepth 1 -type f | sort > "$STATE_DIR/failure-artifacts/live-sandbox-files.txt" 2>/dev/null || true
  printf '%s\n' " - captured live sandbox diagnostics: $live_dir"
}

collect_failure_artifacts() {
  install_log_path="${1:-}"
  failure_dir="$STATE_DIR/failure-artifacts"
  mkdir -p "$failure_dir" || true

  if [ -n "$install_log_path" ] && [ -f "$install_log_path" ]; then
    cp "$install_log_path" "$failure_dir/install.log" || true
    tail -n 300 "$install_log_path" > "$failure_dir/install.tail.log" 2>&1 || true
  fi

  sudo_cmd sh -c 'if [ -f /root/.local/state/nemoclaw/openshell-docker-gateway/openshell-gateway.log ]; then tail -n 500 /root/.local/state/nemoclaw/openshell-docker-gateway/openshell-gateway.log; else echo "gateway log not found"; fi' > "$failure_dir/openshell-gateway.tail.log" 2>&1 || true
  sudo_cmd docker ps -a > "$failure_dir/docker-ps-a.txt" 2>&1 || true
  sudo_cmd docker images --format 'table {{.Repository}}\t{{.Tag}}\t{{.ID}}\t{{.CreatedSince}}\t{{.Size}}' > "$failure_dir/docker-images.txt" 2>&1 || true
  sudo_cmd openshell sandbox list > "$failure_dir/openshell-sandbox-list.txt" 2>&1 || true
  sudo_cmd openshell sandbox get "$SANDBOX_NAME" > "$failure_dir/openshell-sandbox-get.txt" 2>&1 || true
  if [ -d "$failure_dir/live-sandbox" ]; then
    find "$failure_dir/live-sandbox" -maxdepth 1 -type f | sort > "$failure_dir/live-sandbox-files.txt" 2>/dev/null || true
  fi

  printf '\n==> NemoClaw failure diagnostics\n'
  printf '%s\n' " - artifacts directory: $failure_dir"
  [ -f "$failure_dir/install.log" ] && printf '%s\n' " - install log: $failure_dir/install.log"
  [ -f "$failure_dir/openshell-gateway.tail.log" ] && printf '%s\n' " - OpenShell gateway log tail: $failure_dir/openshell-gateway.tail.log"
  [ -f "$failure_dir/docker-ps-a.txt" ] && printf '%s\n' " - Docker container snapshot: $failure_dir/docker-ps-a.txt"
  [ -f "$failure_dir/openshell-sandbox-list.txt" ] && printf '%s\n' " - OpenShell sandbox list: $failure_dir/openshell-sandbox-list.txt"
  [ -d "$failure_dir/live-sandbox" ] && printf '%s\n' " - Live sandbox diagnostics: $failure_dir/live-sandbox"
  if [ -s "$failure_dir/openshell-gateway.tail.log" ]; then
    printf '%s\n' " - OpenShell gateway log tail:"
    tail -n 80 "$failure_dir/openshell-gateway.tail.log" | sed 's/^/   | /'
  fi
}

repair_stale_openshell_docker_gateway() {
  if ! command -v docker >/dev/null 2>&1; then
    return 0
  fi
  if ! sudo_cmd docker info >/dev/null 2>&1; then
    return 0
  fi
  if sudo_cmd docker network inspect openshell-docker >/dev/null 2>&1; then
    return 0
  fi
  stale_gateway_present=false
  if pgrep -f "[o]penshell.*docker.*gateway" >/dev/null 2>&1 || pgrep -f "[o]penshell.*gateway.*${SANDBOX_NAME}" >/dev/null 2>&1; then
    stale_gateway_present=true
  fi
  if sudo_cmd pgrep -f "[o]penshell.*docker.*gateway" >/dev/null 2>&1 || sudo_cmd pgrep -f "[o]penshell.*gateway.*${SANDBOX_NAME}" >/dev/null 2>&1; then
    stale_gateway_present=true
  fi
  if [ -d "$HOME/.local/state/$SANDBOX_NAME/openshell-docker-gateway" ] || [ -d "$HOME/.local/state/nemoclaw/openshell-docker-gateway" ]; then
    stale_gateway_present=true
  fi
  if sudo_cmd test -d "/root/.local/state/$SANDBOX_NAME/openshell-docker-gateway" || sudo_cmd test -d /root/.local/state/nemoclaw/openshell-docker-gateway; then
    stale_gateway_present=true
  fi
  if [ "$stale_gateway_present" != "true" ]; then
    return 0
  fi

  # OpenShell's Docker gateway can outlive a previous failed run while Docker's
  # openshell-docker network has been removed by cleanup or a Docker restart.
  # The upstream installer then "reuses" that stale gateway PID and sandbox
  # creation fails with "network openshell-docker not found". Reset only the
  # NemoClaw/OpenShell gateway state before install.sh so OpenShell recreates a
  # coherent gateway/network pair on this run.
  printf '%s\n' " - OpenShell Docker network openshell-docker is missing; resetting stale OpenShell gateway state"
  if command -v openshell >/dev/null 2>&1; then
    openshell gateway destroy -g "$SANDBOX_NAME" >/dev/null 2>&1 || true
    if [ "$SANDBOX_NAME" != "nemoclaw" ]; then
      openshell gateway destroy -g nemoclaw >/dev/null 2>&1 || true
    fi
  fi
  if sudo_cmd sh -c 'command -v openshell >/dev/null 2>&1'; then
    sudo_cmd openshell gateway destroy -g "$SANDBOX_NAME" >/dev/null 2>&1 || true
    if [ "$SANDBOX_NAME" != "nemoclaw" ]; then
      sudo_cmd openshell gateway destroy -g nemoclaw >/dev/null 2>&1 || true
    fi
  fi
  pkill -f "[o]penshell.*docker.*gateway" >/dev/null 2>&1 || true
  pkill -f "[o]penshell.*gateway.*${SANDBOX_NAME}" >/dev/null 2>&1 || true
  sudo_cmd pkill -f "[o]penshell.*docker.*gateway" >/dev/null 2>&1 || true
  sudo_cmd pkill -f "[o]penshell.*gateway.*${SANDBOX_NAME}" >/dev/null 2>&1 || true
  rm -rf "$HOME/.local/state/$SANDBOX_NAME/openshell-docker-gateway" "$HOME/.local/state/nemoclaw/openshell-docker-gateway" 2>/dev/null || true
  sudo_cmd rm -rf "/root/.local/state/$SANDBOX_NAME/openshell-docker-gateway" /root/.local/state/nemoclaw/openshell-docker-gateway 2>/dev/null || true
}

ensure_docker_default_runtime_runc() {
  if ! command -v docker >/dev/null 2>&1; then
    return 0
  fi
  if ! sudo_cmd docker info >/dev/null 2>&1; then
    return 0
  fi

  # NemoClaw's installer runs a bridge-network preflight using a plain busybox
  # container that does not request a GPU. GPU AMIs frequently ship Docker with
  # "default-runtime": "nvidia", which forces even non-GPU containers through
  # nvidia-container-runtime. On some driver/runtime combinations that path
  # leaves a trivial busybox stuck in "Created" and never started, so the
  # installer's 20s start probe times out (status 143) and fails the whole
  # deploy. Ollama and vLLM are unaffected because they request the nvidia
  # runtime explicitly. Force runc as the default runtime so generic containers
  # start immediately while keeping the nvidia runtime registered for workloads
  # that ask for it by name.
  current_default_runtime="$(sudo_cmd docker info --format '{{.DefaultRuntime}}' 2>/dev/null || true)"
  if [ "$current_default_runtime" = "runc" ]; then
    return 0
  fi

  printf '%s\n' " - Docker default runtime is '${current_default_runtime:-unknown}'; forcing 'runc' so non-GPU preflight containers start promptly"

  if ! command -v python3 >/dev/null 2>&1; then
    printf '%s\n' "python3 is required to update Docker configuration" >&2
    return 1
  fi

  sudo_cmd mkdir -p /etc/docker
  daemon_json_in="$(mktemp)"
  daemon_json_out="$(mktemp)"
  if sudo_cmd test -f /etc/docker/daemon.json; then
    sudo_cmd cat /etc/docker/daemon.json > "$daemon_json_in" 2>/dev/null || : > "$daemon_json_in"
  else
    : > "$daemon_json_in"
  fi

  if ! DOCKER_DAEMON_JSON_IN="$daemon_json_in" python3 - "$daemon_json_out" <<'PY'
import json, os, sys

src = os.environ.get("DOCKER_DAEMON_JSON_IN", "")
out_path = sys.argv[1]

data = {}
try:
    with open(src) as fh:
        text = fh.read().strip()
    if text:
        parsed = json.loads(text)
        if isinstance(parsed, dict):
            data = parsed
except Exception:
    data = {}

data["default-runtime"] = "runc"

with open(out_path, "w") as fh:
    json.dump(data, fh, indent=2)
    fh.write("\n")
PY
  then
    printf '%s\n' "Failed to prepare Docker configuration; leaving it unchanged" >&2
    rm -f "$daemon_json_in" "$daemon_json_out"
    return 1
  fi

  if ! apply_docker_config "$daemon_json_out"; then
    rm -f "$daemon_json_in" "$daemon_json_out"
    return 1
  fi
  rm -f "$daemon_json_in" "$daemon_json_out"


}

prewarm_docker_bridge_network() {
  if ! command -v docker >/dev/null 2>&1; then
    return 0
  fi
  if ! sudo_cmd docker info >/dev/null 2>&1; then
    return 0
  fi

  # Mirror NemoClaw's installer bridge preflight (docker run --rm --network
  # bridge busybox true) but with retries and a longer per-attempt timeout. The
  # first container start after a fresh boot or a Docker restart can be slow
  # while containerd warms up image and network state, so warming it here keeps
  # the installer's stricter 20s probe from being the first (and failing)
  # attempt.
  printf '%s\n' " - pre-warming Docker bridge network before NemoClaw installer probe"
  attempt=1
  max_attempts=5
  while [ "$attempt" -le "$max_attempts" ]; do
    if sudo_cmd timeout 60 docker run --rm --network bridge busybox true >/dev/null 2>&1; then
      printf '%s\n' " - Docker bridge network is ready (attempt $attempt)"
      return 0
    fi
    printf '%s\n' " - Docker bridge warm-up attempt $attempt/$max_attempts did not succeed; retrying"
    attempt=$((attempt + 1))
    sleep 3
  done
  printf '%s\n' " - WARNING: Docker bridge network warm-up did not succeed after $max_attempts attempts; continuing to installer"
}

stop_stale_dante_dashboard_proxy() {
  # validate-nemoclaw intentionally leaves a host-side proxy alive when the
  # user asks for a public browser URL. If a previous run is interrupted, that
  # proxy can keep port 18789 busy even after the sandbox is gone. Stop only the
  # Dante-owned proxy before install.sh so upstream NemoClaw can bind its normal
  # dashboard port instead of silently falling back to a secondary port.
  if pgrep -f "[d]ashboard-forward-proxy[.]py .* 18789 " >/dev/null 2>&1 || sudo_cmd pgrep -f "[d]ashboard-forward-proxy[.]py .* 18789 " >/dev/null 2>&1; then
    printf '%s\n' " - stopping stale Dante dashboard proxy on port 18789 before NemoClaw install"
  fi
  pkill -f "[d]ashboard-forward-proxy[.]py .* 18789 " >/dev/null 2>&1 || true
  sudo_cmd pkill -f "[d]ashboard-forward-proxy[.]py .* 18789 " >/dev/null 2>&1 || true
}

stop_stale_dante_inference_proxy() {
  if [ "$INFERENCE_PROXY_ENABLED" != "true" ] || [ "${INFERENCE_PROXY_PORT:-0}" -le 0 ]; then
    return 0
  fi
  # This proxy is Dante-owned glue between the OpenShell sandbox and a local
  # runtime that intentionally binds only to host loopback. Stop only the proxy
  # for the selected derived port so an interrupted previous run cannot keep
  # the sandbox-facing port busy.
  if pgrep -f "[i]nference-forward-proxy[.]py .* ${INFERENCE_PROXY_PORT} " >/dev/null 2>&1 || sudo_cmd pgrep -f "[i]nference-forward-proxy[.]py .* ${INFERENCE_PROXY_PORT} " >/dev/null 2>&1; then
    printf '%s\n' " - stopping stale Dante inference proxy on port $INFERENCE_PROXY_PORT before NemoClaw install"
  fi
  pkill -f "[i]nference-forward-proxy[.]py .* ${INFERENCE_PROXY_PORT} " >/dev/null 2>&1 || true
  sudo_cmd pkill -f "[i]nference-forward-proxy[.]py .* ${INFERENCE_PROXY_PORT} " >/dev/null 2>&1 || true
}

start_dante_inference_proxy() {
  if [ "$INFERENCE_PROXY_ENABLED" != "true" ]; then
    return 0
  fi
  if [ "${INFERENCE_PROXY_PORT:-0}" -le 0 ] || [ "${INFERENCE_PROXY_TARGET_PORT:-0}" -le 0 ]; then
    echo "local inference proxy is enabled but proxy or target port is invalid" >&2
    return 1
  fi
  require_cmd python3
  stop_stale_dante_inference_proxy
  proxy_script="$STATE_DIR/inference-forward-proxy.py"
  proxy_log="$STATE_DIR/inference-forward-proxy.log"
  cat > "$proxy_script" <<'PY'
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
print(f"inference proxy listening on {bind_host}:{bind_port} -> {target_host}:{target_port}", flush=True)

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
  printf '%s\n' " - starting Dante inference proxy for $INFERENCE_PROXY_PROVIDER: $INFERENCE_PROXY_BIND_HOST:$INFERENCE_PROXY_PORT -> $INFERENCE_PROXY_TARGET_HOST:$INFERENCE_PROXY_TARGET_PORT"
  sudo_cmd python3 "$proxy_script" "$INFERENCE_PROXY_BIND_HOST" "$INFERENCE_PROXY_PORT" "$INFERENCE_PROXY_TARGET_HOST" "$INFERENCE_PROXY_TARGET_PORT" >"$proxy_log" 2>&1 &
  inference_proxy_pid="$!"
  sleep 2
  if ! kill -0 "$inference_proxy_pid" >/dev/null 2>&1; then
    cat "$proxy_log" >&2 || true
    return 1
  fi
  printf '%s\n' "$inference_proxy_pid" > "$STATE_DIR/inference-forward.pid"
  printf '%s:%s -> %s:%s\n' "$INFERENCE_PROXY_BIND_HOST" "$INFERENCE_PROXY_PORT" "$INFERENCE_PROXY_TARGET_HOST" "$INFERENCE_PROXY_TARGET_PORT" > "$STATE_DIR/inference-forward.host"
  printf '%s\n' " - Dante inference proxy endpoint for OpenShell: $INFERENCE_PROXY_ENDPOINT_URL"
}

apply_dante_policy_preset_overrides() {
  if [ "$LOCAL_INFERENCE_POLICY_OVERRIDE_ENABLED" != "true" ]; then
    return 0
  fi
  if [ "${LOCAL_INFERENCE_POLICY_PORT:-0}" -le 0 ]; then
    return 0
  fi
  if [ -z "${LOCAL_INFERENCE_POLICY_HOST:-}" ]; then
    return 0
  fi
  preset_path="$INSTALL_DIR/nemoclaw-blueprint/policies/presets/local-inference.yaml"
  if [ ! -f "$preset_path" ]; then
    printf '%s\n' " - local-inference policy preset not found in NemoClaw checkout; skipping Dante policy override"
    return 0
  fi
  require_cmd python3
  python3 - "$preset_path" "$LOCAL_INFERENCE_POLICY_HOST" "$LOCAL_INFERENCE_POLICY_PORT" <<'PY'
from pathlib import Path
import re
import sys

preset_path = Path(sys.argv[1])
host = sys.argv[2].strip()
port_raw = sys.argv[3].strip()

if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]*", host):
    raise SystemExit(f"invalid policy override host: {host!r}")
try:
    port = int(port_raw)
except ValueError:
    raise SystemExit(f"invalid policy override port: {port_raw!r}")
if port < 1 or port > 65535:
    raise SystemExit(f"invalid policy override port: {port}")

text = preset_path.read_text()
lines = text.splitlines()
# This patcher relies on the current local-inference preset shape: host_re
# matches endpoint list items like "- host: <host>", insert_at finds the
# four-space-indented "    binaries:" section, existing ports may be written as
# "port: <n>" or "- <n>", and block preserves the exact indentation required for
# host, port, protocol, enforcement, allowed_ips, and rules.
host_re = re.compile(r"^(\s*)-\s+host:\s*[\"']?" + re.escape(host) + r"[\"']?\s*$")
for index, line in enumerate(lines):
    match = host_re.match(line)
    if not match:
        continue
    endpoint_indent = match.group(1)
    cursor = index + 1
    while cursor < len(lines):
        current = lines[cursor]
        if re.match(r"^" + re.escape(endpoint_indent) + r"-\s+host:", current):
            break
        if re.match(r"^\s*binaries:\s*$", current):
            break
        if re.match(r"^\s*port:\s*" + re.escape(str(port)) + r"\s*$", current):
            print(f" - local-inference policy preset already allows {host}:{port}")
            raise SystemExit(0)
        if re.match(r"^\s*-\s*" + re.escape(str(port)) + r"\s*$", current):
            print(f" - local-inference policy preset already allows {host}:{port}")
            raise SystemExit(0)
        cursor += 1

insert_at = None
for index, line in enumerate(lines):
    if re.match(r"^\s{4}binaries:\s*$", line):
        insert_at = index
        break
if insert_at is None:
    raise SystemExit("could not find local-inference binaries section for policy override")

block = [
    f"      - host: {host}",
    f"        port: {port}",
    "        protocol: rest",
    "        enforcement: enforce",
    "        allowed_ips:",
    "          - 10.0.0.0/8",
    "          - 172.16.0.0/12",
    "          - 192.168.0.0/16",
    "        rules:",
    '          - allow: { method: GET, path: "/**" }',
    '          - allow: { method: POST, path: "/**" }',
]
lines[insert_at:insert_at] = block
preset_path.write_text("\n".join(lines) + ("\n" if text.endswith("\n") else ""))
print(f" - policy override: allowing OpenShell sandbox access to {host}:{port}")
PY
}

patch_nemoclaw_ollama_tool_override() {
  if [ "${NEMOCLAW_OLLAMA_REQUIRE_TOOLS_VALUE:-}" != "0" ]; then
    return 0
  fi
  onboard_path="$INSTALL_DIR/src/lib/onboard.ts"
  if [ ! -f "$onboard_path" ]; then
    printf '%s\n' " - NemoClaw onboard.ts not found; skipping Ollama tool-probe override patch"
    return 0
  fi
  require_cmd python3
  python3 - "$onboard_path" <<'PY'
from pathlib import Path
import sys

path = Path(sys.argv[1])
text = path.read_text()
old = "const allowToolsIncompatible = probe.allowToolsIncompatible === true;"
new = (
    "const allowToolsIncompatible = probe.allowToolsIncompatible === true || "
    'process.env.NEMOCLAW_OLLAMA_REQUIRE_TOOLS === "0";'
)
if new in text:
    print(" - NemoClaw Ollama tool-probe override patch already present")
    raise SystemExit(0)
if old not in text:
    print(" - warning: NemoClaw Ollama tool-probe override shape changed; continuing without the compatibility patch")
    raise SystemExit(0)
path.write_text(text.replace(old, new, 1))
print(" - patched NemoClaw Ollama tool-probe override for NEMOCLAW_OLLAMA_REQUIRE_TOOLS=0")
PY
}

patch_nemoclaw_rebuild_catalog_revision() {
  local path="$INSTALL_DIR/src/lib/onboard/workload/rebuild.ts"
  [ -f "$path" ] || return 0
  python3 - "$path" <<'PY'
from pathlib import Path
import sys
p=Path(sys.argv[1]);s=p.read_text()
marker='// DANTE: resolve rebuild catalogs using the installed source identity.'
if marker in s: raise SystemExit(0)
# Current upstream already resolves the installed source revision. Preserve its
# implementation and managed-image validation instead of applying the old patch.
upstream='''      const catalogRevision =
        qualificationRevision ??
        (liveCatalog ? null : installedManagedImageCatalogRevision(process.env, rootDir));'''
if (s.count(upstream) == 1 and
    s.count('        ...(catalogRevision ? { catalogRevision } : {}),') == 1 and
    '  installedManagedImageCatalogRevision,\n' in s and
    'policy: "require-managed"' in s):
    print(' - upstream already resolves rebuild catalogs using the installed source identity')
    raise SystemExit(0)
a='  liveE2eManagedImageCatalog,\n'
b='    const qualificationRevision = liveE2eManagedImageRevision(process.env);\n'
c='        ...(qualificationRevision ? { catalogRevision: qualificationRevision } : {}),'
if any(s.count(x)!=1 for x in (a,b,c)): raise SystemExit('NemoClaw rebuild catalog source shape changed; refusing patch')
s=s.replace('import { isDeepStrictEqual } from "node:util";', 'import { isDeepStrictEqual } from "node:util";\nimport { resolve as resolveRebuildRoot } from "node:path";',1)
s=s.replace(a,'  installedManagedImageCatalogRevision,\n'+a,1)
s=s.replace(c,'''        // DANTE: resolve rebuild catalogs using the installed source identity.
        ...((qualificationRevision ?? (liveCatalog ? null : installedManagedImageCatalogRevision(
          process.env, resolveRebuildRoot(__dirname, "../../../.."),
        ))) ? { catalogRevision: qualificationRevision ?? installedManagedImageCatalogRevision(
          process.env, resolveRebuildRoot(__dirname, "../../../.."),
        )! } : {}),''',1)
p.write_text(s)
PY
}

patch_deepagents_tool_call_streaming_override() {
  patch_path="$INSTALL_DIR/agents/langchain-deepagents-code/patch-managed-deepagents-code.py"
  if [ ! -f "$patch_path" ]; then
    printf '%s\n' " - Deep Agents Code managed patch not found; skipping streaming tool-call override"
    return 0
  fi
  require_cmd python3
  python3 - "$patch_path" <<'PY'
from pathlib import Path
import sys

path = Path(sys.argv[1])
text = path.read_text()
marker = '"disable_streaming": "tool_calling"'
if marker in text:
    print(" - Deep Agents Code streaming tool-call override already present")
    raise SystemExit(0)

# Both legacy return literals and current kwargs dictionaries use this managed
# endpoint. Add the transport override without replacing newer provider options.
old = '        "base_url": managed_inference_base_url(),\n'
new = old + '''        # Dante/NIM compatibility: NIM Nemotron tool parsers do not support
        # streaming tool calls. Preserve upstream provider-specific options.
        "disable_streaming": "tool_calling",
'''
if text.count(old) != 1:
    print(" - warning: Deep Agents Code provider kwargs shape changed; continuing without the streaming compatibility patch")
    raise SystemExit(0)
path.write_text(text.replace(old, new, 1))
print(" - patched Deep Agents Code to disable streaming when tool calls are present")
PY
}

restart_openclaw_gateway_in_sandbox() {
  local container_id="$1"
  local restart_reason="$2"

  if [ "${DEFER_OPENCLAW_RESTART:-false}" = "true" ]; then
    OPENCLAW_CONFIG_CHANGED=true
    return 0
  fi

  # Current OpenClaw runs under the sandbox supervisor. Killing its process
  # terminates the sandbox; use the native restart handoff and readiness checks.
  if ! gateway_restart_with_cli_policy "${OPENCLAW_CLI_ADMIN_POLICY:-manual}" "${OPENCLAW_RESTART_APPROVAL_TIMEOUT_SECONDS:-300}" sandbox_network_exec "$container_id" env -u OPENCLAW_HOME -u OPENCLAW_STATE_DIR -u OPENCLAW_CONFIG_PATH; then
    echo "failed to restart OpenClaw gateway after $restart_reason" >&2
    return 1
  fi
  local ready=false
  for _ in $(seq 1 60); do
    if sandbox_network_exec "$container_id" sh -c 'curl --max-time 3 -fsS http://127.0.0.1:18789/readyz' 2>/dev/null | python3 -c 'import json,sys; sys.exit(0 if json.load(sys.stdin).get("ready") is True else 1)' 2>/dev/null; then
      ready=true
      break
    fi
    sleep 2
  done
  if [ "$ready" != "true" ]; then
    echo "OpenClaw gateway did not become ready after $restart_reason" >&2
    return 1
  fi
  echo "restarted OpenClaw gateway after $restart_reason"
}

patch_openclaw_allowed_origins() {
  allowed_origins="$OPENCLAW_ALLOWED_ORIGINS"
  if [ -n "$CHAT_UI_URL" ]; then
    allowed_origins="${allowed_origins:+$allowed_origins,}$CHAT_UI_URL"
  fi
  if [ -z "$allowed_origins" ]; then
    return 0
  fi

  container_id="$(sandbox_container_id "$SANDBOX_NAME" || true)"
  if [ -z "$container_id" ]; then
    echo "could not find OpenShell sandbox container for '$SANDBOX_NAME'" >&2
    return 1
  fi

  patch_script="$(cat <<'PY'
import hashlib
import json
import os
import sys
from pathlib import Path

config_path = Path("/sandbox/.openclaw/openclaw.json")
hash_path = Path("/sandbox/.openclaw/.config-hash")
requested = []
for value in (os.environ.get("DANTE_OPENCLAW_ALLOWED_ORIGINS") or "").split(","):
    value = value.strip().rstrip("/")
    if value and value not in requested:
        requested.append(value)

if not requested:
    sys.exit(10)

try:
    cfg = json.loads(config_path.read_text())
except Exception as exc:
    print(f"failed to read OpenClaw config: {exc}", file=sys.stderr)
    sys.exit(1)

gateway = cfg.setdefault("gateway", {})
if not isinstance(gateway, dict):
    cfg["gateway"] = gateway = {}
control_ui = gateway.setdefault("controlUi", {})
if not isinstance(control_ui, dict):
    gateway["controlUi"] = control_ui = {}

current = control_ui.get("allowedOrigins")
if isinstance(current, str):
    current = [current]
elif not isinstance(current, list):
    current = []

normalized = []
for value in current:
    if isinstance(value, str):
        value = value.strip().rstrip("/")
        if value and value not in normalized:
            normalized.append(value)

patched = False
for origin in requested:
    if origin not in normalized:
        normalized.append(origin)
        patched = True

control_ui["allowedOrigins"] = normalized

if not patched:
    print("OpenClaw control UI allowedOrigins already includes Dante Visualizer origins")
    sys.exit(10)

serialized = json.dumps(cfg, indent=2) + "\n"
config_path.write_text(serialized)
try:
    digest = hashlib.sha256(serialized.encode("utf-8")).hexdigest()
    hash_path.write_text(f"{digest}  openclaw.json\n")
except Exception as exc:
    print(f"warning: failed to refresh OpenClaw config hash: {exc}", file=sys.stderr)
print("patched OpenClaw control UI allowedOrigins: " + ", ".join(requested))
PY
)"

  set +e
  sudo_cmd docker exec -e "DANTE_OPENCLAW_ALLOWED_ORIGINS=$allowed_origins" "$container_id" python3 -c "$patch_script"
  patch_status="$?"
  set -e
  case "$patch_status" in
    0)
      restart_openclaw_gateway_in_sandbox "$container_id" "allowedOrigins patch"
      ;;
    10)
      return 0
      ;;
    *)
      return "$patch_status"
      ;;
  esac
}

patch_openclaw_openai_http_api() {
  container_id="$(sandbox_container_id "$SANDBOX_NAME" || true)"
  if [ -z "$container_id" ]; then
    echo "could not find OpenShell sandbox container for '$SANDBOX_NAME'" >&2
    return 1
  fi

  patch_script="$(cat <<'PY'
import hashlib
import json
import sys
from pathlib import Path

config_path = Path("/sandbox/.openclaw/openclaw.json")
hash_path = Path("/sandbox/.openclaw/.config-hash")

try:
    cfg = json.loads(config_path.read_text())
except Exception as exc:
    print(f"failed to read OpenClaw config: {exc}", file=sys.stderr)
    sys.exit(1)

if not isinstance(cfg, dict):
    print("OpenClaw config root is not a JSON object", file=sys.stderr)
    sys.exit(1)

def mapping(parent, key):
    value = parent.get(key)
    if not isinstance(value, dict):
        value = {}
        parent[key] = value
    return value

gateway = mapping(cfg, "gateway")
http = mapping(gateway, "http")
endpoints = mapping(http, "endpoints")
chat_completions = mapping(endpoints, "chatCompletions")

if chat_completions.get("enabled") is True:
    print("OpenClaw OpenAI-compatible HTTP API already enabled")
    sys.exit(10)

chat_completions["enabled"] = True
serialized = json.dumps(cfg, indent=2) + "\n"
config_path.write_text(serialized)
try:
    digest = hashlib.sha256(serialized.encode("utf-8")).hexdigest()
    hash_path.write_text(f"{digest}  openclaw.json\n")
except Exception as exc:
    print(f"warning: failed to refresh OpenClaw config hash: {exc}", file=sys.stderr)
print("enabled OpenClaw OpenAI-compatible HTTP API")
PY
)"

  set +e
  sudo_cmd docker exec "$container_id" python3 -c "$patch_script"
  patch_status="$?"
  set -e
  case "$patch_status" in
    0)
      restart_openclaw_gateway_in_sandbox "$container_id" "OpenAI-compatible HTTP API patch"
      ;;
    10)
      return 0
      ;;
    *)
      return "$patch_status"
      ;;
  esac
}

patch_openclaw_inference_provider_config() {
  if [ -z "${NEMOCLAW_MODEL_VALUE:-}" ] && [ -z "${NEMOCLAW_ENDPOINT_URL_VALUE:-}" ] && [ "${OPENCLAW_PROVIDER_TIMEOUT_SECONDS:-0}" -le 0 ]; then
    return 0
  fi

  container_id="$(sandbox_container_id "$SANDBOX_NAME" || true)"
  if [ -z "$container_id" ]; then
    echo "could not find OpenShell sandbox container for '$SANDBOX_NAME'" >&2
    return 1
  fi

  patch_script="$(cat <<'PY'
import hashlib
import json
import os
import sys
from pathlib import Path

config_path = Path("/sandbox/.openclaw/openclaw.json")
hash_path = Path("/sandbox/.openclaw/.config-hash")
model_id = (os.environ.get("DANTE_OPENCLAW_INFERENCE_MODEL") or "").strip()
endpoint_url = (os.environ.get("DANTE_OPENCLAW_INFERENCE_ENDPOINT_URL") or "").strip()
# The Ollama endpoint is host-local input for onboarding. Preserve the
# authenticated sandbox route selected by NemoClaw instead of bypassing it.
if os.environ.get("DANTE_OPENCLAW_INFERENCE_PROVIDER") == "ollama":
    endpoint_url = ""
preferred_api = (os.environ.get("DANTE_OPENCLAW_INFERENCE_PREFERRED_API") or "").strip()
timeout_raw = (os.environ.get("DANTE_OPENCLAW_PROVIDER_TIMEOUT_SECONDS") or "").strip()
context_window = int(os.environ.get("DANTE_OPENCLAW_CONTEXT_WINDOW") or "0")
if context_window < 0:
    raise ValueError("OpenClaw context window must be non-negative")

def normalized_openai_base_url(raw):
    if not raw:
        return ""
    value = raw.rstrip("/")
    if value.endswith("/v1"):
        return value
    return f"{value}/v1"

try:
    timeout_seconds = int(timeout_raw) if timeout_raw else 0
except ValueError:
    print(f"invalid OpenClaw provider timeout: {timeout_raw!r}", file=sys.stderr)
    sys.exit(1)

try:
    cfg = json.loads(config_path.read_text())
except Exception as exc:
    print(f"failed to read OpenClaw config: {exc}", file=sys.stderr)
    sys.exit(1)

models = cfg.setdefault("models", {})
if not isinstance(models, dict):
    print("OpenClaw config models section is not an object", file=sys.stderr)
    sys.exit(1)
providers = models.setdefault("providers", {})
if not isinstance(providers, dict):
    print("OpenClaw config models.providers section is not an object", file=sys.stderr)
    sys.exit(1)
provider = providers.setdefault("inference", {})
if not isinstance(provider, dict):
    print("OpenClaw inference provider section is not an object", file=sys.stderr)
    sys.exit(1)

patched = False

if endpoint_url:
    endpoint_url = normalized_openai_base_url(endpoint_url)

if endpoint_url and provider.get("baseUrl") != endpoint_url:
    provider["baseUrl"] = endpoint_url
    patched = True

if preferred_api and provider.get("api") != preferred_api:
    provider["api"] = preferred_api
    patched = True

if timeout_seconds > 0 and provider.get("timeoutSeconds") != timeout_seconds:
    provider["timeoutSeconds"] = timeout_seconds
    patched = True

if model_id:
    provider.setdefault("api", "openai-completions")
    provider_models = provider.get("models")
    if not isinstance(provider_models, list) or not provider_models:
        provider_models = [{}]
        provider["models"] = provider_models

    model = None
    target_names = {model_id, f"inference/{model_id}"}
    for candidate in provider_models:
        if isinstance(candidate, dict) and (candidate.get("id") in target_names or candidate.get("name") in target_names):
            model = candidate
            break
    if model is None:
        first = provider_models[0]
        if not isinstance(first, dict):
            first = {}
            provider_models[0] = first
        model = first

    desired_name = f"inference/{model_id}"
    if model.get("id") != model_id:
        model["id"] = model_id
        patched = True
    if model.get("name") != desired_name:
        model["name"] = desired_name
        patched = True
    if model.get("input") != ["text"]:
        model["input"] = ["text"]
        patched = True
    if "cost" not in model or not isinstance(model.get("cost"), dict):
        model["cost"] = {"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0}
        patched = True
    if context_window > 0 and model.get("contextWindow") != context_window:
        model["contextWindow"] = context_window
        patched = True
    elif "contextWindow" not in model:
        model["contextWindow"] = 262144
        patched = True
    if "maxTokens" not in model:
        model["maxTokens"] = 4096
        patched = True
    if os.environ.get("DANTE_OPENCLAW_INFERENCE_PROVIDER") == "ollama":
        # The authenticated inference route hides Ollama from API auto-detection.
        # Ollama consumes max_tokens, not the adapter's max_completion_tokens.
        compat = model.get("compat")
        if not isinstance(compat, dict):
            compat = {}
            model["compat"] = compat
        if compat.get("maxTokensField") != "max_tokens":
            compat["maxTokensField"] = "max_tokens"
            patched = True
        if model_id in ("nemotron-3-nano:30b", "nemotron-3.5-lightning:30b"):
            # Declare the model capability so OpenClaw's configured thinking
            # mode reaches Ollama, including an explicit "none" when off.
            if model.get("reasoning") is not True:
                model["reasoning"] = True
                patched = True
            for key, value in {
                "supportsReasoningEffort": True,
                "supportedReasoningEfforts": ["none", "low", "medium", "high"],
            }.items():
                if compat.get(key) != value:
                    compat[key] = value
                    patched = True
            effort_map = compat.get("reasoningEffortMap")
            if not isinstance(effort_map, dict):
                effort_map = {}
                compat["reasoningEffortMap"] = effort_map
            if effort_map.get("off") != "none":
                effort_map["off"] = "none"
                patched = True

if patched:
    serialized = json.dumps(cfg, indent=2) + "\n"
    config_path.write_text(serialized)
    try:
        digest = hashlib.sha256(serialized.encode("utf-8")).hexdigest()
        hash_path.write_text(f"{digest}  openclaw.json\n")
    except Exception as exc:
        print(f"warning: failed to refresh OpenClaw config hash: {exc}", file=sys.stderr)
    print("patched OpenClaw inference provider config")
else:
    print("OpenClaw inference provider config already matches Dante settings")
    sys.exit(10)
PY
)"

  set +e
  sudo_cmd docker exec \
    -e DANTE_OPENCLAW_INFERENCE_PROVIDER="$NEMOCLAW_PROVIDER_VALUE" \
    -e DANTE_OPENCLAW_INFERENCE_MODEL="$NEMOCLAW_MODEL_VALUE" \
    -e DANTE_OPENCLAW_INFERENCE_ENDPOINT_URL="$NEMOCLAW_ENDPOINT_URL_VALUE" \
    -e DANTE_OPENCLAW_INFERENCE_PREFERRED_API="${NEMOCLAW_PREFERRED_API_VALUE:-}" \
    -e DANTE_OPENCLAW_PROVIDER_TIMEOUT_SECONDS="${OPENCLAW_PROVIDER_TIMEOUT_SECONDS:-0}" \
    -e DANTE_OPENCLAW_CONTEXT_WINDOW="${OPENCLAW_CONTEXT_WINDOW:-0}" \
    "$container_id" python3 -c "$patch_script"
  patch_status="$?"
  set -e
  case "$patch_status" in
    0)
      restart_openclaw_gateway_in_sandbox "$container_id" "inference provider config patch"
      ;;
    10)
      return 0
      ;;
    *)
      return "$patch_status"
      ;;
  esac
}

# OpenClaw assumes OpenAI-compatible chat models can receive tool payloads.
# Llama 3.1 NIM accepts normal OpenAI chat completions, but rejects both the
# full OpenClaw tool bundle and the later fallback shape tools: []. The model
# metadata patch disables OpenClaw tools for the generated NIM model. The small
# runtime patch below covers the bundled OpenAI-compatible provider path that
# still forwards an empty tools array even when there are no tools to send.
# Qwen NIM also defaults to thinking-only output unless chat-template thinking
# is disabled, so the same NIM-scoped patch injects
# chat_template_kwargs.enable_thinking=false for Qwen inference models.
# Keep this scoped to NIM so Ollama/vLLM/OpenAI-compatible tasks preserve their
# normal tool behavior.
patch_nim_openclaw_tool_compat() {
  if [ "$NEMOCLAW_PROVIDER_SELECTED" != "nim" ]; then
    return 0
  fi

  container_id="$(sandbox_container_id "$SANDBOX_NAME" || true)"
  if [ -z "$container_id" ]; then
    echo "could not find OpenShell sandbox container for '$SANDBOX_NAME'" >&2
    return 1
  fi

  patch_script="$(cat <<'PY'
import hashlib
import json
import os
import sys
from pathlib import Path

config_path = Path("/sandbox/.openclaw/openclaw.json")
hash_path = Path("/sandbox/.openclaw/.config-hash")
model_id = (os.environ.get("DANTE_NIM_MODEL") or "").strip()
target_refs = {model_id, f"inference/{model_id}"} if model_id else set()

try:
    cfg = json.loads(config_path.read_text())
except Exception as exc:
    print(f"failed to read OpenClaw config: {exc}", file=sys.stderr)
    sys.exit(1)

providers = ((cfg.get("models") or {}).get("providers") or {})
patched = False
matched = False

def model_matches(model):
    if not isinstance(model, dict):
        return False
    if not target_refs:
        return False
    return model.get("id") in target_refs or model.get("name") in target_refs

def patch_model(model):
    global patched
    compat = model.setdefault("compat", {})
    if compat.get("supportsTools") is not False:
        compat["supportsTools"] = False
        patched = True

for provider in providers.values():
    if not isinstance(provider, dict):
        continue
    for model in provider.get("models") or []:
        if model_matches(model):
            matched = True
            patch_model(model)

if not matched:
    inference_provider = providers.get("inference")
    inference_models = inference_provider.get("models") if isinstance(inference_provider, dict) else None
    if isinstance(inference_models, list) and inference_models:
        patch_model(inference_models[0])
        matched = True

if not matched:
    print("no OpenClaw inference model found to patch", file=sys.stderr)
    sys.exit(1)

# NemoClaw generates this additive MCP allowance even for chat-only NIM models.
# OpenClaw expands it to an explicit allowlist and rejects the request before
# inference when supportsTools=false. Remove only that generated allowance;
# preserve operator allowlists and all other tool settings.
tools = cfg.get("tools")
if isinstance(tools, dict) and isinstance(tools.get("alsoAllow"), list):
    also_allow = tools["alsoAllow"]
    remaining = [entry for entry in also_allow if entry != "bundle-mcp"]
    if remaining != also_allow:
        if remaining:
            tools["alsoAllow"] = remaining
        else:
            del tools["alsoAllow"]
        patched = True
        print("removed generated bundle-mcp tool allowance for chat-only NIM")

if patched:
    serialized = json.dumps(cfg, indent=2) + "\n"
    config_path.write_text(serialized)
    try:
        digest = hashlib.sha256(serialized.encode("utf-8")).hexdigest()
        hash_path.write_text(f"{digest}  openclaw.json\n")
    except Exception as exc:
        print(f"warning: failed to refresh OpenClaw config hash: {exc}", file=sys.stderr)
    print("patched OpenClaw model compat: supportsTools=false")
else:
    print("OpenClaw model compat already has supportsTools=false")

def patch_file(path, replacements):
    try:
        text = path.read_text()
    except FileNotFoundError:
        return "missing"
    except Exception as exc:
        print(f"warning: failed to read {path}: {exc}", file=sys.stderr)
        return "error"

    original = text
    for old, new in replacements:
        text = text.replace(old, new)
    if text == original:
        if (
            ("context.tools && context.tools.length > 0" in text and "false && hasToolHistory(context.messages)" in text)
            or "Dante/NIM compatibility: disable Qwen chat-template thinking" in text
        ):
            return "already"
        print(f"warning: OpenClaw provider patch markers not found in {path}", file=sys.stderr)
        return "unchanged"

    backup = path.with_suffix(path.suffix + ".dante-empty-tools-bak")
    try:
        if not backup.exists():
            backup.write_text(original)
        path.write_text(text)
    except Exception as exc:
        print(f"warning: failed to patch {path}: {exc}", file=sys.stderr)
        return "error"
    return "patched"

# OpenClaw 2026.4.x can route embedded agent calls through the bundled pi-ai
# OpenAI-completions provider. That provider treats an empty list as a real
# tools: [] request field. NIM/vLLM rejects that field, so omit tools unless
# at least one concrete tool exists. This is intentionally a narrow, versioned
# compatibility patch applied inside the sandbox container after NemoClaw has
# installed OpenClaw.
pi_ai_replacements = [
    (
        "if (context.tools) {\n        params.tools = convertTools(context.tools, compat);",
        "if (context.tools && context.tools.length > 0) {\n        params.tools = convertTools(context.tools, compat);",
    ),
    (
        "else if (hasToolHistory(context.messages)) {\n        // Anthropic (via LiteLLM/proxy) requires tools param when conversation has tool_calls/tool_results\n        params.tools = [];\n    }",
        "else if (false && hasToolHistory(context.messages)) {\n        // Dante/NIM compatibility: omit empty tools arrays because NIM rejects tools: [].\n        params.tools = [];\n    }",
    ),
    (
        "    // OpenRouter provider routing preferences\n    if (model.baseUrl.includes(\"openrouter.ai\") && model.compat?.openRouterRouting) {",
        "    if (model.provider === \"inference\" && String(model.id ?? \"\").toLowerCase().includes(\"qwen\")) {\n        // Dante/NIM compatibility: disable Qwen chat-template thinking for NIM benchmark traffic.\n        params.chat_template_kwargs = {\n            ...(params.chat_template_kwargs ?? {}),\n            enable_thinking: false,\n        };\n    }\n    // OpenRouter provider routing preferences\n    if (model.baseUrl.includes(\"openrouter.ai\") && model.compat?.openRouterRouting) {",
    ),
]

provider_stream_replacements = [
    (
        "if (context.tools) {\n\t\tparams.tools = convertTools(context.tools, compat, model);",
        "if (context.tools && context.tools.length > 0) {\n\t\tparams.tools = convertTools(context.tools, compat, model);",
    ),
    (
        "} else if (hasToolHistory(context.messages)) params.tools = [];",
        "} else if (false && hasToolHistory(context.messages)) params.tools = [];",
    ),
    (
        "if (context.tools) params.tools = convertResponsesTools(context.tools, model, { strict: resolveOpenAIStrictToolSetting(model, { transport: \"stream\" }) });",
        "if (context.tools && context.tools.length > 0) params.tools = convertResponsesTools(context.tools, model, { strict: resolveOpenAIStrictToolSetting(model, { transport: \"stream\" }) });",
    ),
]

openai_transport_replacements = [
    (
        "else if (resolvedCompletionsReasoningEffort && model.reasoning && compat.supportsReasoningEffort && !handledQwenThinkingFormat && !omitGpt54MiniToolReasoningEffort) params.reasoning_effort = resolvedCompletionsReasoningEffort;\n\treturn params;",
        "else if (resolvedCompletionsReasoningEffort && model.reasoning && compat.supportsReasoningEffort && !handledQwenThinkingFormat && !omitGpt54MiniToolReasoningEffort) params.reasoning_effort = resolvedCompletionsReasoningEffort;\n\tif (model.provider === \"inference\" && String(model.id ?? \"\").toLowerCase().includes(\"qwen\")) {\n\t\t// Dante/NIM compatibility: disable Qwen chat-template thinking for NIM benchmark traffic.\n\t\tsetQwenChatTemplateThinking(params, false);\n\t}\n\treturn params;",
    ),
]

patched_runtime = []
already_runtime = []
warning_runtime = []

pi_ai_paths = [
    Path("/usr/local/lib/node_modules/openclaw/node_modules/@mariozechner/pi-ai/dist/providers/openai-completions.js"),
]
for path in Path("/sandbox/.openclaw/plugin-runtime-deps").glob("*/node_modules/@mariozechner/pi-ai/dist/providers/openai-completions.js"):
    pi_ai_paths.append(path)

provider_stream_paths = []
provider_stream_candidates = list(Path("/usr/local/lib/node_modules/openclaw/dist").glob("provider-stream-*.js"))
provider_stream_candidates.extend(Path("/sandbox/.openclaw/plugin-runtime-deps").glob("*/dist/provider-stream-*.js"))
for path in provider_stream_candidates:
    try:
        text = path.read_text()
    except Exception:
        continue
    if "params.tools" in text and ("convertTools" in text or "convertResponsesTools" in text):
        provider_stream_paths.append(path)

openai_transport_paths = []
openai_transport_candidates = list(Path("/usr/local/lib/node_modules/openclaw/dist").glob("openai-transport-stream-*.js"))
openai_transport_candidates.extend(Path("/sandbox/.openclaw/plugin-runtime-deps").glob("*/dist/openai-transport-stream-*.js"))
for path in openai_transport_candidates:
    try:
        text = path.read_text()
    except Exception:
        continue
    if "buildOpenAICompletionsParams" in text and "setQwenChatTemplateThinking" in text:
        openai_transport_paths.append(path)

for path in pi_ai_paths:
    result = patch_file(path, pi_ai_replacements)
    if result == "patched":
        patched_runtime.append(str(path))
    elif result == "already":
        already_runtime.append(str(path))
    elif result in {"unchanged", "error"}:
        warning_runtime.append(str(path))

for path in provider_stream_paths:
    result = patch_file(path, provider_stream_replacements)
    if result == "patched":
        patched_runtime.append(str(path))
    elif result == "already":
        already_runtime.append(str(path))
    elif result in {"unchanged", "error"}:
        warning_runtime.append(str(path))

for path in openai_transport_paths:
    result = patch_file(path, openai_transport_replacements)
    if result == "patched":
        patched_runtime.append(str(path))
    elif result == "already":
        already_runtime.append(str(path))
    elif result in {"unchanged", "error"}:
        warning_runtime.append(str(path))

if patched_runtime:
    print(f"patched OpenClaw NIM compatibility handling in {len(patched_runtime)} file(s)")
elif already_runtime:
    print("OpenClaw NIM compatibility handling already patched")
else:
    print("warning: no OpenClaw NIM compatibility runtime files were patched", file=sys.stderr)

if warning_runtime:
    print(f"warning: {len(warning_runtime)} OpenClaw runtime file(s) did not match expected patch markers", file=sys.stderr)
PY
)"

  sudo_cmd docker exec -e "DANTE_NIM_MODEL=$NEMOCLAW_MODEL_VALUE" "$container_id" python3 -c "$patch_script"

  restart_openclaw_gateway_in_sandbox "$container_id" "NIM compatibility patch"
}

# Normalise any legacy "~" variants into a usable on-host path before the task
# starts touching state files or replacing the install directory.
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
INSTALL_DIR="$(expand_path "$INSTALL_DIR" "/var/lib/dante/nemoclaw")"
OPENCLAW_OTEL_OUTPUT_DIR="$(expand_path "$OPENCLAW_OTEL_OUTPUT_DIR_RAW" "$STATE_DIR/otel")"
OPENCLAW_OTEL_COLLECTOR_CONFIG_PATH="$OPENCLAW_OTEL_OUTPUT_DIR/collector-config.yaml"
OPENCLAW_OTEL_COLLECTOR_METRICS_PATH="$OPENCLAW_OTEL_OUTPUT_DIR/metrics.json"
OPENCLAW_OTEL_COLLECTOR_LOG_PATH="$OPENCLAW_OTEL_OUTPUT_DIR/collector.log"
METRICS_PATH="$STATE_DIR/deploy-nemoclaw-metrics.json"
DEPLOY_START_MS="$(now_ms)"
CURRENT_PHASE="init"
FAILURE_METRICS_WRITTEN=false
LIVE_SANDBOX_ARTIFACTS_CAPTURED=false

# Persist a one-time snapshot of the host state that deploy mutates so
# destroy-nemoclaw can later reverse only the changes this task actually owns.
# The deploy task intentionally converges the host into a known-good state for
# NemoClaw, but it must still be able to put Docker config and docker-group
# membership back the way they were before Dante touched the machine.
mkdir -p "$STATE_DIR"
rm -rf "$STATE_DIR/failure-artifacts" 2>/dev/null || true

write_failure_metrics_once() {
  exit_code="${1:-1}"
  if [ "$FAILURE_METRICS_WRITTEN" = "true" ]; then
    return
  fi
  if [ -n "${install_log:-}" ] && [ -f "${install_log:-}" ]; then
    collect_failure_artifacts "$install_log" || true
  fi
  write_deploy_metrics "failed" "$CURRENT_PHASE" "$exit_code" || true
  if [ ! -s "$METRICS_PATH" ]; then
    write_minimal_failure_metrics "$exit_code" || true
  fi
  FAILURE_METRICS_WRITTEN=true
}

on_error() {
  exit_code="$?"
  write_failure_metrics_once "$exit_code"
  exit "$exit_code"
}

on_exit() {
  exit_code="$?"
  if [ "$exit_code" -ne 0 ]; then
    write_failure_metrics_once "$exit_code"
  fi
}

trap on_error ERR
trap on_exit EXIT

if [ -n "$NEMOCLAW_CREDENTIALS_JSON_B64" ]; then
  require_cmd base64
  mkdir -p "$HOME/.nemoclaw"
  printf '%s' "$NEMOCLAW_CREDENTIALS_JSON_B64" | base64 --decode > "$HOME/.nemoclaw/credentials.json"
  chmod 600 "$HOME/.nemoclaw/credentials.json"
  mkdir -p "$HOME/.openclaw"
  printf '%s' "$NEMOCLAW_CREDENTIALS_JSON_B64" | base64 --decode > "$HOME/.openclaw/credentials.json"
  chmod 600 "$HOME/.openclaw/credentials.json"
  sudo_cmd env NEMOCLAW_CREDENTIALS_JSON_B64="$NEMOCLAW_CREDENTIALS_JSON_B64" sh -c '
    mkdir -p /root/.nemoclaw
    printf "%s" "$NEMOCLAW_CREDENTIALS_JSON_B64" | base64 --decode > /root/.nemoclaw/credentials.json
    chmod 600 /root/.nemoclaw/credentials.json
    mkdir -p /root/.openclaw
    printf "%s" "$NEMOCLAW_CREDENTIALS_JSON_B64" | base64 --decode > /root/.openclaw/credentials.json
    chmod 600 /root/.openclaw/credentials.json
  '
fi

if [ ! -e "$STATE_DIR/.snapshot-complete" ]; then
  if sudo_cmd test -f /etc/docker/daemon.json; then
    sudo_cmd cp /etc/docker/daemon.json "$STATE_DIR/docker-daemon.before.json"
  else
    : > "$STATE_DIR/docker-daemon.was-absent"
  fi

  if id -nG "$TARGET_USER" | tr ' ' '\n' | grep -qx docker; then
    : > "$STATE_DIR/docker-group.preexisting"
  fi

  : > "$STATE_DIR/.snapshot-complete"
fi

# Establish the minimum host-side dependencies needed to bootstrap the upstream
# NemoClaw flow. The business goal here is not to fully provision the host by
# hand inside Dante, but to guarantee the prerequisites needed for the upstream
# setup scripts and git-based checkout path.
sudo_cmd apt-get update -qq
sudo_cmd apt-get install -y -qq git curl ca-certificates openssh-client python3

if [ -d /run/systemd/system ]; then
  dante_boot_recovery remove "$SANDBOX_NAME"
fi
CURRENT_PHASE="openshell_gateway_preflight"
stop_stale_dante_dashboard_proxy
repair_stale_openshell_docker_gateway
CURRENT_PHASE="local_inference_proxy"
start_dante_inference_proxy
CURRENT_PHASE="openclaw_otel_collector"
start_openclaw_otel_collector

# Reset tracked source and remove untracked source overrides on every run,
# preserving ignored build artifacts needed to verify existing CLI launchers.
CURRENT_PHASE="clone_nemoclaw"
log_step "Preparing NemoClaw source checkout"
prepare_nemoclaw_checkout
NEMOCLAW_SOURCE_REVISION="$(git -C "$INSTALL_DIR" rev-parse HEAD)"
printf '%s\n' " - NemoClaw source ref: $REPO_REF; commit: $NEMOCLAW_SOURCE_REVISION"

CURRENT_PHASE="policy_preset_overrides"
apply_dante_policy_preset_overrides
CURRENT_PHASE="nemoclaw_source_overrides"
patch_nemoclaw_ollama_tool_override
patch_deepagents_tool_call_streaming_override
patch_nemoclaw_rebuild_catalog_revision

# Older NemoClaw refs ship a dedicated setup-spark.sh helper for Spark hosts.
# Newer refs removed that script because the standard install.sh + onboard flow
# now handles the old Spark-specific setup internally. Keep the legacy helper
# when it exists and otherwise skip this pre-step so modern refs proceed into
# the standard installer path below.
setup_spark_script="$INSTALL_DIR/scripts/setup-spark.sh"
CURRENT_PHASE="setup_spark"
if [ -f "$setup_spark_script" ]; then
  sudo_cmd env NVIDIA_API_KEY="$NVIDIA_API_KEY" bash "$setup_spark_script"
else
  printf '%s\n' " - scripts/setup-spark.sh not found; skipping legacy setup-spark.sh pre-step and using install.sh onboard flow"
fi

if [ ! -f "$STATE_DIR/docker-group.preexisting" ] && id -nG "$TARGET_USER" | tr ' ' '\n' | grep -qx docker; then
  : > "$STATE_DIR/docker-group.added"
fi

# Keep policy choice deterministic in non-interactive mode so automation does
# not block waiting for the final preset prompt.
# NemoClaw onboarding ends with a policy prompt. Dante keeps this non-
# interactive by selecting either the suggested presets or an explicit skip.
NEMOCLAW_POLICY_MODE="suggested"
case "$(printf '%s' "$POLICY_ANSWER" | tr '[:upper:]' '[:lower:]')" in
  n|no|skip|none)
    NEMOCLAW_POLICY_MODE="skip"
    ;;
esac

# CHAT_UI_URL controls which browser origin OpenClaw will trust for its
# Control UI. For local-only deploys that remains localhost; for public
# dashboard exposure it must match the host name so external browsers are
# allowed through the OpenClaw origin checks baked into the sandbox image.
CHAT_UI_URL="http://127.0.0.1:$DASHBOARD_TARGET_PORT"
if [ "$PUBLIC_DASHBOARD_FORWARD" = "true" ]; then
  CHAT_UI_URL="http://$ACCESS_HOST:$DASHBOARD_TARGET_PORT"
fi

cd "$INSTALL_DIR"
# Upstream verifies existing managed CLI launchers before rebuilding/relinking.
# Uninstalling first breaks that ownership check by removing their targets.

# Capture the full installer output because it is the primary debugging
# artifact and the source for simple deployment metadata such as the selected
# dashboard port.
#
# The installer output is redirected straight to a file rather than piped
# through tee. Earlier versions kept the SSH session open indefinitely because a
# background child inherited stdout/stderr from the pipeline even after the
# install itself had completed successfully.
#
# To avoid the operator seeing an apparently hung task during long installs, run
# install.sh in the background and print a periodic heartbeat while its output
# accumulates in the temp log file.
install_log="$(mktemp)"
install_heartbeat_seconds=30
install_timeout_seconds="$INSTALL_TIMEOUT_SECONDS"

# Ensure the host Docker daemon will start a plain bridge container quickly and
# pre-warm the bridge network so the installer's own 20s bridge probe does not
# fail on GPU AMIs that default to the nvidia container runtime.
CURRENT_PHASE="docker_runtime_preflight"
ensure_docker_default_runtime_runc
prewarm_docker_bridge_network

CURRENT_PHASE="user_service_preflight"
prepare_nemoclaw_user_service

log_step "Running upstream NemoClaw installer"
# A reboot can clear the temporary checkout behind npm links. Remove only the
# exact upstream wrappers so the installer can recreate them without treating
# its own stale launcher as an unrelated user command.
cleanup_nemoclaw_host_cli_wrappers "$HOME/.local/bin" /root/.local/bin
CURRENT_PHASE="nemoclaw_install"
printf '%s\n' " - install.sh output is being captured and will be printed after completion"
if [ -n "$INFERENCE_CONFIG_ERROR" ]; then
  echo "$INFERENCE_CONFIG_ERROR" >&2
  write_failure_metrics_once 1
  exit 1
fi
install_start_epoch="$(date +%s)"
prepare_nemoclaw_download_cache
nemoclaw_install_env=(
  "npm_config_cache=$NEMOCLAW_DOWNLOAD_CACHE/npm"
  "PIP_CACHE_DIR=$NEMOCLAW_DOWNLOAD_CACHE/pip"
  "UV_CACHE_DIR=$NEMOCLAW_DOWNLOAD_CACHE/uv"
  "NEMOCLAW_REPO_ROOT=$INSTALL_DIR"
  "NVIDIA_API_KEY=$NVIDIA_API_KEY"
  "NEMOCLAW_NON_INTERACTIVE=1"
  "NEMOCLAW_ACCEPT_THIRD_PARTY_SOFTWARE=1"
  "NEMOCLAW_SANDBOX_NAME=$SANDBOX_NAME"
  "NEMOCLAW_POLICY_MODE=$NEMOCLAW_POLICY_MODE"
  "CHAT_UI_URL=$CHAT_UI_URL"
)
if [ "$NEMOCLAW_POLICY_MODE" != "skip" ] && [ -n "$NEMOCLAW_POLICY_PRESETS_VALUE" ]; then
  nemoclaw_install_env+=("NEMOCLAW_POLICY_PRESETS=$NEMOCLAW_POLICY_PRESETS_VALUE")
  printf '%s\n' " - enabling NemoClaw policy presets: $NEMOCLAW_POLICY_PRESETS_VALUE"
fi
if [ -n "$NEMOCLAW_SANDBOX_GPU_VALUE" ]; then
  nemoclaw_install_env+=("NEMOCLAW_SANDBOX_GPU=$NEMOCLAW_SANDBOX_GPU_VALUE")
fi
if [ -n "$NEMOCLAW_OLLAMA_REQUIRE_TOOLS_VALUE" ]; then
  nemoclaw_install_env+=("NEMOCLAW_OLLAMA_REQUIRE_TOOLS=$NEMOCLAW_OLLAMA_REQUIRE_TOOLS_VALUE")
fi
if [ -n "$NEMOCLAW_PROVIDER_VALUE" ]; then
  nemoclaw_install_env+=("NEMOCLAW_PROVIDER=$NEMOCLAW_PROVIDER_VALUE")
fi
if [ -n "$NEMOCLAW_AGENT_VALUE" ]; then
  nemoclaw_install_env+=("NEMOCLAW_AGENT=$NEMOCLAW_AGENT_VALUE")
fi
case "$(printf '%s' "$NEMOCLAW_AGENT_VALUE" | tr '[:upper:]' '[:lower:]')" in
  hermes|nemohermes)
    if [ -n "$NEMOCLAW_HERMES_DASHBOARD_VALUE" ]; then
      nemoclaw_install_env+=("NEMOCLAW_HERMES_DASHBOARD=$NEMOCLAW_HERMES_DASHBOARD_VALUE")
      nemoclaw_install_env+=("NEMOCLAW_HERMES_DASHBOARD_PORT=$NEMOCLAW_HERMES_DASHBOARD_PORT_VALUE")
      if [ -n "$NEMOCLAW_HERMES_DASHBOARD_TUI_VALUE" ]; then
        nemoclaw_install_env+=("NEMOCLAW_HERMES_DASHBOARD_TUI=$NEMOCLAW_HERMES_DASHBOARD_TUI_VALUE")
      fi
      printf '%s\n' " - enabling native Hermes dashboard on sandbox port $NEMOCLAW_HERMES_DASHBOARD_PORT_VALUE"
    fi
    ;;
esac
if [ -n "$NEMOCLAW_MODEL_VALUE" ]; then
  nemoclaw_install_env+=("NEMOCLAW_MODEL=$NEMOCLAW_MODEL_VALUE")
fi
if [ -n "$NEMOCLAW_ENDPOINT_URL_VALUE" ]; then
  nemoclaw_install_env+=("NEMOCLAW_ENDPOINT_URL=$NEMOCLAW_ENDPOINT_URL_VALUE")
fi
if [ -n "$COMPATIBLE_API_KEY_VALUE" ]; then
  nemoclaw_install_env+=("COMPATIBLE_API_KEY=$COMPATIBLE_API_KEY_VALUE")
fi
if [ -n "$NEMOCLAW_PREFERRED_API_VALUE" ]; then
  nemoclaw_install_env+=("NEMOCLAW_PREFERRED_API=$NEMOCLAW_PREFERRED_API_VALUE")
fi
if [ -n "$NEMOCLAW_EXPERIMENTAL_VALUE" ]; then
  nemoclaw_install_env+=("NEMOCLAW_EXPERIMENTAL=$NEMOCLAW_EXPERIMENTAL_VALUE")
fi
if [ -n "$NEMOCLAW_YES_VALUE" ]; then
  nemoclaw_install_env+=("NEMOCLAW_YES=$NEMOCLAW_YES_VALUE")
fi
if [ "$OPENCLAW_OTEL_ENABLED" = "true" ]; then
  nemoclaw_install_env+=("NEMOCLAW_OPENCLAW_OTEL=1")
  nemoclaw_install_env+=("NEMOCLAW_OPENCLAW_OTEL_ENDPOINT=$OPENCLAW_OTEL_ENDPOINT")
  nemoclaw_install_env+=("NEMOCLAW_OPENCLAW_OTEL_SERVICE_NAME=$OPENCLAW_OTEL_SERVICE_NAME")
  nemoclaw_install_env+=("NEMOCLAW_OPENCLAW_OTEL_SAMPLE_RATE=$OPENCLAW_OTEL_SAMPLE_RATE")
  printf '%s\n' " - enabling OpenClaw OTEL diagnostics: $OPENCLAW_OTEL_ENDPOINT"
fi
nemoclaw_install_args=()
case "$ONBOARD_SESSION_MODE" in
  fresh)
    nemoclaw_install_args+=(--fresh)
    printf '%s\n' " - onboarding session mode: fresh (--fresh)"
    ;;
  resume)
    printf '%s\n' " - onboarding session mode: resume (will run nemoclaw onboard --resume if the installer finds a recorded session)"
    ;;
  none)
    printf '%s\n' " - onboarding session mode: none"
    ;;
  auto|*)
    if onboard_session_file_exists; then
      nemoclaw_install_args+=(--fresh)
      printf '%s\n' " - onboarding session mode: auto (--fresh because a recorded session exists)"
    else
      printf '%s\n' " - onboarding session mode: auto"
    fi
    ;;
esac
sudo_cmd env "${nemoclaw_install_env[@]}" bash "$INSTALL_DIR/install.sh" "${nemoclaw_install_args[@]}" >"$install_log" 2>&1 &
install_pid=$!

while kill -0 "$install_pid" >/dev/null 2>&1; do
  sleep "$install_heartbeat_seconds"
  if kill -0 "$install_pid" >/dev/null 2>&1; then
    elapsed="$(( $(date +%s) - install_start_epoch ))"
    printf '%s\n' " - install.sh still running (${elapsed}s elapsed)"
    if [ -s "$install_log" ]; then
      printf '%s\n' " - install.sh log tail:"
      tail -n 20 "$install_log" | sed 's/^/   | /'
    fi
    if [ "$LIVE_SANDBOX_ARTIFACTS_CAPTURED" = "false" ] && grep -Eq 'Create stream exited with code 1 after sandbox was created|Container is restarting after a failure|Sandbox failed to become ready|Waiting for sandbox to become ready' "$install_log" 2>/dev/null; then
      collect_live_sandbox_artifacts "install.sh reported sandbox startup failure before readiness" || true
      LIVE_SANDBOX_ARTIFACTS_CAPTURED=true
    fi
    if [ "$elapsed" -ge "$install_timeout_seconds" ]; then
      printf '%s\n' " - install.sh exceeded timeout (${install_timeout_seconds}s); terminating"
      kill "$install_pid" >/dev/null 2>&1 || true
      sleep 2
      kill -9 "$install_pid" >/dev/null 2>&1 || true
      write_failure_metrics_once 1
      cat "$install_log"
      echo "install.sh timed out during NemoClaw deploy" >&2
      exit 1
    fi
  fi
done

install_status=0
wait "$install_pid" || install_status="$?"
if [ "$install_status" -ne 0 ] && should_resume_onboard_after_install_failure "$install_log"; then
  if run_nemoclaw_onboard_resume "$install_log"; then
    install_status=0
  else
    install_status="$?"
  fi
fi
if [ "$install_status" -ne 0 ]; then
  write_failure_metrics_once "$install_status"
  cat "$install_log"
  echo "install.sh failed during NemoClaw deploy" >&2
  exit "$install_status"
fi
cat "$install_log"
DASHBOARD_PORT="$(detect_dashboard_port "$install_log")"
DASHBOARD_TARGET_PORT="$DASHBOARD_PORT"
agent_runtime="$(printf '%s' "${NEMOCLAW_AGENT_VALUE:-openclaw}" | tr '[:upper:]' '[:lower:]')"
case "$agent_runtime" in
  hermes|nemohermes) agent_runtime="hermes" ;;
  *) agent_runtime="openclaw" ;;
esac
if [ "$agent_runtime" = "hermes" ]; then
  printf '%s\n' " - selected NemoHermes control port: $DASHBOARD_PORT"
else
  printf '%s\n' " - selected OpenClaw dashboard port: $DASHBOARD_PORT"
fi
installer_verified_dashboard=false
if grep -Eq 'Deployment verified.*gateway.*dashboard.*healthy' "$install_log" 2>/dev/null; then
  installer_verified_dashboard=true
fi

if [ "$agent_runtime" = "hermes" ]; then
  printf '%s\n' " - Hermes agent selected; skipping OpenClaw dashboard patching"
else
  DEFER_OPENCLAW_RESTART=true
  OPENCLAW_CONFIG_CHANGED=false
  if ! patch_openclaw_allowed_origins; then
    printf '%s\n' " - warning: could not add Dante Visualizer origin to OpenClaw allowedOrigins; proxied dashboard access may be rejected by the OpenClaw gateway"
  fi

  if ! patch_openclaw_openai_http_api; then
    printf '%s\n' " - warning: could not enable the OpenClaw OpenAI-compatible HTTP API; AIPerf agent targets may fail to reach /v1/models"
  fi

  if ! patch_openclaw_inference_provider_config; then
    printf '%s\n' " - warning: could not converge OpenClaw inference provider config; agent requests may keep using stale provider settings"
  fi

  if ! patch_nim_openclaw_tool_compat; then
    printf '%s\n' " - warning: could not patch OpenClaw NIM model compatibility; chat may fail if the NIM model rejects multi-tool payloads"
  fi
  DEFER_OPENCLAW_RESTART=false
  if [ "$OPENCLAW_CONFIG_CHANGED" = "true" ]; then
    container_id="$(sandbox_container_id "$SANDBOX_NAME")"
    restart_openclaw_gateway_in_sandbox "$container_id" "configuration updates" || exit 1
  fi
fi

dashboard_url="http://127.0.0.1:$DASHBOARD_PORT/"
if [ "$PUBLIC_DASHBOARD_FORWARD" = "true" ]; then
  dashboard_url="http://$ACCESS_HOST:$DASHBOARD_PORT/"
fi
openclaw_dashboard_url=""
openclaw_token=""
if [ "$agent_runtime" = "hermes" ]; then
  printf '%s\n' " - Hermes agent selected; skipping OpenClaw dashboard link generation"
else
  openclaw_dashboard_url="$dashboard_url"
  if resolve_nemoclaw_cli; then
    token_output="$(nemoclaw_cmd gateway-token --quiet "$SANDBOX_NAME" 2>/dev/null || true)"
    openclaw_token="$(extract_openclaw_token "$token_output")"
    if [ -z "$openclaw_token" ]; then
      token_output="$(nemoclaw_cmd "$SANDBOX_NAME" gateway-token --quiet 2>/dev/null || true)"
      openclaw_token="$(extract_openclaw_token "$token_output")"
    fi
  else
    printf '%s\n' " - warning: NemoClaw CLI was not found after install; dashboard link will not include a token"
  fi
  if [ -n "$openclaw_token" ]; then
    openclaw_dashboard_url="${dashboard_url}#token=$openclaw_token"
    printf '%s\n' " - OpenClaw UI URL: $openclaw_dashboard_url"
  else
    printf '%s\n' " - warning: could not extract OpenClaw gateway token; dashboard link will not include a token"
  fi
fi

if [ "$BOOT_RECOVERY" = "true" ]; then
  CURRENT_PHASE="boot_recovery"
  resolve_root_nemoclaw_cli || { echo "NemoClaw CLI missing for boot recovery" >&2; exit 1; }
  proxy_script=""
  proxy_args=()
  if [ "$INFERENCE_PROXY_ENABLED" = "true" ]; then
    proxy_script="$STATE_DIR/inference-forward-proxy.py"
    proxy_args=("$INFERENCE_PROXY_BIND_HOST" "$INFERENCE_PROXY_PORT" "$INFERENCE_PROXY_TARGET_HOST" "$INFERENCE_PROXY_TARGET_PORT")
    stop_stale_dante_inference_proxy
  fi
  recovery_dashboard_port="$DASHBOARD_PORT"
  case "${NEMOCLAW_AGENT_VALUE:-openclaw}" in
    hermes|nemohermes) recovery_dashboard_port="$NEMOCLAW_HERMES_DASHBOARD_PORT_VALUE" ;;
    langchain-deepagents-code|deepagents|deepcode) recovery_dashboard_port=0 ;;
  esac
  dante_boot_recovery install "$SANDBOX_NAME" "$NEMOCLAW_CLI_BIN" "$recovery_dashboard_port" "$proxy_script" "${proxy_args[@]}"
fi

# Persist only the raw install outputs and operator-selected settings. Dante's
# gateway/dashboard/API smoke tests are owned by validate-nemoclaw.
cat > "$STATE_DIR/deploy.env" <<EOF
INSTALL_DIR=$INSTALL_DIR
NEMOCLAW_REPO_REF=$REPO_REF
NEMOCLAW_SOURCE_REVISION=$NEMOCLAW_SOURCE_REVISION
SANDBOX_NAME=$SANDBOX_NAME
TARGET_USER=$TARGET_USER
PUBLIC_DASHBOARD_FORWARD=$PUBLIC_DASHBOARD_FORWARD
CHAT_UI_URL=$CHAT_UI_URL
NEMOCLAW_SANDBOX_GPU=${NEMOCLAW_SANDBOX_GPU_VALUE:-auto}
NEMOCLAW_AGENT=${NEMOCLAW_AGENT_VALUE:-openclaw}
NEMOCLAW_HERMES_DASHBOARD=${NEMOCLAW_HERMES_DASHBOARD_VALUE:-}
NEMOCLAW_HERMES_DASHBOARD_PORT=${NEMOCLAW_HERMES_DASHBOARD_PORT_VALUE:-}
NEMOCLAW_HERMES_DASHBOARD_TUI=${NEMOCLAW_HERMES_DASHBOARD_TUI_VALUE:-}
DASHBOARD_PORT=$DASHBOARD_PORT
DASHBOARD_TARGET_PORT=$DASHBOARD_TARGET_PORT
INSTALLER_VERIFIED_DASHBOARD=$installer_verified_dashboard
OPENCLAW_API_BASE_PATH=
INFERENCE_PROXY_ENABLED=$INFERENCE_PROXY_ENABLED
INFERENCE_PROXY_PROVIDER=$INFERENCE_PROXY_PROVIDER
INFERENCE_PROXY_ENDPOINT_URL=$INFERENCE_PROXY_ENDPOINT_URL
INFERENCE_PROXY_BIND_HOST=$INFERENCE_PROXY_BIND_HOST
INFERENCE_PROXY_PORT=$INFERENCE_PROXY_PORT
INFERENCE_PROXY_TARGET_HOST=$INFERENCE_PROXY_TARGET_HOST
INFERENCE_PROXY_TARGET_PORT=$INFERENCE_PROXY_TARGET_PORT
LOCAL_INFERENCE_POLICY_OVERRIDE_ENABLED=$LOCAL_INFERENCE_POLICY_OVERRIDE_ENABLED
LOCAL_INFERENCE_POLICY_HOST=$LOCAL_INFERENCE_POLICY_HOST
LOCAL_INFERENCE_POLICY_PORT=$LOCAL_INFERENCE_POLICY_PORT
OPENCLAW_OTEL_ENABLED=$OPENCLAW_OTEL_ENABLED
OPENCLAW_OTEL_ENDPOINT=$OPENCLAW_OTEL_ENDPOINT
OPENCLAW_OTEL_SERVICE_NAME=$OPENCLAW_OTEL_SERVICE_NAME
OPENCLAW_OTEL_SAMPLE_RATE=$OPENCLAW_OTEL_SAMPLE_RATE
EOF

write_deploy_metrics "success" "" "0" || true
rm -f "$install_log"

if [ "$agent_runtime" = "hermes" ]; then
  echo "NemoHermes install completed for sandbox '$SANDBOX_NAME' at $dashboard_url"
else
  echo "NemoClaw install completed for sandbox '$SANDBOX_NAME' at $dashboard_url"
fi
echo "Run validate-nemoclaw to execute Dante-owned post-install checks."
exit 0
`)
	return script.String()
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

func normalizeRemotePath(path string, fallback string) string {
	path = strings.TrimSpace(path)
	switch {
	case path == "":
		return fallback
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

func (t Task) normalizedAgentName() string {
	agentName := strings.ToLower(strings.TrimSpace(t.conf.AgentName))
	switch agentName {
	case "", "openclaw":
		return ""
	default:
		return agentName
	}
}

func (t Task) hermesDashboardEnabled() bool {
	agentName := t.normalizedAgentName()
	if !isHermesAgentName(agentName) {
		return false
	}
	return boolValue(t.conf.HermesDashboardEnabled)
}

func isHermesAgentName(agentName string) bool {
	return agentName == "hermes" || agentName == "nemohermes"
}

func isOpenClawAgentName(agentName string) bool {
	return agentName == "" || agentName == "openclaw"
}

func (t Task) hermesDashboardPort() int {
	if t.conf.HermesDashboardPort > 0 {
		return t.conf.HermesDashboardPort
	}
	return defaultHermesDashboardPort
}

func (t Task) installTimeoutSeconds() int {
	if t.conf.InstallTimeoutSeconds > 0 {
		return t.conf.InstallTimeoutSeconds
	}
	return defaultInstallTimeoutSeconds
}

func (t Task) onboardSessionMode() string {
	mode := strings.ToLower(strings.TrimSpace(t.conf.OnboardSessionMode))
	if mode == "" {
		return "auto"
	}
	if onboardSessionModeSupported(mode) {
		return mode
	}
	return "auto"
}

func onboardSessionModeSupported(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "auto", "resume", "fresh", "none":
		return true
	default:
		return false
	}
}

func (t Task) openClawOTELEnabled() bool {
	if !isOpenClawAgentName(t.normalizedAgentName()) {
		return false
	}
	return boolValueWithDefault(t.conf.OpenClawOTELEnabled, true)
}

func (t Task) openClawOTELEndpoint() string {
	if endpoint := strings.TrimSpace(t.conf.OpenClawOTELEndpoint); endpoint != "" {
		return endpoint
	}
	return defaultOpenClawOTELEndpointForPort(t.openClawOTELCollectorListenPort())
}

func defaultOpenClawOTELEndpointForPort(port int) string {
	return fmt.Sprintf("http://host.openshell.internal:%d", port)
}

func (t Task) openClawOTELServiceName() string {
	return firstNonEmpty(t.conf.OpenClawOTELServiceName, defaultOpenClawOTELService)
}

func (t Task) openClawOTELSampleRate() string {
	sampleRate := defaultOpenClawOTELSampleRate
	if t.conf.OpenClawOTELSampleRate != nil {
		sampleRate = *t.conf.OpenClawOTELSampleRate
	}
	return strconv.FormatFloat(sampleRate, 'f', -1, 64)
}

func (t Task) openClawOTELCollectorOutputDir() string {
	return normalizeRemotePath(t.conf.OpenClawOTELCollectorOutputDir, defaultOpenClawOTELOutputDir)
}

func (t Task) openClawOTELCollectorImage() string {
	return firstNonEmpty(t.conf.OpenClawOTELCollectorImage, defaultOpenClawOTELImage)
}

func (t Task) openClawOTELCollectorContainerName() string {
	return firstNonEmpty(t.conf.OpenClawOTELCollectorContainerName, defaultOpenClawOTELContainer)
}

func (t Task) openClawOTELCollectorListenHost() string {
	return firstNonEmpty(t.conf.OpenClawOTELCollectorListenHost, defaultOpenClawOTELListenHost)
}

func (t Task) openClawOTELCollectorListenPort() int {
	if t.conf.OpenClawOTELCollectorListenPort > 0 {
		return t.conf.OpenClawOTELCollectorListenPort
	}
	return defaultOpenClawOTELListenPort
}

func (t Task) openClawOTELTracesFile() string {
	return firstNonEmpty(t.conf.OpenClawOTELTracesFile, defaultOpenClawOTELTracesFile)
}

func (t Task) openClawProviderTimeoutSeconds() int {
	if t.conf.OpenClawProviderTimeoutSeconds > 0 {
		return t.conf.OpenClawProviderTimeoutSeconds
	}
	return defaultOpenClawProviderTimeoutSeconds
}

func (t Task) openClawOTELCollectorConfig() string {
	return fmt.Sprintf(`receivers:
  otlp:
    protocols:
      http:
        endpoint: 0.0.0.0:4318

processors:
  batch: {}

exporters:
  file/openclaw_traces:
    path: %s
    format: json

service:
  pipelines:
    traces:
      receivers: [otlp]
      processors: [batch]
      exporters: [file/openclaw_traces]
`, strconv.Quote("/otel-output/"+t.openClawOTELTracesFile()))
}

func validateOpenClawOTELEndpoint(raw string) error {
	raw = strings.TrimSpace(raw)
	parsed, err := url.Parse(raw)
	if err != nil || parsed == nil || parsed.Scheme == "" || parsed.Host == "" {
		return fmt.Errorf("openclaw_otel_endpoint must be an http(s) OTLP/HTTP endpoint")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("openclaw_otel_endpoint must use http or https")
	}
	if parsed.User != nil {
		return fmt.Errorf("openclaw_otel_endpoint must not include credentials")
	}
	return nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

func compatibleAPIKeyOrDefault(apiKey string) string {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return defaultCompatibleAPIKey
	}
	return apiKey
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

// loadNemoclawCredentialsJSON reads the optional workspace-local env file,
// copies each KEY=VALUE pair into a generic map, and returns the JSON payload
// that deploy later writes to both ~/.nemoclaw/credentials.json and
// ~/.openclaw/credentials.json.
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

// parseEnvValue accepts the simple KEY=VALUE forms used in workspace env files
// and normalizes quoted and unquoted values so the generated JSON is stable.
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

func boolValue(v *bool) bool {
	return v != nil && *v
}

func boolValueWithDefault(v *bool, fallback bool) bool {
	if v == nil {
		return fallback
	}
	return *v
}

func boolToShell(v *bool, fallback bool) string {
	if boolValueWithDefault(v, fallback) {
		return "true"
	}
	return "false"
}

func (t Task) openClawRestartApprovalTimeoutSeconds() int {
	if t.conf.OpenClawRestartApprovalTimeoutSeconds == nil {
		return 300
	}
	return *t.conf.OpenClawRestartApprovalTimeoutSeconds
}
