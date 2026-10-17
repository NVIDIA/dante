// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package aiperf

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	nemoclawmetrics "github.com/nvidia/dante/src/dante/pkg/nemoclaw/metrics"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/aiperf/types"
)

const (
	TaskName              = "aiperf"
	Description           = "Runs AIPerf benchmark profiles against OpenAI-compatible direct provider or agent endpoints and publishes normalized metrics to the Dante visualizer"
	defaultStateDir       = "~/.dante/nemoclaw"
	defaultArtifactDir    = "~/.dante/nemoclaw/aiperf/artifacts"
	defaultRunner         = "docker"
	defaultContainerImage = "nvcr.io/nvidia/ai-dynamo/aiperf:0.13.0"
	defaultAIPerfBinary   = "aiperf"
	defaultEndpointType   = "chat"
	defaultUI             = "none"
	defaultAIPerfPackage  = "aiperf"
	defaultAIPerfVenv     = "~/.dante/nemoclaw/aiperf/venv"
	defaultRequestCount   = 20
	// Keep warmup disabled by default so short deploy smoke profiles do not add
	// extra AIPerf containers or requests before the measured cell starts.
	defaultWarmupRequests            = 0
	defaultTimeoutSeconds            = 3600
	defaultEndpointTimeoutSeconds    = 300
	defaultHeaderProxyTimeoutSeconds = 300
	defaultSSHConnectTimeout         = 5 * time.Minute
	defaultSSHConnectRetryDelay      = 5 * time.Second
	// Detached (reconnect_resume) execution tuning. The benchmark runs as a
	// setsid'd remote process that survives SSH/SSM tunnel drops; Dante polls a
	// log + exit-code sentinel and reconnects when the tunnel flaps.
	detachedPollInterval      = 5 * time.Second
	detachedReconnectDelay    = 5 * time.Second
	detachedDeadConfirmations = 3
	// Each poll command (log tail / liveness probe) is a near-instant remote
	// read, so a generous per-command ceiling only ever trips when the transport
	// is half-open. Bounding it forces a reconnect instead of an indefinite hang
	// inside session.Wait when an SSM tunnel silently drops.
	detachedPollCommandTimeout = 60 * time.Second
	detachedMinOverallWait     = 2 * time.Hour
	detachedOverallWaitScale   = 8
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.Aiperf,
		workflowConf: conf,
	}
	t.applySSHDefaults()
	t.applyStaticDefaults()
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
}

func (t *Task) applyStaticDefaults() {
	t.conf.StateDir = normalizeRemoteStateDir(t.conf.StateDir, defaultStateDir)
	t.conf.ArtifactDir = normalizeRemoteStateDir(t.conf.ArtifactDir, defaultArtifactDir)
	t.conf.Runner = strings.ToLower(strings.TrimSpace(t.conf.Runner))
	if t.conf.Runner == "" {
		t.conf.Runner = defaultRunner
	}
	if strings.TrimSpace(t.conf.ContainerImage) == "" {
		t.conf.ContainerImage = defaultContainerImage
	}
	if t.conf.PullContainerImage == nil {
		pullContainerImage := true
		t.conf.PullContainerImage = &pullContainerImage
	}
	if t.conf.ContainerUseGPUs == nil {
		containerUseGPUs := true
		t.conf.ContainerUseGPUs = &containerUseGPUs
	}
	if strings.TrimSpace(t.conf.AIPerfBinary) == "" {
		t.conf.AIPerfBinary = defaultAIPerfBinary
	}
	if t.conf.InstallIfMissing == nil {
		installIfMissing := false
		t.conf.InstallIfMissing = &installIfMissing
	}
	if t.conf.SkipUnreachableTargets == nil {
		skipUnreachableTargets := false
		t.conf.SkipUnreachableTargets = &skipUnreachableTargets
	}
	if t.conf.RunIsolationBenchmarks == nil {
		runIsolationBenchmarks := true
		t.conf.RunIsolationBenchmarks = &runIsolationBenchmarks
	}
	if t.conf.WarnOnlyAgentFailuresWithIsolation == nil {
		warnOnlyAgentFailuresWithIsolation := true
		t.conf.WarnOnlyAgentFailuresWithIsolation = &warnOnlyAgentFailuresWithIsolation
	}
	if strings.TrimSpace(t.conf.AIPerfPackage) == "" {
		t.conf.AIPerfPackage = defaultAIPerfPackage
	}
	t.conf.AIPerfVenv = normalizeRemoteStateDir(t.conf.AIPerfVenv, defaultAIPerfVenv)
	if strings.TrimSpace(t.conf.EndpointType) == "" {
		t.conf.EndpointType = defaultEndpointType
	}
	if strings.TrimSpace(t.conf.UI) == "" {
		t.conf.UI = defaultUI
	}
	if t.conf.RequestCount <= 0 {
		t.conf.RequestCount = defaultRequestCount
	}
	// A configured value of 0 intentionally disables warmup. Only negative
	// values are treated as invalid and restored to the static default.
	if t.conf.WarmupRequests < 0 {
		t.conf.WarmupRequests = defaultWarmupRequests
	}
	if t.conf.TimeoutSeconds <= 0 {
		t.conf.TimeoutSeconds = defaultTimeoutSeconds
	}
	if t.conf.EndpointTimeoutSeconds <= 0 {
		t.conf.EndpointTimeoutSeconds = defaultEndpointTimeoutSeconds
	}
	if t.conf.HeaderProxyTimeoutSeconds <= 0 {
		t.conf.HeaderProxyTimeoutSeconds = defaultHeaderProxyTimeoutSeconds
	}
	if len(t.conf.Concurrency) == 0 {
		t.conf.Concurrency = []int{1}
	}
	if len(t.conf.InputTokens) == 0 {
		t.conf.InputTokens = []int{200}
	}
	if len(t.conf.OutputTokens) == 0 {
		t.conf.OutputTokens = []int{128}
	}
	t.conf.Concurrency = positiveInts(t.conf.Concurrency, []int{1})
	t.conf.InputTokens = positiveInts(t.conf.InputTokens, []int{200})
	t.conf.OutputTokens = positiveInts(t.conf.OutputTokens, []int{128})
	t.conf.RequestCount = requestCountAtLeastMaxConcurrency(t.conf.RequestCount, t.conf.Concurrency)
	t.conf.ExtraArgs = normalizedArgs(t.conf.ExtraArgs)
	t.conf.ContainerArgs = normalizedArgs(t.conf.ContainerArgs)
	t.conf.Models = normalizedArgs(t.conf.Models)
	t.conf.Runtimes = normalizedArgs(t.conf.Runtimes)
	t.conf.Targets = normalizedTargetConfigs(t.conf.Targets)
}

func (t Task) validateOptions() {
	if t.conf.Hostname == "" && !t.workflowRunsProvisionBefore(TaskName) {
		log.Suggestion("hostname is required", &t.workflowConf, &t.workflowConf.SSH.IPAddress, "<nemoclaw-hostname>")
	}
	if t.conf.User == "" {
		log.Suggestion("user is required", &t.workflowConf, &t.workflowConf.SSH.User, "<ssh-user>")
	}
	if strings.TrimSpace(t.conf.Runtime) == "" && len(t.conf.Runtimes) == 0 && len(t.conf.RuntimeEndpoints) == 0 && len(t.conf.Targets) == 0 {
		log.Suggestion("runtime or runtimes is required for retryable AIPerf", &t.workflowConf, &t.workflowConf.Tasks.Aiperf.Runtime, "ollama")
	}
	if strings.TrimSpace(t.conf.OpenAIBaseURL) == "" && len(t.conf.RuntimeEndpoints) == 0 && len(t.conf.Targets) == 0 {
		log.Suggestion("openai_base_url or runtime_endpoints is required for retryable AIPerf", &t.workflowConf, &t.workflowConf.Tasks.Aiperf.OpenAIBaseURL, "http://127.0.0.1:11434/v1")
	}
	for name, target := range t.conf.Targets {
		if strings.TrimSpace(target.BaseURL) == "" {
			log.Suggestion("aiperf target base_url is required", &t.workflowConf, &t.workflowConf.Tasks.Aiperf.Targets, map[string]types.TargetConfig{name: {BaseURL: "http://127.0.0.1:11434/v1"}})
		}
	}
	if len(t.conf.Models) == 0 && !aiperfTargetsHaveModels(t.conf.Targets) {
		log.Suggestion("models should be set explicitly for retryable AIPerf", &t.workflowConf, &t.workflowConf.Tasks.Aiperf.Models, []string{"nemotron-3-nano:30b"})
	}
	if t.conf.RequestCount < 1 {
		log.Suggestion("request_count must be greater than zero", &t.workflowConf, &t.workflowConf.Tasks.Aiperf.RequestCount, defaultRequestCount)
	}
	if t.conf.TimeoutSeconds < 1 {
		log.Suggestion("timeout_seconds must be greater than zero", &t.workflowConf, &t.workflowConf.Tasks.Aiperf.TimeoutSeconds, defaultTimeoutSeconds)
	}
	if t.conf.EndpointTimeoutSeconds < 1 {
		log.Suggestion("endpoint_timeout_seconds must be greater than zero", &t.workflowConf, &t.workflowConf.Tasks.Aiperf.EndpointTimeoutSeconds, defaultEndpointTimeoutSeconds)
	}
	if t.conf.HeaderProxyTimeoutSeconds < 1 {
		log.Suggestion("header_proxy_timeout_seconds must be greater than zero", &t.workflowConf, &t.workflowConf.Tasks.Aiperf.HeaderProxyTimeoutSeconds, defaultHeaderProxyTimeoutSeconds)
	}
	if t.conf.Runner != "" && t.conf.Runner != "docker" && t.conf.Runner != "local" {
		log.Suggestion("runner must be docker or local", &t.workflowConf, &t.workflowConf.Tasks.Aiperf.Runner, defaultRunner)
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip, false) {
		log.Notice("OK: AIPerf skipped")
		return r, nil
	}
	t.applySSHDefaults()
	t.applyStaticDefaults()
	hostname, err := t.resolveHostname(r)
	if err != nil {
		return r, err
	}
	t.conf.Hostname = hostname

	sshResult, err := t.connectWithRetry()
	if err != nil {
		return r, fmt.Errorf("failed to connect to NemoClaw host over SSH: %w", err)
	}
	client := sshResult.Client
	if err := dante_ssh.RequireClient(client); err != nil {
		return r, fmt.Errorf("failed to connect to NemoClaw host over SSH: %w", err)
	}
	// client may be replaced by the detached poll loop when it reconnects after a
	// tunnel drop, so close whatever client is current at return rather than
	// binding Close to the original handle.
	defer func() {
		dante_ssh.CloseClient(client)
	}()
	if sshResult.KeyPath != "" {
		log.Debug("AIPerf SSH auth selected", "method", sshResult.Method, "key_path", sshResult.KeyPath, "host", t.conf.Hostname, "user", t.conf.User)
	} else {
		log.Debug("AIPerf SSH auth selected", "method", sshResult.Method, "host", t.conf.Hostname, "user", t.conf.User)
	}

	log.Notice("Running AIPerf benchmark matrix", "host", t.conf.Hostname, "user", t.conf.User)
	scriptEnv := map[string]string{}
	if t.conf.NGCAPIKey != "" {
		scriptEnv["NGC_API_KEY_VALUE"] = t.conf.NGCAPIKey
	}
	var output []byte
	var runErr error
	if boolValue(t.conf.ReconnectResume, false) {
		output, runErr = t.runBenchmarkDetached(&client, scriptEnv)
	} else {
		output, runErr = dante_ssh.RunScriptStreamingWithEnv(client, t.buildBenchmarkScript(), scriptEnv)
	}
	if len(output) > 0 {
		log.Info("Remote aiperf output captured", "bytes", len(output))
		log.Debug("Remote aiperf stdout/stderr was streamed to the task log; raw per-run output is retained in each aiperf.log artifact")
	}
	// The detached poll loop may have left the client nil after a final tunnel
	// drop; reconnect once so metrics still publish from the on-disk metrics.json.
	if client == nil {
		if res, err := t.connectWithRetry(); err == nil {
			client = res.Client
		}
	}
	metrics := map[string]any(nil)
	publishErr := error(nil)
	if client == nil {
		publishErr = fmt.Errorf("no live SSH client to read remote aiperf metrics")
	} else {
		metrics, publishErr = t.publishRemoteMetrics(client)
	}
	if publishErr != nil {
		log.Warn("Failed to publish aiperf metrics to stats.json", "path", t.remoteMetricsPath(), "error", publishErr)
	}
	if runErr != nil {
		return r, fmt.Errorf("failed to run AIPerf benchmark matrix on NemoClaw host: %w", runErr)
	}

	r.Aiperf = &types.Result{
		Hostname:        t.conf.Hostname,
		User:            t.conf.User,
		StateDir:        normalizeRemoteStateDir(t.conf.StateDir, defaultStateDir),
		ArtifactDir:     normalizeRemoteStateDir(t.conf.ArtifactDir, defaultArtifactDir),
		Runtime:         primaryRuntime(t.conf.Runtime, t.conf.Runtimes, t.conf.RuntimeEndpoints),
		OpenAIBaseURL:   t.conf.OpenAIBaseURL,
		ModelCount:      len(t.conf.Models),
		RunCount:        intFromMap(metrics, "run_count"),
		SuccessfulRuns:  intFromMap(metrics, "successful_runs"),
		FailedRuns:      intFromMap(metrics, "failed_runs"),
		Metrics:         t.remoteMetricsPath(),
		Summary:         t.remoteSummaryPath(),
		ProfileArtifact: t.remoteArtifactDir(),
	}
	return r, nil
}

func (t Task) connectWithRetry() (dante_ssh.ConnectWithFallbackResult, error) {
	deadline := time.Now().Add(defaultSSHConnectTimeout)
	lastErr := error(nil)
	attempt := 1
	for {
		sshResult, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
			Base:         t.workflowConf.SSH,
			IPAddress:    t.conf.Hostname,
			User:         t.conf.User,
			WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
		})
		if err == nil {
			return sshResult, nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			break
		}
		log.Info("Waiting for SSH access for AIPerf", "host", t.conf.Hostname, "user", t.conf.User, "attempt", attempt, "error", err)
		time.Sleep(minDuration(defaultSSHConnectRetryDelay, time.Until(deadline)))
		attempt++
	}
	return dante_ssh.ConnectWithFallbackResult{}, fmt.Errorf("failed to connect within %s: %w", defaultSSHConnectTimeout, lastErr)
}

// runBenchmarkDetached launches the benchmark matrix as a detached remote
// process and polls a log + exit-code sentinel until it finishes, reconnecting
// the SSH/SSM tunnel if it drops mid-run. The benchmark script body is identical
// to the foreground path; only the launch and wait strategy differ, so failure
// semantics (exit status, fail_on_benchmark_error behavior) are preserved.
//
// clientPtr is updated in place when the poll loop reconnects after a tunnel
// drop so the caller can publish metrics over a live connection afterward.
func (t Task) runBenchmarkDetached(clientPtr *dante_ssh.Client, scriptEnv map[string]string) ([]byte, error) {
	launcher := t.buildDetachedLauncherScript(t.buildBenchmarkScript())
	if _, err := dante_ssh.RunScriptStreamingWithEnv(*clientPtr, launcher, scriptEnv); err != nil {
		return nil, fmt.Errorf("failed to launch detached AIPerf benchmark: %w", err)
	}
	// In dry-run the launcher only records an action event and nothing actually
	// runs remotely, so there is no sentinel to poll for.
	if dante_exec.DefaultExecMode == "dry-run" {
		return nil, nil
	}
	return t.pollDetachedBenchmark(clientPtr)
}

// remoteExpandPathFunc is a shell snippet defining expand_path, which resolves a
// tilde-prefixed (or embedded "/~/") path into an absolute path on the remote
// host. The detached launcher and the poll loop MUST use identical expansion so
// the poller looks for the exact sentinel files the launcher wrote; keeping the
// logic in one constant prevents the two from drifting apart.
const remoteExpandPathFunc = `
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
`

// remotePollPrologue returns a shell snippet that resolves the AIPerf sentinel
// paths into RUN_LOG/RUN_EXIT/RUN_PID using the exact same expand_path logic the
// detached launcher used. Prepending this to each poll command lets the remote
// shell perform the tilde expansion itself, so tail/cat/kill target the same
// absolute files the launcher wrote instead of a literal "~/..." path. The
// trailing newline keeps the following command on its own line.
func remotePollPrologue(stateDir string) string {
	return remoteExpandPathFunc +
		"STATE_DIR=" + shellQuote(stateDir) + "\n" +
		`STATE_DIR="$(expand_path "$STATE_DIR" "$HOME/.dante/nemoclaw")"
AIPERF_STATE_DIR="$STATE_DIR/aiperf"
RUN_LOG="$AIPERF_STATE_DIR/run.log"
RUN_EXIT="$AIPERF_STATE_DIR/run.exit"
RUN_PID="$AIPERF_STATE_DIR/run.pid"
`
}

// buildDetachedLauncherScript wraps the benchmark script so it runs under setsid
// (surviving SSH disconnects), records its exit status to a sentinel file, and
// writes a pid file. The benchmark body is base64-embedded so no secret is
// written to disk: NGC_API_KEY_VALUE is exported into the launcher's environment
// (from the stdin bootstrap) and inherited by the detached child in memory.
func (t Task) buildDetachedLauncherScript(benchmarkScript string) string {
	encoded := base64.StdEncoding.EncodeToString([]byte(benchmarkScript))

	var script strings.Builder
	script.WriteString("#!/usr/bin/env bash\n")
	script.WriteString("set -euo pipefail\n")
	script.WriteString("STATE_DIR=" + shellQuote(t.conf.StateDir) + "\n")
	script.WriteString("NGC_API_KEY_VALUE=${NGC_API_KEY_VALUE:-}\n")
	script.WriteString("export NGC_API_KEY_VALUE\n")
	script.WriteString(remoteExpandPathFunc)
	script.WriteString(`
STATE_DIR="$(expand_path "$STATE_DIR" "$HOME/.dante/nemoclaw")"
AIPERF_STATE_DIR="$STATE_DIR/aiperf"
mkdir -p "$AIPERF_STATE_DIR"
RUN_SCRIPT="$AIPERF_STATE_DIR/run.sh"
RUN_WRAPPER="$AIPERF_STATE_DIR/run_wrapper.sh"
RUN_LOG="$AIPERF_STATE_DIR/run.log"
RUN_EXIT="$AIPERF_STATE_DIR/run.exit"
RUN_PID="$AIPERF_STATE_DIR/run.pid"

# Stop and clear any benchmark left over from a previous task attempt so a retry
# starts clean instead of double-running or harvesting a stale exit code.
if [ -f "$RUN_PID" ]; then
  OLD_PID="$(cat "$RUN_PID" 2>/dev/null || true)"
  if [ -n "${OLD_PID:-}" ]; then kill "$OLD_PID" >/dev/null 2>&1 || true; fi
fi
rm -f "$RUN_EXIT" "$RUN_LOG" "$RUN_PID"

printf '%s' '` + encoded + `' | base64 -d > "$RUN_SCRIPT"

# The wrapper records its OWN pid ($$) as the first thing it does. We must not
# use the launcher-side "$!" of "setsid ... &": setsid forks, so that pid
# belongs to the short-lived setsid parent and is gone almost immediately,
# which would make a liveness check see the benchmark as dead at the first poll.
cat > "$RUN_WRAPPER" <<WRAP
#!/usr/bin/env bash
echo \$\$ > "$RUN_PID"
bash "$RUN_SCRIPT"
echo \$? > "$RUN_EXIT"
WRAP

setsid bash "$RUN_WRAPPER" >"$RUN_LOG" 2>&1 </dev/null &
LAUNCHER_BG_PID=$!
disown || true
echo "aiperf benchmark launched detached (launcher bg pid=$LAUNCHER_BG_PID)"
`)
	return script.String()
}

// pollDetachedBenchmark tails the detached run log and watches the exit-code
// sentinel, reconnecting on SSH errors until the benchmark finishes or an
// overall deadline elapses. It returns the streamed combined output and an error
// that mirrors the foreground path when the remote command exits non-zero.
func (t Task) pollDetachedBenchmark(clientPtr *dante_ssh.Client) ([]byte, error) {
	// Resolve the sentinel paths on the remote host with the exact same
	// expand_path logic the launcher used. Building the paths in Go and
	// shell-quoting them would prevent the remote shell from expanding a
	// leading "~", so tail/cat/kill would target a literal "~/..." path that
	// does not exist — making a finished benchmark look like it never stops.
	prologue := remotePollPrologue(t.conf.StateDir)

	overall := time.Duration(t.conf.TimeoutSeconds) * time.Second * detachedOverallWaitScale
	if overall < detachedMinOverallWait {
		overall = detachedMinOverallWait
	}
	deadline := time.Now().Add(overall)

	var output bytes.Buffer
	var lineBuf strings.Builder
	offset := 0
	// Require several consecutive "dead" observations before failing so a single
	// transient read during process startup/teardown can't abort a healthy run.
	deadObservations := 0

	reconnect := func() bool {
		res, err := t.connectWithRetry()
		if err != nil {
			log.Warn("AIPerf reconnect failed while polling detached benchmark", "host", t.conf.Hostname, "error", err)
			return false
		}
		*clientPtr = res.Client
		log.Notice("AIPerf reconnected to detached benchmark", "host", t.conf.Hostname)
		return true
	}

	for {
		if time.Now().After(deadline) {
			flushRemoteLine(&lineBuf)
			return output.Bytes(), fmt.Errorf("timed out after %s waiting for detached AIPerf benchmark to finish", overall)
		}
		if *clientPtr == nil {
			if !reconnect() {
				time.Sleep(detachedReconnectDelay)
				continue
			}
		}

		chunk, err := dante_ssh.CombinedOutputTimeout(*clientPtr, prologue+fmt.Sprintf("tail -c +%d -- \"$RUN_LOG\" 2>/dev/null || true", offset+1), detachedPollCommandTimeout)
		if err != nil {
			dropClient(clientPtr)
			time.Sleep(detachedReconnectDelay)
			continue
		}
		if len(chunk) > 0 {
			streamRemoteChunk(&output, &lineBuf, chunk)
			offset += len(chunk)
		}

		// Order matters: check the exit sentinel first so a benchmark that has
		// already finished (and whose wrapper has exited, leaving a now-dead pid)
		// is read as its real exit code rather than as a dead process. An
		// absent/empty pid file means the wrapper has not recorded its pid yet
		// (startup race), so treat that as still-running rather than dead.
		statusCmd := prologue + "if [ -f \"$RUN_EXIT\" ]; then cat \"$RUN_EXIT\"; elif [ ! -s \"$RUN_PID\" ]; then echo __RUNNING__; elif kill -0 \"$(cat \"$RUN_PID\" 2>/dev/null)\" 2>/dev/null; then echo __RUNNING__; else echo __DEAD__; fi"
		statusOut, err := dante_ssh.CombinedOutputTimeout(*clientPtr, statusCmd, detachedPollCommandTimeout)
		if err != nil {
			dropClient(clientPtr)
			time.Sleep(detachedReconnectDelay)
			continue
		}
		status := strings.TrimSpace(string(statusOut))
		switch status {
		case "__RUNNING__":
			deadObservations = 0
			time.Sleep(detachedPollInterval)
			continue
		case "__DEAD__":
			// A single "dead" reading can be a transient artifact of the
			// startup/teardown race (pid file briefly stale, exit sentinel not
			// yet flushed) or a dropped tunnel returning a stale view. Require
			// several consecutive confirmations, re-establishing the connection
			// between checks, before declaring the benchmark failed.
			deadObservations++
			if deadObservations < detachedDeadConfirmations {
				dropClient(clientPtr)
				time.Sleep(detachedReconnectDelay)
				continue
			}
			flushRemoteLine(&lineBuf)
			err := fmt.Errorf("ssh script failed: remote AIPerf process exited without recording an exit status")
			log.ErrorReason(err, output.Bytes())
			return output.Bytes(), err
		default:
			// Exit sentinel is present. Flush any trailing log bytes the final
			// tail above may have missed before interpreting the status.
			if tail, terr := dante_ssh.CombinedOutputTimeout(*clientPtr, prologue+fmt.Sprintf("tail -c +%d -- \"$RUN_LOG\" 2>/dev/null || true", offset+1), detachedPollCommandTimeout); terr == nil && len(tail) > 0 {
				streamRemoteChunk(&output, &lineBuf, tail)
				offset += len(tail)
			}
			flushRemoteLine(&lineBuf)
			code, perr := strconv.Atoi(status)
			if perr != nil {
				err := fmt.Errorf("ssh script failed: unreadable remote exit status %q", status)
				log.ErrorReason(err, output.Bytes())
				return output.Bytes(), err
			}
			if code != 0 {
				err := fmt.Errorf("ssh script failed: remote command exited with status %d", code)
				log.ErrorReason(err, output.Bytes())
				return output.Bytes(), err
			}
			return output.Bytes(), nil
		}
	}
}

func dropClient(clientPtr *dante_ssh.Client) {
	if clientPtr == nil || *clientPtr == nil {
		return
	}
	_ = (*clientPtr).Close()
	*clientPtr = nil
}

// streamRemoteChunk mirrors a tailed log chunk to the combined buffer and the
// terminal, and emits complete lines to the task report. A residual line buffer
// is kept across chunks so reconnect-boundary splits do not fragment log lines.
func streamRemoteChunk(output *bytes.Buffer, lineBuf *strings.Builder, chunk []byte) {
	output.Write(chunk)
	_, _ = os.Stdout.Write(chunk)
	for _, b := range chunk {
		if b == '\n' || b == '\r' {
			flushRemoteLine(lineBuf)
			continue
		}
		_ = lineBuf.WriteByte(b)
	}
}

func flushRemoteLine(lineBuf *strings.Builder) {
	if lineBuf.Len() == 0 {
		return
	}
	line := strings.ToValidUTF8(lineBuf.String(), "")
	lineBuf.Reset()
	if strings.TrimSpace(line) == "" {
		return
	}
	log.DebugStream("Remote stdout", "content", line)
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) publishRemoteMetrics(client dante_ssh.Client) (map[string]any, error) {
	output, err := dante_ssh.CombinedOutputTimeout(client, remoteReadMetricsCommand(t.remoteMetricsPath()), detachedPollCommandTimeout)
	if err != nil {
		return nil, fmt.Errorf("failed to read remote aiperf metrics: %w", err)
	}
	if strings.TrimSpace(string(output)) == "" {
		log.Debug("Remote aiperf metrics file was not present", "path", t.remoteMetricsPath())
		return nil, nil
	}
	log.DebugText("Remote aiperf metrics JSON", string(output))
	if err := nemoclawmetrics.PublishJSON(TaskName, output); err != nil {
		return nil, err
	}
	var metrics map[string]any
	if err := json.Unmarshal(output, &metrics); err != nil {
		log.Warn("Failed to parse remote aiperf metrics for task result", "path", t.remoteMetricsPath(), "error", err)
		return nil, nil
	}
	return metrics, nil
}

func remoteReadMetricsCommand(path string) string {
	return nemoclawmetrics.RemoteReadCommand(path)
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
	return "", fmt.Errorf("hostname is required; set tasks.aiperf.hostname or ssh.ip_address, or run provision-nemoclaw-vm before aiperf")
}

func (t Task) workflowRunsProvisionBefore(currentTaskName string) bool {
	workflowName := strings.TrimSpace(t.workflowConf.WorkflowName)
	if workflowName == "" {
		return false
	}
	for _, invocation := range t.workflowConf.Workflows[workflowName] {
		if invocation.Name == currentTaskName {
			return false
		}
		if invocation.Name == "provision-nemoclaw-vm" {
			return true
		}
	}
	return false
}

func (t Task) buildBenchmarkScript() string {
	t.applySSHDefaults()
	t.applyStaticDefaults()

	configJSON := mustJSON(map[string]any{
		"runner":                       strings.TrimSpace(t.conf.Runner),
		"container_image":              strings.TrimSpace(t.conf.ContainerImage),
		"pull_container_image":         boolValue(t.conf.PullContainerImage, true),
		"container_use_gpus":           boolValue(t.conf.ContainerUseGPUs, true),
		"container_args":               normalizedArgs(t.conf.ContainerArgs),
		"aiperf_binary":                t.conf.AIPerfBinary,
		"install_if_missing":           boolValue(t.conf.InstallIfMissing, false),
		"aiperf_package":               strings.TrimSpace(t.conf.AIPerfPackage),
		"aiperf_venv":                  strings.TrimSpace(t.conf.AIPerfVenv),
		"runtime":                      strings.TrimSpace(t.conf.Runtime),
		"runtime_endpoints":            cloneStringMap(t.conf.RuntimeEndpoints),
		"openai_base_url":              strings.TrimSpace(t.conf.OpenAIBaseURL),
		"targets":                      targetConfigsForJSON(t.conf.Targets),
		"skip_unreachable_targets":     boolValue(t.conf.SkipUnreachableTargets, false),
		"models":                       normalizedArgs(t.conf.Models),
		"runtimes":                     normalizedArgs(t.conf.Runtimes),
		"concurrency":                  positiveInts(t.conf.Concurrency, []int{1}),
		"input_tokens":                 positiveInts(t.conf.InputTokens, []int{200}),
		"output_tokens":                positiveInts(t.conf.OutputTokens, []int{128}),
		"request_count":                t.conf.RequestCount,
		"warmup_requests":              t.conf.WarmupRequests,
		"timeout_seconds":              t.conf.TimeoutSeconds,
		"endpoint_timeout_seconds":     t.conf.EndpointTimeoutSeconds,
		"header_proxy_timeout_seconds": t.conf.HeaderProxyTimeoutSeconds,
		"endpoint_type":                strings.TrimSpace(t.conf.EndpointType),
		"tokenizer":                    strings.TrimSpace(t.conf.Tokenizer),
		"tokenizers":                   cloneStringMap(t.conf.Tokenizers),
		"ui":                           strings.TrimSpace(t.conf.UI),
		"streaming":                    boolValue(t.conf.Streaming, true),
		"fail_on_benchmark_error":      boolValue(t.conf.FailOnBenchmarkError, false),
		"run_isolation_benchmarks":     boolValue(t.conf.RunIsolationBenchmarks, true),
		"warn_only_agent_failures_with_isolation": boolValue(t.conf.WarnOnlyAgentFailuresWithIsolation, true),
		"extra_args": normalizedArgs(t.conf.ExtraArgs),
	})

	var script strings.Builder
	script.WriteString("#!/usr/bin/env bash\n")
	script.WriteString("set -euo pipefail\n")
	script.WriteString("STATE_DIR=" + shellQuote(t.conf.StateDir) + "\n")
	script.WriteString("ARTIFACT_DIR=" + shellQuote(t.conf.ArtifactDir) + "\n")
	script.WriteString("AIPERF_CONFIG_JSON=" + shellQuote(configJSON) + "\n")
	script.WriteString("NGC_API_KEY_VALUE=${NGC_API_KEY_VALUE:-}\n")
	script.WriteString(`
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
ARTIFACT_DIR="$(expand_path "$ARTIFACT_DIR" "$HOME/.dante/nemoclaw/aiperf/artifacts")"
AIPERF_STATE_DIR="$STATE_DIR/aiperf"
METRICS_PATH="$AIPERF_STATE_DIR/metrics.json"
SUMMARY_PATH="$AIPERF_STATE_DIR/summary.json"
mkdir -p "$AIPERF_STATE_DIR" "$ARTIFACT_DIR"
rm -f "$METRICS_PATH" "$SUMMARY_PATH"

export AIPERF_CONFIG_JSON AIPERF_STATE_DIR ARTIFACT_DIR METRICS_PATH SUMMARY_PATH NGC_API_KEY_VALUE

if ! command -v python3 >/dev/null 2>&1; then
  echo "python3 is required to normalize AIPerf benchmark metrics" >&2
  exit 1
fi

python3 - <<'PY'
import atexit
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import http.client
import json
import math
import os
from pathlib import Path
import re
import select
import shlex
import shutil
import socket
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

state_dir = Path(os.environ["AIPERF_STATE_DIR"])
artifact_root = Path(os.environ["ARTIFACT_DIR"])
metrics_path = Path(os.environ["METRICS_PATH"])
summary_path = Path(os.environ["SUMMARY_PATH"])
config = json.loads(os.environ["AIPERF_CONFIG_JSON"])
started_ms = int(time.time() * 1000)

def as_list(value):
    if value is None:
        return []
    if isinstance(value, list):
        return value
    return [value]

def clean_strings(values):
    out = []
    for value in as_list(values):
        text = str(value).strip()
        if text:
            out.append(text)
    return out

def positive_ints(values, fallback):
    out = []
    for value in as_list(values):
        try:
            parsed = int(value)
        except Exception:
            continue
        if parsed > 0:
            out.append(parsed)
    return out or fallback

def slug(value):
    text = re.sub(r"[^A-Za-z0-9_.-]+", "_", str(value).strip())
    text = text.strip("._")
    return text or "value"

def run_text(args):
    try:
        return subprocess.check_output(args, text=True, stderr=subprocess.DEVNULL).strip()
    except Exception:
        return ""

def gpu_snapshot():
    csv = run_text(["nvidia-smi", "--query-gpu=name", "--format=csv,noheader"])
    names = [line.strip() for line in csv.splitlines() if line.strip()]
    return {
        "gpu_type": names[0] if names else None,
        "gpu_count": len(names),
        "gpus": names,
    }

def read_json(path):
    try:
        with open(path, "r", encoding="utf-8") as fh:
            return json.load(fh)
    except Exception:
        return None

def write_json(path, payload):
    path.parent.mkdir(parents=True, exist_ok=True)
    with open(path, "w", encoding="utf-8") as fh:
        json.dump(payload, fh, indent=2, sort_keys=True)
        fh.write("\n")

def read_state_env_file(path):
    values = {}
    try:
        lines = Path(path).read_text(encoding="utf-8").splitlines()
    except Exception:
        return values
    for line in lines:
        text = line.strip()
        if not text or text.startswith("#") or "=" not in text:
            continue
        key, value = text.split("=", 1)
        key = key.strip()
        value = value.strip().strip("'\"")
        if key:
            values[key] = value
    return values

def read_first_line(path):
    try:
        for line in Path(path).read_text(encoding="utf-8").splitlines():
            text = line.strip()
            if text:
                return text
    except Exception:
        return ""
    return ""

def token_from_fragment_url(raw_url):
    try:
        parsed = urllib.parse.urlparse(str(raw_url or ""))
        values = urllib.parse.parse_qs(parsed.fragment)
        token_values = values.get("token") or []
        return str(token_values[0] if token_values else "").strip()
    except Exception:
        return ""

state_env = {}
for env_name in ("deploy.env", "validate.env"):
    state_env.update(read_state_env_file(state_dir.parent / env_name))
    state_env.update(read_state_env_file(state_dir / env_name))
if "OPENCLAW_GATEWAY_TOKEN" not in state_env:
    token = token_from_fragment_url(state_env.get("OPENCLAW_DASHBOARD_URL"))
    if token:
        state_env["OPENCLAW_GATEWAY_TOKEN"] = token

def hermes_api_server_key_from_sandbox():
    for key_name in ("HERMES_API_SERVER_KEY", "API_SERVER_KEY"):
        value = os.environ.get(key_name) or state_env.get(key_name)
        if value:
            return str(value).strip()
    docker = shutil.which("docker")
    if not docker:
        return ""
    try:
        raw = subprocess.check_output(
            [docker, "ps", "--format", "{{.ID}}\t{{.Names}}"],
            text=True,
            stderr=subprocess.DEVNULL,
            timeout=10,
        )
    except Exception:
        return ""
    sandbox_name = str(state_env.get("SANDBOX_NAME") or state_env.get("NEMOCLAW_SANDBOX_NAME") or "nemoclaw").strip().lower()
    container_ids = []
    for line in raw.splitlines():
        parts = line.split("\t", 1)
        if not parts or not parts[0].strip():
            continue
        name = parts[1].strip() if len(parts) > 1 else ""
        if sandbox_name and sandbox_name in name.lower():
            container_ids.append(parts[0].strip())
    for container_id in container_ids:
        try:
            token = subprocess.check_output(
                [
                    docker,
                    "exec",
                    container_id,
                    "sh",
                    "-lc",
                    "set -a; [ ! -f /sandbox/.hermes/.env ] || . /sandbox/.hermes/.env; printf '%s' \"${API_SERVER_KEY:-}\"",
                ],
                text=True,
                stderr=subprocess.DEVNULL,
                timeout=10,
            ).strip()
        except Exception:
            continue
        if token:
            return token
    return ""

hermes_api_server_key = hermes_api_server_key_from_sandbox()
if hermes_api_server_key:
    state_env.setdefault("HERMES_API_SERVER_KEY", hermes_api_server_key)
    state_env.setdefault("API_SERVER_KEY", hermes_api_server_key)

def expand_config_value(value):
    text = str(value or "")
    def replace_braced(match):
        name = match.group(1)
        return os.environ.get(name, state_env.get(name, ""))
    text = re.sub(r"\$\{([A-Za-z_][A-Za-z0-9_]*)\}", replace_braced, text)
    def replace_plain(match):
        name = match.group(1)
        return os.environ.get(name, state_env.get(name, ""))
    return re.sub(r"\$([A-Za-z_][A-Za-z0-9_]*)", replace_plain, text)

def normalize_headers(headers):
    if not isinstance(headers, dict):
        return {}
    normalized = {}
    for key, value in headers.items():
        name = str(key or "").strip()
        text = expand_config_value(value).strip()
        if name and text:
            normalized[name] = text
    return normalized

def url_for_models(base_url):
    return base_url.rstrip("/") + "/models"

def wait_for_endpoint(runtime, base_url, timeout_seconds):
    deadline = time.time() + max(1, int(timeout_seconds))
    last_error = None
    while time.time() < deadline:
        try:
            request = urllib.request.Request(url_for_models(base_url), method="GET")
            with urllib.request.urlopen(request, timeout=10) as response:
                body = response.read().decode("utf-8")
            return json.loads(body), None
        except Exception as exc:
            last_error = str(exc)
            time.sleep(3)
    return None, "OpenAI-compatible /models endpoint for %s did not become reachable before timeout: %s" % (runtime, last_error or "unknown error")

def discover_model(models_response):
    if not isinstance(models_response, dict):
        return ""
    data = models_response.get("data") or []
    if not data:
        return ""
    first = data[0]
    if isinstance(first, dict):
        return str(first.get("id") or "").strip()
    return ""

def discovered_model_ids(models_response):
    if not isinstance(models_response, dict):
        return set()
    ids = set()
    for item in models_response.get("data") or []:
        if isinstance(item, dict):
            model_id = str(item.get("id") or "").strip()
            if model_id:
                ids.add(model_id)
        elif str(item).strip():
            ids.add(str(item).strip())
    return ids

def normalize_key(value):
    return re.sub(r"[^a-z0-9]+", "_", value.lower()).strip("_")

def leaves(value, path=()):
    if isinstance(value, dict):
        for key, item in value.items():
            yield from leaves(item, path + (str(key),))
    elif isinstance(value, list):
        for index, item in enumerate(value):
            yield from leaves(item, path + (str(index),))
    else:
        yield path, value

def number(value):
    if isinstance(value, bool) or value is None:
        return None
    if isinstance(value, (int, float)):
        if isinstance(value, float) and (math.isnan(value) or math.isinf(value)):
            return None
        return float(value)
    try:
        return float(str(value).strip())
    except Exception:
        return None

def metric_leaf_index(payload):
    index = []
    if payload is None:
        return index
    for path, value in leaves(payload):
        parsed = number(value)
        if parsed is None:
            continue
        normalized_path = normalize_key(" ".join(path))
        leaf = normalize_key(path[-1] if path else "")
        index.append((normalized_path, leaf, parsed))
    return index

def pick_by_terms(index, families, quantile_terms=()):
    family_terms = [normalize_key(term) for term in families]
    q_terms = [normalize_key(term) for term in quantile_terms]
    for full_path, leaf, value in index:
        has_family = any(term and term in full_path for term in family_terms)
        has_quantile = not q_terms or any(term and (term == leaf or term in full_path) for term in q_terms)
        if has_family and has_quantile:
            return value
    return None

def profile_top_level_number(profile, keys):
    if not isinstance(profile, dict):
        return None
    for key in keys:
        value = profile.get(key)
        parsed = number(value)
        if parsed is not None:
            return parsed
        if isinstance(value, dict):
            for nested_key in ("avg", "sum", "count", "value", "total"):
                parsed = number(value.get(nested_key))
                if parsed is not None:
                    return parsed
    return None

def profile_error_count(profile):
    return profile_top_level_number(profile, [
        "error_request_count",
        "failed_request_count",
        "request_failures",
        "errors",
        "error_count",
    ])

def profile_success_count(profile, expected_request_count=None):
    explicit_success_count = profile_top_level_number(profile, [
        "successful_request_count",
        "success_request_count",
        "completed_request_count",
        "request_count_successful",
    ])
    if explicit_success_count is not None:
        return explicit_success_count

    # AIPerf 0.8.x exports successful requests as top-level request_count and
    # failed requests separately as error_request_count. Only treat
    # request_count as a success count when the paired error field is present
    # and the two counts reconcile with the requested cell size.
    error_count = profile_error_count(profile)
    request_count = profile_top_level_number(profile, ["request_count"])
    if error_count is None or request_count is None:
        return None
    if expected_request_count:
        total = request_count + error_count
        if abs(total - expected_request_count) <= 0.001:
            return request_count
        return None
    if error_count > 0:
        return request_count
    return None

def compact_profile_error_summary(profile):
    if not isinstance(profile, dict):
        return []
    summary = profile.get("error_summary")
    if not isinstance(summary, list):
        return []
    out = []
    for item in summary[:5]:
        if not isinstance(item, dict):
            continue
        details = item.get("error_details") if isinstance(item.get("error_details"), dict) else {}
        out.append({
            "count": item.get("count"),
            "type": details.get("type") or item.get("type"),
            "message": details.get("message") or item.get("message"),
        })
    return out

def profile_failure_summary(profile, expected_request_count):
    if profile is None:
        return "profile_export_aiperf.json could not be parsed as JSON"
    error_count = profile_error_count(profile)
    success_count = profile_success_count(profile, expected_request_count)
    error_summary = compact_profile_error_summary(profile)
    if not error_summary and not error_count:
        return ""
    if success_count is not None and success_count > 0:
        return ""
    if expected_request_count and error_count is not None and error_count >= expected_request_count:
        detail = error_summary[0].get("message") if error_summary else ""
        if detail:
            return "AIPerf export contains no successful requests and %.0f errors: %s" % (error_count, detail)
        return "AIPerf export contains no successful requests and %.0f errors" % error_count
    if error_summary and success_count in (None, 0):
        detail = error_summary[0].get("message") if error_summary else ""
        if detail:
            return "AIPerf export contains only request errors: %s" % detail
        return "AIPerf export contains only request errors"
    return ""

def normalize_profile(profile, runtime, model, concurrency, input_tokens, output_tokens, artifact_dir, export_path, gpu, request_count):
    index = metric_leaf_index(profile)
    output_tps = pick_by_terms(index, [
        "output_tokens_per_second",
        "output_token_throughput",
        "output_throughput",
        "generation_tokens_per_second",
    ])
    requests_per_second = pick_by_terms(index, [
        "requests_per_second",
        "request_throughput",
        "request_rate",
    ])
    tokens_per_second_per_user = pick_by_terms(index, [
        "tokens_per_second_per_user",
        "tokens_per_user_per_second",
        "per_user_tokens_per_second",
    ])
    if tokens_per_second_per_user is None and output_tps is not None and concurrency > 0:
        tokens_per_second_per_user = output_tps / concurrency
    errors = pick_by_terms(index, ["errors", "error_count", "failed_requests", "request_failures"])
    if errors is None:
        errors = profile_error_count(profile)
    success_count = profile_success_count(profile, request_count)
    return {
        "runtime": runtime,
        "model": model,
        "gpu_type": gpu.get("gpu_type"),
        "gpu_count": gpu.get("gpu_count"),
        "concurrency": concurrency,
        "input_tokens_mean": input_tokens,
        "output_tokens_mean": output_tokens,
        "ttft_p50": pick_by_terms(index, ["ttft", "time_to_first_token"], ["p50", "50"]),
        "ttft_p90": pick_by_terms(index, ["ttft", "time_to_first_token"], ["p90", "90"]),
        "ttft_p99": pick_by_terms(index, ["ttft", "time_to_first_token"], ["p99", "99"]),
        "itl_p50": pick_by_terms(index, ["itl", "inter_token_latency"], ["p50", "50"]),
        "itl_p90": pick_by_terms(index, ["itl", "inter_token_latency"], ["p90", "90"]),
        "itl_p99": pick_by_terms(index, ["itl", "inter_token_latency"], ["p99", "99"]),
        "request_latency_p50": pick_by_terms(index, ["request_latency", "e2e_latency", "end_to_end_latency", "latency"], ["p50", "50"]),
        "request_latency_p90": pick_by_terms(index, ["request_latency", "e2e_latency", "end_to_end_latency", "latency"], ["p90", "90"]),
        "request_latency_p99": pick_by_terms(index, ["request_latency", "e2e_latency", "end_to_end_latency", "latency"], ["p99", "99"]),
        "output_tokens_per_second": output_tps,
        "requests_per_second": requests_per_second,
        "tokens_per_second_per_user": tokens_per_second_per_user,
        "errors": errors or 0,
        "successful_requests": success_count,
        "failed_requests": errors or 0,
        "aiperf_error_summary": compact_profile_error_summary(profile),
        "artifact_dir": str(artifact_dir),
        "profile_export": str(export_path) if export_path else None,
    }

def apply_profile_result(run_record, profile_result, runtime, model, concurrency, input_tokens, output_tokens, combo_dir, gpu, request_count):
    run_record["duration_ms"] = profile_result["duration_ms"]
    run_record["exit_code"] = profile_result["exit_code"]
    if profile_result["exit_code"] != 0:
        run_record["error"] = concise_failure_line(profile_result["stdout_tail"]) or "aiperf profile exited with code %s" % profile_result["exit_code"]
        run_record["stdout_tail"] = profile_result["stdout_tail"]
        return False
    if not profile_result["profile_export"]:
        run_record["error"] = "profile_export_aiperf.json was not produced"
        run_record["stdout_tail"] = profile_result["stdout_tail"]
        return False

    profile = read_json(profile_result["profile_export"])
    if profile is not None:
        run_record.update(normalize_profile(profile, runtime, model, concurrency, input_tokens, output_tokens, combo_dir, profile_result["profile_export"], gpu, request_count))
    else:
        run_record["profile_export"] = str(profile_result["profile_export"])
    profile_failure = profile_failure_summary(profile, request_count)
    if profile_failure:
        run_record["error"] = profile_failure
        if profile is not None:
            run_record["aiperf_error_summary"] = compact_profile_error_summary(profile)
        return False

    error_count = profile_error_count(profile)
    success_count = profile_success_count(profile, request_count)
    if error_count and success_count and success_count > 0:
        run_record["status"] = "warning"
        run_record["warning"] = (
            "AIPerf profile completed with %.0f successful requests and %.0f request errors"
            % (success_count, error_count)
        )
        run_record["aiperf_error_summary"] = compact_profile_error_summary(profile)
    else:
        run_record["status"] = "success"
    return True

def normalize_tokenizer_key(value):
    return str(value or "").strip().lower()

def known_tokenizer_for_model(model):
    normalized = normalize_tokenizer_key(model)
    # NIM model IDs do not always resolve to the Hugging Face tokenizer AIPerf
    # should use, so keep scoped defaults while still allowing dante.yaml to
    # override them.
    known = {
        "meta/llama-3.1-8b-instruct": "hugging-quants/Meta-Llama-3.1-8B-Instruct-AWQ-INT4",
        "inference/meta/llama-3.1-8b-instruct": "hugging-quants/Meta-Llama-3.1-8B-Instruct-AWQ-INT4",
        "nvidia/nemotron-3-ultra-550b-a55b": "nvidia/NVIDIA-Nemotron-3-Ultra-550B-A55B-NVFP4",
        "inference/nvidia/nemotron-3-ultra-550b-a55b": "nvidia/NVIDIA-Nemotron-3-Ultra-550B-A55B-NVFP4",
        "nvidia/nvidia-nemotron-3-ultra-550b-a55b-nvfp4": "nvidia/NVIDIA-Nemotron-3-Ultra-550B-A55B-NVFP4",
        "nvidia/nemotron-3-super-120b-a12b": "nvidia/NVIDIA-Nemotron-3-Super-120B-A12B-NVFP4",
        "nvidia/nvidia-nemotron-3-super-120b-a12b-nvfp4": "nvidia/NVIDIA-Nemotron-3-Super-120B-A12B-NVFP4",
        "nvidia/nemotron-3-nano-30b-a3b": "nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B-NVFP4",
        "nvidia/nvidia-nemotron-3-nano-30b-a3b-nvfp4": "nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B-NVFP4",
        "nvidia/nvidia-nemotron-nano-9b-v2": "nvidia/NVIDIA-Nemotron-Nano-9B-v2",
        "inference/nvidia/nvidia-nemotron-nano-9b-v2": "nvidia/NVIDIA-Nemotron-Nano-9B-v2",
        "nemotron-3-nano:30b": "nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B-NVFP4",
        "nemotron-3-nano": "nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B-NVFP4",
        "nvidia/qwen3.6-35b-a3b-nvfp4": "nvidia/Qwen3.6-35B-A3B-NVFP4",
        "qwen/qwen2.5-7b-instruct": "Qwen/Qwen2.5-7B-Instruct",
        "gpt-oss:20b": "openai/gpt-oss-20b",
    }
    return known.get(normalized, "")

def tokenizer_for(target, model):
    runtime = str(target.get("name") or target.get("runtime") or "").strip()
    configured = str(target.get("tokenizer") or config.get("tokenizer") or "").strip()
    if configured:
        return configured
    tokenizers = {}
    if isinstance(config.get("tokenizers"), dict):
        tokenizers.update(config.get("tokenizers"))
    if isinstance(target.get("tokenizers"), dict):
        tokenizers.update(target.get("tokenizers"))
    normalized_map = {
        normalize_tokenizer_key(key): str(value).strip()
        for key, value in tokenizers.items()
        if str(key).strip() and str(value).strip()
    }
    candidates = [
        model,
        "%s/%s" % (runtime, model),
        "%s:%s" % (runtime, model),
        runtime,
    ]
    for candidate in candidates:
        tokenizer = normalized_map.get(normalize_tokenizer_key(candidate))
        if tokenizer:
            return tokenizer
    known = known_tokenizer_for_model(model)
    if known:
        return known
    return str(model or "").strip()

def target_bool(target, key, fallback):
    if key in target and target.get(key) is not None:
        return bool(target.get(key))
    return bool(fallback)

def target_strings(target, key, fallback=None):
    values = clean_strings(target.get(key))
    if values:
        return values
    return clean_strings(fallback)

def merge_target_extra_args(target):
    return clean_strings(config.get("extra_args")) + clean_strings(target.get("extra_args"))

def target_endpoint_type(target):
    return str(target.get("endpoint_type") or config.get("endpoint_type") or "chat").strip() or "chat"

def target_streaming(target):
    if target.get("streaming") is not None:
        return bool(target.get("streaming"))
    return bool(config.get("streaming", True))

def target_request_body_overrides(target):
    overrides = target.get("request_body_overrides")
    return overrides if isinstance(overrides, dict) else {}

def deep_merge_json_object(base, overrides):
    if not isinstance(base, dict) or not isinstance(overrides, dict):
        return base
    for key, value in overrides.items():
        if isinstance(value, dict) and isinstance(base.get(key), dict):
            deep_merge_json_object(base[key], value)
        else:
            base[key] = value
    return base

def chat_completions_url(base_url):
    return str(base_url or "").rstrip("/") + "/chat/completions"

HTTP_BODY_PREVIEW_BYTES = 8192
HTTP_DIAGNOSTIC_LOG_LIMIT = 3
UNREDACTED_DIAGNOSTICS = str(os.environ.get("AIPERF_UNREDACTED") or "").strip().lower() in ("1", "true", "yes", "on")
SENSITIVE_HEADER_RE = re.compile(r"(?i)(authorization|cookie|api[-_]?key|token|secret|password)")
URL_SECRET_RE = re.compile(r"(?i)([?&](?:token|api_key|key|password|secret)=)([^&\s\"']+)")
http_diagnostic_print_counts = {}

def diagnostic_text(value):
    text = str(value)
    if UNREDACTED_DIAGNOSTICS:
        return text
    return URL_SECRET_RE.sub(r"\1<redacted>", text)

def diagnostic_headers(headers):
    out = {}
    for key, value in (headers or {}).items():
        name = str(key)
        if not UNREDACTED_DIAGNOSTICS and SENSITIVE_HEADER_RE.search(name):
            out[name] = "<redacted>"
        else:
            out[name] = diagnostic_text(value)
    return out

def body_preview(raw, total_length=None, limit=HTTP_BODY_PREVIEW_BYTES):
    if raw is None:
        raw = b""
    if isinstance(raw, str):
        encoded = raw.encode("utf-8", errors="replace")
    else:
        encoded = bytes(raw)
    length = len(encoded) if total_length is None else int(total_length or 0)
    return {
        "preview": encoded[:limit].decode("utf-8", errors="replace"),
        "bytes": length,
        "truncated": length > limit,
    }

def diagnostic_request_body(raw, total_length=None, limit=HTTP_BODY_PREVIEW_BYTES):
    preview = body_preview(raw, total_length, limit)
    if not UNREDACTED_DIAGNOSTICS and preview["preview"]:
        preview["preview"] = "<redacted>"
    return preview

def diagnostic_request_json(value):
    if UNREDACTED_DIAGNOSTICS:
        return value
    if isinstance(value, dict):
        redacted = {}
        for key, item in value.items():
            name = str(key)
            if SENSITIVE_HEADER_RE.search(name) or name.lower() in ("content", "prompt", "messages"):
                redacted[name] = "<redacted>"
            else:
                redacted[name] = diagnostic_request_json(item)
        return redacted
    if isinstance(value, list):
        return [diagnostic_request_json(item) for item in value]
    return value

def print_http_diagnostic(reason, record):
    target = str(record.get("target") or "target")
    key = "%s/%s" % (target, reason)
    count = http_diagnostic_print_counts.get(key, 0)
    if count >= HTTP_DIAGNOSTIC_LOG_LIMIT:
        return
    http_diagnostic_print_counts[key] = count + 1
    payload = json.dumps(record, sort_keys=True)
    print("AIPerf HTTP diagnostic %s: %s" % (reason, payload[:20000]), file=sys.stderr, flush=True)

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

def compact_chat_probe(probe):
    return {
        "target": probe.get("target"),
        "model": probe.get("model"),
        "url": probe.get("url"),
        "artifact": probe.get("artifact"),
        "status_code": probe.get("status_code"),
        "content_type": probe.get("content_type"),
        "streaming": probe.get("streaming"),
        "object": probe.get("object"),
        "stream_object_values": probe.get("stream_object_values"),
        "openai_object_present": probe.get("openai_object_present"),
        "error": probe.get("error"),
    }

def host_port_from_state_file(path):
    value = read_first_line(path)
    if not value or ":" not in value:
        return "", 0
    host, port = value.rsplit(":", 1)
    try:
        parsed_port = int(port)
    except Exception:
        parsed_port = 0
    return host.strip(), parsed_port

def model_from_models_response(base_url):
    try:
        request = urllib.request.Request(url_for_models(base_url), method="GET")
        with urllib.request.urlopen(request, timeout=15) as response:
            body = response.read().decode("utf-8")
        return discover_model(json.loads(body))
    except Exception:
        return ""

def direct_backend_endpoint_from_state():
    provider = str(state_env.get("INFERENCE_PROXY_PROVIDER") or "").strip().lower()
    target_host = str(state_env.get("INFERENCE_PROXY_TARGET_HOST") or "").strip()
    try:
        target_port = int(str(state_env.get("INFERENCE_PROXY_TARGET_PORT") or "0").strip())
    except Exception:
        target_port = 0
    endpoint_path = "/v1"
    endpoint_url = str(state_env.get("INFERENCE_PROXY_ENDPOINT_URL") or "").strip()
    if endpoint_url:
        try:
            parsed = urllib.parse.urlparse(endpoint_url)
            if parsed.path:
                endpoint_path = parsed.path
        except Exception:
            pass
    if target_host and target_port > 0:
        return {
            "provider": provider or "direct-backend",
            "base_url": "http://%s:%s%s" % (target_host, target_port, endpoint_path),
        }

    for candidate_provider, state_file, path in (
        ("nim", state_dir / "nim" / "nim-host", "/v1"),
        ("vllm", state_dir / "vllm" / "vllm-host", "/v1"),
        ("ollama", state_dir / "ollama" / "ollama-host", "/v1"),
    ):
        host, port = host_port_from_state_file(state_file)
        if port > 0:
            return {
                "provider": candidate_provider,
                "base_url": "http://127.0.0.1:%s%s" % (port, path),
            }
    return None

def direct_backend_model(provider, base_url, fallback_model):
    discovered = model_from_models_response(base_url)
    if discovered:
        return discovered
    provider = str(provider or "").strip().lower()
    if provider == "nim":
        model = read_first_line(state_dir / "nim" / "model-name")
        if model:
            return model
    if provider == "vllm":
        models_response = read_json(state_dir / "vllm" / "models-response.json")
        model = discover_model(models_response)
        if model:
            return model
    if provider == "ollama":
        model = read_first_line(state_dir / "ollama" / "preload-models")
        if model:
            return model
    return fallback_model

def should_probe_direct_backend(target):
    return not bool(target.get("isolation")) and (bool(target.get("headers")) or bool(target.get("agent")))

def target_is_agent(target):
    return bool(target.get("headers")) or bool(str(target.get("agent") or "").strip())

def target_is_primary(target):
    return not bool(target.get("isolation"))

def target_provider(target):
    return str(target.get("provider") or "").strip().lower()

def target_is_direct_provider(target):
    return (
        target_is_primary(target)
        and not target_is_agent(target)
        and str(target.get("group") or "").strip().lower() == "direct"
        and target_provider(target) in ("ollama", "vllm", "nim")
    )

def missing_direct_provider_target_warnings(targets):
    direct_providers = {target_provider(target) for target in targets if target_is_direct_provider(target)}
    warnings = []
    for target in targets:
        if not target_is_primary(target) or not target_is_agent(target):
            continue
        provider = target_provider(target)
        if provider not in ("ollama", "vllm", "nim") or provider in direct_providers:
            continue
        target_name = str(target.get("name") or target.get("runtime") or "agent").strip() or "agent"
        warnings.append(
            "AIPerf target contract missing direct %s provider benchmark for agent target %s; add %s-direct alongside the OpenClaw/Hermes target so direct runtime and agent-layer performance are both measured."
            % (provider, target_name, provider)
        )
    return warnings

def probe_direct_backend_for_target(target, fallback_model):
    if not should_probe_direct_backend(target):
        return None
    endpoint = direct_backend_endpoint_from_state()
    if not endpoint:
        return None
    direct_base_url = str(endpoint.get("base_url") or "").strip()
    if not direct_base_url:
        return None
    if direct_base_url.rstrip("/") == str(target.get("base_url") or "").strip().rstrip("/"):
        return None
    provider = str(endpoint.get("provider") or "direct-backend").strip() or "direct-backend"
    model = direct_backend_model(provider, direct_base_url, fallback_model)
    direct_target = {
        "name": "%s-direct-backend" % (target.get("name") or provider),
        "runtime": provider,
        "provider": provider,
        "group": "direct-backend",
        "base_url": direct_base_url,
        "headers": {},
        "request_body_overrides": target_request_body_overrides(target),
        "streaming": target.get("streaming"),
    }
    probe = probe_chat_completion(direct_target, model, direct_base_url)
    probe["compared_with_target"] = target.get("name")
    compact = compact_chat_probe(probe)
    compact["compared_with_target"] = target.get("name")
    compact["provider"] = provider
    return compact

def direct_backend_isolation_target(target):
    if not target_is_agent(target):
        return None
    endpoint = direct_backend_endpoint_from_state()
    if not endpoint:
        return None
    direct_base_url = str(endpoint.get("base_url") or "").strip()
    if not direct_base_url:
        return None
    if direct_base_url.rstrip("/") == str(target.get("base_url") or "").strip().rstrip("/"):
        return None
    provider = str(endpoint.get("provider") or "direct-backend").strip() or "direct-backend"
    primary_models = target_strings(target, "models", config.get("models"))
    fallback_model = primary_models[0] if primary_models else ""
    model = direct_backend_model(provider, direct_base_url, fallback_model)
    payload = {
        "runtime": provider,
        "provider": provider,
        "group": "isolation",
        "base_url": direct_base_url,
        "models": [model] if model else [],
        "streaming": target_streaming(target),
        "request_body_overrides": target_request_body_overrides(target),
        "benchmark_role": "isolation",
        "isolation": True,
        "isolation_type": "direct-backend",
        "primary_target": target.get("name"),
    }
    return normalize_target("%s-direct-backend" % target.get("name"), payload)

def non_streaming_isolation_target(target):
    if not target_is_agent(target) or not target_streaming(target):
        return None
    payload = dict(target)
    payload["group"] = "isolation"
    payload["streaming"] = False
    payload["benchmark_role"] = "isolation"
    payload["isolation"] = True
    payload["isolation_type"] = "non-streaming"
    payload["primary_target"] = target.get("name")
    return normalize_target("%s-non-streaming" % target.get("name"), payload)

def expand_isolation_targets(targets):
    if not bool(config.get("run_isolation_benchmarks", True)):
        return targets
    expanded = []
    seen = set()
    for target in targets:
        name = str(target.get("name") or "").strip()
        if name and name not in seen:
            expanded.append(target)
            seen.add(name)
        if bool(target.get("isolation")):
            continue
        for candidate in (
            direct_backend_isolation_target(target),
            non_streaming_isolation_target(target),
        ):
            if not candidate:
                continue
            candidate_name = str(candidate.get("name") or "").strip()
            if not candidate_name or candidate_name in seen:
                continue
            expanded.append(candidate)
            seen.add(candidate_name)
    return expanded

def probe_chat_completion(target, model, endpoint):
    runtime = str(target.get("name") or target.get("runtime") or "runtime")
    streaming = target_streaming(target)
    probe_dir = artifact_root / "diagnostics" / slug(runtime) / slug(model)
    probe_path = probe_dir / "chat-completion-probe.json"
    payload = {
        "model": model,
        "messages": [{"role": "user", "content": "Reply with one short word."}],
        "max_tokens": 32,
        "temperature": 0,
        "stream": streaming,
    }
    deep_merge_json_object(payload, target_request_body_overrides(target))
    request_headers = {"Content-Type": "application/json"}
    body_bytes = json.dumps(payload).encode("utf-8")
    request_url = chat_completions_url(endpoint)
    result = {
        "target": runtime,
        "model": model,
        "url": diagnostic_text(request_url),
        "streaming": streaming,
        "request": {
            "method": "POST",
            "headers": diagnostic_headers(request_headers),
            "body": diagnostic_request_json(payload),
            "body_preview": diagnostic_request_body(body_bytes),
        },
    }
    try:
        request = urllib.request.Request(request_url, data=body_bytes, headers=request_headers, method="POST")
        with urllib.request.urlopen(request, timeout=90) as response:
            raw_body = response.read(65537)
            result["status_code"] = response.status
            result["response_headers"] = diagnostic_headers(dict(response.getheaders()))
    except urllib.error.HTTPError as exc:
        raw_body = exc.read(65537)
        result["status_code"] = exc.code
        result["response_headers"] = diagnostic_headers(dict(exc.headers.items()))
        result["error"] = "HTTP %s from chat completions probe" % exc.code
    except Exception as exc:
        result["error"] = str(exc)
        write_json(probe_path, result)
        result["artifact"] = str(probe_path)
        print("AIPerf chat probe failed for %s/%s: %s" % (runtime, model, exc), flush=True)
        print_http_diagnostic("chat_probe_exception", result)
        return result

    body_text = raw_body.decode("utf-8", errors="replace")
    result["content_type"] = result.get("response_headers", {}).get("Content-Type") or result.get("response_headers", {}).get("content-type")
    result["body_truncated"] = len(raw_body) > 65536
    result["body_preview"] = body_text[:65536]
    result["response_body_preview"] = body_preview(raw_body)
    object_type = None
    stream_object_values = []
    if streaming:
        stream_events, stream_object_values = parse_stream_objects(body_text)
        result["stream_events"] = stream_events
        result["stream_object_values"] = stream_object_values
        object_type = stream_object_values[0] if stream_object_values else None
    else:
        try:
            response_json = json.loads(body_text)
            result["response_json"] = response_json
            if isinstance(response_json, dict):
                object_type = response_json.get("object")
        except Exception as exc:
            result["json_parse_error"] = str(exc)
    result["object"] = object_type
    result["openai_object_present"] = bool(object_type)
    write_json(probe_path, result)
    result["artifact"] = str(probe_path)
    if result["openai_object_present"]:
        print("AIPerf chat probe for %s/%s returned OpenAI object %s" % (runtime, model, object_type), flush=True)
    else:
        print("warning: AIPerf chat probe for %s/%s did not find an OpenAI object field; see %s" % (runtime, model, probe_path), flush=True)
        print_http_diagnostic("chat_probe_missing_object", result)
    if int(result.get("status_code") or 0) >= 400:
        print_http_diagnostic("chat_probe_http_error", result)
    return result

def model_availability_error(target, models_response, models):
    if not target_bool(target, "require_models_available", False) or not models:
        return ""
    available = discovered_model_ids(models_response)
    if not available:
        return "Target %s requires configured models but /models returned no model ids" % target.get("name")
    missing = [model for model in models if model not in available]
    if missing:
        return "Target %s does not advertise configured model(s) %s from /models; available: %s" % (
            target.get("name"),
            ", ".join(missing),
            ", ".join(sorted(available)),
        )
    return ""

proxy_servers = []

def shutdown_header_proxies():
    for server in proxy_servers:
        try:
            server.shutdown()
        except Exception:
            pass

atexit.register(shutdown_header_proxies)

def free_loopback_port():
    sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    try:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]
    finally:
        sock.close()

def start_header_proxy(target):
    headers_to_inject = normalize_headers(target.get("headers"))
    request_body_overrides = target_request_body_overrides(target)
    if not headers_to_inject and not request_body_overrides:
        return str(target.get("base_url") or "").strip()
    raw_base_url = str(target.get("base_url") or "").strip()
    parsed = urllib.parse.urlsplit(raw_base_url)
    if parsed.scheme not in ("http", "https") or not parsed.hostname:
        return raw_base_url
    upstream_port = parsed.port
    if upstream_port is None:
        upstream_port = 443 if parsed.scheme == "https" else 80
    upstream_netloc = parsed.netloc
    local_port = free_loopback_port()
    local_prefix = parsed.path.rstrip("/")
    diagnostics_path = artifact_root / "diagnostics" / slug(target.get("name")) / "header-proxy.jsonl"
    diagnostics_lock = threading.Lock()
    hop_by_hop = {
        "connection",
        "keep-alive",
        "proxy-authenticate",
        "proxy-authorization",
        "te",
        "trailer",
        "transfer-encoding",
        "upgrade",
    }

    def write_proxy_diagnostic(record):
        try:
            record["timestamp_ms"] = int(time.time() * 1000)
            record["target"] = target.get("name")
            record["raw_base_url"] = raw_base_url
            record["local_base_url"] = "http://127.0.0.1:%s%s" % (local_port, local_prefix)
            diagnostics_path.parent.mkdir(parents=True, exist_ok=True)
            with diagnostics_lock:
                with open(diagnostics_path, "a", encoding="utf-8") as fh:
                    fh.write(json.dumps(record, sort_keys=True) + "\n")
        except Exception:
            pass

    class HeaderProxyHandler(BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, format, *args):
            return

        def do_GET(self):
            self.proxy_request()

        def do_POST(self):
            self.proxy_request()

        def proxy_request(self):
            body = b""
            try:
                content_length = int(self.headers.get("Content-Length", "0") or "0")
            except Exception:
                content_length = 0
            if content_length > 0:
                body = self.rfile.read(content_length)
            original_content_length = content_length
            request_body_override_applied = False
            request_body_override_error = ""
            if request_body_overrides and body and self.command.upper() in ("POST", "PUT", "PATCH") and "chat/completions" in self.path:
                try:
                    payload = json.loads(body.decode("utf-8"))
                    if isinstance(payload, dict):
                        deep_merge_json_object(payload, request_body_overrides)
                        body = json.dumps(payload, separators=(",", ":")).encode("utf-8")
                        request_body_override_applied = True
                    else:
                        request_body_override_error = "request body JSON was not an object"
                except Exception as exc:
                    request_body_override_error = str(exc)

            outbound_headers = {}
            for key, value in self.headers.items():
                if key.lower() in hop_by_hop or key.lower() == "host":
                    continue
                outbound_headers[key] = value
            outbound_headers.update(headers_to_inject)
            outbound_headers["Host"] = upstream_netloc
            if body:
                outbound_headers["Content-Length"] = str(len(body))

            started = int(time.time() * 1000)
            diagnostic = {
                "method": self.command,
                "path": diagnostic_text(self.path),
                "upstream_url": diagnostic_text("%s://%s%s" % (parsed.scheme, upstream_netloc, self.path)),
                "header_proxy_timeout_seconds": header_proxy_timeout_seconds,
                "request_content_length": len(body),
                "original_request_content_length": original_content_length,
                "request_header_names": sorted(self.headers.keys()),
                "request_headers": diagnostic_headers(dict(self.headers.items())),
                "request_body_preview": diagnostic_request_body(body, len(body)),
                "injected_header_names": sorted(headers_to_inject.keys()),
                "injected_headers": diagnostic_headers(headers_to_inject),
                "request_body_override_keys": sorted(request_body_overrides.keys()),
                "request_body_override_applied": request_body_override_applied,
                "request_body_override_error": request_body_override_error,
                "upstream_request_headers": diagnostic_headers(outbound_headers),
                "upstream_host": parsed.hostname,
                "upstream_port": upstream_port,
            }
            conn_cls = http.client.HTTPSConnection if parsed.scheme == "https" else http.client.HTTPConnection
            conn = conn_cls(parsed.hostname, upstream_port, timeout=header_proxy_timeout_seconds)
            try:
                conn.request(self.command, self.path, body=body if body else None, headers=outbound_headers)
                response = conn.getresponse()
                response_headers = response.getheaders()
                diagnostic["upstream_status"] = response.status
                diagnostic["upstream_reason"] = response.reason
                diagnostic["upstream_header_names"] = sorted({key for key, _ in response_headers})
                diagnostic["upstream_response_headers"] = diagnostic_headers(dict(response_headers))
                for key, value in response_headers:
                    lower = key.lower()
                    if lower == "content-type":
                        diagnostic["upstream_content_type"] = value
                    elif lower == "content-length":
                        diagnostic["upstream_content_length"] = value
                self.send_response(response.status, response.reason)
                for key, value in response_headers:
                    if key.lower() in hop_by_hop:
                        continue
                    self.send_header(key, value)
                self.send_header("Connection", "close")
                self.end_headers()
                bytes_forwarded = 0
                response_preview = bytearray()
                while True:
                    # Forward available SSE bytes without waiting for 64 KiB
                    # or EOF, preserving first-token and inter-token timing.
                    chunk = response.read1(65536)
                    if not chunk:
                        break
                    if len(response_preview) < HTTP_BODY_PREVIEW_BYTES:
                        remaining = HTTP_BODY_PREVIEW_BYTES - len(response_preview)
                        response_preview.extend(chunk[:remaining])
                    bytes_forwarded += len(chunk)
                    self.wfile.write(chunk)
                    self.wfile.flush()
                diagnostic["response_bytes_forwarded"] = bytes_forwarded
                diagnostic["response_body_preview"] = body_preview(bytes(response_preview), bytes_forwarded)
            except Exception as exc:
                diagnostic["error"] = str(exc)
                message = ("AIPerf target header proxy failed: %s" % exc).encode("utf-8")
                self.send_response(502)
                self.send_header("Content-Type", "text/plain")
                self.send_header("Content-Length", str(len(message)))
                self.send_header("Connection", "close")
                self.end_headers()
                self.wfile.write(message)
            finally:
                diagnostic["duration_ms"] = max(0, int(time.time() * 1000) - started)
                write_proxy_diagnostic(diagnostic)
                status = int(diagnostic.get("upstream_status") or 0)
                is_chat = "chat/completions" in str(diagnostic.get("path") or "")
                if diagnostic.get("error") or status >= 400:
                    print_http_diagnostic("header_proxy_http_error", diagnostic)
                elif is_chat:
                    print_http_diagnostic("header_proxy_chat", diagnostic)
                self.close_connection = True
                try:
                    conn.close()
                except Exception:
                    pass

    server = ThreadingHTTPServer(("127.0.0.1", local_port), HeaderProxyHandler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    proxy_servers.append(server)
    local_base_url = "http://127.0.0.1:%s%s" % (local_port, local_prefix)
    proxy_label = "header/request-body" if request_body_overrides else "header"
    print("Started AIPerf %s proxy for target %s: %s -> %s" % (proxy_label, target.get("name"), local_base_url, raw_base_url), flush=True)
    print("AIPerf proxy diagnostics for target %s: %s" % (target.get("name"), diagnostics_path), flush=True)
    return local_base_url

def concise_failure_line(text):
    markers = [
        "ambiguous tokenizer",
        "cannot be greater than the request count",
        "value error",
        "bad request",
        "failed",
        "failure",
        "error",
        "exception",
    ]
    for line in reversed(str(text or "").replace("\r", "\n").split("\n")):
        clean = re.sub(r"\x1b\[[0-9;?]*[ -/]*[@-~]", "", line).strip()
        if not clean:
            continue
        lower = clean.lower()
        if any(marker in lower for marker in markers):
            return clean[-1000:]
    return ""

def failure_reason(errors, runs):
    reasons = [str(error).strip() for error in errors if str(error).strip()]
    for run in runs:
        error = str(run.get("error") or "").strip()
        if not error:
            continue
        label = "%s/%s c%s i%s o%s" % (
            run.get("runtime") or "runtime",
            run.get("model") or "model",
            run.get("concurrency") or "?",
            run.get("input_tokens_mean") or "?",
            run.get("output_tokens_mean") or "?",
        )
        reasons.append("%s: %s" % (label, error))
    return "; ".join(reasons[:3])

def build_aiperf_command(binary, model, endpoint_type, base_url, tokenizer, input_tokens, output_tokens, concurrency, request_count, ui, artifact_dir, streaming, extra_args):
    command = [
        binary,
        "profile",
        "--model", model,
        "--endpoint-type", endpoint_type,
        "--url", base_url,
        "--tokenizer", tokenizer,
        "--synthetic-input-tokens-mean", str(input_tokens),
        "--synthetic-input-tokens-stddev", "0",
        "--output-tokens-mean", str(output_tokens),
        "--concurrency", str(concurrency),
        "--request-count", str(request_count),
        "--ui", ui,
        "--artifact-dir", str(artifact_dir),
    ]
    if streaming:
        command.append("--streaming")
    command.extend(extra_args)
    return command

def container_artifact_path(host_artifact_dir):
    try:
        rel = Path(host_artifact_dir).resolve().relative_to(artifact_root.resolve())
    except Exception:
        rel = Path(slug(host_artifact_dir))
    text = rel.as_posix().strip("/")
    return "/artifacts/" + text if text else "/artifacts"

def configured_container_name(container_args):
    for index, arg in enumerate(container_args):
        if arg == "--name" and index + 1 < len(container_args):
            return container_args[index + 1]
        if arg.startswith("--name="):
            return arg.split("=", 1)[1]
    return ""

def generated_container_name(runtime, model, artifact_dir):
    seed = "%s-%s-%s-%s" % (os.getpid(), int(time.time() * 1000), runtime, model)
    return "dante-aiperf-" + slug(seed)[:48]

def cleanup_docker_container(container_name, reason):
    if not container_name:
        return
    docker = str(config.get("resolved_docker_binary") or "docker")
    print("Cleaning up AIPerf Docker container %s after %s" % (container_name, reason), flush=True)
    try:
        subprocess.run([docker, "rm", "-f", container_name], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=30)
    except Exception as exc:
        print("warning: failed to clean up AIPerf Docker container %s: %s" % (container_name, exc), flush=True)

def build_docker_profile_command(runtime, model, endpoint_type, base_url, tokenizer, input_tokens, output_tokens, concurrency, request_count, ui, artifact_dir, streaming, extra_args):
    docker = str(config.get("resolved_docker_binary") or "docker")
    image = str(config.get("container_image") or "nvcr.io/nvidia/ai-dynamo/aiperf:0.13.0").strip()
    container_dir = container_artifact_path(artifact_dir)
    container_args = clean_strings(config.get("container_args"))
    container_name = configured_container_name(container_args)
    command = [
        docker,
        "run",
        "--rm",
        # AIPerf runs on the target host over SSH and normally receives the
        # runtime deploy task's loopback URL, such as 127.0.0.1:8000/v1. Host
        # networking keeps that URL pointed at the target host instead of the
        # transient AIPerf container itself.
        "--network", "host",
        "-e", "DANTE_ARTIFACT_DIR=%s" % container_dir,
        "-v", "%s:/artifacts" % artifact_root,
    ]
    if not container_name:
        # docker run --rm only removes the container if the docker client exits
        # normally. Give each profile a name so Dante can remove stale AIPerf
        # containers after local timeout or interrupted SSH sessions.
        container_name = generated_container_name(runtime, model, artifact_dir)
        command.extend(["--name", container_name])
    if bool(config.get("container_use_gpus", True)):
        command.extend(["--gpus", "all"])
    command.extend(container_args)
    command.extend(["--entrypoint", "aiperf", image])
    command.extend(build_aiperf_command("aiperf", model, endpoint_type, base_url, tokenizer, input_tokens, output_tokens, concurrency, request_count, ui, container_dir, streaming, extra_args)[1:])
    return command, container_name

def build_profile_command(runtime, binary, model, endpoint_type, base_url, tokenizer, input_tokens, output_tokens, concurrency, request_count, ui, artifact_dir, streaming, extra_args):
    if str(config.get("runner") or "docker").strip().lower() == "docker":
        return build_docker_profile_command(runtime, model, endpoint_type, base_url, tokenizer, input_tokens, output_tokens, concurrency, request_count, ui, artifact_dir, streaming, extra_args)
    return build_aiperf_command(binary, model, endpoint_type, base_url, tokenizer, input_tokens, output_tokens, concurrency, request_count, ui, artifact_dir, streaming, extra_args), ""

def stream_subprocess_output(args, timeout_seconds, env, output_path, label, docker_container_name=""):
    # AIPerf can run for minutes, and Docker only exposes its stdout/stderr
    # through the foreground docker run process. Stream the pipe to Dante while
    # also retaining the exact same bytes in aiperf.log for post-run analysis.
    print("\n==> %s" % label, flush=True)
    print("command: %s" % shlex.join(args), flush=True)
    started = time.time()
    deadline = started + max(1, int(timeout_seconds))
    process = subprocess.Popen(args, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=env, bufsize=0)
    output = bytearray()
    fd = process.stdout.fileno()
    timed_out = False

    try:
        while True:
            now = time.time()
            if now >= deadline and process.poll() is None:
                timed_out = True
                process.terminate()
                break

            wait_seconds = 0.2
            if timeout_seconds:
                wait_seconds = max(0.0, min(wait_seconds, deadline - now))
            ready, _, _ = select.select([fd], [], [], wait_seconds)
            if ready:
                chunk = os.read(fd, 65536)
                if chunk:
                    output.extend(chunk)
                    sys.stdout.write(chunk.decode("utf-8", errors="replace"))
                    sys.stdout.flush()
                else:
                    break

            if process.poll() is not None:
                while True:
                    chunk = os.read(fd, 65536)
                    if not chunk:
                        break
                    output.extend(chunk)
                    sys.stdout.write(chunk.decode("utf-8", errors="replace"))
                    sys.stdout.flush()
                break

        if timed_out:
            try:
                process.kill()
            except Exception:
                pass
            try:
                process.wait(timeout=5)
            except Exception:
                pass
            cleanup_docker_container(docker_container_name, "timeout")
            text = output.decode("utf-8", errors="replace")
            output_path.write_text(text, encoding="utf-8")
            raise subprocess.TimeoutExpired(args, timeout_seconds, output=text)

        returncode = process.wait()
        text = output.decode("utf-8", errors="replace")
        output_path.write_text(text, encoding="utf-8")
        print("\n==> %s exited with code %s" % (label, returncode), flush=True)
        return subprocess.CompletedProcess(args, returncode, stdout=text)
    finally:
        if process.poll() is None:
            try:
                process.kill()
            except Exception:
                pass
            cleanup_docker_container(docker_container_name, "process cleanup")

def executable(path):
    return bool(path) and Path(path).is_file() and os.access(str(path), os.X_OK)

def config_path(value, fallback):
    text = str(value or "").strip()
    if not text:
        text = str(fallback)
    return Path(os.path.expanduser(text))

def find_aiperf_binary(binary):
    binary = str(binary or "aiperf").strip() or "aiperf"
    if "/" in binary:
        return binary if executable(binary) else ""
    found = shutil.which(binary)
    if found:
        return found
    venv_dir = config_path(config.get("aiperf_venv"), state_dir / "venv")
    managed = venv_dir / "bin" / binary
    if executable(managed):
        return str(managed)
    user_bin = Path.home() / ".local" / "bin" / binary
    if executable(user_bin):
        return str(user_bin)
    return ""

def run_install_attempt(label, args, attempts, timeout=900):
    install_log = state_dir / "aiperf-install.log"
    started = int(time.time() * 1000)
    try:
        completed = subprocess.run(args, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=timeout)
        output = completed.stdout or ""
        ended = int(time.time() * 1000)
        attempts.append({
            "label": label,
            "command": args,
            "exit_code": completed.returncode,
            "duration_ms": max(0, ended - started),
            "stdout_tail": output[-4000:],
        })
        with open(install_log, "a", encoding="utf-8") as fh:
            fh.write("\n== %s ==\n" % label)
            fh.write("command: %s\n" % " ".join(args))
            fh.write(output)
            if output and not output.endswith("\n"):
                fh.write("\n")
        return completed.returncode == 0
    except Exception as exc:
        attempts.append({
            "label": label,
            "command": args,
            "exit_code": None,
            "duration_ms": max(0, int(time.time() * 1000) - started),
            "stdout_tail": str(exc),
        })
        with open(install_log, "a", encoding="utf-8") as fh:
            fh.write("\n== %s ==\n" % label)
            fh.write("command: %s\n" % " ".join(args))
            fh.write(str(exc) + "\n")
        return False

def install_aiperf_if_missing(binary):
    attempts = []
    resolved = find_aiperf_binary(binary)
    if resolved:
        return resolved, attempts
    binary = str(binary or "aiperf").strip() or "aiperf"
    package = str(config.get("aiperf_package") or "aiperf").strip()
    if not bool(config.get("install_if_missing", True)):
        attempts.append({"label": "auto-install disabled", "command": [], "exit_code": None, "duration_ms": 0, "stdout_tail": "install_if_missing is false"})
        return "", attempts
    if "/" in binary:
        attempts.append({"label": "auto-install skipped", "command": [], "exit_code": None, "duration_ms": 0, "stdout_tail": "aiperf_binary is a path; set it to a command name or install that path manually"})
        return "", attempts
    if not package:
        attempts.append({"label": "auto-install skipped", "command": [], "exit_code": None, "duration_ms": 0, "stdout_tail": "aiperf_package is empty"})
        return "", attempts

    venv_dir = config_path(config.get("aiperf_venv"), state_dir / "venv")
    venv_python = venv_dir / "bin" / "python"
    venv_binary = venv_dir / "bin" / binary

    # AIPerf is benchmark tooling, not part of NemoClaw itself. Installing it
    # into a Dante-owned venv keeps default workflows repeatable without
    # mutating the host Python environment or depending on an operator pre-step.
    print("AIPerf binary was not found; installing %s into %s" % (package, venv_dir))
    if run_install_attempt("create managed venv", [sys.executable, "-m", "venv", str(venv_dir)], attempts):
        if run_install_attempt("install aiperf in managed venv", [str(venv_python), "-m", "pip", "install", "--upgrade", package], attempts):
            if executable(venv_binary):
                return str(venv_binary), attempts
            resolved = find_aiperf_binary(binary)
            if resolved:
                return resolved, attempts

    if run_install_attempt("install aiperf with user pip", [sys.executable, "-m", "pip", "install", "--user", "--upgrade", package], attempts):
        resolved = find_aiperf_binary(binary)
        if resolved:
            return resolved, attempts

    if run_install_attempt("install aiperf with user pip and break-system-packages", [sys.executable, "-m", "pip", "install", "--user", "--break-system-packages", "--upgrade", package], attempts):
        resolved = find_aiperf_binary(binary)
        if resolved:
            return resolved, attempts

    return "", attempts

def run_runner_attempt(label, args, attempts, timeout=900, input_text=None):
    started = int(time.time() * 1000)
    try:
        completed = subprocess.run(args, input=input_text, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=timeout)
        output = completed.stdout or ""
        attempts.append({
            "label": label,
            "command": args,
            "exit_code": completed.returncode,
            "duration_ms": max(0, int(time.time() * 1000) - started),
            "stdout_tail": output[-4000:],
        })
        return completed.returncode == 0, output
    except Exception as exc:
        attempts.append({
            "label": label,
            "command": args,
            "exit_code": None,
            "duration_ms": max(0, int(time.time() * 1000) - started),
            "stdout_tail": str(exc),
        })
        return False, str(exc)

def run_runner_attempt_with_retries(label, args, attempts, max_attempts=5, initial_delay=10, max_delay=120, timeout=900, input_text=None):
    delay = int(initial_delay)
    last_output = ""
    for attempt in range(1, int(max_attempts) + 1):
        attempt_label = "%s attempt %d/%d" % (label, attempt, max_attempts)
        print(attempt_label, flush=True)
        ok, output = run_runner_attempt(attempt_label, args, attempts, timeout=timeout, input_text=input_text)
        last_output = output
        if ok:
            return True, output
        if attempt >= max_attempts:
            break
        exit_code = attempts[-1].get("exit_code") if attempts else None
        print("%s failed with exit code %s; retrying in %ss" % (label, exit_code, delay), flush=True)
        time.sleep(delay)
        delay = min(delay * 2, int(max_delay))
    return False, last_output

def docker_login_nvcr(docker, image, attempts):
    if not image.startswith("nvcr.io/"):
        return True, ""
    api_key = os.environ.get("NGC_API_KEY_VALUE", "").strip()
    if not api_key:
        print("warning: NGC_API_KEY/NVIDIA_API_KEY was not provided; docker pull for nvcr.io AIPerf images may require a prior docker login", flush=True)
        return True, ""
    # Use --password-stdin so the API key is never present in the recorded
    # command line, task report, or process table. The literal username is what
    # NGC expects for API-key based Docker authentication.
    return run_runner_attempt(
        "login to nvcr.io for aiperf container image",
        [docker, "login", "nvcr.io", "--username", "$oauthtoken", "--password-stdin"],
        attempts,
        timeout=120,
        input_text=api_key + "\n",
    )

def docker_platform_arch():
    machine = str(os.uname().machine or "").lower()
    aliases = {
        "x86_64": "amd64",
        "amd64": "amd64",
        "aarch64": "arm64",
        "arm64": "arm64",
    }
    return aliases.get(machine, machine)

def docker_repository_reference(image):
    ref = str(image or "").split("@", 1)[0]
    slash_index = ref.rfind("/")
    colon_index = ref.rfind(":")
    if colon_index > slash_index:
        return ref[:colon_index]
    return ref

def resolve_platform_manifest_image(docker, image, attempts):
    image = str(image or "").strip()
    if not image or "@" in image:
        return ""
    ok, output = run_runner_attempt("inspect aiperf container manifest", [docker, "manifest", "inspect", image], attempts, timeout=120)
    if not ok:
        return ""
    try:
        manifest = json.loads(output)
    except Exception as exc:
        print("warning: failed to parse AIPerf container manifest for %s: %s" % (image, exc), flush=True)
        return ""
    manifests = manifest.get("manifests") if isinstance(manifest, dict) else None
    if not isinstance(manifests, list):
        return ""
    wanted_arch = docker_platform_arch()
    for descriptor in manifests:
        if not isinstance(descriptor, dict):
            continue
        platform = descriptor.get("platform") or {}
        if not isinstance(platform, dict):
            continue
        if str(platform.get("os") or "").lower() != "linux":
            continue
        if str(platform.get("architecture") or "").lower() != wanted_arch:
            continue
        digest = str(descriptor.get("digest") or "").strip()
        if digest:
            resolved = docker_repository_reference(image) + "@" + digest
            print("Resolved AIPerf container image platform digest: %s" % resolved, flush=True)
            return resolved
    print("warning: no linux/%s manifest found for AIPerf container image %s" % (wanted_arch, image), flush=True)
    return ""

def prepare_docker_runner():
    attempts = []
    docker = shutil.which("docker")
    if not docker:
        return None, {
            "failure": "Docker CLI was not found on the remote host; install Docker or set tasks.aiperf.runner: local",
            "attempts": attempts,
        }
    image = str(config.get("container_image") or "nvcr.io/nvidia/ai-dynamo/aiperf:0.13.0").strip()
    if not image:
        return None, {
            "failure": "AIPerf container image is empty; set tasks.aiperf.container_image",
            "attempts": attempts,
        }
    ok, _ = docker_login_nvcr(docker, image, attempts)
    if not ok:
        return None, {
            "failure": "Failed to login to nvcr.io before pulling AIPerf container image: %s" % image,
            "attempts": attempts,
        }
    if bool(config.get("pull_container_image", True)):
        ok, output = run_runner_attempt_with_retries("pull aiperf container image", [docker, "pull", image], attempts, timeout=1800)
        if not ok and "incorrect repository format" in str(output or "").lower():
            platform_image = resolve_platform_manifest_image(docker, image, attempts)
            if platform_image:
                ok, _ = run_runner_attempt_with_retries("pull aiperf container image platform digest", [docker, "pull", platform_image], attempts, timeout=1800)
                if ok:
                    image = platform_image
                    config["container_image"] = image
        if not ok:
            return None, {
                "failure": "Failed to pull AIPerf container image: %s" % image,
                "attempts": attempts,
            }
    config["resolved_docker_binary"] = docker
    print("Using AIPerf Docker image: %s" % image)
    return {"runner": "docker", "docker": docker, "image": image, "attempts": attempts}, None

def prepare_local_runner():
    resolved, attempts = install_aiperf_if_missing(config.get("aiperf_binary") or "aiperf")
    if not resolved:
        return None, {
            "failure": "AIPerf binary was not found on the remote host: %s" % (config.get("aiperf_binary") or "aiperf"),
            "attempts": attempts,
        }
    config["resolved_aiperf_binary"] = resolved
    print("Using AIPerf binary: %s" % resolved)
    return {"runner": "local", "binary": resolved, "attempts": attempts}, None

def prepare_runner():
    runner = str(config.get("runner") or "docker").strip().lower()
    config["runner"] = runner
    if runner == "docker":
        return prepare_docker_runner()
    if runner == "local":
        return prepare_local_runner()
    return None, {"failure": "Unsupported AIPerf runner: %s" % runner, "attempts": []}

def run_profile(target, model, endpoint, concurrency, input_tokens, output_tokens, request_count, artifact_dir, warmup=False):
    runtime = str(target.get("name") or target.get("runtime") or "runtime")
    binary = str(config.get("resolved_aiperf_binary") or config.get("aiperf_binary") or "aiperf")
    endpoint_type = target_endpoint_type(target)
    tokenizer = tokenizer_for(target, model)
    ui = str(config.get("ui") or "none")
    streaming = target_streaming(target)
    extra_args = merge_target_extra_args(target)
    timeout_seconds = max(1, int(config.get("timeout_seconds") or 3600))
    artifact_dir.mkdir(parents=True, exist_ok=True)
    command, docker_container_name = build_profile_command(runtime, binary, model, endpoint_type, endpoint, tokenizer, input_tokens, output_tokens, concurrency, request_count, ui, artifact_dir, streaming, extra_args)
    write_json(artifact_dir / "command.json", {"command": command, "warmup": warmup, "docker_container_name": docker_container_name})
    if docker_container_name:
        cleanup_docker_container(docker_container_name, "pre-run stale cleanup")
    started = int(time.time() * 1000)
    env = os.environ.copy()
    env["DANTE_ARTIFACT_DIR"] = str(artifact_dir)
    runner = str(config.get("runner") or "docker").strip().lower()
    label = "AIPerf Docker container stdout/stderr" if runner == "docker" else "AIPerf stdout/stderr"
    if warmup:
        label = "AIPerf warmup " + label
    completed = stream_subprocess_output(command, timeout_seconds, env, artifact_dir / "aiperf.log", label, docker_container_name)
    ended = int(time.time() * 1000)
    export_path = artifact_dir / "profile_export_aiperf.json"
    if not export_path.exists():
        matches = sorted(artifact_dir.rglob("profile_export_aiperf.json"))
        export_path = matches[0] if matches else None
    return {
        "command": command,
        "exit_code": completed.returncode,
        "duration_ms": max(0, ended - started),
        "profile_export": export_path,
        "stdout_tail": (completed.stdout or "")[-8000:],
    }

def normalize_target(name, payload):
    if not isinstance(payload, dict):
        payload = {}
    target = dict(payload)
    target_name = str(name or target.get("name") or target.get("runtime") or "runtime").strip() or "runtime"
    target["name"] = target_name
    target["runtime"] = str(target.get("runtime") or target.get("provider") or target.get("agent") or target_name).strip() or target_name
    target["group"] = str(target.get("group") or "").strip()
    target["provider"] = str(target.get("provider") or "").strip()
    target["agent"] = str(target.get("agent") or "").strip()
    target["base_url"] = expand_config_value(target.get("base_url") or target.get("openai_base_url") or "").strip()
    target["models"] = clean_strings(target.get("models"))
    target["endpoint_type"] = str(target.get("endpoint_type") or "").strip()
    target["tokenizer"] = str(target.get("tokenizer") or "").strip()
    target["tokenizers"] = target.get("tokenizers") if isinstance(target.get("tokenizers"), dict) else {}
    target["headers"] = normalize_headers(target.get("headers"))
    target["request_body_overrides"] = target_request_body_overrides(target)
    target["extra_args"] = clean_strings(target.get("extra_args"))
    target["skip"] = bool(target.get("skip", False))
    target["require_models_available"] = bool(target.get("require_models_available", False))
    target["benchmark_role"] = str(target.get("benchmark_role") or "primary").strip() or "primary"
    target["isolation"] = bool(target.get("isolation", target["benchmark_role"] == "isolation"))
    target["isolation_type"] = str(target.get("isolation_type") or "").strip()
    target["primary_target"] = str(target.get("primary_target") or "").strip()
    return target

def target_matches_request(target, requested):
    if not requested:
        return True
    values = {
        str(target.get("name") or ""),
        str(target.get("runtime") or ""),
        str(target.get("provider") or ""),
        str(target.get("agent") or ""),
        str(target.get("group") or ""),
    }
    return bool(values.intersection(set(requested)))

def target_execution_order(target):
    if target_is_direct_provider(target):
        role_order = 0
    elif target_is_agent(target):
        role_order = 1
    else:
        role_order = 2
    return (
        role_order,
        target_provider(target),
        str(target.get("name") or target.get("runtime") or ""),
    )

def runtime_plan():
    requested = clean_strings(config.get("runtimes"))
    configured_targets = config.get("targets") or {}
    targets = []
    if isinstance(configured_targets, dict) and configured_targets:
        for name in sorted(configured_targets):
            target = normalize_target(name, configured_targets.get(name))
            if target.get("skip"):
                continue
            if target_matches_request(target, requested):
                targets.append(target)
        return sorted(targets, key=target_execution_order)

    endpoints = {str(key).strip(): str(value).strip() for key, value in (config.get("runtime_endpoints") or {}).items() if str(key).strip() and str(value).strip()}
    runtime = str(config.get("runtime") or "").strip()
    openai_base_url = str(config.get("openai_base_url") or "").strip()
    if openai_base_url:
        endpoints.setdefault(runtime or "runtime", openai_base_url)
    if not requested:
        if runtime:
            requested = [runtime]
        elif endpoints:
            requested = sorted(endpoints)
        else:
            requested = ["runtime"]
    targets = [
        normalize_target(name, {"runtime": name, "base_url": endpoints.get(name) or openai_base_url})
        for name in requested
    ]
    return sorted(targets, key=target_execution_order)

runner_info, runner_error = prepare_runner()
runner_attempts = runner_info.get("attempts", []) if runner_info else runner_error.get("attempts", [])
if runner_error:
    error_summary = {
        "task": "aiperf",
        "status": "failed",
        "failure": runner_error["failure"],
        "runner": str(config.get("runner") or "docker"),
        "container_image": str(config.get("container_image") or ""),
        "pull_container_image": bool(config.get("pull_container_image", True)),
        "install_if_missing": bool(config.get("install_if_missing", False)),
        "aiperf_package": str(config.get("aiperf_package") or "aiperf"),
        "aiperf_venv": str(config_path(config.get("aiperf_venv"), state_dir / "venv")),
        "runner_attempts": runner_attempts,
        "run_count": 0,
        "successful_runs": 0,
        "failed_runs": 0,
        "runs": [],
        "errors": [runner_error["failure"]],
        "duration_ms": int(time.time() * 1000) - started_ms,
    }
    write_json(summary_path, error_summary)
    write_json(metrics_path, error_summary)
    print(error_summary["failure"], file=sys.stderr)
    sys.exit(1)

gpu = gpu_snapshot()
targets = expand_isolation_targets(runtime_plan())
concurrency_values = positive_ints(config.get("concurrency"), [1])
input_values = positive_ints(config.get("input_tokens"), [200])
output_values = positive_ints(config.get("output_tokens"), [128])
request_count = max(1, int(config.get("request_count") or 20))
max_concurrency = max(concurrency_values) if concurrency_values else 1
if request_count < max_concurrency:
    print("AIPerf request_count %s is lower than max concurrency %s; using %s" % (request_count, max_concurrency, max_concurrency))
    request_count = max_concurrency
warmup_requests = max(0, int(config.get("warmup_requests") or 0))
endpoint_timeout_seconds = max(1, int(config.get("endpoint_timeout_seconds") or 300))
header_proxy_timeout_seconds = max(1, int(config.get("header_proxy_timeout_seconds") or 300))

runs = []
errors = []
skipped_targets = []
successful_runs = 0
failed_runs = 0
models_by_runtime = {}
tokenizers_by_model = {}
chat_probes = []
direct_backend_probes = []
chat_probe_by_model = {}
direct_backend_probe_by_model = {}

for target in targets:
    runtime = str(target.get("name") or target.get("runtime") or "runtime")
    endpoint = str(target.get("base_url") or "").strip()
    if not endpoint:
        error = "No OpenAI-compatible endpoint configured for target %s" % runtime
        if bool(config.get("skip_unreachable_targets", False)):
            skipped_targets.append({"target": runtime, "reason": error})
        else:
            errors.append(error)
        continue
    benchmark_endpoint = start_header_proxy(target)
    models_response, wait_error = wait_for_endpoint(runtime, benchmark_endpoint, endpoint_timeout_seconds)
    if wait_error:
        if bool(config.get("skip_unreachable_targets", False)):
            skipped_targets.append({"target": runtime, "reason": wait_error})
        else:
            errors.append(wait_error)
        continue
    models = target_strings(target, "models", config.get("models"))
    if not models:
        discovered = discover_model(models_response)
        if discovered:
            models = [discovered]
    if not models:
        error = "No models configured and /models did not return data[0].id for target %s" % runtime
        if bool(config.get("skip_unreachable_targets", False)):
            skipped_targets.append({"target": runtime, "reason": error})
        else:
            errors.append(error)
        continue
    availability_error = model_availability_error(target, models_response, models)
    if availability_error:
        if bool(config.get("skip_unreachable_targets", False)):
            skipped_targets.append({"target": runtime, "reason": availability_error})
        else:
            errors.append(availability_error)
        continue
    models_by_runtime[runtime] = models
    diagnostics_dir = artifact_root / "diagnostics" / slug(runtime)
    write_json(diagnostics_dir / "models-response.json", models_response)

    for model in models:
        probe = probe_chat_completion(target, model, benchmark_endpoint)
        compact_probe = compact_chat_probe(probe)
        chat_probes.append(compact_probe)
        chat_probe_by_model["%s/%s" % (runtime, model)] = compact_probe
        direct_probe = probe_direct_backend_for_target(target, model)
        if direct_probe:
            direct_backend_probes.append(direct_probe)
            direct_backend_probe_by_model["%s/%s" % (runtime, model)] = direct_probe

    if warmup_requests > 0:
        warmup_dir = artifact_root / "warmup" / slug(runtime) / slug(models[0])
        try:
            warmup_result = run_profile(target, models[0], benchmark_endpoint, 1, input_values[0], min(output_values[0], 128), warmup_requests, warmup_dir, warmup=True)
            if warmup_result["exit_code"] != 0:
                errors.append("Warmup failed for %s/%s with exit code %s" % (runtime, models[0], warmup_result["exit_code"]))
        except Exception as exc:
            errors.append("Warmup failed for %s/%s: %s" % (runtime, models[0], exc))

    for model in models:
        resolved_tokenizer = tokenizer_for(target, model)
        tokenizers_by_model[model] = resolved_tokenizer
        for concurrency in concurrency_values:
            for input_tokens in input_values:
                for output_tokens in output_values:
                    combo_dir = artifact_root / slug(runtime) / slug(model) / ("c%s_i%s_o%s" % (concurrency, input_tokens, output_tokens))
                    run_record = {
                        "runtime": runtime,
                        "target": runtime,
                        "group": target.get("group") or None,
                        "provider": target.get("provider") or None,
                        "agent": target.get("agent") or None,
                        "benchmark_role": target.get("benchmark_role") or "primary",
                        "isolation": bool(target.get("isolation")),
                        "isolation_type": target.get("isolation_type") or None,
                        "primary_target": target.get("primary_target") or None,
                        "streaming": target_streaming(target),
                        "model": model,
                        "gpu_type": gpu.get("gpu_type"),
                        "gpu_count": gpu.get("gpu_count"),
                        "concurrency": concurrency,
                        "input_tokens_mean": input_tokens,
                        "output_tokens_mean": output_tokens,
                        "tokenizer": resolved_tokenizer,
                        "artifact_dir": str(combo_dir),
                        "status": "failed",
                    }
                    probe_key = "%s/%s" % (runtime, model)
                    if probe_key in chat_probe_by_model:
                        run_record["chat_probe"] = chat_probe_by_model[probe_key]
                    if probe_key in direct_backend_probe_by_model:
                        run_record["direct_backend_probe"] = direct_backend_probe_by_model[probe_key]
                    try:
                        profile_result = run_profile(target, model, benchmark_endpoint, concurrency, input_tokens, output_tokens, request_count, combo_dir)
                        if apply_profile_result(run_record, profile_result, runtime, model, concurrency, input_tokens, output_tokens, combo_dir, gpu, request_count):
                            successful_runs += 1
                        else:
                            failed_runs += 1
                    except subprocess.TimeoutExpired as exc:
                        run_record["error"] = "aiperf profile timed out after %s seconds" % exc.timeout
                        if exc.output:
                            run_record["stdout_tail"] = str(exc.output)[-8000:]
                        failed_runs += 1
                    except Exception as exc:
                        run_record["error"] = str(exc)
                        failed_runs += 1
                    runs.append(run_record)

ended_ms = int(time.time() * 1000)
primary_runs = [run for run in runs if not bool(run.get("isolation"))]
isolation_runs = [run for run in runs if bool(run.get("isolation"))]
def run_completed(run):
    return run.get("status") in ("success", "warning")

def run_failed(run):
    return not run_completed(run)

primary_successful_runs = sum(1 for run in primary_runs if run_completed(run))
primary_failed_runs = sum(1 for run in primary_runs if run_failed(run))
isolation_successful_runs = sum(1 for run in isolation_runs if run_completed(run))
isolation_failed_runs = sum(1 for run in isolation_runs if run_failed(run))
warning_runs = [run for run in runs if run.get("status") == "warning"]
primary_agent_targets = [
    target.get("name")
    for target in targets
    if not bool(target.get("isolation")) and target_is_agent(target)
]
primary_agent_failures = [
    run for run in primary_runs
    if run_failed(run) and (run.get("agent") or run.get("group") == "agent" or run.get("target") in primary_agent_targets)
]
warnings = missing_direct_provider_target_warnings(targets)
fail_on_benchmark_error = bool(config.get("fail_on_benchmark_error"))
best_effort_benchmark_failure = False
warning_only_agent_failure = (
    bool(config.get("warn_only_agent_failures_with_isolation", True))
    and bool(primary_agent_failures)
    and isolation_successful_runs > 0
)
if warning_only_agent_failure:
    failed_names = sorted({str(run.get("target") or run.get("runtime") or "agent") for run in primary_agent_failures})
    warnings.append(
        "Primary agent AIPerf benchmark failed for %s, but at least one direct-backend or non-streaming isolation benchmark succeeded; continuing without hard failure."
        % ", ".join(failed_names)
    )
elif (
    bool(config.get("warn_only_agent_failures_with_isolation", True))
    and primary_agent_targets
    and primary_successful_runs == 0
    and errors
    and isolation_successful_runs > 0
):
    warning_only_agent_failure = True
    warnings.append(
        "Primary agent AIPerf benchmark did not complete for %s, but at least one direct-backend or non-streaming isolation benchmark succeeded; continuing without hard failure."
        % ", ".join(sorted(str(name) for name in primary_agent_targets if name))
    )
elif primary_agent_failures and not isolation_successful_runs:
    failed_names = sorted({str(run.get("target") or run.get("runtime") or "agent") for run in primary_agent_failures})
    warnings.append(
        "Primary agent AIPerf benchmark failed for %s and no isolation benchmark succeeded."
        % ", ".join(failed_names)
    )
if primary_successful_runs > 0 and isolation_failed_runs > 0:
    warnings.append(
        "One or more AIPerf isolation benchmarks failed even though a primary benchmark succeeded; inspect isolation run artifacts before comparing providers."
    )
if warning_runs:
    warnings.append(
        "One or more AIPerf cells completed with request errors; inspect aiperf_error_summary before comparing providers."
    )
if failed_runs and not fail_on_benchmark_error:
    best_effort_benchmark_failure = True
    warnings.append(
        "AIPerf benchmark failures are being treated as best-effort because fail_on_benchmark_error is false; workflow execution will continue."
    )

status = "success"
hard_failure = False
if not targets:
    status = "failed"
    hard_failure = True
    errors.append("No AIPerf targets were selected")
elif skipped_targets and not successful_runs and not failed_runs:
    status = "warning" if not fail_on_benchmark_error else "failed"
    hard_failure = fail_on_benchmark_error
    errors.append("No AIPerf targets were benchmarked successfully")
elif primary_failed_runs and primary_successful_runs:
    status = "warning" if warnings else "partial"
elif primary_failed_runs and not primary_successful_runs:
    if warning_only_agent_failure or not fail_on_benchmark_error:
        status = "warning"
    else:
        status = "failed"
        hard_failure = True
elif errors and not successful_runs:
    status = "warning" if not fail_on_benchmark_error else "failed"
    hard_failure = fail_on_benchmark_error
elif errors or warnings or isolation_failed_runs or warning_runs:
    status = "warning"

if fail_on_benchmark_error and failed_runs and not warning_only_agent_failure:
    hard_failure = True
    status = "failed"

target_summaries = []
for target in targets:
    target_summaries.append({
        "name": target.get("name"),
        "runtime": target.get("runtime"),
        "group": target.get("group") or None,
        "provider": target.get("provider") or None,
        "agent": target.get("agent") or None,
        "base_url": target.get("base_url"),
        "models": target_strings(target, "models", config.get("models")),
        "require_models_available": bool(target.get("require_models_available", False)),
        "headers_configured": bool(target.get("headers")),
        "benchmark_role": target.get("benchmark_role") or "primary",
        "isolation": bool(target.get("isolation")),
        "isolation_type": target.get("isolation_type") or None,
        "primary_target": target.get("primary_target") or None,
        "streaming": target_streaming(target),
    })

summary = {
    "task": "aiperf",
    "status": status,
    "duration_ms": max(0, ended_ms - started_ms),
    "runtime": targets[0].get("name") if len(targets) == 1 else None,
    "runtimes": [item.get("name") for item in targets],
    "targets": target_summaries,
    "models": sorted({model for values in models_by_runtime.values() for model in values}),
    "models_by_runtime": models_by_runtime,
    "gpu_type": gpu.get("gpu_type"),
    "gpu_count": gpu.get("gpu_count"),
    "gpu": gpu,
    "matrix": {
        "concurrency": concurrency_values,
        "input_tokens": input_values,
        "output_tokens": output_values,
        "request_count": request_count,
        "streaming": bool(config.get("streaming", True)),
        "endpoint_type": str(config.get("endpoint_type") or "chat"),
        "tokenizer": str(config.get("tokenizer") or "").strip() or None,
        "tokenizers": tokenizers_by_model,
    },
    "benchmark_status": status,
    "hard_failure": hard_failure,
    "run_count": len(runs),
    "successful_runs": successful_runs,
    "failed_runs": failed_runs,
    "primary_run_count": len(primary_runs),
    "primary_successful_runs": primary_successful_runs,
    "primary_failed_runs": primary_failed_runs,
    "isolation_run_count": len(isolation_runs),
    "isolation_successful_runs": isolation_successful_runs,
    "isolation_failed_runs": isolation_failed_runs,
    "errors": errors,
    "warnings": warnings,
    "best_effort_benchmark_failure": best_effort_benchmark_failure,
    "warning_only_agent_failure": warning_only_agent_failure,
    "skipped_targets": skipped_targets,
    "chat_probes": chat_probes,
    "direct_backend_probes": direct_backend_probes,
    "runs": runs,
    "artifact_dir": str(artifact_root),
    "summary_path": str(summary_path),
    "runner": runner_info.get("runner"),
    "aiperf_binary": runner_info.get("binary"),
    "container_image": runner_info.get("image"),
    "runner_attempts": runner_attempts,
}
write_json(summary_path, summary)
write_json(metrics_path, summary)
print("AIPerf metrics summary: %s" % metrics_path)
print("AIPerf raw artifacts: %s" % artifact_root)
for warning in warnings:
    print("WARNING: %s" % warning, flush=True)

if failed_runs:
    reason = failure_reason(errors, runs)
    if reason:
        print("AIPerf benchmark failures: %s" % reason, file=sys.stderr, flush=True)

if hard_failure:
    reason = failure_reason(errors, runs)
    if reason:
        print("AIPerf failed: %s" % reason, file=sys.stderr)
    sys.exit(1)
PY
`)
	return script.String()
}

func (t Task) remoteMetricsPath() string {
	return normalizeRemoteStateDir(t.conf.StateDir, defaultStateDir) + "/aiperf/metrics.json"
}

func (t Task) remoteSummaryPath() string {
	return normalizeRemoteStateDir(t.conf.StateDir, defaultStateDir) + "/aiperf/summary.json"
}

func (t Task) remoteArtifactDir() string {
	return normalizeRemoteStateDir(t.conf.ArtifactDir, defaultArtifactDir)
}

func primaryRuntime(runtime string, runtimes []string, endpoints map[string]string) string {
	if strings.TrimSpace(runtime) != "" {
		return strings.TrimSpace(runtime)
	}
	if len(runtimes) > 0 {
		return strings.TrimSpace(runtimes[0])
	}
	if len(endpoints) == 1 {
		for name := range endpoints {
			return name
		}
	}
	return ""
}

func intFromMap(values map[string]any, key string) int {
	if values == nil {
		return 0
	}
	switch typed := values[key].(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case json.Number:
		value, _ := typed.Int64()
		return int(value)
	default:
		return 0
	}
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

func normalizedArgs(args []string) []string {
	normalized := make([]string, 0, len(args))
	for _, arg := range args {
		arg = strings.TrimSpace(arg)
		if arg == "" {
			continue
		}
		normalized = append(normalized, arg)
	}
	return normalized
}

func positiveInts(values []int, fallback []int) []int {
	normalized := make([]int, 0, len(values))
	for _, value := range values {
		if value > 0 {
			normalized = append(normalized, value)
		}
	}
	if len(normalized) == 0 {
		return append([]int(nil), fallback...)
	}
	return normalized
}

func requestCountAtLeastMaxConcurrency(requestCount int, concurrency []int) int {
	maxConcurrency := 1
	for _, value := range concurrency {
		if value > maxConcurrency {
			maxConcurrency = value
		}
	}
	if requestCount < maxConcurrency {
		return maxConcurrency
	}
	return requestCount
}

func cloneStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make(map[string]string, len(values))
	for _, key := range keys {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(values[key]) == "" {
			continue
		}
		out[strings.TrimSpace(key)] = strings.TrimSpace(values[key])
	}
	return out
}

func cloneJSONMap(values map[string]any) map[string]any {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]any, len(values))
	for key, value := range values {
		cleanKey := strings.TrimSpace(key)
		if cleanKey == "" {
			continue
		}
		out[cleanKey] = cloneJSONValue(value)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneJSONMap(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneJSONValue(item)
		}
		return out
	default:
		return typed
	}
}

func normalizedTargetConfigs(values map[string]types.TargetConfig) map[string]types.TargetConfig {
	if len(values) == 0 {
		return nil
	}
	keys := make([]string, 0, len(values))
	byKey := make(map[string]types.TargetConfig, len(values))
	for rawKey, target := range values {
		key := strings.TrimSpace(rawKey)
		if key != "" {
			keys = append(keys, key)
			byKey[key] = target
		}
	}
	sort.Strings(keys)
	out := make(map[string]types.TargetConfig, len(keys))
	for _, key := range keys {
		target := byKey[key]
		if target.Skip == nil {
			skip := false
			target.Skip = &skip
		}
		if target.RequireModelsAvailable == nil {
			requireModelsAvailable := false
			target.RequireModelsAvailable = &requireModelsAvailable
		}
		target.Group = strings.TrimSpace(target.Group)
		target.Provider = strings.TrimSpace(target.Provider)
		target.Agent = strings.TrimSpace(target.Agent)
		target.BaseURL = strings.TrimSpace(target.BaseURL)
		target.Models = normalizedArgs(target.Models)
		target.EndpointType = strings.TrimSpace(target.EndpointType)
		target.Tokenizer = strings.TrimSpace(target.Tokenizer)
		target.Tokenizers = cloneStringMap(target.Tokenizers)
		target.Headers = cloneStringMap(target.Headers)
		target.RequestBodyOverrides = cloneJSONMap(target.RequestBodyOverrides)
		target.ExtraArgs = normalizedArgs(target.ExtraArgs)
		out[key] = target
	}
	return out
}

func targetConfigsForJSON(values map[string]types.TargetConfig) map[string]any {
	if len(values) == 0 {
		return nil
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		target := values[key]
		payload := map[string]any{
			"skip":                     boolValue(target.Skip, false),
			"group":                    strings.TrimSpace(target.Group),
			"provider":                 strings.TrimSpace(target.Provider),
			"agent":                    strings.TrimSpace(target.Agent),
			"base_url":                 strings.TrimSpace(target.BaseURL),
			"models":                   normalizedArgs(target.Models),
			"require_models_available": boolValue(target.RequireModelsAvailable, false),
			"endpoint_type":            strings.TrimSpace(target.EndpointType),
			"tokenizer":                strings.TrimSpace(target.Tokenizer),
			"tokenizers":               cloneStringMap(target.Tokenizers),
			"headers":                  cloneStringMap(target.Headers),
			"request_body_overrides":   cloneJSONMap(target.RequestBodyOverrides),
			"extra_args":               normalizedArgs(target.ExtraArgs),
		}
		if target.Streaming != nil {
			payload["streaming"] = *target.Streaming
		}
		out[key] = payload
	}
	return out
}

func aiperfTargetsHaveModels(values map[string]types.TargetConfig) bool {
	for _, target := range values {
		if len(normalizedArgs(target.Models)) > 0 {
			return true
		}
	}
	return false
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

func mustJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}
