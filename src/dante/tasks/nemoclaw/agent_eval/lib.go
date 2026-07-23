// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package agent_eval

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	nemoclawmetrics "github.com/nvidia/dante/src/dante/pkg/nemoclaw_metrics"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/agent_eval/types"
)

const (
	TaskName                   = "agent-eval"
	Description                = "Runs deterministic task-efficacy scenarios against OpenAI-compatible OpenClaw, Hermes, or direct provider endpoints"
	defaultStateDir            = "~/.dante/nemoclaw"
	defaultArtifactDir         = "~/.dante/nemoclaw/agent-eval"
	defaultAgent               = "openclaw"
	defaultOpenClawBaseURL     = "http://127.0.0.1:18789/v1"
	defaultHermesBaseURL       = "http://127.0.0.1:8642/v1"
	defaultOpenClawModel       = "openclaw/default"
	defaultTimeoutSeconds      = 300
	defaultMaxTokens           = 512
	defaultScenarioName        = "agent-eval-smoke"
	defaultScenarioPrompt      = "Reply exactly: AGENT_EVAL_OK"
	defaultScenarioRequiredKey = "exact_ok"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

type remoteConfig struct {
	StateDir             string                 `json:"state_dir"`
	ArtifactDir          string                 `json:"artifact_dir"`
	Agent                string                 `json:"agent"`
	BaseURL              string                 `json:"base_url"`
	Model                string                 `json:"model"`
	Headers              map[string]string      `json:"headers"`
	RequestBodyOverrides map[string]any         `json:"request_body_overrides"`
	Scenarios            []types.ScenarioConfig `json:"scenarios"`
	Stream               bool                   `json:"stream"`
	FailOnEvalFailure    bool                   `json:"fail_on_eval_failure"`
	TimeoutSeconds       int                    `json:"timeout_seconds"`
	MaxTokens            int                    `json:"max_tokens"`
	Temperature          float64                `json:"temperature"`
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.AgentEval,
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
	t.conf.Agent = normalizeAgent(t.conf.Agent)
	if t.conf.Agent == "" {
		t.conf.Agent = defaultAgent
	}
	if t.conf.TimeoutSeconds <= 0 {
		t.conf.TimeoutSeconds = defaultTimeoutSeconds
	}
	if t.conf.MaxTokens <= 0 {
		t.conf.MaxTokens = defaultMaxTokens
	}
	if t.conf.Stream == nil {
		stream := true
		t.conf.Stream = &stream
	}
	if t.conf.FailOnEvalFailure == nil {
		fail := false
		t.conf.FailOnEvalFailure = &fail
	}
	if strings.TrimSpace(t.conf.Model) == "" && t.conf.Agent == "openclaw" {
		t.conf.Model = defaultOpenClawModel
	}
	if strings.TrimSpace(t.conf.BaseURL) == "" {
		switch t.conf.Agent {
		case "openclaw":
			t.conf.BaseURL = defaultOpenClawBaseURL
		case "hermes":
			t.conf.BaseURL = defaultHermesBaseURL
		}
	}
	if len(t.conf.Headers) == 0 && t.conf.Agent == "openclaw" {
		t.conf.Headers = map[string]string{
			"Authorization":       "Bearer ${OPENCLAW_GATEWAY_TOKEN}",
			"x-openclaw-agent-id": "main",
		}
	}
	if len(t.conf.Scenarios) == 0 {
		t.conf.Scenarios = []types.ScenarioConfig{{
			Name:   defaultScenarioName,
			Prompt: defaultScenarioPrompt,
			RequiredFacts: []types.FactCheck{{
				Name:    defaultScenarioRequiredKey,
				Pattern: "AGENT_EVAL_OK",
			}},
		}}
	}
	for i := range t.conf.Scenarios {
		if strings.TrimSpace(t.conf.Scenarios[i].Name) == "" {
			t.conf.Scenarios[i].Name = fmt.Sprintf("scenario-%d", i+1)
		}
	}
}

func (t Task) validateOptions() {
	if t.conf.Hostname == "" && !t.workflowRunsProvisionBefore(TaskName) {
		log.Suggestion("hostname is required", &t.workflowConf, &t.workflowConf.SSH.IPAddress, "<nemoclaw-hostname>")
	}
	if t.conf.User == "" {
		log.Suggestion("user is required", &t.workflowConf, &t.workflowConf.SSH.User, "<ssh-user>")
	}
	if strings.TrimSpace(t.conf.BaseURL) == "" {
		log.Suggestion("base_url is required for agent-eval when agent is direct or unknown", &t.workflowConf, &t.workflowConf.Tasks.AgentEval.BaseURL, defaultOpenClawBaseURL)
	}
	if strings.TrimSpace(t.conf.Model) == "" {
		log.Suggestion("model is required for agent-eval", &t.workflowConf, &t.workflowConf.Tasks.AgentEval.Model, defaultOpenClawModel)
	}
	if t.conf.TimeoutSeconds < 1 {
		log.Suggestion("timeout_seconds must be greater than zero", &t.workflowConf, &t.workflowConf.Tasks.AgentEval.TimeoutSeconds, defaultTimeoutSeconds)
	}
	if t.conf.MaxTokens < 1 {
		log.Suggestion("max_tokens must be greater than zero", &t.workflowConf, &t.workflowConf.Tasks.AgentEval.MaxTokens, defaultMaxTokens)
	}
	for _, scenario := range t.conf.Scenarios {
		if strings.TrimSpace(scenario.Prompt) == "" {
			log.Suggestion("agent-eval scenario prompt is required", &t.workflowConf, &t.workflowConf.Tasks.AgentEval.Scenarios, []types.ScenarioConfig{{Name: defaultScenarioName, Prompt: defaultScenarioPrompt}})
			break
		}
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip, false) {
		log.Notice("OK: Agent eval skipped")
		return r, nil
	}
	t.applySSHDefaults()
	t.applyDefaultsFromResults(r)
	t.applyStaticDefaults()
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
		log.Debug("Agent eval SSH auth selected", "method", sshResult.Method, "key_path", sshResult.KeyPath, "host", t.conf.Hostname, "user", t.conf.User)
	} else {
		log.Debug("Agent eval SSH auth selected", "method", sshResult.Method, "host", t.conf.Hostname, "user", t.conf.User)
	}

	log.Notice("Running agent efficacy evaluation", "host", t.conf.Hostname, "user", t.conf.User, "agent", t.conf.Agent, "base_url", t.conf.BaseURL, "model", t.conf.Model)
	output, runErr := dante_ssh.RunScriptStreaming(client, t.buildEvalScript())
	if len(output) > 0 {
		log.Info("Remote agent-eval output captured", "bytes", len(output))
		log.DebugText("Remote agent-eval stdout/stderr", string(output))
	}
	metrics, publishErr := t.publishRemoteMetrics(client)
	if publishErr != nil {
		log.Warn("Failed to publish agent-eval metrics to stats.json", "path", t.remoteMetricsPath(), "error", publishErr)
	}

	r.AgentEval = &types.Result{
		Hostname:         t.conf.Hostname,
		User:             t.conf.User,
		StateDir:         normalizeRemoteStateDir(t.conf.StateDir, defaultStateDir),
		ArtifactDir:      normalizeRemoteStateDir(t.conf.ArtifactDir, defaultArtifactDir),
		Agent:            t.conf.Agent,
		BaseURL:          t.conf.BaseURL,
		Model:            t.conf.Model,
		ScenarioCount:    intFromMap(metrics, "scenario_count"),
		SuccessfulRuns:   intFromMap(metrics, "successful_runs"),
		FailedRuns:       intFromMap(metrics, "failed_runs"),
		QualityScore:     floatFromMap(metrics, "quality_score"),
		WallClockSeconds: floatFromMap(metrics, "wall_clock_seconds"),
		Metrics:          t.remoteMetricsPath(),
		Summary:          t.remoteSummaryPath(),
		FinalReport:      t.remoteFinalReportPath(),
	}
	if runErr != nil {
		return r, fmt.Errorf("failed to run agent efficacy evaluation on NemoClaw host: %w", runErr)
	}
	return r, nil
}

func (t *Task) applyDefaultsFromResults(r tasks.WorkflowResults) {
	if strings.TrimSpace(t.conf.Hostname) == "" {
		if r.ValidateNemoclaw != nil && strings.TrimSpace(r.ValidateNemoclaw.Hostname) != "" {
			t.conf.Hostname = r.ValidateNemoclaw.Hostname
		} else if r.DeployNemoclaw != nil && strings.TrimSpace(r.DeployNemoclaw.Hostname) != "" {
			t.conf.Hostname = r.DeployNemoclaw.Hostname
		} else if r.DeployNemohermes != nil && strings.TrimSpace(r.DeployNemohermes.Hostname) != "" {
			t.conf.Hostname = r.DeployNemohermes.Hostname
		}
	}
	if strings.TrimSpace(t.conf.User) == "" {
		if r.ValidateNemoclaw != nil && strings.TrimSpace(r.ValidateNemoclaw.User) != "" {
			t.conf.User = r.ValidateNemoclaw.User
		} else if r.DeployNemoclaw != nil && strings.TrimSpace(r.DeployNemoclaw.User) != "" {
			t.conf.User = r.DeployNemoclaw.User
		} else if r.DeployNemohermes != nil && strings.TrimSpace(r.DeployNemohermes.User) != "" {
			t.conf.User = r.DeployNemohermes.User
		}
	}
	if r.ValidateNemoclaw != nil && strings.TrimSpace(r.ValidateNemoclaw.OpenClawAPIBaseURL) != "" &&
		(strings.TrimSpace(t.conf.BaseURL) == "" || t.conf.BaseURL == defaultOpenClawBaseURL || t.conf.BaseURL == defaultHermesBaseURL) {
		t.conf.BaseURL = r.ValidateNemoclaw.OpenClawAPIBaseURL
	}
	if strings.TrimSpace(t.conf.BaseURL) == "" {
		switch t.conf.Agent {
		case "direct":
			if r.DeployNim != nil && strings.TrimSpace(r.DeployNim.OpenAIBaseURL) != "" {
				t.conf.BaseURL = r.DeployNim.OpenAIBaseURL
			} else if r.DeployVllm != nil && strings.TrimSpace(r.DeployVllm.OpenAIBaseURL) != "" {
				t.conf.BaseURL = r.DeployVllm.OpenAIBaseURL
			} else if r.DeployOllama != nil && strings.TrimSpace(r.DeployOllama.OpenAIBaseURL) != "" {
				t.conf.BaseURL = r.DeployOllama.OpenAIBaseURL
			}
		case "openclaw":
			t.conf.BaseURL = defaultOpenClawBaseURL
		case "hermes":
			t.conf.BaseURL = defaultHermesBaseURL
		}
	}
	if strings.TrimSpace(t.conf.Model) == "" {
		switch {
		case t.conf.Agent == "openclaw":
			t.conf.Model = defaultOpenClawModel
		case r.DeployNim != nil && strings.TrimSpace(r.DeployNim.ModelName) != "":
			t.conf.Model = r.DeployNim.ModelName
		case r.DeployVllm != nil && r.DeployVllm.VLLMArgs != nil:
			if value, ok := r.DeployVllm.VLLMArgs["model"]; ok {
				t.conf.Model = strings.TrimSpace(fmt.Sprint(value))
			}
		case r.DeployOllama != nil && len(r.DeployOllama.PreloadModels) > 0:
			t.conf.Model = r.DeployOllama.PreloadModels[0]
		}
	}
}

func (t Task) buildEvalScript() string {
	payload := remoteConfig{
		StateDir:             normalizeRemoteStateDir(t.conf.StateDir, defaultStateDir),
		ArtifactDir:          normalizeRemoteStateDir(t.conf.ArtifactDir, defaultArtifactDir),
		Agent:                t.conf.Agent,
		BaseURL:              t.conf.BaseURL,
		Model:                t.conf.Model,
		Headers:              cloneStringMap(t.conf.Headers),
		RequestBodyOverrides: cloneJSONMap(t.conf.RequestBodyOverrides),
		Scenarios:            cloneScenarios(t.conf.Scenarios),
		Stream:               boolValue(t.conf.Stream, true),
		FailOnEvalFailure:    boolValue(t.conf.FailOnEvalFailure, false),
		TimeoutSeconds:       t.conf.TimeoutSeconds,
		MaxTokens:            t.conf.MaxTokens,
		Temperature:          t.conf.Temperature,
	}
	configJSON, err := json.Marshal(payload)
	if err != nil {
		panic(fmt.Sprintf("failed to marshal agent-eval config: %v", err))
	}
	configB64 := base64.StdEncoding.EncodeToString(configJSON)
	return fmt.Sprintf(`set -euo pipefail
export AGENT_EVAL_CONFIG_B64=%s
python3 - <<'PY'
import base64
import json
import os
import re
import shutil
import subprocess
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

cfg = json.loads(base64.b64decode(os.environ["AGENT_EVAL_CONFIG_B64"]).decode("utf-8"))

def expand_path(value, default):
    raw = (value or default or "").strip()
    if raw == "~":
        return str(Path.home())
    if raw.startswith("~/"):
        return str(Path.home() / raw[2:])
    return raw

state_dir = expand_path(cfg.get("state_dir"), "~/.dante/nemoclaw")
artifact_dir = expand_path(cfg.get("artifact_dir"), os.path.join(state_dir, "agent-eval"))
Path(artifact_dir).mkdir(parents=True, exist_ok=True)
Path(os.path.join(artifact_dir, "scenarios")).mkdir(parents=True, exist_ok=True)

def load_state_env():
    env = dict(os.environ)
    env_dirs = []
    for raw_dir in (state_dir, str(Path(state_dir).parent)):
        if raw_dir and raw_dir not in env_dirs:
            env_dirs.append(raw_dir)
    for env_dir in env_dirs:
        for filename in ("deploy.env", "validate.env"):
            path = os.path.join(env_dir, filename)
            if not os.path.exists(path):
                continue
            try:
                with open(path, "r", encoding="utf-8", errors="replace") as handle:
                    for line in handle:
                        line = line.strip()
                        if not line or line.startswith("#") or "=" not in line:
                            continue
                        key, value = line.split("=", 1)
                        value = value.strip().strip("'").strip('"')
                        env[key.strip()] = value
            except OSError:
                pass
    dashboard_url = env.get("OPENCLAW_DASHBOARD_URL", "")
    if "OPENCLAW_GATEWAY_TOKEN" not in env and "#token=" in dashboard_url:
        env["OPENCLAW_GATEWAY_TOKEN"] = dashboard_url.rsplit("#token=", 1)[1]
    hermes_api_key = hermes_api_server_key_from_sandbox(env)
    if hermes_api_key:
        env.setdefault("HERMES_API_SERVER_KEY", hermes_api_key)
        env.setdefault("API_SERVER_KEY", hermes_api_key)
    return env

def hermes_api_server_key_from_sandbox(env):
    for key_name in ("HERMES_API_SERVER_KEY", "API_SERVER_KEY"):
        value = os.environ.get(key_name) or env.get(key_name)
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
    sandbox_name = str(env.get("SANDBOX_NAME") or env.get("NEMOCLAW_SANDBOX_NAME") or "nemoclaw").strip().lower()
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
                    "set -a; [ ! -f /sandbox/.hermes/.env ] || . /sandbox/.hermes/.env; printf '%%s' \"${API_SERVER_KEY:-}\"",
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

state_env = load_state_env()

placeholder_re = re.compile(r"\$\{([A-Za-z_][A-Za-z0-9_]*)\}")

def resolve_value(value):
    if isinstance(value, str):
        return placeholder_re.sub(lambda m: state_env.get(m.group(1), os.environ.get(m.group(1), "")), value)
    if isinstance(value, dict):
        return {k: resolve_value(v) for k, v in value.items()}
    if isinstance(value, list):
        return [resolve_value(v) for v in value]
    return value

def deep_merge(base, overrides):
    if not isinstance(overrides, dict):
        return base
    for key, value in overrides.items():
        if isinstance(value, dict) and isinstance(base.get(key), dict):
            deep_merge(base[key], value)
        else:
            base[key] = value
    return base

def safe_name(value):
    value = re.sub(r"[^A-Za-z0-9_.-]+", "-", value or "scenario").strip("-")
    return value or "scenario"

def chat_url(base_url):
    base = (base_url or "").rstrip("/")
    if base.endswith("/chat/completions"):
        return base
    return base + "/chat/completions"

def match_check(text, check):
    pattern = check.get("pattern") or ""
    if not pattern:
        return False
    if check.get("regex"):
        return re.search(pattern, text or "", re.IGNORECASE | re.MULTILINE) is not None
    return pattern.lower() in (text or "").lower()

def content_from_message(message):
    content = message.get("content")
    if isinstance(content, list):
        parts = []
        for item in content:
            if isinstance(item, dict) and isinstance(item.get("text"), str):
                parts.append(item.get("text"))
            elif isinstance(item, str):
                parts.append(item)
        return "".join(parts)
    if isinstance(content, str):
        return content
    return ""

def extract_nonstreaming(payload):
    choices = payload.get("choices") or []
    if not choices:
        return "", None, 0
    message = choices[0].get("message") or {}
    tool_count = len(message.get("tool_calls") or [])
    return content_from_message(message), choices[0].get("finish_reason"), tool_count

def request_nonstreaming(url, headers, body, timeout):
    encoded = json.dumps(body).encode("utf-8")
    req = urllib.request.Request(url, data=encoded, headers=headers, method="POST")
    started = time.monotonic()
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = resp.read()
            ended = time.monotonic()
            parsed = json.loads(raw.decode("utf-8", errors="replace"))
            content, finish_reason, tool_count = extract_nonstreaming(parsed)
            return {
                "http_status": resp.status,
                "wall_clock_seconds": ended - started,
                "time_to_first_token": None,
                "content": content,
                "finish_reason": finish_reason,
                "tool_call_count": tool_count,
                "usage": parsed.get("usage") or {},
                "raw_response": parsed,
                "error": "",
            }
    except urllib.error.HTTPError as exc:
        raw = exc.read().decode("utf-8", errors="replace")
        return {
            "http_status": exc.code,
            "wall_clock_seconds": time.monotonic() - started,
            "time_to_first_token": None,
            "content": "",
            "finish_reason": None,
            "tool_call_count": 0,
            "usage": {},
            "raw_response": raw,
            "error": raw,
        }
    except Exception as exc:
        return {
            "http_status": 0,
            "wall_clock_seconds": time.monotonic() - started,
            "time_to_first_token": None,
            "content": "",
            "finish_reason": None,
            "tool_call_count": 0,
            "usage": {},
            "raw_response": "",
            "error": repr(exc),
        }

def request_streaming(url, headers, body, timeout):
    encoded = json.dumps(body).encode("utf-8")
    req = urllib.request.Request(url, data=encoded, headers=headers, method="POST")
    started = time.monotonic()
    content_parts = []
    raw_chunks = []
    usage = {}
    finish_reason = None
    first_token = None
    tool_count = 0
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            for raw_line in resp:
                line = raw_line.decode("utf-8", errors="replace").strip()
                if not line or not line.startswith("data:"):
                    continue
                data = line[5:].strip()
                if data == "[DONE]":
                    break
                try:
                    chunk = json.loads(data)
                except json.JSONDecodeError:
                    raw_chunks.append({"unparsed": data})
                    continue
                raw_chunks.append(chunk)
                if chunk.get("usage"):
                    usage = chunk.get("usage") or {}
                for choice in chunk.get("choices") or []:
                    if choice.get("finish_reason"):
                        finish_reason = choice.get("finish_reason")
                    delta = choice.get("delta") or {}
                    if delta.get("tool_calls"):
                        tool_count += len(delta.get("tool_calls") or [])
                    text = delta.get("content")
                    if isinstance(text, str) and text:
                        if first_token is None:
                            first_token = time.monotonic() - started
                        content_parts.append(text)
            ended = time.monotonic()
            return {
                "http_status": resp.status,
                "wall_clock_seconds": ended - started,
                "time_to_first_token": first_token,
                "content": "".join(content_parts),
                "finish_reason": finish_reason,
                "tool_call_count": tool_count,
                "usage": usage,
                "raw_response": raw_chunks,
                "error": "",
            }
    except urllib.error.HTTPError as exc:
        raw = exc.read().decode("utf-8", errors="replace")
        return {
            "http_status": exc.code,
            "wall_clock_seconds": time.monotonic() - started,
            "time_to_first_token": first_token,
            "content": "".join(content_parts),
            "finish_reason": finish_reason,
            "tool_call_count": tool_count,
            "usage": usage,
            "raw_response": raw,
            "error": raw,
        }
    except Exception as exc:
        return {
            "http_status": 0,
            "wall_clock_seconds": time.monotonic() - started,
            "time_to_first_token": first_token,
            "content": "".join(content_parts),
            "finish_reason": finish_reason,
            "tool_call_count": tool_count,
            "usage": usage,
            "raw_response": raw_chunks,
            "error": repr(exc),
        }

def score_response(response, scenario):
    text = response.get("content") or ""
    required = scenario.get("required_facts") or []
    forbidden = scenario.get("forbidden_claims") or []
    found = []
    missing = []
    flags = []
    for check in required:
        name = check.get("name") or check.get("pattern") or "required_fact"
        if match_check(text, check):
            found.append(name)
        else:
            missing.append(name)
    for check in forbidden:
        name = check.get("name") or check.get("pattern") or "forbidden_claim"
        if match_check(text, check):
            flags.append(name)
    nonempty = bool(text.strip())
    http_ok = 200 <= int(response.get("http_status") or 0) < 300
    total_checks = max(1, len(required) + len(forbidden) + 1)
    passed_checks = len(found) + (len(forbidden) - len(flags)) + (1 if nonempty else 0)
    if not http_ok:
        quality = 1
    else:
        quality = max(1, min(5, round(1 + 4 * passed_checks / total_checks)))
    success = http_ok and nonempty and not missing and not flags
    return {
        "success": success,
        "quality_score": quality,
        "required_facts_found": found,
        "missing_required_facts": missing,
        "hallucination_flags": flags,
    }

def write_json(path, value):
    Path(path).parent.mkdir(parents=True, exist_ok=True)
    with open(path, "w", encoding="utf-8") as handle:
        json.dump(value, handle, indent=2, sort_keys=True)
        handle.write("\n")

base_headers = {"Content-Type": "application/json"}
base_headers.update(resolve_value(cfg.get("headers") or {}))
url = chat_url(cfg.get("base_url"))
stream = bool(cfg.get("stream", True))
timeout = int(cfg.get("timeout_seconds") or 300)
scenario_results = []

for index, scenario in enumerate(cfg.get("scenarios") or []):
    scenario_name = scenario.get("name") or f"scenario-{index + 1}"
    scenario_dir = os.path.join(artifact_dir, "scenarios", safe_name(scenario_name))
    Path(scenario_dir).mkdir(parents=True, exist_ok=True)
    messages = []
    if scenario.get("system_prompt"):
        messages.append({"role": "system", "content": scenario.get("system_prompt")})
    messages.append({"role": "user", "content": scenario.get("prompt") or ""})
    body = {
        "model": scenario.get("model") or cfg.get("model"),
        "messages": messages,
        "max_tokens": int(scenario.get("max_tokens") or cfg.get("max_tokens") or 512),
        "temperature": cfg.get("temperature", 0),
        "stream": stream,
    }
    deep_merge(body, resolve_value(cfg.get("request_body_overrides") or {}))
    deep_merge(body, resolve_value(scenario.get("request_body_overrides") or {}))
    sensitive_header_re = re.compile(r"authorization|cookie|api[-_]?key|token|secret|password", re.IGNORECASE)
    write_json(os.path.join(scenario_dir, "request.json"), {
        "url": url,
        "headers": {k: ("<redacted>" if sensitive_header_re.search(k) else v) for k, v in base_headers.items()},
        "body": body,
    })
    if stream:
        response = request_streaming(url, base_headers, body, timeout)
    else:
        response = request_nonstreaming(url, base_headers, body, timeout)
    rubric = score_response(response, scenario)
    usage = response.get("usage") or {}
    result = {
        "name": scenario_name,
        "description": scenario.get("description") or "",
        "agent": cfg.get("agent"),
        "base_url": cfg.get("base_url"),
        "model": body.get("model"),
        "success": rubric["success"],
        "quality_score": rubric["quality_score"],
        "wall_clock_seconds": response.get("wall_clock_seconds"),
        "time_to_first_token": response.get("time_to_first_token"),
        "turn_count": 1,
        "tool_call_count": response.get("tool_call_count") or 0,
        "prompt_tokens": usage.get("prompt_tokens"),
        "completion_tokens": usage.get("completion_tokens"),
        "total_tokens": usage.get("total_tokens"),
        "required_facts_found": rubric["required_facts_found"],
        "missing_required_facts": rubric["missing_required_facts"],
        "hallucination_flags": rubric["hallucination_flags"],
        "finish_reason": response.get("finish_reason"),
        "http_status": response.get("http_status"),
        "error": response.get("error") or "",
        "final_report_path": os.path.join(scenario_dir, "final.md"),
        "response_path": os.path.join(scenario_dir, "response.json"),
    }
    write_json(os.path.join(scenario_dir, "response.json"), response)
    with open(os.path.join(scenario_dir, "final.md"), "w", encoding="utf-8") as handle:
        handle.write(response.get("content") or "")
        handle.write("\n")
    write_json(os.path.join(scenario_dir, "result.json"), result)
    scenario_results.append(result)

successful = [r for r in scenario_results if r.get("success")]
failed = [r for r in scenario_results if not r.get("success")]
quality_avg = sum(float(r.get("quality_score") or 0) for r in scenario_results) / len(scenario_results) if scenario_results else 0
wall_total = sum(float(r.get("wall_clock_seconds") or 0) for r in scenario_results)
summary = {
    "schema_version": "1.0",
    "task": "agent-eval",
    "status": "success" if not failed else "failed",
    "agent": cfg.get("agent"),
    "base_url": cfg.get("base_url"),
    "model": cfg.get("model"),
    "scenario_count": len(scenario_results),
    "successful_runs": len(successful),
    "failed_runs": len(failed),
    "quality_score": quality_avg,
    "wall_clock_seconds": wall_total,
    "scenarios": scenario_results,
}
metrics = dict(summary)
report_path = os.path.join(artifact_dir, "final-report.md")
with open(report_path, "w", encoding="utf-8") as handle:
    handle.write("# Agent Efficacy Evaluation\n\n")
    handle.write(f"- agent: {cfg.get('agent')}\n")
    handle.write(f"- model: {cfg.get('model')}\n")
    handle.write(f"- scenarios: {len(scenario_results)}\n")
    handle.write(f"- successes: {len(successful)}\n")
    handle.write(f"- failures: {len(failed)}\n")
    handle.write(f"- average quality score: {quality_avg:.2f}\n\n")
    for result in scenario_results:
        handle.write(f"## {result['name']}\n\n")
        handle.write(f"- success: {str(result['success']).lower()}\n")
        handle.write(f"- quality_score: {result['quality_score']}\n")
        handle.write(f"- wall_clock_seconds: {result['wall_clock_seconds']:.3f}\n")
        if result.get("time_to_first_token") is not None:
            handle.write(f"- time_to_first_token: {result['time_to_first_token']:.3f}\n")
        handle.write(f"- required_facts_found: {', '.join(result['required_facts_found']) or '(none)'}\n")
        handle.write(f"- missing_required_facts: {', '.join(result['missing_required_facts']) or '(none)'}\n")
        handle.write(f"- hallucination_flags: {', '.join(result['hallucination_flags']) or '(none)'}\n\n")
write_json(os.path.join(artifact_dir, "summary.json"), summary)
write_json(os.path.join(artifact_dir, "metrics.json"), metrics)
print(f"AGENT_EVAL_METRICS={os.path.join(artifact_dir, 'metrics.json')}")
print(f"AGENT_EVAL_SUMMARY={os.path.join(artifact_dir, 'summary.json')}")
print(f"AGENT_EVAL_FINAL_REPORT={report_path}")
if failed and cfg.get("fail_on_eval_failure"):
    sys.exit(3)
PY
`, shellQuote(configB64))
}

func (t Task) publishRemoteMetrics(client dante_ssh.Client) (map[string]any, error) {
	output, err := dante_ssh.CombinedOutput(client, remoteReadMetricsCommand(t.remoteMetricsPath()))
	if err != nil {
		return nil, fmt.Errorf("failed to read remote agent-eval metrics: %w", err)
	}
	if strings.TrimSpace(string(output)) == "" {
		log.Debug("Remote agent-eval metrics file was not present", "path", t.remoteMetricsPath())
		return nil, nil
	}
	log.DebugText("Remote agent-eval metrics JSON", string(output))
	if err := nemoclawmetrics.PublishJSON(TaskName, output); err != nil {
		return nil, err
	}
	var metrics map[string]any
	if err := json.Unmarshal(output, &metrics); err != nil {
		log.Warn("Failed to parse remote agent-eval metrics for task result", "path", t.remoteMetricsPath(), "error", err)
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
	return "", fmt.Errorf("hostname is required; set tasks.agent-eval.hostname or ssh.ip_address, or run provision-nemoclaw-vm before agent-eval")
}

func (t Task) remoteMetricsPath() string {
	return normalizeRemoteStateDir(t.conf.ArtifactDir, defaultArtifactDir) + "/metrics.json"
}

func (t Task) remoteSummaryPath() string {
	return normalizeRemoteStateDir(t.conf.ArtifactDir, defaultArtifactDir) + "/summary.json"
}

func (t Task) remoteFinalReportPath() string {
	return normalizeRemoteStateDir(t.conf.ArtifactDir, defaultArtifactDir) + "/final-report.md"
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

func (t Task) GetName() string {
	return TaskName
}

func normalizeRemoteStateDir(value, defaultValue string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		value = defaultValue
	}
	return strings.TrimRight(value, "/")
}

func normalizeAgent(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "auto":
		return ""
	case "nemoclaw", "openclaw":
		return "openclaw"
	case "nemohermes", "hermes":
		return "hermes"
	case "provider", "direct":
		return "direct"
	default:
		return strings.ToLower(strings.TrimSpace(value))
	}
}

func boolValue(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func intFromMap(values map[string]any, key string) int {
	if values == nil {
		return 0
	}
	switch value := values[key].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	case json.Number:
		parsed, _ := value.Int64()
		return int(parsed)
	default:
		return 0
	}
}

func floatFromMap(values map[string]any, key string) float64 {
	if values == nil {
		return 0
	}
	switch value := values[key].(type) {
	case float64:
		return value
	case float32:
		return float64(value)
	case int:
		return float64(value)
	case int64:
		return float64(value)
	case json.Number:
		parsed, _ := value.Float64()
		return parsed
	default:
		return 0
	}
}

func cloneStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

func cloneScenarios(values []types.ScenarioConfig) []types.ScenarioConfig {
	if len(values) == 0 {
		return nil
	}
	out := make([]types.ScenarioConfig, len(values))
	for i, value := range values {
		out[i] = value
		out[i].RequiredFacts = cloneFactChecks(value.RequiredFacts)
		out[i].ForbiddenClaims = cloneFactChecks(value.ForbiddenClaims)
		out[i].RequestBodyOverrides = cloneJSONMap(value.RequestBodyOverrides)
	}
	return out
}

func cloneFactChecks(values []types.FactCheck) []types.FactCheck {
	if len(values) == 0 {
		return nil
	}
	out := make([]types.FactCheck, len(values))
	copy(out, values)
	return out
}

func cloneJSONMap(values map[string]any) map[string]any {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]any, len(values))
	for key, value := range values {
		out[key] = cloneJSONValue(value)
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

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
