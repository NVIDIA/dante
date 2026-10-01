// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_ollama

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	nemoclawmetrics "github.com/nvidia/dante/src/dante/pkg/nemoclaw/metrics"
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/recovery"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_ollama/types"
)

const (
	TaskName               = "deploy-ollama"
	Description            = "Runs Ollama as a Docker container on a NemoClaw host over SSH and exposes the local Ollama and OpenAI-compatible API endpoints for OpenClaw provider configuration"
	defaultStateDir        = "~/.dante/nemoclaw"
	defaultImage           = "ollama/ollama:latest"
	defaultContainerName   = "ollama"
	defaultVolumeName      = "ollama"
	defaultListenHost      = "0.0.0.0"
	defaultEndpointHost    = "127.0.0.1"
	defaultPort            = 11434
	defaultSmokeTestPrompt = "Reply with OK."
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DeployOllama,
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
	if strings.TrimSpace(t.conf.Image) == "" {
		t.conf.Image = defaultImage
	}
	if strings.TrimSpace(t.conf.ContainerName) == "" {
		t.conf.ContainerName = defaultContainerName
	}
	if strings.TrimSpace(t.conf.VolumeName) == "" {
		t.conf.VolumeName = defaultVolumeName
	}
	if strings.TrimSpace(t.conf.ListenHost) == "" {
		t.conf.ListenHost = defaultListenHost
	}
	if t.conf.Port == 0 {
		t.conf.Port = defaultPort
	}
	if strings.TrimSpace(t.conf.SmokeTestPrompt) == "" {
		t.conf.SmokeTestPrompt = defaultSmokeTestPrompt
	}
}

func (t Task) validateOptions() {
	if t.conf.Hostname == "" && !t.workflowRunsTaskBefore("provision-nemoclaw-vm", TaskName) {
		log.Suggestion("hostname is required", &t.workflowConf, &t.workflowConf.SSH.IPAddress, "<nemoclaw-hostname>")
	}
	if t.conf.User == "" {
		log.Suggestion("user is required", &t.workflowConf, &t.workflowConf.SSH.User, "<ssh-user>")
	}
	if t.conf.Port < 1 || t.conf.Port > 65535 {
		log.Suggestion("port must be between 1 and 65535", &t.workflowConf, &t.workflowConf.Tasks.DeployOllama.Port, defaultPort)
	}
	if strings.TrimSpace(t.conf.Image) == "" {
		log.Suggestion("image is required", &t.workflowConf, &t.workflowConf.Tasks.DeployOllama.Image, defaultImage)
	}
	if strings.TrimSpace(t.conf.ContainerName) == "" {
		log.Suggestion("container_name is required", &t.workflowConf, &t.workflowConf.Tasks.DeployOllama.ContainerName, defaultContainerName)
	}
	if strings.TrimSpace(t.conf.VolumeName) == "" {
		log.Suggestion("volume_name is required", &t.workflowConf, &t.workflowConf.Tasks.DeployOllama.VolumeName, defaultVolumeName)
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip, false) {
		log.Notice("OK: DeployOllama skipped")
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
		log.Debug("Deploy Ollama SSH auth selected", "method", sshResult.Method, "key_path", sshResult.KeyPath, "host", t.conf.Hostname, "user", t.conf.User)
	} else {
		log.Debug("Deploy Ollama SSH auth selected", "method", sshResult.Method, "host", t.conf.Hostname, "user", t.conf.User)
	}

	log.Notice("Deploying Ollama on NemoClaw host", "host", t.conf.Hostname, "user", t.conf.User)
	// Stream remote stdout/stderr into the task action log as it arrives so the
	// visualizer shows long image pulls, model downloads, and startup checks live.
	output, err := dante_ssh.RunScriptStreaming(client, t.buildDeployScript())
	if len(output) > 0 {
		log.Info("Remote deploy-ollama output streamed", "bytes", len(output))
	}
	t.publishRemoteMetrics(client)
	if err != nil {
		return r, fmt.Errorf("failed to deploy Ollama on NemoClaw host: %w", err)
	}

	r.DeployOllama = &types.Result{
		Hostname:      t.conf.Hostname,
		User:          t.conf.User,
		Image:         t.conf.Image,
		ContainerName: t.conf.ContainerName,
		VolumeName:    t.conf.VolumeName,
		ListenHost:    t.conf.ListenHost,
		Port:          t.conf.Port,
		NativeBaseURL: t.nativeBaseURL(),
		OpenAIBaseURL: t.openAIBaseURL(),
		UseGPUs:       boolValue(t.conf.UseGPUs, true),
		OllamaArgs:    cloneProviderArgs(t.conf.OllamaArgs),
		PreloadModels: compactStringSlice(t.conf.PreloadModels),
		SmokeTested:   boolValue(t.conf.SmokeTestInference, true),
		Metrics:       t.remoteMetricsPath(),
	}
	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) publishRemoteMetrics(client dante_ssh.Client) {
	output, err := dante_ssh.CombinedOutput(client, remoteReadMetricsCommand(t.remoteMetricsPath()))
	if err != nil {
		log.Warn("Failed to read remote deploy-ollama metrics for stats.json", "path", t.remoteMetricsPath(), "error", err)
		return
	}
	if strings.TrimSpace(string(output)) == "" {
		log.Debug("Remote deploy-ollama metrics file was not present", "path", t.remoteMetricsPath())
		return
	}
	log.DebugText("Remote deploy-ollama metrics JSON", string(output))
	if err := nemoclawmetrics.PublishJSON(TaskName, output); err != nil {
		log.Warn("Failed to publish deploy-ollama metrics to stats.json", "path", t.remoteMetricsPath(), "error", err)
	}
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
	return "", fmt.Errorf("hostname is required; set tasks.deploy-ollama.hostname or ssh.ip_address, or run provision-nemoclaw-vm before deploy-ollama")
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

func (t Task) nativeBaseURL() string {
	return fmt.Sprintf("http://%s:%d", t.endpointHost(), t.conf.Port)
}

func (t Task) openAIBaseURL() string {
	return t.nativeBaseURL() + "/v1"
}

func (t Task) endpointHost() string {
	listenHost := strings.TrimSpace(t.conf.ListenHost)
	if listenHost == "" {
		listenHost = defaultListenHost
	}
	switch listenHost {
	case "0.0.0.0", "::", "[::]":
		// The Docker bind address is not the same thing as the provider URL
		// DANTE should hand to later tasks. Even when an operator deliberately
		// binds all interfaces for sandbox reachability, DANTE task consumers
		// run on the target host or through SSH forwards and should use loopback
		// instead of a public or DNS-routed host address.
		return defaultEndpointHost
	default:
		return listenHost
	}
}

func (t Task) buildDeployScript() string {
	t.applySSHDefaults()
	ollamaArgs := providerArgsToCLIArgs(t.conf.OllamaArgs)
	containerEnv := containerEnvKVs(t.conf.ContainerEnv)
	preloadModels := compactStringSlice(t.conf.PreloadModels)
	providerArgsJSON := mustJSON(cloneProviderArgs(t.conf.OllamaArgs))
	providerConfigJSON := mustJSON(map[string]any{
		"image":                t.conf.Image,
		"container_name":       t.conf.ContainerName,
		"volume_name":          t.conf.VolumeName,
		"listen_host":          t.conf.ListenHost,
		"port":                 t.conf.Port,
		"use_gpus":             boolValue(t.conf.UseGPUs, true),
		"pull_image":           boolValue(t.conf.PullImage, true),
		"smoke_test_inference": boolValue(t.conf.SmokeTestInference, true),
		"preload_models":       preloadModels,
		"container_env":        containerEnv,
	})

	var script strings.Builder
	script.WriteString("#!/usr/bin/env bash\n")
	script.WriteString("set -euo pipefail\n")
	script.WriteString(recovery.GPUDevicesScript)
	script.WriteString("STATE_DIR=" + shellQuote(t.conf.StateDir) + "\n")
	script.WriteString("IMAGE=" + shellQuote(t.conf.Image) + "\n")
	script.WriteString("CONTAINER_NAME=" + shellQuote(t.conf.ContainerName) + "\n")
	script.WriteString("VOLUME_NAME=" + shellQuote(t.conf.VolumeName) + "\n")
	script.WriteString("LISTEN_HOST=" + shellQuote(t.conf.ListenHost) + "\n")
	script.WriteString(fmt.Sprintf("PORT=%d\n", t.conf.Port))
	script.WriteString("SUDO_PASSWORD=" + shellQuote(t.conf.SudoPassword) + "\n")
	script.WriteString("USE_GPUS=" + boolToShell(t.conf.UseGPUs, true) + "\n")
	script.WriteString("PULL_IMAGE=" + boolToShell(t.conf.PullImage, true) + "\n")
	script.WriteString("SMOKE_TEST_INFERENCE=" + boolToShell(t.conf.SmokeTestInference, true) + "\n")
	script.WriteString("SMOKE_TEST_PROMPT_JSON=" + shellQuote(jsonStringLiteral(t.conf.SmokeTestPrompt)) + "\n")
	script.WriteString("PROVIDER_ARGS_JSON=" + shellQuote(providerArgsJSON) + "\n")
	script.WriteString("PROVIDER_ARGS_HASH=" + shellQuote(sha256Hex(providerArgsJSON)) + "\n")
	script.WriteString("PROVIDER_CONFIG_JSON=" + shellQuote(providerConfigJSON) + "\n")
	script.WriteString("preload_models=()\n")
	for _, model := range preloadModels {
		script.WriteString("preload_models+=(" + shellQuote(model) + ")\n")
	}
	script.WriteString("container_env=()\n")
	for _, kv := range containerEnv {
		script.WriteString("container_env+=(" + shellQuote(kv) + ")\n")
	}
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

api_post() {
  local url="$1"
  local payload="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsS --max-time 300 "$url" -H 'Content-Type: application/json' -d "$payload"
    return
  fi
  if command -v python3 >/dev/null 2>&1; then
    API_URL="$url" API_PAYLOAD="$payload" python3 - <<'PY'
import os
import sys
import urllib.request

request = urllib.request.Request(
    os.environ["API_URL"],
    data=os.environ["API_PAYLOAD"].encode("utf-8"),
    headers={"Content-Type": "application/json"},
    method="POST",
)
with urllib.request.urlopen(request, timeout=300) as response:
    sys.stdout.write(response.read().decode("utf-8"))
PY
    return
  fi
  echo "curl or python3 is required for the Ollama inference smoke test" >&2
  return 1
}

api_get() {
  local url="$1"
  if command -v curl >/dev/null 2>&1; then
    curl -fsS --max-time 300 "$url"
    return
  fi
  if command -v python3 >/dev/null 2>&1; then
    API_URL="$url" python3 - <<'PY'
import os
import sys
import urllib.request

with urllib.request.urlopen(os.environ["API_URL"], timeout=300) as response:
    sys.stdout.write(response.read().decode("utf-8"))
PY
    return
  fi
  echo "curl or python3 is required for the Ollama inference smoke test" >&2
  return 1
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

phase_start() {
  CURRENT_PHASE="$1"
  CURRENT_PHASE_START_MS="$(now_ms)"
}

phase_end() {
  local ended_ms
  ended_ms="$(now_ms)"
  printf '%s\t%s\t%s\n' "$CURRENT_PHASE" "$(( ended_ms - CURRENT_PHASE_START_MS ))" "success" >> "$METRICS_PHASES_FILE"
}

write_capacity_snapshot() {
  local path="$1"
  if ! command -v python3 >/dev/null 2>&1; then
    return
  fi
  python3 - "$path" <<'PY'
import json
import os
import shutil
import subprocess
import sys

def run(args):
    try:
        return subprocess.check_output(args, text=True, stderr=subprocess.DEVNULL).strip()
    except Exception:
        return ""

gpus = []
gpu_csv = run(["nvidia-smi", "--query-gpu=name,memory.total,memory.used,memory.free,driver_version", "--format=csv,noheader,nounits"])
for line in gpu_csv.splitlines():
    parts = [part.strip() for part in line.split(",")]
    if len(parts) >= 5:
        gpus.append({
            "name": parts[0],
            "vram_total_mib": int(parts[1]) if parts[1].isdigit() else None,
            "vram_used_mib": int(parts[2]) if parts[2].isdigit() else None,
            "vram_free_mib": int(parts[3]) if parts[3].isdigit() else None,
            "driver_version": parts[4],
        })

meminfo = {}
try:
    with open("/proc/meminfo", "r", encoding="utf-8") as fh:
        for line in fh:
            key, value = line.split(":", 1)
            meminfo[key] = int(value.strip().split()[0]) * 1024
except Exception:
    pass

disk = shutil.disk_usage("/")
with open(sys.argv[1], "w", encoding="utf-8") as fh:
    json.dump({
        "cpu_count": os.cpu_count(),
        "memory_total_bytes": meminfo.get("MemTotal"),
        "memory_available_bytes": meminfo.get("MemAvailable"),
        "disk_root_total_bytes": disk.total,
        "disk_root_used_bytes": disk.used,
        "disk_root_free_bytes": disk.free,
        "gpu_count": len(gpus),
        "gpus": gpus,
    }, fh, sort_keys=True)
PY
}

write_model_metrics() {
  if ! command -v python3 >/dev/null 2>&1; then
    return
  fi
  MODEL_LIST_TEXT="$(docker_cmd exec "$CONTAINER_NAME" ollama list 2>/dev/null || true)" \
  PRELOAD_MODELS_JSON="$(printf '%s\n' "${preload_models[@]}" | python3 -c 'import json,sys; print(json.dumps([line.strip() for line in sys.stdin if line.strip()]))')" \
  python3 - "$OLLAMA_STATE_DIR/model-metrics.json" "$OLLAMA_STATE_DIR/model-cache.tsv" "$METRICS_PHASES_FILE" <<'PY'
import json
import os
import sys

preloaded = set(json.loads(os.environ.get("PRELOAD_MODELS_JSON", "[]")))
cache = {}
try:
    with open(sys.argv[2], "r", encoding="utf-8") as fh:
        for line in fh:
            name, hit = line.rstrip("\n").split("\t", 1)
            cache[name] = hit == "true"
except Exception:
    pass
durations = {}
try:
    with open(sys.argv[3], "r", encoding="utf-8") as fh:
        for line in fh:
            phase, duration, _ = line.rstrip("\n").split("\t", 2)
            if phase.startswith("model_pull_"):
                durations[phase[len("model_pull_"):]] = int(duration)
except Exception:
    pass
models = []
for line in os.environ.get("MODEL_LIST_TEXT", "").splitlines()[1:]:
    parts = line.split()
    if len(parts) >= 4:
        phase_name = "".join(ch if ch.isalnum() or ch == "_" else "_" for ch in parts[0])
        models.append({
            "name": parts[0],
            "id": parts[1],
            "size": " ".join(parts[2:4]),
            "preloaded": parts[0] in preloaded,
            "cache_hit": cache.get(parts[0]),
            "pull_duration_ms": durations.get(phase_name),
        })
with open(sys.argv[1], "w", encoding="utf-8") as fh:
    json.dump(models, fh, sort_keys=True)
PY
}

write_smoke_metrics() {
  local path="$1"
  local endpoint="$2"
  local model="$3"
  local http_status="$4"
  local latency_ms="$5"
  local warning="${6:-}"
  if ! command -v python3 >/dev/null 2>&1; then
    return
  fi
  SMOKE_RESPONSE_PATH="$OLLAMA_STATE_DIR/inference-smoke-test.json" \
  SMOKE_ENDPOINT="$endpoint" \
  SMOKE_MODEL="$model" \
  SMOKE_HTTP_STATUS="$http_status" \
  SMOKE_LATENCY_MS="$latency_ms" \
  SMOKE_WARNING="$warning" \
  python3 - "$path" <<'PY'
import json
import os
import sys

response = {}
try:
    with open(os.environ["SMOKE_RESPONSE_PATH"], "r", encoding="utf-8") as fh:
        response = json.load(fh)
except Exception:
    pass

eval_count = response.get("eval_count")
eval_duration = response.get("eval_duration")
tokens_per_second = None
if eval_count and eval_duration:
    tokens_per_second = eval_count / (eval_duration / 1_000_000_000)
warning = os.environ.get("SMOKE_WARNING") or None

with open(sys.argv[1], "w", encoding="utf-8") as fh:
    json.dump({
        "enabled": True,
        "status": "warning" if warning else "success",
        "endpoint": os.environ.get("SMOKE_ENDPOINT"),
        "model": os.environ.get("SMOKE_MODEL"),
        "http_status": int(os.environ.get("SMOKE_HTTP_STATUS") or 0),
        "latency_ms": int(os.environ.get("SMOKE_LATENCY_MS") or 0),
        "generated_token_count": eval_count,
        "tokens_per_second": tokens_per_second,
        "warning": warning,
    }, fh, sort_keys=True)
PY
}

warn_smoke_test_failure() {
  local reason="$1"
  local endpoint="${2:-}"
  local model="${3:-}"
  local http_status="${4:-0}"
  local latency_ms="${5:-0}"
  # The Ollama container is considered deployed once the service is healthy.
  # Treat generation smoke failures as diagnostics so missing model behavior,
  # model load latency, or prompt quirks do not mask a usable provider endpoint.
  echo "WARNING: Ollama inference smoke test failed but deploy will continue: $reason" >&2
  write_smoke_metrics "$OLLAMA_STATE_DIR/smoke-test-metrics.json" "$endpoint" "$model" "$http_status" "$latency_ms" "$reason" || true
}

write_metrics() {
  local status="$1"
  local failure_phase="${2:-}"
  local exit_code="${3:-0}"
  if ! command -v python3 >/dev/null 2>&1; then
    return
  fi
  METRICS_STATUS="$status" \
  METRICS_FAILURE_PHASE="$failure_phase" \
  METRICS_EXIT_CODE="$exit_code" \
  OLLAMA_STATE_DIR="$OLLAMA_STATE_DIR" \
  METRICS_PHASES_FILE="$METRICS_PHASES_FILE" \
  TASK_START_MS="$TASK_START_MS" \
  IMAGE="$IMAGE" \
  PULL_IMAGE="$PULL_IMAGE" \
  PROVIDER_CONFIG_JSON="$PROVIDER_CONFIG_JSON" \
  PROVIDER_ARGS_JSON="$PROVIDER_ARGS_JSON" \
  PROVIDER_ARGS_HASH="$PROVIDER_ARGS_HASH" \
  SMOKE_HOST="$SMOKE_HOST" \
  PORT="$PORT" \
  SMOKE_TEST_INFERENCE="$SMOKE_TEST_INFERENCE" \
  METRICS_ENDED_MS="$(now_ms)" \
  python3 - "$METRICS_PATH" <<'PY'
import json
import os
import sys
from pathlib import Path

def load_json(path, default):
    try:
        with open(path, "r", encoding="utf-8") as fh:
            return json.load(fh)
    except Exception:
        return default

def read_text(path):
    try:
        return Path(path).read_text(encoding="utf-8")
    except Exception:
        return ""

state = Path(os.environ["OLLAMA_STATE_DIR"])
phases = {}
for line in read_text(os.environ["METRICS_PHASES_FILE"]).splitlines():
    parts = line.split("\t")
    if len(parts) >= 3:
        phases[parts[0]] = {"duration_ms": int(parts[1]), "status": parts[2]}

inspect = load_json(state / "container-inspect.json", [])
container = inspect[0] if inspect else {}
config = json.loads(os.environ.get("PROVIDER_CONFIG_JSON") or "{}")
args = json.loads(os.environ.get("PROVIDER_ARGS_JSON") or "{}")
started = int(os.environ.get("TASK_START_MS") or "0")
ended = int(os.environ.get("METRICS_ENDED_MS") or "0")
metrics = {
    "task": "deploy-ollama",
    "status": os.environ.get("METRICS_STATUS"),
    "duration_ms": max(0, ended - started),
    "phases": phases,
    "image_pull": {
        "image": os.environ.get("IMAGE"),
        "resolved_digest": read_text(state / "image-digest").strip() or None,
        "duration_ms": phases.get("image_pull", {}).get("duration_ms"),
        "bytes": None,
        "enabled": os.environ.get("PULL_IMAGE") == "true",
    },
    "container_launch": {
        "container_id": read_text(state / "container-id").strip() or container.get("Id"),
        "ports": config.get("listen_host", "") + ":" + str(config.get("port", "")),
        "bind_host": config.get("listen_host"),
        "gpu_mode": config.get("use_gpus"),
        "restart_policy": ((container.get("HostConfig") or {}).get("RestartPolicy") or {}).get("Name"),
    },
    "provider_args": {
        "hash": os.environ.get("PROVIDER_ARGS_HASH"),
        "raw": args,
        "config": config,
    },
    "readiness": {
        "endpoint": "http://%s:%s/api/tags" % (os.environ.get("SMOKE_HOST"), os.environ.get("PORT")),
        "duration_ms": phases.get("readiness", {}).get("duration_ms"),
    },
    "models": load_json(state / "model-metrics.json", []),
    "capacity_after_load": load_json(state / "capacity-after-load.json", {}),
    "smoke_test": load_json(state / "smoke-test-metrics.json", {"enabled": os.environ.get("SMOKE_TEST_INFERENCE") == "true"}),
    "logs": {
        "failure_tail": read_text(state / "failure-logs.txt")[-12000:] or None,
        "container_exit_status": ((container.get("State") or {}).get("ExitCode")),
        "health_failure_reason": read_text(state / "health-failure.txt").strip() or None,
    },
}
if metrics["status"] != "success":
    metrics["failure"] = {
        "phase": os.environ.get("METRICS_FAILURE_PHASE"),
        "exit_code": int(os.environ.get("METRICS_EXIT_CODE") or 0),
        "recoverability": "Inspect logs.failure_tail and rerun; deploy-ollama recreates the named container while preserving the configured model volume.",
    }

with open(sys.argv[1], "w", encoding="utf-8") as fh:
    json.dump(metrics, fh, indent=2, sort_keys=True)
    fh.write("\n")
PY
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
METRICS_PATH="$OLLAMA_STATE_DIR/metrics.json"
METRICS_PHASES_FILE="$OLLAMA_STATE_DIR/phase-metrics.tsv"
TASK_START_MS="$(now_ms)"
CURRENT_PHASE="init"
CURRENT_PHASE_START_MS="$TASK_START_MS"
SMOKE_HOST="$LISTEN_HOST"
if [ "$SMOKE_HOST" = "0.0.0.0" ] || [ "$SMOKE_HOST" = "::" ] || [ "$SMOKE_HOST" = "[::]" ]; then
  SMOKE_HOST="127.0.0.1"
fi

mkdir -p "$OLLAMA_STATE_DIR"
: > "$METRICS_PHASES_FILE"

on_error() {
  exit_code="$?"
  printf '%s\n' "deploy-ollama failed during phase: $CURRENT_PHASE" > "$OLLAMA_STATE_DIR/health-failure.txt"
  docker_cmd inspect "$CONTAINER_NAME" > "$OLLAMA_STATE_DIR/container-inspect.json" 2>/dev/null || true
  docker_cmd logs --tail 160 "$CONTAINER_NAME" > "$OLLAMA_STATE_DIR/failure-logs.txt" 2>&1 || true
  write_capacity_snapshot "$OLLAMA_STATE_DIR/capacity-after-load.json" || true
  write_metrics "failed" "$CURRENT_PHASE" "$exit_code" || true
  exit "$exit_code"
}
trap on_error ERR

log_step "Validating Docker prerequisites"
phase_start "docker_prerequisites"
if ! command -v docker >/dev/null 2>&1 && ! sudo_cmd sh -c 'command -v docker >/dev/null 2>&1'; then
  echo "docker is not installed on the remote host; install Docker before running deploy-ollama" >&2
  exit 1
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
  echo "docker info failed; verify the Docker daemon is running" >&2
  exit 1
fi
NVIDIA_RUNTIME_REGISTERED=false
OLLAMA_LLM_LIBRARY=""
if [ "$USE_GPUS" = "true" ]; then
  runtime_info="$(docker_cmd info --format '{{json .Runtimes}}' 2>/dev/null || true)"
  if printf '%s\n' "$runtime_info" | grep -qi '"nvidia"'; then
    NVIDIA_RUNTIME_REGISTERED=true
  fi
  if ! printf '%s\n' "$runtime_info" | grep -qi nvidia \
    && ! command -v nvidia-container-runtime >/dev/null 2>&1 \
    && ! command -v nvidia-ctk >/dev/null 2>&1; then
    echo "GPU mode requested, but NVIDIA container runtime tooling was not detected. Install NVIDIA Container Toolkit or set use_gpus: false." >&2
    exit 1
  fi
  nvidia_info="$(nvidia-container-cli info 2>/dev/null || true)"
  if printf '%s\n' "$nvidia_info" | grep -Eq 'Model:[[:space:]]+NVIDIA GB10|Architecture:[[:space:]]+12\.1'; then
    OLLAMA_LLM_LIBRARY="cuda_v13"
  fi
fi
phase_end

log_step "Preparing Ollama container"
phase_start "container_cleanup"
if docker_cmd ps -a --format '{{.Names}}' | grep -Fxq "$CONTAINER_NAME"; then
  docker_cmd rm -f "$CONTAINER_NAME" >/dev/null
fi
# NemoClaw's upstream installer can leave a host-level ollama.service behind.
# This task owns the configured Ollama Docker container and port, so stop that
# service before docker run; otherwise Docker fails with "address already in use"
# even after the previous managed container has been removed.
if command -v systemctl >/dev/null 2>&1 && systemctl list-unit-files ollama.service >/dev/null 2>&1; then
  if systemctl is-enabled --quiet ollama.service 2>/dev/null; then
    : > "$OLLAMA_STATE_DIR/host-service.enabled"
    sudo_cmd systemctl disable ollama.service
  fi
  if systemctl is-active --quiet ollama.service 2>/dev/null; then
    echo "Stopping host ollama.service so the managed Docker container can bind ${LISTEN_HOST}:${PORT}"
    sudo_cmd systemctl stop ollama.service
  fi
fi
phase_end
if [ "$PULL_IMAGE" = "true" ]; then
  phase_start "image_pull"
  docker_cmd pull "$IMAGE" | tee "$OLLAMA_STATE_DIR/image-pull.log"
  docker_cmd image inspect "$IMAGE" --format '{{index .RepoDigests 0}}' > "$OLLAMA_STATE_DIR/image-digest" 2>/dev/null || true
  phase_end
else
  docker_cmd image inspect "$IMAGE" --format '{{index .RepoDigests 0}}' > "$OLLAMA_STATE_DIR/image-digest" 2>/dev/null || true
fi

if [ -d /run/systemd/system ]; then
  sudo_cmd systemctl enable docker.service
fi
run_args=(run -d --restart unless-stopped --name "$CONTAINER_NAME" -v "${VOLUME_NAME}:/root/.ollama" -e "OLLAMA_HOST=0.0.0.0:11434" -p "${LISTEN_HOST}:${PORT}:11434")
if [ "$USE_GPUS" = "true" ]; then
  run_args+=(--gpus=all)
  dante_gpu_devices
  if [ "$NVIDIA_RUNTIME_REGISTERED" = "true" ]; then
    run_args+=(--runtime=nvidia)
  fi
  if [ -n "$OLLAMA_LLM_LIBRARY" ]; then
    run_args+=(-e "OLLAMA_LLM_LIBRARY=$OLLAMA_LLM_LIBRARY")
  fi
fi
if [ "${#container_env[@]}" -gt 0 ]; then
  for env_kv in "${container_env[@]}"; do
    run_args+=(-e "$env_kv")
  done
fi
ollama_args=(serve)
`)
	for _, arg := range ollamaArgs {
		script.WriteString("ollama_args+=(" + shellQuote(arg) + ")\n")
	}
	script.WriteString(`
phase_start "container_launch"
container_id="$(docker_cmd "${run_args[@]}" "$IMAGE" "${ollama_args[@]}")"
printf '%s\n' "$container_id"
printf '%s\n' "$container_id" > "$OLLAMA_STATE_DIR/container-id"
docker_cmd inspect "$CONTAINER_NAME" > "$OLLAMA_STATE_DIR/container-inspect.json" 2>/dev/null || true
phase_end

printf '%s\n' "$IMAGE" > "$OLLAMA_STATE_DIR/image"
printf '%s\n' "$CONTAINER_NAME" > "$OLLAMA_STATE_DIR/container-name"
printf '%s\n' "$VOLUME_NAME" > "$OLLAMA_STATE_DIR/volume-name"
printf '%s:%s\n' "$LISTEN_HOST" "$PORT" > "$OLLAMA_STATE_DIR/ollama-host"
printf '%s\n' "$NVIDIA_RUNTIME_REGISTERED" > "$OLLAMA_STATE_DIR/nvidia-runtime-registered"
printf '%s\n' "$OLLAMA_LLM_LIBRARY" > "$OLLAMA_STATE_DIR/ollama-llm-library"

log_step "Waiting for Ollama container"
phase_start "readiness"
healthy=false
for _ in $(seq 1 60); do
  if docker_cmd exec "$CONTAINER_NAME" ollama list >/dev/null 2>&1; then
    healthy=true
    break
  fi
  sleep 2
done
if [ "$healthy" != "true" ]; then
  echo "Ollama container did not become healthy" >&2
  docker_cmd logs --tail 120 "$CONTAINER_NAME" || true
  exit 1
fi
phase_end

if [ "${#preload_models[@]}" -gt 0 ]; then
  log_step "Preloading Ollama models"
  : > "$OLLAMA_STATE_DIR/preload-models"
  for preload_model in "${preload_models[@]}"; do
    phase_start "model_pull_${preload_model//[^A-Za-z0-9_]/_}"
    cache_hit=false
    if docker_cmd exec "$CONTAINER_NAME" ollama list 2>/dev/null | awk 'NR > 1 {print $1}' | grep -Fxq "$preload_model"; then
      cache_hit=true
    fi
    printf ' - pulling %s inside container %s\n' "$preload_model" "$CONTAINER_NAME"
    docker_cmd exec "$CONTAINER_NAME" ollama pull "$preload_model"
    printf '%s\n' "$preload_model" >> "$OLLAMA_STATE_DIR/preload-models"
    printf '%s\t%s\n' "$preload_model" "$cache_hit" >> "$OLLAMA_STATE_DIR/model-cache.tsv"
    phase_end
  done
fi
write_model_metrics || true
write_capacity_snapshot "$OLLAMA_STATE_DIR/capacity-after-load.json" || true

if command -v curl >/dev/null 2>&1; then
  curl -fsS "http://${SMOKE_HOST}:${PORT}/api/tags" >/dev/null
fi
`)
	script.WriteString(`
if [ "$SMOKE_TEST_INFERENCE" = "true" ]; then
  tags_response="$(api_get "http://${SMOKE_HOST}:${PORT}/api/tags")"
  smoke_model="$(printf '%s\n' "$tags_response" | sed -n 's/.*"name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n1)"
  if [ -z "$smoke_model" ]; then
    echo "Ollama inference smoke test requested, but no local models are available; skipping inference check"
  else
    log_step "Running Ollama inference smoke test"
    phase_start "smoke_test"
    smoke_payload="$(printf '{"model":"%s","prompt":%s,"stream":false,"options":{"num_predict":8}}' "$smoke_model" "$SMOKE_TEST_PROMPT_JSON")"
    smoke_start_ms="$(now_ms)"
    smoke_status=200
    smoke_response="$(api_post "http://${SMOKE_HOST}:${PORT}/api/generate" "$smoke_payload")" || smoke_status=$?
    smoke_end_ms="$(now_ms)"
    if [ "$smoke_status" != "200" ]; then
      if [ -n "$smoke_response" ]; then
        printf '%s\n' "$smoke_response" > "$OLLAMA_STATE_DIR/inference-smoke-test.json"
      fi
      warn_smoke_test_failure "generate request failed with status $smoke_status" "http://${SMOKE_HOST}:${PORT}/api/generate" "$smoke_model" "$smoke_status" "$(( smoke_end_ms - smoke_start_ms ))"
    else
      printf '%s\n' "$smoke_response" > "$OLLAMA_STATE_DIR/inference-smoke-test.json"
      if ! printf '%s\n' "$smoke_response" | grep -Eq '"response"[[:space:]]*:[[:space:]]*"[^"]+'; then
        warn_smoke_test_failure "generate response did not contain a non-empty response field" "http://${SMOKE_HOST}:${PORT}/api/generate" "$smoke_model" "$smoke_status" "$(( smoke_end_ms - smoke_start_ms ))"
      else
        write_smoke_metrics "$OLLAMA_STATE_DIR/smoke-test-metrics.json" "http://${SMOKE_HOST}:${PORT}/api/generate" "$smoke_model" "$smoke_status" "$(( smoke_end_ms - smoke_start_ms ))" || true
      fi
    fi
    phase_end
  fi
else
  printf '{"enabled":false}\n' > "$OLLAMA_STATE_DIR/smoke-test-metrics.json"
fi

log_step "Ollama deploy complete"
docker_cmd exec "$CONTAINER_NAME" ollama --version || true
docker_cmd inspect "$CONTAINER_NAME" > "$OLLAMA_STATE_DIR/container-inspect.json" 2>/dev/null || true
write_metrics "success" "" "0" || true
printf 'Native API: %s\n' "http://${SMOKE_HOST}:${PORT}"
printf 'OpenAI-compatible API: %s\n' "http://${SMOKE_HOST}:${PORT}/v1"
`)
	return script.String()
}

func boolToShell(v *bool, defaultValue bool) string {
	if boolValue(v, defaultValue) {
		return "true"
	}
	return "false"
}

func compactStringSlice(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			result = append(result, value)
		}
	}
	return result
}

// containerEnvKVs renders the configured container environment map into sorted
// KEY=VALUE strings suitable for docker run -e. Keys are sorted so the generated
// script and its action snapshot stay deterministic, and blank keys are dropped.
func containerEnvKVs(env map[string]string) []string {
	if len(env) == 0 {
		return nil
	}
	keys := make([]string, 0, len(env))
	for key := range env {
		if strings.TrimSpace(key) != "" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	result := make([]string, 0, len(keys))
	for _, key := range keys {
		result = append(result, fmt.Sprintf("%s=%s", key, env[key]))
	}
	return result
}

func boolValue(v *bool, defaultValue bool) bool {
	if v == nil {
		return defaultValue
	}
	return *v
}

func (t Task) remoteMetricsPath() string {
	return normalizeRemoteStateDir(t.conf.StateDir, defaultStateDir) + "/ollama/metrics.json"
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

func providerArgsToCLIArgs(args map[string]any) []string {
	if len(args) == 0 {
		return nil
	}
	keys := make([]string, 0, len(args))
	values := make(map[string]any, len(args))
	seen := make(map[string]bool, len(args))
	for key, value := range args {
		normalized := normalizedProviderArgName(key)
		if normalized == "" {
			continue
		}
		if !seen[normalized] {
			keys = append(keys, normalized)
			seen[normalized] = true
		}
		values[normalized] = value
	}
	sort.Strings(keys)

	out := []string{}
	for _, key := range keys {
		out = appendProviderArg(out, "--"+key, values[key])
	}
	return out
}

func appendProviderArg(out []string, flag string, value any) []string {
	switch typed := value.(type) {
	case nil:
		return out
	case bool:
		if typed {
			return append(out, flag)
		}
		return out
	case string:
		if typed == "" {
			return out
		}
		return append(out, flag, typed)
	case []any:
		for _, item := range typed {
			out = appendProviderArg(out, flag, item)
		}
		return out
	case []string:
		for _, item := range typed {
			out = appendProviderArg(out, flag, item)
		}
		return out
	default:
		return append(out, flag, providerArgValueString(typed))
	}
}

func providerArgValueString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case fmt.Stringer:
		return typed.String()
	}
	if encoded, err := json.Marshal(value); err == nil {
		return string(encoded)
	}
	return fmt.Sprint(value)
}

func normalizedProviderArgName(key string) string {
	key = strings.TrimSpace(key)
	key = strings.TrimLeft(key, "-")
	key = strings.ReplaceAll(key, "_", "-")
	return strings.ToLower(key)
}

func cloneProviderArgs(args map[string]any) map[string]any {
	if len(args) == 0 {
		return nil
	}
	cloned := make(map[string]any, len(args))
	for key, value := range args {
		cloned[key] = value
	}
	return cloned
}

func jsonStringLiteral(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

func mustJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

func sha256Hex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
