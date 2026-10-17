// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nim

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
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nim/types"
)

const (
	TaskName                     = "deploy-nim"
	Description                  = "Runs NIM as an OpenAI-compatible Docker container on a NemoClaw host over SSH for local OpenClaw inference provider configuration"
	defaultStateDir              = "~/.dante/nemoclaw"
	defaultContainerName         = "nim"
	defaultCacheVolumeName       = "nim-cache"
	defaultCachePath             = "/opt/nim/.cache"
	defaultListenHost            = "0.0.0.0"
	defaultEndpointHost          = "127.0.0.1"
	defaultPort                  = 8000
	defaultStartupTimeoutSeconds = 3600
	defaultShmSize               = "16g"
	defaultSmokeTestPrompt       = "Reply with OK."
	pullImageMaxAttempts         = 8
	pullImageInitialDelaySeconds = 10
	pullImageMaxDelaySeconds     = 300
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DeployNim,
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
	if strings.TrimSpace(t.conf.CacheVolumeName) == "" {
		t.conf.CacheVolumeName = defaultCacheVolumeName
	}
	if strings.TrimSpace(t.conf.CachePath) == "" {
		t.conf.CachePath = defaultCachePath
	}
	if strings.TrimSpace(t.conf.ListenHost) == "" {
		t.conf.ListenHost = defaultListenHost
	}
	if t.conf.Port == 0 {
		t.conf.Port = defaultPort
	}
	if t.conf.StartupTimeoutSeconds == 0 {
		t.conf.StartupTimeoutSeconds = defaultStartupTimeoutSeconds
	}
	if strings.TrimSpace(t.conf.ShmSize) == "" {
		t.conf.ShmSize = defaultShmSize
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
		log.Suggestion("port must be between 1 and 65535", &t.workflowConf, &t.workflowConf.Tasks.DeployNim.Port, defaultPort)
	}
	if strings.TrimSpace(t.conf.Image) == "" {
		log.Suggestion("image is required", &t.workflowConf, &t.workflowConf.Tasks.DeployNim.Image, "<hardware-compatible-nim-image>")
	}
	if strings.TrimSpace(t.conf.ModelName) == "" {
		log.Suggestion("model_name is required", &t.workflowConf, &t.workflowConf.Tasks.DeployNim.ModelName, "<nim-model-name>")
	}
	if strings.TrimSpace(t.conf.ContainerName) == "" {
		log.Suggestion("container_name is required", &t.workflowConf, &t.workflowConf.Tasks.DeployNim.ContainerName, defaultContainerName)
	}
	if strings.TrimSpace(t.conf.CacheVolumeName) == "" {
		log.Suggestion("cache_volume_name is required", &t.workflowConf, &t.workflowConf.Tasks.DeployNim.CacheVolumeName, defaultCacheVolumeName)
	}
	if strings.TrimSpace(t.conf.CachePath) == "" {
		log.Suggestion("cache_path is required", &t.workflowConf, &t.workflowConf.Tasks.DeployNim.CachePath, defaultCachePath)
	}
	if t.conf.StartupTimeoutSeconds < 1 {
		log.Suggestion("startup_timeout_seconds must be greater than zero", &t.workflowConf, &t.workflowConf.Tasks.DeployNim.StartupTimeoutSeconds, defaultStartupTimeoutSeconds)
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip, false) {
		log.Notice("OK: DeployNim skipped")
		return r, nil
	}
	if err := t.validateRequiredConfig(); err != nil {
		return r, err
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
		log.Debug("Deploy NIM SSH auth selected", "method", sshResult.Method, "key_path", sshResult.KeyPath, "host", t.conf.Hostname, "user", t.conf.User)
	} else {
		log.Debug("Deploy NIM SSH auth selected", "method", sshResult.Method, "host", t.conf.Hostname, "user", t.conf.User)
	}

	log.Notice("Deploying NIM on NemoClaw host", "host", t.conf.Hostname, "user", t.conf.User)
	// Stream remote stdout/stderr into the task action log as it arrives so the
	// visualizer shows long image pulls, model downloads, and startup checks live.
	output, err := dante_ssh.RunScriptStreaming(client, t.buildDeployScript())
	if len(output) > 0 {
		log.Info("Remote deploy-nim output streamed", "bytes", len(output))
	}
	t.publishRemoteMetrics(client)
	if err != nil {
		return r, fmt.Errorf("failed to deploy NIM on NemoClaw host: %w", err)
	}

	r.DeployNim = &types.Result{
		Hostname:              t.conf.Hostname,
		User:                  t.conf.User,
		Image:                 t.conf.Image,
		ModelName:             t.conf.ModelName,
		ContainerName:         t.conf.ContainerName,
		CacheVolumeName:       t.conf.CacheVolumeName,
		CachePath:             t.conf.CachePath,
		ListenHost:            t.conf.ListenHost,
		Port:                  t.conf.Port,
		OpenAIBaseURL:         t.openAIBaseURL(),
		UseGPUs:               boolValue(t.conf.UseGPUs, true),
		UseHostIPC:            boolValue(t.conf.UseHostIPC, false),
		ShmSize:               t.conf.ShmSize,
		StartupTimeoutSeconds: t.conf.StartupTimeoutSeconds,
		NIMArgs:               cloneProviderArgs(t.conf.NIMArgs),
		ExtraArgs:             append([]string(nil), t.conf.ExtraArgs...),
		ContainerEnv:          cloneStringMap(t.conf.ContainerEnv),
		SmokeTested:           boolValue(t.conf.SmokeTestInference, true),
		Metrics:               t.remoteMetricsPath(),
	}
	return r, nil
}

func (t Task) validateRequiredConfig() error {
	if strings.TrimSpace(t.conf.Image) == "" {
		return fmt.Errorf("tasks.deploy-nim.image is required")
	}
	if strings.TrimSpace(t.conf.ModelName) == "" {
		return fmt.Errorf("tasks.deploy-nim.model_name is required")
	}
	return nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) publishRemoteMetrics(client dante_ssh.Client) {
	output, err := dante_ssh.CombinedOutput(client, remoteReadMetricsCommand(t.remoteMetricsPath()))
	if err != nil {
		log.Warn("Failed to read remote deploy-nim metrics for stats.json", "path", t.remoteMetricsPath(), "error", err)
		return
	}
	if strings.TrimSpace(string(output)) == "" {
		log.Debug("Remote deploy-nim metrics file was not present", "path", t.remoteMetricsPath())
		return
	}
	log.DebugText("Remote deploy-nim metrics JSON", string(output))
	if err := nemoclawmetrics.PublishJSON(TaskName, output); err != nil {
		log.Warn("Failed to publish deploy-nim metrics to stats.json", "path", t.remoteMetricsPath(), "error", err)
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
	return "", fmt.Errorf("hostname is required; set tasks.deploy-nim.hostname or ssh.ip_address, or run provision-nemoclaw-vm before deploy-nim")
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

func (t Task) openAIBaseURL() string {
	return fmt.Sprintf("http://%s:%d/v1", t.endpointHost(), t.conf.Port)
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
	nimArgs := providerArgsToCLIArgs(t.conf.NIMArgs)
	containerEnv := cloneStringMap(t.conf.ContainerEnv)
	providerArgsJSON := mustJSON(cloneProviderArgs(t.conf.NIMArgs))
	providerConfigJSON := mustJSON(map[string]any{
		"image":                   t.conf.Image,
		"model_name":              t.conf.ModelName,
		"container_name":          t.conf.ContainerName,
		"cache_volume_name":       t.conf.CacheVolumeName,
		"cache_path":              t.conf.CachePath,
		"listen_host":             t.conf.ListenHost,
		"port":                    t.conf.Port,
		"startup_timeout_seconds": t.conf.StartupTimeoutSeconds,
		"use_gpus":                boolValue(t.conf.UseGPUs, true),
		"use_host_ipc":            boolValue(t.conf.UseHostIPC, false),
		"shm_size":                t.conf.ShmSize,
		"pull_image":              boolValue(t.conf.PullImage, true),
		"smoke_test_inference":    boolValue(t.conf.SmokeTestInference, true),
		"ngc_api_key_present":     strings.TrimSpace(t.conf.NGCAPIKey) != "",
		"nim_model_name":          t.conf.NIMModelName,
		"nim_served_model_name":   t.conf.NIMServedModelName,
		"container_env_keys":      sortedStringMapKeys(containerEnv),
		"extra_args":              normalizedArgs(t.conf.ExtraArgs),
	})

	var script strings.Builder
	script.WriteString("#!/usr/bin/env bash\n")
	script.WriteString("set -euo pipefail\n")
	script.WriteString(recovery.GPUDevicesScript)
	script.WriteString("STATE_DIR=" + shellQuote(t.conf.StateDir) + "\n")
	script.WriteString("IMAGE=" + shellQuote(t.conf.Image) + "\n")
	script.WriteString("MODEL_NAME=" + shellQuote(t.conf.ModelName) + "\n")
	script.WriteString("CONTAINER_NAME=" + shellQuote(t.conf.ContainerName) + "\n")
	script.WriteString("CACHE_VOLUME_NAME=" + shellQuote(t.conf.CacheVolumeName) + "\n")
	script.WriteString("NIM_CACHE_PATH=" + shellQuote(t.conf.CachePath) + "\n")
	script.WriteString("LISTEN_HOST=" + shellQuote(t.conf.ListenHost) + "\n")
	script.WriteString(fmt.Sprintf("PORT=%d\n", t.conf.Port))
	script.WriteString(fmt.Sprintf("STARTUP_TIMEOUT_SECONDS=%d\n", t.conf.StartupTimeoutSeconds))
	script.WriteString("SUDO_PASSWORD=" + shellQuote(t.conf.SudoPassword) + "\n")
	script.WriteString("NGC_API_KEY_VALUE=" + shellQuote(t.conf.NGCAPIKey) + "\n")
	script.WriteString("HF_TOKEN_VALUE=" + shellQuote(t.conf.HuggingFaceHubToken) + "\n")
	script.WriteString("NIM_MODEL_NAME_VALUE=" + shellQuote(t.conf.NIMModelName) + "\n")
	script.WriteString("NIM_SERVED_MODEL_NAME_VALUE=" + shellQuote(t.conf.NIMServedModelName) + "\n")
	script.WriteString("USE_GPUS=" + boolToShell(t.conf.UseGPUs, true) + "\n")
	script.WriteString("USE_HOST_IPC=" + boolToShell(t.conf.UseHostIPC, false) + "\n")
	script.WriteString("SHM_SIZE=" + shellQuote(t.conf.ShmSize) + "\n")
	script.WriteString("PULL_IMAGE=" + boolToShell(t.conf.PullImage, true) + "\n")
	script.WriteString(fmt.Sprintf("PULL_IMAGE_MAX_ATTEMPTS=%d\n", pullImageMaxAttempts))
	script.WriteString(fmt.Sprintf("PULL_IMAGE_INITIAL_DELAY_SECONDS=%d\n", pullImageInitialDelaySeconds))
	script.WriteString(fmt.Sprintf("PULL_IMAGE_MAX_DELAY_SECONDS=%d\n", pullImageMaxDelaySeconds))
	script.WriteString("SMOKE_TEST_INFERENCE=" + boolToShell(t.conf.SmokeTestInference, true) + "\n")
	script.WriteString("SMOKE_TEST_PROMPT_JSON=" + shellQuote(jsonStringLiteral(t.conf.SmokeTestPrompt)) + "\n")
	script.WriteString("PROVIDER_ARGS_JSON=" + shellQuote(providerArgsJSON) + "\n")
	script.WriteString("PROVIDER_ARGS_HASH=" + shellQuote(sha256Hex(providerArgsJSON)) + "\n")
	script.WriteString("PROVIDER_CONFIG_JSON=" + shellQuote(providerConfigJSON) + "\n")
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

docker_login_nvcr() {
  if [ "$DOCKER_USE_SUDO" = "true" ]; then
    if [ -n "$SUDO_PASSWORD" ]; then
      { printf '%s\n' "$SUDO_PASSWORD"; printf '%s\n' "$NGC_API_KEY_VALUE"; } | sudo -S -p '' docker login nvcr.io --username '$oauthtoken' --password-stdin >/dev/null
    else
      printf '%s\n' "$NGC_API_KEY_VALUE" | sudo -n docker login nvcr.io --username '$oauthtoken' --password-stdin >/dev/null
    fi
  else
    printf '%s\n' "$NGC_API_KEY_VALUE" | docker login nvcr.io --username '$oauthtoken' --password-stdin >/dev/null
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
  echo "curl or python3 is required for the NIM inference smoke test" >&2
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
  echo "curl or python3 is required for the NIM inference smoke test" >&2
  return 1
}

pull_image_with_retries() {
  local attempt=1
  local delay_seconds="$PULL_IMAGE_INITIAL_DELAY_SECONDS"
  local pull_status=1

  : > "$NIM_STATE_DIR/image-pull.log"
  : > "$NIM_STATE_DIR/image-pull-attempts.tsv"

  while [ "$attempt" -le "$PULL_IMAGE_MAX_ATTEMPTS" ]; do
    printf 'docker pull attempt %s/%s for %s\n' "$attempt" "$PULL_IMAGE_MAX_ATTEMPTS" "$IMAGE"
    set +e
    docker_cmd pull "$IMAGE" 2>&1 | tee -a "$NIM_STATE_DIR/image-pull.log"
    pull_status="${PIPESTATUS[0]}"
    set -e

    if [ "$pull_status" -eq 0 ]; then
      printf '%s\tsuccess\t0\t0\n' "$attempt" >> "$NIM_STATE_DIR/image-pull-attempts.tsv"
      return 0
    fi

    printf '%s\tfailed\t%s\t%s\n' "$attempt" "$pull_status" "$delay_seconds" >> "$NIM_STATE_DIR/image-pull-attempts.tsv"
    if pull_error_is_non_retriable; then
      echo "docker pull failed with a non-retriable registry error for $IMAGE; check the NGC image tag, account entitlement, and API key" >&2
      return "$pull_status"
    fi
    if [ "$attempt" -ge "$PULL_IMAGE_MAX_ATTEMPTS" ]; then
      echo "docker pull failed after $attempt attempts for $IMAGE" >&2
      return "$pull_status"
    fi

    echo "docker pull failed with exit code $pull_status; retrying in ${delay_seconds}s" >&2
    sleep "$delay_seconds"
    if [ "$delay_seconds" -lt "$PULL_IMAGE_MAX_DELAY_SECONDS" ]; then
      delay_seconds=$(( delay_seconds * 2 ))
      if [ "$delay_seconds" -gt "$PULL_IMAGE_MAX_DELAY_SECONDS" ]; then
        delay_seconds="$PULL_IMAGE_MAX_DELAY_SECONDS"
      fi
    fi
    attempt=$(( attempt + 1 ))
  done

  return "$pull_status"
}

pull_error_is_non_retriable() {
  # NGC's registry surfaces entitlement/authorization failures as a bare
  # "Access Denied" (no docker-style "denied:"/"pull access denied" prefix), so
  # match that form too. These never succeed on retry, so fail fast instead of
  # burning the runner's deadline on exponential backoff.
  tail -n 120 "$NIM_STATE_DIR/image-pull.log" | grep -Eiq 'Incorrect Repository Format|unauthorized:|authentication required|access denied|denied:|requested access to the resource is denied|manifest unknown|name unknown|pull access denied|repository does not exist|not found|forbidden|403 Forbidden'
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
  local models_response_path="$1"
  if ! command -v python3 >/dev/null 2>&1; then
    return
  fi
  python3 - "$models_response_path" "$NIM_STATE_DIR/model-metrics.json" <<'PY'
import json
import sys

models = []
try:
    with open(sys.argv[1], "r", encoding="utf-8") as fh:
        payload = json.load(fh)
    for item in payload.get("data", []):
        models.append({
            "name": item.get("id"),
            "id": item.get("id"),
            "size": None,
            "cache_hit": None,
            "pull_duration_ms": None,
        })
except Exception:
    pass
with open(sys.argv[2], "w", encoding="utf-8") as fh:
    json.dump(models, fh, sort_keys=True)
PY
}

first_model_id_from_response() {
  local models_response="$1"
  if ! command -v python3 >/dev/null 2>&1; then
    return 1
  fi
  MODELS_RESPONSE="$models_response" python3 - <<'PY'
import json
import os
import sys

try:
    payload = json.loads(os.environ["MODELS_RESPONSE"])
    data = payload.get("data") or []
    if not data:
        raise ValueError("models response has no data entries")
    model_id = data[0].get("id")
    if not model_id:
        raise ValueError("first model entry has no id")
    print(model_id)
except Exception as exc:
    print(str(exc), file=sys.stderr)
    sys.exit(1)
PY
}

write_smoke_metrics() {
  local path="$1"
  local endpoint="$2"
  local model="$3"
  local http_status="$4"
  local latency_ms="$5"
  local failure_reason="${6:-}"
  if ! command -v python3 >/dev/null 2>&1; then
    return
  fi
  SMOKE_RESPONSE_PATH="$NIM_STATE_DIR/inference-smoke-test.json" \
  SMOKE_ENDPOINT="$endpoint" \
  SMOKE_MODEL="$model" \
  SMOKE_HTTP_STATUS="$http_status" \
  SMOKE_LATENCY_MS="$latency_ms" \
  SMOKE_FAILURE_REASON="$failure_reason" \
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
usage = response.get("usage") or {}
completion_tokens = usage.get("completion_tokens")
latency_ms = int(os.environ.get("SMOKE_LATENCY_MS") or 0)
tokens_per_second = None
if completion_tokens and latency_ms:
    tokens_per_second = completion_tokens / (latency_ms / 1000)
failure_reason = os.environ.get("SMOKE_FAILURE_REASON") or None
with open(sys.argv[1], "w", encoding="utf-8") as fh:
    json.dump({
        "enabled": True,
        "status": "warning" if failure_reason else "success",
        "endpoint": os.environ.get("SMOKE_ENDPOINT"),
        "model": os.environ.get("SMOKE_MODEL"),
        "http_status": int(os.environ.get("SMOKE_HTTP_STATUS") or 0),
        "latency_ms": latency_ms,
        "generated_token_count": completion_tokens,
        "tokens_per_second": tokens_per_second,
        "failure_reason": failure_reason,
    }, fh, sort_keys=True)
PY
}

warn_smoke_test_failure() {
  local reason="$1"
  local endpoint="${2:-}"
  local model="${3:-}"
  local http_status="${4:-0}"
  local latency_ms="${5:-0}"
  echo "WARNING: NIM inference smoke test failed but deploy will continue: $reason" >&2
  write_smoke_metrics "$NIM_STATE_DIR/smoke-test-metrics.json" "$endpoint" "$model" "$http_status" "$latency_ms" "$reason" || true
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
  NIM_STATE_DIR="$NIM_STATE_DIR" \
  METRICS_PHASES_FILE="$METRICS_PHASES_FILE" \
  TASK_START_MS="$TASK_START_MS" \
  IMAGE="$IMAGE" \
  MODEL_NAME="$MODEL_NAME" \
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

def load_pull_attempts(path):
    attempts = []
    for line in read_text(path).splitlines():
        parts = line.split("\t")
        if len(parts) < 4:
            continue
        try:
            attempt = int(parts[0])
            exit_code = int(parts[2])
            retry_delay_seconds = int(parts[3])
        except ValueError:
            continue
        attempts.append({
            "attempt": attempt,
            "status": parts[1],
            "exit_code": exit_code,
            "retry_delay_seconds": retry_delay_seconds,
        })
    return attempts

state = Path(os.environ["NIM_STATE_DIR"])
phases = {}
for line in read_text(os.environ["METRICS_PHASES_FILE"]).splitlines():
    parts = line.split("\t")
    if len(parts) >= 3:
        phases[parts[0]] = {"duration_ms": int(parts[1]), "status": parts[2]}
inspect = load_json(state / "container-inspect.json", [])
container = inspect[0] if inspect else {}
config = json.loads(os.environ.get("PROVIDER_CONFIG_JSON") or "{}")
args = json.loads(os.environ.get("PROVIDER_ARGS_JSON") or "{}")
pull_attempts = load_pull_attempts(state / "image-pull-attempts.tsv")
started = int(os.environ.get("TASK_START_MS") or "0")
ended = int(os.environ.get("METRICS_ENDED_MS") or "0")
metrics = {
    "task": "deploy-nim",
    "status": os.environ.get("METRICS_STATUS"),
    "duration_ms": max(0, ended - started),
    "phases": phases,
    "image_pull": {
        "image": os.environ.get("IMAGE"),
        "resolved_digest": read_text(state / "image-digest").strip() or None,
        "duration_ms": phases.get("image_pull", {}).get("duration_ms"),
        "bytes": None,
        "enabled": os.environ.get("PULL_IMAGE") == "true",
        "attempt_count": len(pull_attempts),
        "attempts": pull_attempts,
    },
    "container_launch": {
        "container_id": read_text(state / "container-id").strip() or container.get("Id"),
        "ports": config.get("listen_host", "") + ":" + str(config.get("port", "")),
        "bind_host": config.get("listen_host"),
        "gpu_mode": config.get("use_gpus"),
        "shm_size": config.get("shm_size"),
        "restart_policy": ((container.get("HostConfig") or {}).get("RestartPolicy") or {}).get("Name"),
    },
    "provider_args": {
        "hash": os.environ.get("PROVIDER_ARGS_HASH"),
        "raw": args,
        "config": config,
    },
    "readiness": {
        "endpoint": read_text(state / "readiness-url").strip() or "http://%s:%s/v1/models" % (os.environ.get("SMOKE_HOST"), os.environ.get("PORT")),
        "duration_ms": phases.get("readiness", {}).get("duration_ms"),
    },
    "model": os.environ.get("MODEL_NAME"),
    "models": load_json(state / "model-metrics.json", []),
    "capacity_after_load": load_json(state / "capacity-after-load.json", {}),
    "smoke_test": load_json(state / "smoke-test-metrics.json", {"enabled": os.environ.get("SMOKE_TEST_INFERENCE") == "true"}),
    "logs": {
        "failure_tail": read_text(state / "failure-logs.txt")[-12000:] or None,
        "image_pull_tail": read_text(state / "image-pull.log")[-12000:] or None,
        "container_exit_status": ((container.get("State") or {}).get("ExitCode")),
        "health_failure_reason": read_text(state / "health-failure.txt").strip() or None,
    },
}
if metrics["status"] != "success":
    metrics["failure"] = {
        "phase": os.environ.get("METRICS_FAILURE_PHASE"),
        "exit_code": int(os.environ.get("METRICS_EXIT_CODE") or 0),
        "recoverability": "Inspect logs.failure_tail and rerun; deploy-nim recreates the named container while preserving the configured NIM cache volume.",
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
NIM_STATE_DIR="$STATE_DIR/nim"
METRICS_PATH="$NIM_STATE_DIR/metrics.json"
METRICS_PHASES_FILE="$NIM_STATE_DIR/phase-metrics.tsv"
TASK_START_MS="$(now_ms)"
CURRENT_PHASE="init"
CURRENT_PHASE_START_MS="$TASK_START_MS"
SMOKE_HOST="$LISTEN_HOST"
if [ "$SMOKE_HOST" = "0.0.0.0" ] || [ "$SMOKE_HOST" = "::" ] || [ "$SMOKE_HOST" = "[::]" ]; then
  SMOKE_HOST="127.0.0.1"
fi

if [ "$STARTUP_TIMEOUT_SECONDS" -lt 1 ]; then
  echo "startup_timeout_seconds must be greater than zero" >&2
  exit 1
fi
if [ -z "$NIM_CACHE_PATH" ]; then
  echo "cache_path must not be empty" >&2
  exit 1
fi

mkdir -p "$NIM_STATE_DIR"
: > "$METRICS_PHASES_FILE"

on_error() {
  exit_code="$?"
  printf '%s\n' "deploy-nim failed during phase: $CURRENT_PHASE" > "$NIM_STATE_DIR/health-failure.txt"
  docker_cmd inspect "$CONTAINER_NAME" > "$NIM_STATE_DIR/container-inspect.json" 2>/dev/null || true
  docker_cmd logs --tail 160 "$CONTAINER_NAME" > "$NIM_STATE_DIR/failure-logs.txt" 2>&1 || true
  write_capacity_snapshot "$NIM_STATE_DIR/capacity-after-load.json" || true
  write_metrics "failed" "$CURRENT_PHASE" "$exit_code" || true
  exit "$exit_code"
}
trap on_error ERR

log_step "Validating Docker prerequisites"
phase_start "docker_prerequisites"
if ! command -v docker >/dev/null 2>&1 && ! sudo_cmd sh -c 'command -v docker >/dev/null 2>&1'; then
  echo "docker is not installed on the remote host; install Docker before running deploy-nim" >&2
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
if [ "$USE_GPUS" = "true" ]; then
  runtime_info="$(docker_cmd info --format '{{json .Runtimes}}' 2>/dev/null || true)"
  if ! printf '%s\n' "$runtime_info" | grep -qi nvidia \
    && ! command -v nvidia-container-runtime >/dev/null 2>&1 \
    && ! command -v nvidia-ctk >/dev/null 2>&1; then
    echo "GPU mode requested, but NVIDIA container runtime tooling was not detected. Install NVIDIA Container Toolkit or set use_gpus: false." >&2
    exit 1
  fi
fi
phase_end

log_step "Preparing NIM container"
phase_start "container_cleanup"
if docker_cmd ps -a --format '{{.Names}}' | grep -Fxq "$CONTAINER_NAME"; then
  if [ "$(docker_cmd inspect --format '{{index .Config.Labels "io.nvidia.dante.managed"}}' "$CONTAINER_NAME" 2>/dev/null || true)" != "true" ]; then
    echo "container name $CONTAINER_NAME is already used by a container not managed by Dante" >&2
    exit 1
  fi
  docker_cmd rm -f "$CONTAINER_NAME" >/dev/null
fi
docker_cmd ps -a --format '{{.ID}}\t{{.Names}}\t{{.Ports}}' | while IFS="$(printf '\t')" read -r stale_container_id stale_container_name stale_container_ports; do
  [ -n "$stale_container_id" ] || continue
  [ "$stale_container_name" != "$CONTAINER_NAME" ] || continue
  case "$stale_container_ports" in
    *":${PORT}->"*)
      if [ "$(docker_cmd inspect --format '{{index .Config.Labels "io.nvidia.dante.managed"}}' "$stale_container_id" 2>/dev/null || true)" != "true" ]; then
        echo "host port $PORT is already used by container $stale_container_name, which is not managed by Dante; refusing to remove it" >&2
        exit 1
      fi
      printf ' - remove stale container publishing host port %s: %s (%s)\n' "$PORT" "$stale_container_name" "$stale_container_id"
      docker_cmd rm -f "$stale_container_id" >/dev/null || true
      ;;
  esac
done
phase_end
if [ "$PULL_IMAGE" = "true" ]; then
  case "$IMAGE" in
    nvcr.io/*)
      if [ -n "$NGC_API_KEY_VALUE" ]; then
        phase_start "registry_login"
        docker_login_nvcr
        phase_end
      else
        echo "NGC_API_KEY was not provided; docker pull for nvcr.io images may require a prior docker login" >&2
      fi
      ;;
  esac
  phase_start "image_pull"
  pull_image_with_retries
  docker_cmd image inspect "$IMAGE" --format '{{index .RepoDigests 0}}' > "$NIM_STATE_DIR/image-digest" 2>/dev/null || true
  phase_end
else
  docker_cmd image inspect "$IMAGE" --format '{{index .RepoDigests 0}}' > "$NIM_STATE_DIR/image-digest" 2>/dev/null || true
fi

if [ -d /run/systemd/system ]; then
  sudo_cmd systemctl enable docker.service
fi
run_args=(run -d --restart unless-stopped --name "$CONTAINER_NAME" --label io.nvidia.dante.managed=true --label io.nvidia.dante.task=deploy-nim -v "${CACHE_VOLUME_NAME}:${NIM_CACHE_PATH}" -e "NIM_CACHE_PATH=${NIM_CACHE_PATH}" -p "${LISTEN_HOST}:${PORT}:8000")
if [ "$USE_GPUS" = "true" ]; then
  run_args+=(--gpus=all)
  dante_gpu_devices
fi
if [ "$USE_HOST_IPC" = "true" ]; then
  run_args+=(--ipc=host)
elif [ -n "$SHM_SIZE" ]; then
  run_args+=(--shm-size="$SHM_SIZE")
fi
if [ -n "$NGC_API_KEY_VALUE" ]; then
  run_args+=(-e "NGC_API_KEY=${NGC_API_KEY_VALUE}")
fi
if [ -n "$HF_TOKEN_VALUE" ]; then
  run_args+=(-e "HF_TOKEN=${HF_TOKEN_VALUE}" -e "HUGGING_FACE_HUB_TOKEN=${HF_TOKEN_VALUE}")
fi
if [ -n "$NIM_MODEL_NAME_VALUE" ]; then
  run_args+=(-e "NIM_MODEL_NAME=${NIM_MODEL_NAME_VALUE}")
fi
if [ -n "$NIM_SERVED_MODEL_NAME_VALUE" ]; then
  run_args+=(-e "NIM_SERVED_MODEL_NAME=${NIM_SERVED_MODEL_NAME_VALUE}")
fi

server_args=()
`)
	for _, key := range sortedStringMapKeys(containerEnv) {
		value := containerEnv[key]
		if !validEnvName(key) {
			continue
		}
		script.WriteString("run_args+=(-e " + shellQuote(key+"="+value) + ")\n")
	}
	for _, arg := range nimArgs {
		script.WriteString("server_args+=(" + shellQuote(arg) + ")\n")
	}
	for _, arg := range normalizedArgs(t.conf.ExtraArgs) {
		script.WriteString("server_args+=(" + shellQuote(arg) + ")\n")
	}
	script.WriteString(`
phase_start "container_launch"
container_id="$(docker_cmd "${run_args[@]}" "$IMAGE" "${server_args[@]}")"
printf '%s\n' "$container_id"
printf '%s\n' "$container_id" > "$NIM_STATE_DIR/container-id"
docker_cmd inspect "$CONTAINER_NAME" > "$NIM_STATE_DIR/container-inspect.json" 2>/dev/null || true
phase_end

printf '%s\n' "$IMAGE" > "$NIM_STATE_DIR/image"
printf '%s\n' "$MODEL_NAME" > "$NIM_STATE_DIR/model-name"
printf '%s\n' "$CONTAINER_NAME" > "$NIM_STATE_DIR/container-name"
printf '%s\n' "$CACHE_VOLUME_NAME" > "$NIM_STATE_DIR/cache-volume-name"
printf '%s\n' "$NIM_CACHE_PATH" > "$NIM_STATE_DIR/cache-path"
printf '%s\n' "$SHM_SIZE" > "$NIM_STATE_DIR/shm-size"
printf '%s:%s\n' "$LISTEN_HOST" "$PORT" > "$NIM_STATE_DIR/nim-host"

log_step "Waiting for NIM container"
phase_start "readiness"
healthy=false
readiness_url=""
deadline=$((SECONDS + STARTUP_TIMEOUT_SECONDS))
while [ "$SECONDS" -lt "$deadline" ]; do
  if ! docker_cmd ps --format '{{.Names}}' | grep -Fxq "$CONTAINER_NAME"; then
    echo "NIM container exited before becoming healthy" >&2
    docker_cmd logs --tail 160 "$CONTAINER_NAME" || true
    exit 1
  fi
  for candidate_url in \
    "http://${SMOKE_HOST}:${PORT}/v1/models" \
    "http://${SMOKE_HOST}:${PORT}/v1/health/ready" \
    "http://${SMOKE_HOST}:${PORT}/health/ready" \
    "http://${SMOKE_HOST}:${PORT}/health"; do
    if api_get "$candidate_url" >/dev/null 2>&1; then
      healthy=true
      readiness_url="$candidate_url"
      break
    fi
  done
  [ "$healthy" = "true" ] && break
  sleep 5
done
if [ "$healthy" != "true" ]; then
  echo "NIM container did not become healthy before startup_timeout_seconds elapsed" >&2
  docker_cmd logs --tail 160 "$CONTAINER_NAME" || true
  exit 1
fi
printf '%s\n' "$readiness_url" > "$NIM_STATE_DIR/readiness-url"
phase_end
write_capacity_snapshot "$NIM_STATE_DIR/capacity-after-load.json" || true

if [ "$SMOKE_TEST_INFERENCE" = "true" ]; then
  log_step "Running NIM inference smoke test"
  phase_start "smoke_test"
  smoke_model=""
  chat_completions_url=""
  for models_url in "http://${SMOKE_HOST}:${PORT}/v1/models" "http://${SMOKE_HOST}:${PORT}/models"; do
    if models_response="$(api_get "$models_url" 2>/dev/null)"; then
      printf '%s\n' "$models_response" > "$NIM_STATE_DIR/models-response.json"
      write_model_metrics "$NIM_STATE_DIR/models-response.json" || true
      smoke_model="$(first_model_id_from_response "$models_response" 2>/dev/null || true)"
      if [ -n "$smoke_model" ]; then
        chat_completions_url="${models_url%/models}/chat/completions"
        break
      fi
    fi
  done
  if [ -z "$smoke_model" ]; then
    smoke_model="$MODEL_NAME"
    chat_completions_url="http://${SMOKE_HOST}:${PORT}/v1/chat/completions"
  fi
  if [ -z "$smoke_model" ]; then
    warn_smoke_test_failure "could not discover a served model from /v1/models or /models, and model_name is empty" "" "" "0" "0"
    phase_end
  else
    smoke_extra_fields=""
    case "$(printf '%s %s %s\n' "$smoke_model" "$MODEL_NAME" "$IMAGE" | tr '[:upper:]' '[:lower:]')" in
      *qwen*)
        smoke_extra_fields=',"chat_template_kwargs":{"enable_thinking":false}'
        ;;
    esac
    smoke_payload="$(printf '{"model":"%s","messages":[{"role":"user","content":%s}],"max_tokens":32,"stream":false%s}' "$smoke_model" "$SMOKE_TEST_PROMPT_JSON" "$smoke_extra_fields")"
    smoke_start_ms="$(now_ms)"
    smoke_status=200
    smoke_response="$(api_post "$chat_completions_url" "$smoke_payload")" || smoke_status=$?
    smoke_end_ms="$(now_ms)"
    smoke_latency_ms="$(( smoke_end_ms - smoke_start_ms ))"
    if [ "$smoke_status" != "200" ]; then
      if [ -n "$smoke_response" ]; then
        printf '%s\n' "$smoke_response" > "$NIM_STATE_DIR/inference-smoke-test.json"
      fi
      warn_smoke_test_failure "chat completions request failed with status $smoke_status" "$chat_completions_url" "$smoke_model" "$smoke_status" "$smoke_latency_ms"
      phase_end
    else
      printf '%s\n' "$smoke_response" > "$NIM_STATE_DIR/inference-smoke-test.json"
      if ! printf '%s\n' "$smoke_response" | grep -Eq '"content"[[:space:]]*:[[:space:]]*"[^"]+'; then
        warn_smoke_test_failure "chat completions response did not contain non-empty assistant content" "$chat_completions_url" "$smoke_model" "$smoke_status" "$smoke_latency_ms"
        phase_end
      else
        write_smoke_metrics "$NIM_STATE_DIR/smoke-test-metrics.json" "$chat_completions_url" "$smoke_model" "$smoke_status" "$smoke_latency_ms" || true
        phase_end
      fi
    fi
  fi
else
  printf '{"enabled":false}\n' > "$NIM_STATE_DIR/smoke-test-metrics.json"
fi

log_step "NIM deploy complete"
docker_cmd inspect "$CONTAINER_NAME" > "$NIM_STATE_DIR/container-inspect.json" 2>/dev/null || true
write_metrics "success" "" "0" || true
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

func boolValue(v *bool, defaultValue bool) bool {
	if v == nil {
		return defaultValue
	}
	return *v
}

func (t Task) remoteMetricsPath() string {
	return normalizeRemoteStateDir(t.conf.StateDir, defaultStateDir) + "/nim/metrics.json"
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

func cloneStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func sortedStringMapKeys(values map[string]string) []string {
	if len(values) == 0 {
		return nil
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func validEnvName(value string) bool {
	if value == "" {
		return false
	}
	for index, char := range value {
		if char == '_' || char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z' {
			continue
		}
		if index > 0 && char >= '0' && char <= '9' {
			continue
		}
		return false
	}
	return true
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
