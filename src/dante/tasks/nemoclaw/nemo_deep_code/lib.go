// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nemo_deep_code

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	nemoclawmetrics "github.com/nvidia/dante/src/dante/pkg/nemoclaw_metrics"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/nemo_deep_code/types"
)

const (
	TaskName                     = "validate-nemo-deep-code"
	Description                  = "Validates NemoClaw's Deep Code Agent through dcode inside the OpenShell sandbox and captures functional and performance artifacts"
	defaultStateDir              = "~/.dante/nemoclaw"
	defaultArtifactDir           = "~/.dante/nemoclaw/nemo-deep-code"
	defaultFixtureDestination    = "/tmp/dante-nemo-deep-code/fixtures"
	defaultSandboxName           = "nemoclaw"
	defaultWorkingDir            = "/sandbox"
	defaultDeepAgentsConfigPath  = "/sandbox/.deepagents/config.toml"
	defaultTimeoutSeconds        = 600
	defaultRepetitions           = 1
	defaultParallelWorkers       = 1
	defaultPromptName            = "nemo-deep-code-smoke"
	defaultPrompt                = "Reply exactly: NEMO_DEEP_CODE_OK"
	defaultFailOnPromptFailure   = true
	defaultRequireDeepAgentsConf = true
	defaultFixtureReset          = true
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

type remoteConfig struct {
	StateDir                string               `json:"state_dir"`
	ArtifactDir             string               `json:"artifact_dir"`
	Fixture                 types.FixtureConfig  `json:"fixture"`
	SandboxName             string               `json:"sandbox_name"`
	WorkingDir              string               `json:"working_dir"`
	ConfigPath              string               `json:"deepagents_config_path"`
	Prompts                 []types.PromptConfig `json:"prompts"`
	TimeoutSeconds          int                  `json:"timeout_seconds"`
	Repetitions             int                  `json:"repetitions"`
	ParallelWorkers         int                  `json:"parallel_workers"`
	FailOnPromptFailure     bool                 `json:"fail_on_prompt_failure"`
	RequireDeepAgentsConfig bool                 `json:"require_deepagents_config"`
	SudoPassword            string               `json:"sudo_password"`
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.NemoDeepCode,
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
	t.conf.StateDir = normalizeRemotePath(t.conf.StateDir, defaultStateDir)
	t.conf.ArtifactDir = normalizeRemotePath(t.conf.ArtifactDir, defaultArtifactDir)
	if strings.TrimSpace(t.conf.WorkingDir) == "" {
		t.conf.WorkingDir = defaultWorkingDir
	}
	if strings.TrimSpace(t.conf.ConfigPath) == "" {
		t.conf.ConfigPath = defaultDeepAgentsConfigPath
	}
	if t.conf.TimeoutSeconds <= 0 {
		t.conf.TimeoutSeconds = defaultTimeoutSeconds
	}
	if t.conf.Repetitions <= 0 {
		t.conf.Repetitions = defaultRepetitions
	}
	if t.conf.ParallelWorkers <= 0 {
		t.conf.ParallelWorkers = defaultParallelWorkers
	}
	if t.conf.Fixture.ResetBetweenRuns == nil {
		value := defaultFixtureReset
		t.conf.Fixture.ResetBetweenRuns = &value
	}
	if strings.TrimSpace(t.conf.Fixture.Source) != "" && strings.TrimSpace(t.conf.Fixture.Destination) == "" && boolValue(t.conf.Fixture.ResetBetweenRuns, defaultFixtureReset) {
		t.conf.Fixture.Destination = defaultFixtureDestination
	}
	if t.conf.FailOnPromptFailure == nil {
		value := defaultFailOnPromptFailure
		t.conf.FailOnPromptFailure = &value
	}
	if t.conf.RequireDeepAgentsConfig == nil {
		value := defaultRequireDeepAgentsConf
		t.conf.RequireDeepAgentsConfig = &value
	}
	if len(t.conf.Prompts) == 0 {
		prompt := strings.TrimSpace(t.conf.Prompt)
		if prompt == "" {
			prompt = defaultPrompt
		}
		t.conf.Prompts = []types.PromptConfig{{
			Name:   defaultPromptName,
			Prompt: prompt,
		}}
	}
	for i := range t.conf.Prompts {
		if strings.TrimSpace(t.conf.Prompts[i].Name) == "" {
			t.conf.Prompts[i].Name = fmt.Sprintf("prompt-%d", i+1)
		}
	}
}

func (t Task) validateOptions() {
	if boolValue(t.conf.Skip, false) {
		return
	}
	if t.conf.Hostname == "" && !t.workflowRunsTaskBefore("provision-nemoclaw-vm", TaskName) && !t.workflowRunsTaskBefore("deploy-nemoclaw", TaskName) && !t.workflowRunsTaskBefore("validate-nemoclaw", TaskName) {
		log.Suggestion("hostname is required", &t.workflowConf, &t.workflowConf.SSH.IPAddress, "<nemoclaw-hostname>")
	}
	if t.conf.User == "" {
		log.Suggestion("user is required", &t.workflowConf, &t.workflowConf.SSH.User, "<ssh-user>")
	}
	if strings.TrimSpace(t.conf.WorkingDir) == "" {
		log.Suggestion("working_dir is required", &t.workflowConf, &t.workflowConf.Tasks.NemoDeepCode.WorkingDir, defaultWorkingDir)
	}
	if strings.TrimSpace(t.conf.ConfigPath) == "" {
		log.Suggestion("deepagents_config_path is required", &t.workflowConf, &t.workflowConf.Tasks.NemoDeepCode.ConfigPath, defaultDeepAgentsConfigPath)
	}
	if t.conf.TimeoutSeconds < 1 {
		log.Suggestion("timeout_seconds must be greater than zero", &t.workflowConf, &t.workflowConf.Tasks.NemoDeepCode.TimeoutSeconds, defaultTimeoutSeconds)
	}
	if t.conf.Repetitions < 1 {
		log.Suggestion("repetitions must be greater than zero", &t.workflowConf, &t.workflowConf.Tasks.NemoDeepCode.Repetitions, defaultRepetitions)
	}
	if t.conf.ParallelWorkers < 1 {
		log.Suggestion("parallel_workers must be greater than zero", &t.workflowConf, &t.workflowConf.Tasks.NemoDeepCode.ParallelWorkers, defaultParallelWorkers)
	}
	for _, prompt := range t.conf.Prompts {
		if strings.TrimSpace(prompt.Prompt) == "" {
			log.Suggestion("validate-nemo-deep-code prompt is required", &t.workflowConf, &t.workflowConf.Tasks.NemoDeepCode.Prompts, []types.PromptConfig{{Name: defaultPromptName, Prompt: defaultPrompt}})
			break
		}
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if boolValue(t.conf.Skip, false) {
		log.Notice("OK: Nemo Deep Code skipped")
		return r, nil
	}
	t.applySSHDefaults()
	t.applyStaticDefaults()
	t.applyDefaultsFromResults(r)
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
		log.Debug("Nemo Deep Code SSH auth selected", "method", sshResult.Method, "key_path", sshResult.KeyPath, "host", t.conf.Hostname, "user", t.conf.User)
	} else {
		log.Debug("Nemo Deep Code SSH auth selected", "method", sshResult.Method, "host", t.conf.Hostname, "user", t.conf.User)
	}

	log.Notice("Running Nemo Deep Code validation prompts", "host", t.conf.Hostname, "user", t.conf.User, "sandbox", t.conf.SandboxName, "prompts", len(t.conf.Prompts), "repetitions", t.conf.Repetitions, "parallel_workers", t.conf.ParallelWorkers)
	output, runErr := dante_ssh.RunScriptStreaming(client, t.buildDeepCodeScript())
	if len(output) > 0 {
		log.Info("Remote validate-nemo-deep-code output captured", "bytes", len(output))
		log.DebugText("Remote validate-nemo-deep-code stdout/stderr", string(output))
	}
	metrics, publishErr := t.publishRemoteMetrics(client)
	if publishErr != nil {
		log.Warn("Failed to publish validate-nemo-deep-code metrics to stats.json", "path", t.remoteMetricsPath(), "error", publishErr)
	}

	r.NemoDeepCode = &types.Result{
		Hostname:                  t.conf.Hostname,
		User:                      t.conf.User,
		StateDir:                  normalizeRemotePath(t.conf.StateDir, defaultStateDir),
		ArtifactDir:               normalizeRemotePath(t.conf.ArtifactDir, defaultArtifactDir),
		SandboxName:               t.conf.SandboxName,
		WorkingDir:                t.conf.WorkingDir,
		ConfigPath:                t.conf.ConfigPath,
		PromptCount:               intFromMap(metrics, "prompt_count"),
		TotalRuns:                 intFromMap(metrics, "total_runs"),
		SuccessfulRuns:            intFromMap(metrics, "successful_runs"),
		FailedRuns:                intFromMap(metrics, "failed_runs"),
		Repetitions:               intFromMap(metrics, "repetitions"),
		ParallelWorkers:           intFromMap(metrics, "parallel_workers"),
		PassRate:                  floatFromMap(metrics, "pass_rate"),
		PromptWallClockP50Seconds: floatFromMap(metrics, "prompt_wall_clock_p50_seconds"),
		PromptWallClockP90Seconds: floatFromMap(metrics, "prompt_wall_clock_p90_seconds"),
		WallClockSeconds:          floatFromMap(metrics, "wall_clock_seconds"),
		DcodeAvailable:            boolFromMap(metrics, "dcode_available"),
		ConfigPresent:             boolFromMap(metrics, "deepagents_config_present"),
		Metrics:                   t.remoteMetricsPath(),
		Summary:                   t.remoteSummaryPath(),
		FinalReport:               t.remoteFinalReportPath(),
	}
	if runErr != nil {
		return r, fmt.Errorf("failed to run validate-nemo-deep-code task on NemoClaw host: %w", runErr)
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
	if strings.TrimSpace(t.conf.SandboxName) == "" {
		if r.ValidateNemoclaw != nil && strings.TrimSpace(r.ValidateNemoclaw.SandboxName) != "" {
			t.conf.SandboxName = r.ValidateNemoclaw.SandboxName
		} else if r.DeployNemoclaw != nil && strings.TrimSpace(r.DeployNemoclaw.SandboxName) != "" {
			t.conf.SandboxName = r.DeployNemoclaw.SandboxName
		} else if r.DeployNemohermes != nil && strings.TrimSpace(r.DeployNemohermes.SandboxName) != "" {
			t.conf.SandboxName = r.DeployNemohermes.SandboxName
		}
	}
	if strings.TrimSpace(t.conf.SandboxName) == "" {
		t.conf.SandboxName = strings.TrimSpace(t.workflowConf.Tasks.DeployNemoclaw.SandboxName)
	}
	if strings.TrimSpace(t.conf.SandboxName) == "" {
		t.conf.SandboxName = defaultSandboxName
	}
}

func (t Task) buildDeepCodeScript() string {
	payload := remoteConfig{
		StateDir:                normalizeRemotePath(t.conf.StateDir, defaultStateDir),
		ArtifactDir:             normalizeRemotePath(t.conf.ArtifactDir, defaultArtifactDir),
		Fixture:                 t.conf.Fixture,
		SandboxName:             strings.TrimSpace(t.conf.SandboxName),
		WorkingDir:              strings.TrimSpace(t.conf.WorkingDir),
		ConfigPath:              strings.TrimSpace(t.conf.ConfigPath),
		Prompts:                 clonePrompts(t.conf.Prompts),
		TimeoutSeconds:          t.conf.TimeoutSeconds,
		Repetitions:             t.conf.Repetitions,
		ParallelWorkers:         t.conf.ParallelWorkers,
		FailOnPromptFailure:     boolValue(t.conf.FailOnPromptFailure, defaultFailOnPromptFailure),
		RequireDeepAgentsConfig: boolValue(t.conf.RequireDeepAgentsConfig, defaultRequireDeepAgentsConf),
		SudoPassword:            t.conf.SudoPassword,
	}
	configJSON, err := json.Marshal(payload)
	if err != nil {
		panic(fmt.Sprintf("failed to marshal validate-nemo-deep-code config: %v", err))
	}
	configB64 := base64.StdEncoding.EncodeToString(configJSON)
	return fmt.Sprintf(`set -euo pipefail
export NEMO_DEEP_CODE_CONFIG_B64=%s
python3 - <<'PY'
import base64
import concurrent.futures
import json
import math
import os
import re
import shlex
import subprocess
import sys
import tempfile
import time
from pathlib import Path

cfg = json.loads(base64.b64decode(os.environ["NEMO_DEEP_CODE_CONFIG_B64"]).decode("utf-8"))

def expand_path(value, default):
    raw = (value or default or "").strip()
    if raw == "~":
        return str(Path.home())
    if raw.startswith("~/"):
        return str(Path.home() / raw[2:])
    return raw

def safe_name(value):
    value = re.sub(r"[^A-Za-z0-9_.-]+", "-", value or "prompt").strip("-")
    return value or "prompt"

def write_json(path, value):
    Path(path).parent.mkdir(parents=True, exist_ok=True)
    with open(path, "w", encoding="utf-8") as handle:
        json.dump(value, handle, indent=2, sort_keys=True)
        handle.write("\n")

def run_local(argv, timeout=30, use_sudo=False):
    stdin = None
    full = list(argv)
    if use_sudo:
        if cfg.get("sudo_password"):
            full = ["sudo", "-S", "-p", ""] + full
            stdin = cfg.get("sudo_password", "") + "\n"
        else:
            full = ["sudo", "-n"] + full
    return subprocess.run(full, input=stdin, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout)

def load_state_env(state_dir):
    env = dict(os.environ)
    for filename in ("deploy.env", "validate.env"):
        path = os.path.join(state_dir, filename)
        if not os.path.exists(path):
            continue
        try:
            with open(path, "r", encoding="utf-8", errors="replace") as handle:
                for line in handle:
                    line = line.strip()
                    if not line or line.startswith("#") or "=" not in line:
                        continue
                    key, value = line.split("=", 1)
                    env[key.strip()] = value.strip().strip("'").strip('"')
        except OSError:
            pass
    return env

def sandbox_from_state(state_env):
    for key in ("SANDBOX_NAME", "NEMOCLAW_SANDBOX_NAME", "OPENSHELL_SANDBOX_NAME"):
        if state_env.get(key):
            return state_env[key]
    return ""

def openshell_candidates():
    return [
        ["openshell"],
        ["/usr/local/bin/openshell"],
        ["/root/.local/bin/openshell"],
    ]

def sandbox_ssh_config(sandbox_name):
    errors = []
    for prefix in openshell_candidates():
        argv = prefix + ["sandbox", "ssh-config", sandbox_name]
        for use_sudo in (False, True):
            try:
                proc = run_local(argv, timeout=30, use_sudo=use_sudo)
            except Exception as exc:
                errors.append(f"{'sudo ' if use_sudo else ''}{' '.join(argv)}: {exc!r}")
                continue
            if proc.returncode == 0 and proc.stdout.strip():
                return proc.stdout, use_sudo
            detail = (proc.stderr or proc.stdout or "").strip()
            errors.append(f"{'sudo ' if use_sudo else ''}{' '.join(argv)}: exit={proc.returncode} {detail}")
    raise RuntimeError("failed to get OpenShell sandbox ssh-config for " + sandbox_name + ": " + "; ".join(errors))

def ssh_host_from_config(text):
    for line in text.splitlines():
        fields = line.strip().split()
        if len(fields) >= 2 and fields[0].lower() == "host":
            return fields[1]
    raise RuntimeError("OpenShell ssh-config did not contain a Host entry")

def sandbox_command(ssh_config_path, ssh_host, command, timeout, use_sudo=False):
    remote_command = "sh -lc " + shlex.quote(command)
    argv = [
        "ssh",
        "-F", ssh_config_path,
        "-o", "StrictHostKeyChecking=no",
        "-o", "UserKnownHostsFile=/dev/null",
        ssh_host,
        remote_command,
    ]
    return run_local(argv, timeout=timeout, use_sudo=use_sudo)

def choose_sandbox_ssh_mode(ssh_config_path, ssh_host, preferred_sudo=False):
    probe = "printf NEMO_DEEP_CODE_SANDBOX_READY"
    errors = []
    sudo_modes = (True, False) if preferred_sudo else (False, True)
    for use_sudo in sudo_modes:
        try:
            proc = sandbox_command(ssh_config_path, ssh_host, probe, timeout=30, use_sudo=use_sudo)
        except Exception as exc:
            errors.append(f"{'sudo ' if use_sudo else ''}ssh: {exc!r}")
            continue
        if proc.returncode == 0 and "NEMO_DEEP_CODE_SANDBOX_READY" in proc.stdout:
            return use_sudo
        errors.append(f"{'sudo ' if use_sudo else ''}ssh: exit={proc.returncode} {(proc.stderr or proc.stdout).strip()}")
    raise RuntimeError("failed to SSH into OpenShell sandbox: " + "; ".join(errors))

def sandbox_sh(command, timeout):
    proc = sandbox_command(ssh_config_path, ssh_host, command, timeout=timeout, use_sudo=sandbox_use_sudo)
    return proc

def write_sandbox_file(path, content):
    encoded = base64.b64encode(content.encode("utf-8")).decode("ascii")
    parent = os.path.dirname(path)
    command = (
        "mkdir -p " + shlex.quote(parent) +
        " && printf %%s " + shlex.quote(encoded) +
        " | base64 -d > " + shlex.quote(path)
    )
    proc = sandbox_sh(command, 30)
    if proc.returncode != 0:
        raise RuntimeError("failed to write sandbox file " + path + ": " + (proc.stderr or proc.stdout))

def read_status(proc):
    return "success" if proc.returncode == 0 else "failed"

def cfg_bool(value, default=False):
    if value is None:
        return default
    return bool(value)

def positive_int(value, default):
    try:
        parsed = int(value)
    except Exception:
        return default
    if parsed < 1:
        return default
    return parsed

def output_checks(prompt_cfg, stdout, stderr):
    combined = (stdout or "") + "\n" + (stderr or "")
    checks = []

    def add(kind, pattern, passed, detail=""):
        checks.append({
            "kind": kind,
            "pattern": pattern,
            "passed": bool(passed),
            "detail": detail,
        })

    for pattern in prompt_cfg.get("expected_substrings") or []:
        add("expected_substring", pattern, pattern in combined)

    for pattern in prompt_cfg.get("expected_regex") or []:
        try:
            add("expected_regex", pattern, re.search(pattern, combined, re.MULTILINE | re.DOTALL) is not None)
        except re.error as exc:
            add("expected_regex", pattern, False, "invalid regex: " + str(exc))

    for pattern in prompt_cfg.get("forbidden_substrings") or []:
        add("forbidden_substring", pattern, pattern not in combined)

    for pattern in prompt_cfg.get("forbidden_regex") or []:
        try:
            add("forbidden_regex", pattern, re.search(pattern, combined, re.MULTILINE | re.DOTALL) is None)
        except re.error as exc:
            add("forbidden_regex", pattern, False, "invalid regex: " + str(exc))

    passed = all(item["passed"] for item in checks)
    return checks, passed

def percentile(values, pct):
    clean = sorted(float(value) for value in values if value is not None)
    if not clean:
        return None
    if len(clean) == 1:
        return clean[0]
    rank = (float(pct) / 100.0) * (len(clean) - 1)
    lower = int(math.floor(rank))
    upper = int(math.ceil(rank))
    if lower == upper:
        return clean[lower]
    return clean[lower] + (clean[upper] - clean[lower]) * (rank - lower)

def copy_fixture_command(source, destination, reset):
    source_q = shlex.quote(source)
    destination_q = shlex.quote(destination)
    copy_expr = (
        "if [ -d " + source_q + " ]; then "
        "cp -a " + source_q + "/. " + destination_q + "/; "
        "else cp -a " + source_q + " " + destination_q + "/; fi"
    )
    if reset:
        return "rm -rf " + destination_q + " && mkdir -p " + destination_q + " && " + copy_expr
    return (
        "mkdir -p " + destination_q + " && "
        "if [ ! -e " + destination_q + "/.dante_fixture_ready ]; then "
        + copy_expr +
        " && touch " + destination_q + "/.dante_fixture_ready; fi"
    )

def prepare_fixture(prompt_name, repetition, base_working_dir):
    fixture = cfg.get("fixture") or {}
    source = (fixture.get("source") or "").strip()
    if source == "":
        return base_working_dir, ""
    reset = cfg_bool(fixture.get("reset_between_runs"), True)
    destination = (fixture.get("destination") or "").strip()
    if reset:
        destination_base = destination or "/tmp/dante-nemo-deep-code/fixtures"
        run_destination = destination_base.rstrip("/") + "/" + safe_name(prompt_name) + "-run-" + f"{repetition:03d}"
    else:
        run_destination = destination or base_working_dir
    proc = sandbox_sh(copy_fixture_command(source, run_destination, reset), 300)
    if proc.returncode != 0:
        raise RuntimeError("failed to prepare fixture " + source + " -> " + run_destination + ": " + (proc.stderr or proc.stdout))
    return run_destination, run_destination

state_dir = expand_path(cfg.get("state_dir"), "~/.dante/nemoclaw")
artifact_dir = expand_path(cfg.get("artifact_dir"), os.path.join(state_dir, "nemo-deep-code"))
Path(artifact_dir).mkdir(parents=True, exist_ok=True)
Path(os.path.join(artifact_dir, "prompts")).mkdir(parents=True, exist_ok=True)

state_env = load_state_env(state_dir)
sandbox_name = (cfg.get("sandbox_name") or sandbox_from_state(state_env) or "nemoclaw").strip()
working_dir = (cfg.get("working_dir") or "/sandbox").strip()
config_path = (cfg.get("deepagents_config_path") or "/sandbox/.deepagents/config.toml").strip()
write_json(os.path.join(artifact_dir, "config.json"), {
    "sandbox_name": sandbox_name,
    "working_dir": working_dir,
    "deepagents_config_path": config_path,
    "prompt_count": len(cfg.get("prompts") or []),
    "repetitions": positive_int(cfg.get("repetitions"), 1),
    "parallel_workers": positive_int(cfg.get("parallel_workers"), 1),
    "fixture": cfg.get("fixture") or {},
    "timeout_seconds": cfg.get("timeout_seconds"),
    "fail_on_prompt_failure": bool(cfg.get("fail_on_prompt_failure", True)),
    "require_deepagents_config": bool(cfg.get("require_deepagents_config", True)),
})

started = time.monotonic()
ssh_config_text, ssh_config_sudo = sandbox_ssh_config(sandbox_name)
ssh_host = ssh_host_from_config(ssh_config_text)
ssh_config_file = tempfile.NamedTemporaryFile("w", encoding="utf-8", delete=False)
try:
    ssh_config_file.write(ssh_config_text)
    ssh_config_file.flush()
    ssh_config_file.close()
    os.chmod(ssh_config_file.name, 0o600)
    ssh_config_path = ssh_config_file.name
    sandbox_use_sudo = choose_sandbox_ssh_mode(ssh_config_path, ssh_host, ssh_config_sudo)

    checks = {}
    dcode_proc = sandbox_sh("command -v dcode", 30)
    checks["dcode_path"] = dcode_proc.stdout.strip()
    checks["dcode_available"] = dcode_proc.returncode == 0 and bool(dcode_proc.stdout.strip())
    deepagents_proc = sandbox_sh("command -v deepagents-code || true", 30)
    checks["deepagents_code_path"] = deepagents_proc.stdout.strip()
    version_proc = sandbox_sh("dcode --version 2>/dev/null || deepagents-code --version 2>/dev/null || true", 30)
    checks["version"] = version_proc.stdout.strip()
    config_proc = sandbox_sh("test -s " + shlex.quote(config_path), 30)
    checks["deepagents_config_present"] = config_proc.returncode == 0
    write_json(os.path.join(artifact_dir, "checks.json"), checks)

    if not checks["dcode_available"]:
        raise RuntimeError("dcode was not found in sandbox " + sandbox_name)
    if bool(cfg.get("require_deepagents_config", True)) and not checks["deepagents_config_present"]:
        raise RuntimeError("Deep Agents Code config was not found at " + config_path)

    prompt_specs = []
    default_repetitions = positive_int(cfg.get("repetitions"), 1)
    parallel_workers = positive_int(cfg.get("parallel_workers"), 1)
    for index, prompt_cfg in enumerate(cfg.get("prompts") or []):
        repetitions = positive_int(prompt_cfg.get("repetitions"), default_repetitions)
        for repetition in range(1, repetitions + 1):
            prompt_specs.append({
                "index": index,
                "repetition": repetition,
                "prompt_cfg": prompt_cfg,
            })

    def run_prompt(spec):
        index = spec["index"]
        repetition = spec["repetition"]
        prompt_cfg = spec["prompt_cfg"]
        prompt_name = prompt_cfg.get("name") or f"prompt-{index + 1}"
        prompt_text = prompt_cfg.get("prompt") or ""
        prompt_dir = os.path.join(artifact_dir, "prompts", safe_name(prompt_name), f"run-{repetition:03d}")
        Path(prompt_dir).mkdir(parents=True, exist_ok=True)
        stdout_path = os.path.join(prompt_dir, "stdout.txt")
        stderr_path = os.path.join(prompt_dir, "stderr.txt")
        result_path = os.path.join(prompt_dir, "result.json")
        with open(os.path.join(prompt_dir, "prompt.txt"), "w", encoding="utf-8") as handle:
            handle.write(prompt_text)
            handle.write("\n")

        timeout_seconds = positive_int(prompt_cfg.get("timeout_seconds"), positive_int(cfg.get("timeout_seconds"), 600))
        sandbox_dir = "/tmp/dante-nemo-deep-code/runs/" + safe_name(prompt_name) + f"-run-{repetition:03d}"
        prompt_path = sandbox_dir + "/prompt.txt"
        run_path = sandbox_dir + "/run.sh"
        base_working_dir = (prompt_cfg.get("working_dir") or working_dir or "/sandbox").strip()

        prompt_start = time.monotonic()
        try:
            prompt_working_dir, fixture_path = prepare_fixture(prompt_name, repetition, base_working_dir)
            write_sandbox_file(prompt_path, prompt_text)
            run_script = (
                "set -eu\n"
                "export DEEPAGENTS_CODE_DISABLE_UPDATE_CHECK=1\n"
                "export DEEPAGENTS_CODE_AUTOUPDATE=0\n"
                "export NO_UPDATE_NOTIFIER=1\n"
                "cd " + shlex.quote(prompt_working_dir) + " 2>/dev/null || cd /sandbox\n"
                "dcode -n \"$(cat " + shlex.quote(prompt_path) + ")\"\n"
            )
            write_sandbox_file(run_path, run_script)
            chmod_proc = sandbox_sh("chmod 700 " + shlex.quote(run_path), 30)
            if chmod_proc.returncode != 0:
                raise RuntimeError("failed to chmod sandbox run script: " + (chmod_proc.stderr or chmod_proc.stdout))

            proc = sandbox_sh("timeout " + str(timeout_seconds) + " sh " + shlex.quote(run_path), timeout_seconds + 15)
            prompt_end = time.monotonic()
            stdout = proc.stdout or ""
            stderr = proc.stderr or ""
            with open(stdout_path, "w", encoding="utf-8") as handle:
                handle.write(stdout)
            with open(stderr_path, "w", encoding="utf-8") as handle:
                handle.write(stderr)
            checks, checks_passed = output_checks(prompt_cfg, stdout, stderr)
            success = proc.returncode == 0 and checks_passed
            result = {
                "name": prompt_name,
                "repetition": repetition,
                "status": "success" if success else "failed",
                "success": success,
                "exit_code": proc.returncode,
                "working_dir": prompt_working_dir,
                "fixture_path": fixture_path,
                "timeout_seconds": timeout_seconds,
                "wall_clock_seconds": prompt_end - prompt_start,
                "output_checks": checks,
                "output_checks_passed": checks_passed,
                "stdout_path": stdout_path,
                "stderr_path": stderr_path,
                "stdout_bytes": len(stdout.encode("utf-8")),
                "stderr_bytes": len(stderr.encode("utf-8")),
            }
        except Exception as exc:
            prompt_end = time.monotonic()
            message = str(exc)
            with open(stdout_path, "w", encoding="utf-8") as handle:
                handle.write("")
            with open(stderr_path, "w", encoding="utf-8") as handle:
                handle.write(message)
                handle.write("\n")
            result = {
                "name": prompt_name,
                "repetition": repetition,
                "status": "failed",
                "success": False,
                "exit_code": -1,
                "working_dir": base_working_dir,
                "fixture_path": "",
                "timeout_seconds": timeout_seconds,
                "wall_clock_seconds": prompt_end - prompt_start,
                "output_checks": [],
                "output_checks_passed": False,
                "error": message,
                "stdout_path": stdout_path,
                "stderr_path": stderr_path,
                "stdout_bytes": 0,
                "stderr_bytes": len(message.encode("utf-8")),
            }
        write_json(result_path, result)
        return result

    prompt_results = []
    if prompt_specs:
        with concurrent.futures.ThreadPoolExecutor(max_workers=parallel_workers) as executor:
            futures = [executor.submit(run_prompt, spec) for spec in prompt_specs]
            for future in concurrent.futures.as_completed(futures):
                prompt_results.append(future.result())
    prompt_results.sort(key=lambda item: (item.get("name") or "", int(item.get("repetition") or 0)))

    successful = [item for item in prompt_results if item.get("success")]
    failed = [item for item in prompt_results if not item.get("success")]
    durations = [item.get("wall_clock_seconds") for item in prompt_results]
    pass_rate = (len(successful) / len(prompt_results)) if prompt_results else 0
    summary_rows = []
    prompt_names = sorted({item.get("name") for item in prompt_results})
    for prompt_name in prompt_names:
        rows = [item for item in prompt_results if item.get("name") == prompt_name]
        row_successes = [item for item in rows if item.get("success")]
        row_durations = [item.get("wall_clock_seconds") for item in rows]
        summary_rows.append({
            "name": prompt_name,
            "total_runs": len(rows),
            "successful_runs": len(row_successes),
            "failed_runs": len(rows) - len(row_successes),
            "pass_rate": (len(row_successes) / len(rows)) if rows else 0,
            "wall_clock_p50_seconds": percentile(row_durations, 50),
            "wall_clock_p90_seconds": percentile(row_durations, 90),
        })
    wall_total = time.monotonic() - started
    summary = {
        "schema_version": "1.0",
        "task": "validate-nemo-deep-code",
        "status": "success" if not failed else "failed",
        "sandbox_name": sandbox_name,
        "working_dir": working_dir,
        "deepagents_config_path": config_path,
        "prompt_count": len(cfg.get("prompts") or []),
        "total_runs": len(prompt_results),
        "successful_runs": len(successful),
        "failed_runs": len(failed),
        "repetitions": default_repetitions,
        "parallel_workers": parallel_workers,
        "pass_rate": pass_rate,
        "prompt_wall_clock_p50_seconds": percentile(durations, 50),
        "prompt_wall_clock_p90_seconds": percentile(durations, 90),
        "wall_clock_seconds": wall_total,
        "dcode_available": checks.get("dcode_available", False),
        "deepagents_config_present": checks.get("deepagents_config_present", False),
        "ssh_config_used_sudo": ssh_config_sudo,
        "sandbox_ssh_used_sudo": sandbox_use_sudo,
        "summary_rows": summary_rows,
        "prompts": prompt_results,
    }
    report_path = os.path.join(artifact_dir, "final-report.md")
    with open(report_path, "w", encoding="utf-8") as handle:
        handle.write("# Validate Nemo Deep Code\n\n")
        handle.write(f"- sandbox: {sandbox_name}\n")
        handle.write(f"- working_dir: {working_dir}\n")
        handle.write(f"- deepagents_config_path: {config_path}\n")
        handle.write(f"- prompts: {len(cfg.get('prompts') or [])}\n")
        handle.write(f"- total_runs: {len(prompt_results)}\n")
        handle.write(f"- successes: {len(successful)}\n")
        handle.write(f"- failures: {len(failed)}\n")
        handle.write(f"- pass_rate: {pass_rate:.3f}\n")
        if summary["prompt_wall_clock_p50_seconds"] is not None:
            handle.write(f"- prompt_wall_clock_p50_seconds: {summary['prompt_wall_clock_p50_seconds']:.3f}\n")
        if summary["prompt_wall_clock_p90_seconds"] is not None:
            handle.write(f"- prompt_wall_clock_p90_seconds: {summary['prompt_wall_clock_p90_seconds']:.3f}\n")
        handle.write(f"- wall_clock_seconds: {wall_total:.3f}\n\n")
        handle.write("| Prompt | Runs | Success | Failed | Pass rate | p50 wall s | p90 wall s |\n")
        handle.write("|--------|------|---------|--------|-----------|------------|------------|\n")
        for row in summary_rows:
            p50 = "" if row["wall_clock_p50_seconds"] is None else f"{row['wall_clock_p50_seconds']:.3f}"
            p90 = "" if row["wall_clock_p90_seconds"] is None else f"{row['wall_clock_p90_seconds']:.3f}"
            handle.write(f"| {row['name']} | {row['total_runs']} | {row['successful_runs']} | {row['failed_runs']} | {row['pass_rate']:.3f} | {p50} | {p90} |\n")
        handle.write("\n")
        for result in prompt_results:
            handle.write(f"## {result['name']} run {result['repetition']:03d}\n\n")
            handle.write(f"- status: {result['status']}\n")
            handle.write(f"- exit_code: {result['exit_code']}\n")
            handle.write(f"- wall_clock_seconds: {result['wall_clock_seconds']:.3f}\n")
            handle.write(f"- output_checks_passed: {result['output_checks_passed']}\n")
            if result.get("fixture_path"):
                handle.write(f"- fixture_path: {result['fixture_path']}\n")
            handle.write(f"- stdout: {result['stdout_path']}\n")
            handle.write(f"- stderr: {result['stderr_path']}\n\n")
    write_json(os.path.join(artifact_dir, "summary.json"), summary)
    write_json(os.path.join(artifact_dir, "metrics.json"), summary)
    print("NEMO_DEEP_CODE_METRICS=" + os.path.join(artifact_dir, "metrics.json"))
    print("NEMO_DEEP_CODE_SUMMARY=" + os.path.join(artifact_dir, "summary.json"))
    print("NEMO_DEEP_CODE_FINAL_REPORT=" + report_path)
    if failed and bool(cfg.get("fail_on_prompt_failure", True)):
        sys.exit(3)
finally:
    try:
        os.unlink(ssh_config_file.name)
    except Exception:
        pass
PY
`, shellQuote(configB64))
}

func (t Task) publishRemoteMetrics(client dante_ssh.Client) (map[string]any, error) {
	output, err := dante_ssh.CombinedOutput(client, nemoclawmetrics.RemoteReadCommand(t.remoteMetricsPath()))
	if err != nil {
		return nil, fmt.Errorf("failed to read remote validate-nemo-deep-code metrics: %w", err)
	}
	if strings.TrimSpace(string(output)) == "" {
		log.Debug("Remote validate-nemo-deep-code metrics file was not present", "path", t.remoteMetricsPath())
		return nil, nil
	}
	log.DebugText("Remote validate-nemo-deep-code metrics JSON", string(output))
	if err := nemoclawmetrics.PublishJSON(TaskName, output); err != nil {
		return nil, err
	}
	var metrics map[string]any
	if err := json.Unmarshal(output, &metrics); err != nil {
		log.Warn("Failed to parse remote validate-nemo-deep-code metrics for task result", "path", t.remoteMetricsPath(), "error", err)
		return nil, nil
	}
	return metrics, nil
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
	return "", fmt.Errorf("hostname is required; set tasks.validate-nemo-deep-code.hostname or ssh.ip_address, or run provision-nemoclaw-vm before validate-nemo-deep-code")
}

func (t Task) remoteMetricsPath() string {
	return normalizeRemotePath(t.conf.ArtifactDir, defaultArtifactDir) + "/metrics.json"
}

func (t Task) remoteSummaryPath() string {
	return normalizeRemotePath(t.conf.ArtifactDir, defaultArtifactDir) + "/summary.json"
}

func (t Task) remoteFinalReportPath() string {
	return normalizeRemotePath(t.conf.ArtifactDir, defaultArtifactDir) + "/final-report.md"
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

func (t Task) GetName() string {
	return TaskName
}

func normalizeRemotePath(value, defaultValue string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		value = defaultValue
	}
	return strings.TrimRight(value, "/")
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

func boolFromMap(values map[string]any, key string) bool {
	if values == nil {
		return false
	}
	switch value := values[key].(type) {
	case bool:
		return value
	case string:
		return strings.EqualFold(value, "true")
	default:
		return false
	}
}

func clonePrompts(values []types.PromptConfig) []types.PromptConfig {
	if len(values) == 0 {
		return nil
	}
	out := make([]types.PromptConfig, len(values))
	copy(out, values)
	return out
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
