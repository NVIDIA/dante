#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Generate deterministic NemoClaw DANTE workspaces for the standard profiles."""

from __future__ import annotations

import argparse
import shutil
import sys
from pathlib import Path


AIPERF_DIGEST = (
    "nvcr.io/nvidia/ai-dynamo/aiperf"
    "@sha256:3f384faff67d7135653c00b274744e7be7c1fe25d9d61a8e5b17ad740aa4812b"
)
AIPERF_TAG = "nvcr.io/nvidia/ai-dynamo/aiperf:0.13.0"
NEMOCLAW_REPO_REF = "main"
VLLM_IMAGE = "vllm/vllm-openai:v0.27.1"
OLLAMA_MODEL = "nemotron-3.5-lightning:30b"
OLLAMA_TOKENIZER = "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
OLLAMA_MODEL_URL = "https://ollama.com/library/nemotron-3.5-lightning"
CSP_OLLAMA_MODEL = "nemotron-3-nano:4b"
CSP_OLLAMA_TOKENIZER = "gpt2"
CSP_VLLM_GPU_MEMORY_UTILIZATION = 0.90
CSP_VLLM_MAX_MODEL_LEN = 8192
CSP_VLLM_MODEL = "nvidia/NVIDIA-Nemotron-Nano-9B-v2"
CSP_NIM_MODEL = "nvidia/nvidia-nemotron-nano-9b-v2"
CSP_NIM_IMAGE = "nvcr.io/nim/nvidia/nvidia-nemotron-nano-9b-v2:1.12.2"
CSP_NIM_MODEL_URL = "https://docs.nvidia.com/nim/large-language-models/1.15.0/models.html"
OPENCLAW_PROVIDER_TIMEOUT_SECONDS = 300
VLLM_MODEL = "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
VLLM_MODEL_URL = "https://huggingface.co/" + VLLM_MODEL
VLLM_RECIPE_URL = VLLM_MODEL_URL + "#1x-dgx-spark-gb10"
NIM_SPARK_MODEL = "nvidia/nemotron-3.5-lightning-30b-a3b"
NIM_SPARK_IMAGE = "nvcr.io/nim/nvidia/nemotron-3.5-lightning-30b-a3b:2.0.13"
NIM_SPARK_TOKENIZER = VLLM_MODEL
NIM_SPARK_MODEL_URL = "https://catalog.ngc.nvidia.com/orgs/nim/teams/nvidia/containers/nemotron-3.5-lightning-30b-a3b"
NIM_ULTRA_MODEL = "nvidia/nemotron-3-ultra-550b-a55b"
NIM_ULTRA_IMAGE = "nvcr.io/nim/nvidia/nemotron-3-ultra-550b-a55b:2.0.5-variant"
NIM_ULTRA_TOKENIZER = "nvidia/NVIDIA-Nemotron-3-Ultra-550B-A55B-NVFP4"
NIM_ULTRA_MODEL_URL = "https://docs.nvidia.com/nim/large-language-models/latest/day-0/get-started-nemotron-3-ultra.html"
REPO_ROOT = Path(__file__).resolve().parents[7]
CHECKED_IN_WORKSPACE_ROOT = REPO_ROOT / "ci" / "workspaces"
YAML_SPDX_HEADER = (
    "# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.\n"
    "# SPDX-License-Identifier: Apache-2.0\n\n"
)
NIM_SUPER_MODEL = "nvidia/nemotron-3-super-120b-a12b"
NIM_SUPER_IMAGE = "nvcr.io/nim/nvidia/nemotron-3-super-120b-a12b-turbo:1.0.0"
NIM_SUPER_TOKENIZER = "nvidia/NVIDIA-Nemotron-3-Super-120B-A12B-NVFP4"
NIM_SUPER_MODEL_URL = "https://docs.nvidia.com/nim/large-language-models/2.0.4/turbo/get-started-nemotron-3-super-120b-a12b.html"
NIM_MODEL = NIM_SPARK_MODEL
NIM_IMAGE = NIM_SPARK_IMAGE
NIM_TOKENIZER = NIM_SPARK_TOKENIZER
NIM_MODEL_URL = NIM_SPARK_MODEL_URL
NVIDIA_HOSTED_BASE_URL = "https://integrate.api.nvidia.com/v1"
DEFAULT_POLICY_PRESETS = (
    "local-inference,npm,pypi,brew,github,huggingface,brave,"
    "slack,discord,telegram,wechat,whatsapp,jira,outlook,"
    "openclaw-pricing,openclaw-diagnostics-otel-local"
)
DEEP_CODE_POLICY_PRESETS = (
    "local-inference,npm,pypi,brew,github,huggingface,brave,jira,outlook"
)

TASK_COMMENTS = {
    "provision-nemoclaw-vm": "# Provisions the AWS VM, networking, SSH/SSM access, and connection details for NemoClaw.",
    "deprovision-nemoclaw-vm": "# Destroys the AWS VM and infrastructure created by provision-nemoclaw-vm.",
    "connect-nemoclaw-vm": "# Opens local SSH/SSM forwards to the NemoClaw host for dashboards and runtime APIs.",
    "deploy-nemoclaw": "# Installs and onboards NemoClaw/OpenClaw using the configured inference provider and model.",
    "deploy-nemohermes": "# Installs and onboards NemoHermes by running the NemoClaw installer with the Hermes agent.",
    "validate-nemoclaw": "# Checks the selected NemoClaw agent runtime, sandbox health, dashboard access, and configured credentials.",
    "destroy-nemoclaw": "# Uninstalls NemoClaw/OpenClaw and removes the configured sandbox and related artifacts.",
    "destroy-nemohermes": "# Cleans up NemoHermes by reusing the NemoClaw destroy flow.",
    "deploy-ollama": "# Starts the Ollama runtime container and preloads the configured models.",
    "destroy-ollama": "# Stops and removes the Ollama container and optionally its model volume.",
    "deploy-vllm": "# Starts the vLLM OpenAI-compatible runtime container with the configured model args.",
    "destroy-vllm": "# Stops and removes the vLLM container and optionally its model cache volume.",
    "deploy-nim": "# Starts the NIM OpenAI-compatible runtime container with the configured image and model.",
    "destroy-nim": "# Stops and removes the NIM container and optionally its model cache volume.",
    "agent-eval": "# Runs deterministic agent task-efficacy scenarios and publishes quality metrics.",
    "validate-nemo-deep-code": "# Validates NemoClaw Deep Code prompts through dcode inside the OpenShell sandbox and records perf metrics.",
    "aiperf": "# Runs AIPerf through the selected agent API and direct runtime API, then publishes metrics.",
    "archive-nemoclaw-run": "# Archives evidence and generates the deterministic NemoClaw analysis report.",
}

PROFILES = {
    "spark1": {
        "target": "spark-1",
        "exec_mode": "standard",
        "ssh_user": "",
        "task_user": "",
        "visualizer_port": 8889,
        "openclaw_local_port": 18789,
        "hermes_local_port": 19121,
        "ollama_local_port": 11134,
        "openai_local_port": 18000,
        "streamer_port": 8080,
        "nemoclaw_repo_ref": NEMOCLAW_REPO_REF,
        "nim_image": NIM_SPARK_IMAGE,
        "nim_model": NIM_SPARK_MODEL,
        "nim_tokenizer": NIM_SPARK_TOKENIZER,
        "nim_model_url": NIM_SPARK_MODEL_URL,
        "nim_model_label": "Nemotron 3.5 Lightning DGX Spark",
        "aiperf_image": AIPERF_TAG,
        "is_csp": False,
    },
    "spark2": {
        "target": "spark-2",
        "exec_mode": "standard",
        "ssh_user": "",
        "task_user": "",
        "visualizer_port": 8890,
        "openclaw_local_port": 18790,
        "hermes_local_port": 19120,
        "ollama_local_port": 11135,
        "openai_local_port": 18001,
        "streamer_port": 8081,
        "nemoclaw_repo_ref": NEMOCLAW_REPO_REF,
        "nim_image": NIM_SPARK_IMAGE,
        "nim_model": NIM_SPARK_MODEL,
        "nim_tokenizer": NIM_SPARK_TOKENIZER,
        "nim_model_url": NIM_SPARK_MODEL_URL,
        "nim_model_label": "Nemotron 3.5 Lightning DGX Spark",
        "aiperf_image": AIPERF_TAG,
        "is_csp": False,
    },
    "csp": {
        "target": "",
        "exec_mode": "standard",
        "block_on_exit": "always",
        "ssh_user": "ubuntu",
        "task_user": "",
        "visualizer_port": 8888,
        "openclaw_local_port": 18791,
        "hermes_local_port": 19121,
        "ollama_local_port": 11136,
        "openai_local_port": 18002,
        "streamer_port": 8080,
        "nemoclaw_repo_ref": NEMOCLAW_REPO_REF,
        "aiperf_image": AIPERF_DIGEST,
        "tofu_iac_directory": "/iac",
        "tofu_output_dir": "iac",
        "aws_profile": "default",
        "ollama_model": CSP_OLLAMA_MODEL,
        "ollama_tokenizer": CSP_OLLAMA_TOKENIZER,
        "vllm_gpu_memory_utilization": CSP_VLLM_GPU_MEMORY_UTILIZATION,
        "vllm_max_model_len": CSP_VLLM_MAX_MODEL_LEN,
        "vllm_model": CSP_VLLM_MODEL,
        "vllm_image": "vllm/vllm-openai:nightly",
        "nim_image": CSP_NIM_IMAGE,
        "nim_model": CSP_NIM_MODEL,
        "nim_tokenizer": CSP_VLLM_MODEL,
        "nim_model_url": CSP_NIM_MODEL_URL,
        "nim_model_label": "Nemotron Nano 9B v2 A10G",
        "nim_container_env": {
            "NIM_MAX_MODEL_LEN": "131072",
            "NIM_MAX_NUM_SEQS": "4",
        },
        "is_csp": True,
    },
}

for profile in PROFILES.values():
    profile.setdefault("block_on_exit", "always")
    profile.setdefault("aws_profile", "default")
    if not profile["is_csp"]:
        profile["nim_use_host_ipc"] = True
        profile["nim_container_env"] = {
            "NIM_PASSTHROUGH_ARGS": (
                "--reasoning-parser nemotron_v3 --enable-auto-tool-choice "
                "--tool-call-parser qwen3_coder --gpu-memory-utilization 0.75 "
                "--max-model-len 65536 --max-num-seqs 8 "
                "--default-chat-template-kwargs '{\"enable_thinking\":false}'"
            ),
        }

LOCAL_PROVIDER_CONFIGS = {
    "ollama": {
        "inference_provider": "ollama",
        "inference_model": OLLAMA_MODEL,
        "inference_endpoint_url": "http://127.0.0.1:11434",
        "ollama_require_tools": False,
        "direct_target_name": "ollama-direct",
        "direct_aiperf_base_url": "http://127.0.0.1:11434/v1",
        "hermes_aiperf_model": OLLAMA_MODEL,
        "aiperf_tokenizer": OLLAMA_TOKENIZER,
        "aiperf_tokenizer_models": [OLLAMA_MODEL],
    },
    "vllm": {
        "inference_provider": "vllm",
        "inference_model": VLLM_MODEL,
        "inference_endpoint_url": "http://host.openshell.internal:8000/v1",
        "direct_target_name": "vllm-direct",
        "direct_aiperf_base_url": "http://127.0.0.1:8000/v1",
        "hermes_aiperf_model": VLLM_MODEL,
        "aiperf_tokenizer": VLLM_MODEL,
        "aiperf_tokenizer_models": [VLLM_MODEL],
    },
    "nim": {
        "inference_provider": "nim",
        "inference_model": NIM_MODEL,
        "inference_endpoint_url": "http://host.openshell.internal:8000/v1",
        "direct_target_name": "nim-direct",
        "direct_aiperf_base_url": "http://127.0.0.1:8000/v1",
        "hermes_aiperf_model": NIM_MODEL,
        "aiperf_tokenizer": NIM_TOKENIZER,
        "aiperf_tokenizer_models": [
            NIM_MODEL,
            f"inference/{NIM_MODEL}",
        ],
    },
}

HOSTED_PROVIDER_CONFIGS = {
    "nvidia-hosted": {
        "provider_label": "nvidia-hosted",
        "inference_provider": "nvidia",
        "inference_model": NIM_ULTRA_MODEL,
        "inference_endpoint_url": "",
        "direct_target_name": "nvidia-hosted-direct",
        "direct_aiperf_base_url": NVIDIA_HOSTED_BASE_URL,
        "direct_require_models_available": False,
        "direct_headers": {
            "Authorization": "Bearer ${NVIDIA_API_KEY}",
        },
        "hermes_aiperf_model": NIM_ULTRA_MODEL,
        "aiperf_tokenizer": NIM_ULTRA_TOKENIZER,
        "aiperf_tokenizer_models": [
            NIM_ULTRA_MODEL,
            f"inference/{NIM_ULTRA_MODEL}",
        ],
    },
}

PROVIDER_CONFIGS = {
    **LOCAL_PROVIDER_CONFIGS,
    **HOSTED_PROVIDER_CONFIGS,
}

PROVIDER_DISPLAY_NAMES = {
    "ollama": "Ollama",
    "vllm": "vLLM",
    "nim": "NIM",
    "nvidia-hosted": "NVIDIA-hosted",
}

AGENT_CONFIGS = {
    "nemoclaw": {
        "deploy_task": "deploy-nemoclaw",
        "destroy_task": "destroy-nemoclaw",
        "workflow_prefix": "nemoclaw",
        "target_name": "openclaw-agent",
        "target_agent": "openclaw",
        "target_model": "openclaw/default",
        "target_base_url": "http://127.0.0.1:18789/v1",
        "tokenizer_aliases": ["openclaw", "openclaw/default"],
    },
    "nemohermes": {
        "deploy_task": "deploy-nemohermes",
        "destroy_task": "destroy-nemohermes",
        "workflow_prefix": "nemohermes",
        "target_name": "hermes-agent",
        "target_agent": "hermes",
        "target_model": "",
        "target_base_url": "http://127.0.0.1:8642/v1",
        "tokenizer_aliases": ["hermes"],
    },
}

PROVIDER_RUNTIME_TASKS = {
    "ollama": ("deploy-ollama", "destroy-ollama"),
    "vllm": ("deploy-vllm", "destroy-vllm"),
    "nim": ("deploy-nim", "destroy-nim"),
}

AIPERF_PROFILES = {
    "smoke": {
        "label": "smoke",
        "concurrency": [1],
        "input_tokens": [20],
        "output_tokens": [8],
        "request_count": 1,
        "warmup_requests": 0,
        "timeout_seconds": 300,
        "endpoint_timeout_seconds": 300,
        "header_proxy_timeout_seconds": 300,
        "extra_args": ["--no-server-metrics"],
    },
    "demo": {
        "label": "demo smoke",
        "concurrency": [1],
        "input_tokens": [32],
        # Agent requests can emit tool-call JSON before answering. A 16-token
        # cap can truncate that JSON and make OpenClaw reject the response.
        "output_tokens": [128],
        "request_count": 1,
        "warmup_requests": 0,
        "timeout_seconds": 300,
        "endpoint_timeout_seconds": 300,
        "header_proxy_timeout_seconds": 300,
        "extra_args": ["--no-server-metrics"],
        "pull_container_image": False,
        "streaming": False,
    },
    "spark-balanced": {
        "label": "spark balanced",
        "concurrency": [1, 2, 5],
        "input_tokens": [200],
        "output_tokens": [128],
        "request_count": 20,
        "warmup_requests": 1,
        "timeout_seconds": 1800,
        "endpoint_timeout_seconds": 900,
        "header_proxy_timeout_seconds": 300,
        "extra_args": ["--no-server-metrics"],
    },
    "short-comparison": {
        "label": "short comparison",
        "concurrency": [1, 5, 10],
        "input_tokens": [200],
        "output_tokens": [128],
        "request_count": 30,
        "warmup_requests": 2,
        "timeout_seconds": 1800,
        "endpoint_timeout_seconds": 900,
        "header_proxy_timeout_seconds": 300,
        "extra_args": ["--no-server-metrics"],
    },
    "latency-shape": {
        "label": "latency shape",
        "concurrency": [1],
        "input_tokens": [200, 1000, 4000],
        "output_tokens": [128],
        "request_count": 10,
        "warmup_requests": 1,
        "timeout_seconds": 1200,
        "endpoint_timeout_seconds": 900,
        "header_proxy_timeout_seconds": 300,
        "extra_args": ["--no-server-metrics"],
    },
    "throughput-sweep": {
        "label": "throughput sweep",
        "concurrency": [1, 2, 5, 10, 25, 50],
        "input_tokens": [200],
        "output_tokens": [128],
        "request_count": 50,
        "warmup_requests": 2,
        "timeout_seconds": 1800,
        "endpoint_timeout_seconds": 1200,
        "header_proxy_timeout_seconds": 300,
        "extra_args": ["--no-server-metrics"],
    },
    "long-context-output": {
        "label": "long context / long output",
        "concurrency": [1, 5],
        "input_tokens": [1000, 4000],
        "output_tokens": [128, 512],
        "request_count": 10,
        "warmup_requests": 1,
        "timeout_seconds": 3600,
        "endpoint_timeout_seconds": 1800,
        "header_proxy_timeout_seconds": 300,
        "extra_args": ["--no-server-metrics"],
    },
    "full-matrix": {
        "label": "full matrix",
        "concurrency": [1, 2, 5, 10, 25, 50],
        "input_tokens": [200, 1000, 4000],
        "output_tokens": [128, 512],
        "request_count": 50,
        "warmup_requests": 2,
        "timeout_seconds": 3600,
        "endpoint_timeout_seconds": 1800,
        "header_proxy_timeout_seconds": 300,
        "extra_args": ["--no-server-metrics"],
    },
}

DEFAULT_AIPERF_PROFILE = "spark-balanced"
DEMO_AIPERF_PROFILE = "demo"
DEEP_CODE_AGENT_NAME = "langchain-deepagents-code"
DEEP_CODE_PROMPT = "Inspect /sandbox and reply with exactly one line: NEMO_DEEP_CODE_OK"
PRESERVED_WORKSPACE_ENTRIES = (
    "skills",
    ".env",
    ".nemoclaw_env",
    ".dante",
    ".aws",
    "reports",
    "terraform.tfstate",
    "terraform.tfstate.backup",
    "dante-actions.jsonl",
)


def render_int_list(values: list[int], spaces: int) -> str:
    prefix = " " * spaces
    return "\n".join(f"{prefix}- {value}" for value in values)


def render_string_list(values: list[str], spaces: int) -> str:
    prefix = " " * spaces
    return "\n".join(f"{prefix}- {quote(value)}" for value in values)


def render_string_map(values: dict[str, str], spaces: int) -> str:
    prefix = " " * spaces
    return "\n".join(f"{prefix}{key}: {quote(values[key])}" for key in sorted(values))


def render_aiperf_profile(profile_name: str) -> str:
    profile = AIPERF_PROFILES[profile_name]
    return f"""    concurrency:
{render_int_list(profile["concurrency"], 6)}
    input_tokens:
{render_int_list(profile["input_tokens"], 6)}
    output_tokens:
{render_int_list(profile["output_tokens"], 6)}
    request_count: {profile["request_count"]}
    warmup_requests: {profile["warmup_requests"]}
    timeout_seconds: {profile["timeout_seconds"]}
    endpoint_timeout_seconds: {profile["endpoint_timeout_seconds"]}
    header_proxy_timeout_seconds: {profile["header_proxy_timeout_seconds"]}
    endpoint_type: "chat"
"""

def quote(value: str) -> str:
    return '"' + value.replace("\\", "\\\\").replace('"', '\\"') + '"'


def nim_profile_settings(profile: dict[str, object]) -> dict[str, str]:
    return {
        "image": str(profile["nim_image"]),
        "model": str(profile["nim_model"]),
        "tokenizer": str(profile["nim_tokenizer"]),
        "model_url": str(profile["nim_model_url"]),
        "model_label": str(profile["nim_model_label"]),
    }


def nim_container_env(profile: dict[str, object]) -> dict[str, str]:
    values = profile.get("nim_container_env")
    if not isinstance(values, dict):
        return {}
    return {str(key): str(value) for key, value in values.items()}


def provider_config_for_profile(provider: str, profile: dict[str, object]) -> dict[str, object]:
    provider_config = dict(PROVIDER_CONFIGS[provider])
    if provider == "ollama":
        model = str(profile.get("ollama_model", OLLAMA_MODEL))
        tokenizer = str(profile.get("ollama_tokenizer", OLLAMA_TOKENIZER))
        provider_config["inference_model"] = model
        provider_config["hermes_aiperf_model"] = model
        provider_config["aiperf_tokenizer"] = tokenizer
        provider_config["aiperf_tokenizer_models"] = [model]
        # Ollama's OpenAI endpoint consumes max_tokens, not AIPerf's default
        # max_completion_tokens. Keep the benchmark output cap effective.
        provider_config["direct_extra_args"] = ["--use-legacy-max-tokens"]
        if model == OLLAMA_MODEL:
            # AIPerf 0.8 can coerce even JSON extra-input strings to null.
            # Inject the literal string after AIPerf serializes its request.
            provider_config["direct_request_body_overrides"] = {"reasoning_effort": "none"}
        return provider_config
    if provider == "vllm":
        model = str(profile.get("vllm_model", VLLM_MODEL))
        provider_config.update(
            inference_model=model,
            openclaw_context_window=int(profile.get("vllm_max_model_len", 65536)),
            hermes_aiperf_model=model,
            aiperf_tokenizer=model,
            aiperf_tokenizer_models=[model],
        )
        return provider_config
    if provider != "nim":
        return provider_config

    nim_settings = nim_profile_settings(profile)
    model = nim_settings["model"]
    tokenizer = nim_settings["tokenizer"]
    provider_config["inference_model"] = model
    provider_config["openclaw_context_window"] = 131072 if profile["is_csp"] else 65536
    provider_config["hermes_aiperf_model"] = model
    provider_config["aiperf_tokenizer"] = tokenizer
    provider_config["aiperf_tokenizer_models"] = [
        model,
        f"inference/{model}",
    ]
    return provider_config


def provider_has_runtime(provider: str) -> bool:
    return provider in PROVIDER_RUNTIME_TASKS


def provider_runtime_tasks(provider: str) -> tuple[str, str]:
    return PROVIDER_RUNTIME_TASKS[provider]


def provider_label(provider_config: dict[str, object]) -> str:
    return str(provider_config.get("provider_label", provider_config["inference_provider"]))


def section_comment(task: str) -> str:
    return f"  {TASK_COMMENTS[task]}\n"


def render_aiperf_tokenizers(provider_config: dict[str, object], agent_config: dict[str, object]) -> str:
    tokenizer = str(provider_config["aiperf_tokenizer"])
    model_keys = [str(model) for model in provider_config["aiperf_tokenizer_models"]]
    keys = model_keys + [str(alias) for alias in agent_config["tokenizer_aliases"]]
    keys = list(dict.fromkeys(keys))
    return "\n".join(f"      {quote(key)}: {quote(tokenizer)}" for key in keys)


def render_request_body_overrides(overrides: dict[str, object], indent: int) -> str:
    lines: list[str] = []
    prefix = " " * indent
    child_prefix = " " * (indent + 2)
    for key, value in overrides.items():
        if isinstance(value, dict):
            lines.append(f"{prefix}{key}:")
            for child_key, child_value in value.items():
                rendered = str(child_value).lower() if isinstance(child_value, bool) else quote(str(child_value))
                lines.append(f"{child_prefix}{child_key}: {rendered}")
        else:
            rendered = str(value).lower() if isinstance(value, bool) else quote(str(value))
            lines.append(f"{prefix}{key}: {rendered}")
    return "\n".join(lines)


def render_aiperf_direct_target(provider_config: dict[str, object]) -> str:
    target_name = str(provider_config["direct_target_name"])
    provider = quote(provider_label(provider_config))
    direct_model = quote(str(provider_config["inference_model"]))
    tokenizer = quote(str(provider_config["aiperf_tokenizer"]))
    require_models_available = str(provider_config.get("direct_require_models_available", True)).lower()
    target = f"""      {target_name}:
        group: "direct"
        provider: {provider}
        base_url: {quote(str(provider_config["direct_aiperf_base_url"]))}
        models:
          - {direct_model}
        tokenizer: {tokenizer}
        require_models_available: {require_models_available}"""
    headers = provider_config.get("direct_headers")
    if isinstance(headers, dict) and headers:
        target += "\n        headers:\n" + render_string_map({str(key): str(value) for key, value in headers.items()}, 10)
    extra_args = provider_config.get("direct_extra_args")
    if extra_args:
        target += "\n        extra_args:\n" + render_string_list([str(arg) for arg in extra_args], 10)
    request_body_overrides = dict(provider_config.get("request_body_overrides") or {})
    request_body_overrides.update(provider_config.get("direct_request_body_overrides") or {})
    if isinstance(request_body_overrides, dict) and request_body_overrides:
        target += "\n        request_body_overrides:\n" + render_request_body_overrides(request_body_overrides, 10)
    return target


def render_aiperf_target(provider_config: dict[str, object], agent_config: dict[str, object]) -> str:
    target_name = str(agent_config["target_name"])
    target_agent = str(agent_config["target_agent"])
    target_model = str(agent_config["target_model"]) or str(provider_config["hermes_aiperf_model"])
    provider = quote(provider_label(provider_config))
    tokenizer = quote(str(provider_config["aiperf_tokenizer"]))
    target = f"""      {target_name}:
        group: "agent"
        provider: {provider}
        agent: {quote(target_agent)}
        base_url: {quote(str(agent_config["target_base_url"]))}
        models:
          - {quote(target_model)}
        tokenizer: {tokenizer}"""
    if target_agent == "openclaw":
        target += '\n        headers:\n          Authorization: "Bearer ${OPENCLAW_GATEWAY_TOKEN}"\n          x-openclaw-agent-id: "main"'
        extra_args = provider_config.get("openclaw_extra_args")
        if extra_args:
            target += "\n        extra_args:\n" + render_string_list([str(arg) for arg in extra_args], 10)
    elif target_agent == "hermes":
        target += '\n        headers:\n          Authorization: "Bearer ${HERMES_API_SERVER_KEY}"'
    request_body_overrides = provider_config.get("request_body_overrides")
    if isinstance(request_body_overrides, dict) and request_body_overrides:
        target += "\n        request_body_overrides:\n" + render_request_body_overrides(request_body_overrides, 10)
    return target


def render_aiperf_targets(
    provider_config: dict[str, object],
    agent_config: dict[str, object],
) -> str:
    return "\n".join([
        render_aiperf_direct_target(provider_config),
        render_aiperf_target(provider_config, agent_config),
    ])


def render_agent_eval_task(
    provider_config: dict[str, object],
    agent_config: dict[str, object],
    *,
    host: str,
    user: str,
) -> str:
    target_agent = str(agent_config["target_agent"])
    target_model = str(agent_config["target_model"]) or str(provider_config["hermes_aiperf_model"])
    provider = provider_label(provider_config)
    served_model = str(provider_config["inference_model"])
    target_base_url = str(agent_config["target_base_url"])
    task = f"""{section_comment("agent-eval")}  agent-eval:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s
    hostname: {host}
    user: {user}
    state_dir: "~/.dante/nemoclaw"
    artifact_dir: "~/.dante/nemoclaw/agent-eval"
    agent: {quote(target_agent)}
    base_url: {quote(target_base_url)}
    model: {quote(target_model)}
    stream: true
    timeout_seconds: 300
    max_tokens: 256
    temperature: 0
    fail_on_eval_failure: false"""
    if target_agent == "openclaw":
        task += '\n    headers:\n      Authorization: "Bearer ${OPENCLAW_GATEWAY_TOKEN}"\n      x-openclaw-agent-id: "main"'
    request_body_overrides = provider_config.get("request_body_overrides")
    if isinstance(request_body_overrides, dict) and request_body_overrides:
        task += "\n    request_body_overrides:\n" + render_request_body_overrides(request_body_overrides, 6)
    task += f"""
    scenarios:
      - name: "provider-agent-summary"
        description: "Verify the agent can follow a structured diagnostic task with supplied provider facts."
        prompt: "Using only these facts, return exactly five short lines: provider={provider}; agent={target_agent}; model={served_model}; endpoint={target_base_url}; purpose=DANTE agent efficacy evaluation."
        required_facts:
          - name: "provider"
            pattern: {quote(provider)}
          - name: "agent"
            pattern: {quote(target_agent)}
          - name: "model"
            pattern: {quote(served_model)}
          - name: "endpoint"
            pattern: {quote(target_base_url)}
          - name: "purpose"
            pattern: "DANTE agent efficacy"
        forbidden_claims:
          - name: "unsupported_external_validation"
            pattern: "I checked external logs"
          - name: "unsupported_internet_claim"
            pattern: "I searched the internet"
"""
    return task


def render_nemo_deep_code_task(*, host: str, user: str) -> str:
    return f"""{section_comment("validate-nemo-deep-code")}  validate-nemo-deep-code:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s
    hostname: {host}
    user: {user}
    state_dir: "~/.dante/nemoclaw"
    artifact_dir: "~/.dante/nemoclaw/nemo-deep-code"
    sandbox_name: "nemoclaw"
    working_dir: "/sandbox"
    deepagents_config_path: "/sandbox/.deepagents/config.toml"
    timeout_seconds: 600
    repetitions: 1
    parallel_workers: 1
    fail_on_prompt_failure: true
    require_deepagents_config: true
    prompts:
      - name: "nemo-deep-code-smoke"
        prompt: {quote(DEEP_CODE_PROMPT)}
        timeout_seconds: 600
        expected_substrings:
          - "NEMO_DEEP_CODE_OK"
"""


def render_header(profile: dict[str, object]) -> str:
    target = str(profile["target"])
    ssh_user = str(profile["ssh_user"])
    header = f"""global:
  environment: "noop"
  exec_mode: {quote(str(profile["exec_mode"]))}
  block_on_exit: {quote(str(profile["block_on_exit"]))}
  visualizer:
    enabled: true
    host: "0.0.0.0"
    port: {profile["visualizer_port"]}
    theme: "light"
    openclaw_proxy:
      enabled: true
      path: "/proxy/openclaw/"
      local_host: "127.0.0.1"
      local_port: {profile["openclaw_local_port"]}
    hermes_proxy:
      enabled: true
      path: "/proxy/nemohermes/"
      local_host: "127.0.0.1"
      local_port: {profile["hermes_local_port"]}
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: {profile["streamer_port"]}
    show_controls: true

"""
    if profile["is_csp"]:
        header += f"""tofu:
  binary_path: "terraform"
  iac_directory: {quote(str(profile["tofu_iac_directory"]))}
  output_dir: {quote(str(profile["tofu_output_dir"]))}
  state_file: "terraform.tfstate"

aws:
  region: "us-west-2"
  profile: {quote(str(profile["aws_profile"]))}
  sdk_load_config: true
  shared_config_file: "/root/.aws/config"

"""
    header += f"""ssh:
  ip_address: {quote(target)}
  user: {quote(ssh_user)}
  ssh_key_path: ""
  password: ""

tasks:
"""
    return header


def render_tfvars(values: list[tuple[str, str]], spaces: int) -> str:
    prefix = " " * spaces
    return "\n".join(
        f"{prefix}- key: {quote(key)}\n{prefix}  value: {quote(value)}"
        for key, value in values
    )


def csp_lifecycle_tfvars(profile: dict[str, object]) -> list[tuple[str, str]]:
    values = [
        ("enable_ssm", "true"),
        ("associate_public_ip_address", "false"),
        ("create_ssm_vpc_endpoints", "false"),
        ("create_nat_gateway", "true"),
    ]
    extra = profile.get("provision_tfvars")
    if isinstance(extra, dict):
        values.extend((str(key), str(value)) for key, value in extra.items())
    return values


def render_csp_lifecycle_tasks(profile: dict[str, object]) -> str:
    name = str(profile.get("provision_name", "nemoclaw-spark"))
    instance_type = str(profile.get("provision_instance_type", "g5.4xlarge"))
    state_file = str(profile.get("provision_state_file", ""))
    state_file_block = f"\n    state_file: {quote(state_file)}" if state_file else ""
    public_key = str(profile.get("provision_public_key", ""))
    public_key_block = f"\n    public_key: {quote(public_key)}" if public_key else ""
    ssh_readiness_timeout_seconds = int(profile.get("provision_ssh_readiness_timeout_seconds", 600))
    tfvars = render_tfvars(csp_lifecycle_tfvars(profile), 6)
    deprovision_tfvars_block = ""
    if isinstance(profile.get("provision_tfvars"), dict) and profile.get("provision_tfvars"):
        deprovision_tfvars_block = f"\n    tfvars:\n{tfvars}"
    return f"""  # Provisions the AWS VM, networking, SSH/SSM access, and connection details for NemoClaw.
  provision-nemoclaw-vm:
    provider: "aws"
    name: {quote(name)}{state_file_block}{public_key_block}
    instance_type: {quote(instance_type)}
    ssh_readiness_timeout_seconds: {ssh_readiness_timeout_seconds}
    ssh_connection_method: "aws-ssm"
    ssm_local_host: "127.0.0.1"
    ssm_local_port: 0
    ssm_remote_port: 22
    ssm_tunnel_timeout_seconds: 300
    tfvars:
{tfvars}
    tags:
      - key: "managed-by"
        value: "dante"
      - key: "service"
        value: "nemoclaw"

  # Destroys the AWS VM and infrastructure created by provision-nemoclaw-vm.
  deprovision-nemoclaw-vm:
    provider: "aws"
    name: {quote(name)}{state_file_block}{public_key_block}
    instance_type: {quote(instance_type)}{deprovision_tfvars_block}
    tags:
      - key: "managed-by"
        value: "dante"
      - key: "service"
        value: "nemoclaw"

"""


def render_tasks(
    profile: dict[str, object],
    provider: str,
    agent: str,
    aiperf_profile_name: str,
    *,
    include_aiperf_targets: bool = True,
) -> str:
    target = str(profile["target"])
    task_user = str(profile["task_user"])
    host = quote(target)
    user = quote(task_user)
    repo_ref = quote(str(profile["nemoclaw_repo_ref"]))
    dashboard_port = 18789
    provider_config = provider_config_for_profile(provider, profile)
    ollama_model = str(provider_config_for_profile("ollama", profile)["inference_model"])
    vllm_model = str(provider_config_for_profile("vllm", profile)["inference_model"])
    vllm_image = str(profile.get("vllm_image", VLLM_IMAGE))
    vllm_model_args = '      mamba_ssm_cache_dtype: "float32"'
    if vllm_model == VLLM_MODEL:
        vllm_model_args = '''      moe_backend: "marlin"
      kv_cache_dtype: "fp8"
      mamba_backend: "flashinfer"
      mamba_cache_mode: "align"
      reasoning_parser: "nemotron_v3"
      default_chat_template_kwargs:
        enable_thinking: false'''
    vllm_gpu_memory_utilization = float(profile.get("vllm_gpu_memory_utilization", 0.80))
    vllm_max_model_len = int(profile.get("vllm_max_model_len", 65536))
    agent_config = AGENT_CONFIGS[agent]
    nim_settings = nim_profile_settings(profile)
    nim_env = nim_container_env(profile)
    nim_cache_volume_name = str(profile.get("nim_cache_volume_name", "nim-cache"))
    nim_use_host_ipc = "true" if profile.get("nim_use_host_ipc") is True else "false"
    nim_shm_size = str(profile.get("nim_shm_size", "16g"))
    nim_startup_timeout_seconds = int(profile.get("nim_startup_timeout_seconds", 3600))
    nim_container_env_block = ""
    if nim_env:
        nim_container_env_block = "\n    container_env:\n" + render_string_map(nim_env, 6)
    inference_provider = quote(str(provider_config["inference_provider"]))
    inference_model = quote(str(provider_config["inference_model"]))
    inference_endpoint_url = quote(str(provider_config["inference_endpoint_url"]))
    inference_preferred_api = str(provider_config.get("inference_preferred_api", ""))
    inference_preferred_api_block = ""
    if inference_preferred_api:
        inference_preferred_api_block = f"\n    inference_preferred_api: {quote(inference_preferred_api)}"
    ollama_require_tools_block = ""
    if "ollama_require_tools" in provider_config:
        ollama_require_tools_block = (
            f"\n    ollama_require_tools: {str(provider_config['ollama_require_tools']).lower()}"
        )
    profile_settings = AIPERF_PROFILES[aiperf_profile_name]
    aiperf_targets = render_aiperf_targets(provider_config, agent_config)
    aiperf_tokenizers = render_aiperf_tokenizers(provider_config, agent_config)
    if include_aiperf_targets:
        aiperf_targets_config = f"    targets:\n{aiperf_targets}"
        aiperf_tokenizers_config = f"    tokenizers:\n{aiperf_tokenizers}"
    else:
        # Workflow invocation config supplies the provider-specific maps. Keeping
        # base maps here would merge stale provider entries into later ALL passes.
        aiperf_targets_config = "    targets: {}"
        aiperf_tokenizers_config = "    tokenizers: {}"
    aiperf_profile = render_aiperf_profile(aiperf_profile_name)
    aiperf_extra_args = render_string_list(
        [str(arg) for arg in profile_settings.get("extra_args", [])],
        6,
    )
    pull_container_image = "false" if profile_settings.get("pull_container_image") is False else "true"
    streaming = "false" if profile_settings.get("streaming") is False else "true"

    tasks = ""
    if profile["is_csp"]:
        tasks += render_csp_lifecycle_tasks(profile)

    tasks += f"""{section_comment("connect-nemoclaw-vm")}  connect-nemoclaw-vm:
    hostname: {host}
    user: {user}
    forwards:
      - name: "agent-dashboard"
        local: "127.0.0.1:{profile["openclaw_local_port"]}"
        remote: "127.0.0.1:18789"
      - name: "nemohermes-dashboard"
        local: "127.0.0.1:{profile["hermes_local_port"]}"
        remote: "127.0.0.1:9119"
      - name: "ollama-api"
        local: "127.0.0.1:{profile["ollama_local_port"]}"
        remote: "127.0.0.1:11434"
      - name: "openai-runtime-api"
        local: "127.0.0.1:{profile["openai_local_port"]}"
        remote: "127.0.0.1:8000"

{section_comment("deploy-nemoclaw")}  deploy-nemoclaw:
    hostname: {host}
    user: {user}
    nemoclaw_credentials_file: ".nemoclaw_env"
    nemoclaw_repo_ref: {repo_ref}
    install_dir: "/var/lib/dante/nemoclaw"
    boot_recovery: true
    state_dir: "~/.dante/nemoclaw"
    sandbox_name: "nemoclaw"
    sandbox_gpu: false
    policy_presets: "{DEFAULT_POLICY_PRESETS}"
    inference_provider: {inference_provider}
    inference_model: {inference_model}
    inference_endpoint_url: {inference_endpoint_url}{inference_preferred_api_block}{ollama_require_tools_block}
    openclaw_provider_timeout_seconds: {OPENCLAW_PROVIDER_TIMEOUT_SECONDS}
    openclaw_context_window: {provider_config.get("openclaw_context_window", 0)}
    openclaw_cli_admin_policy: "managed-local-cli"
    openclaw_restart_approval_timeout_seconds: 300
    install_timeout_seconds: 3600
    onboard_session_mode: "auto"
    public_dashboard_forward: false

{section_comment("deploy-nemohermes")}  deploy-nemohermes:
    hostname: {host}
    user: {user}
    nemoclaw_credentials_file: ".nemoclaw_env"
    nemoclaw_repo_ref: {repo_ref}
    install_dir: "/var/lib/dante/nemoclaw"
    boot_recovery: true
    state_dir: "~/.dante/nemoclaw"
    sandbox_name: "nemoclaw"
    deployment_name: "nemohermes"
    config_path: ""
    deploy_command: ""
    sandbox_gpu: false
    policy_presets: "{DEFAULT_POLICY_PRESETS}"
    inference_provider: {inference_provider}
    inference_model: {inference_model}
    inference_endpoint_url: {inference_endpoint_url}{inference_preferred_api_block}{ollama_require_tools_block}
    install_timeout_seconds: 3600
    onboard_session_mode: "auto"
    hermes_dashboard_enabled: true
    hermes_dashboard_port: 9119
    hermes_dashboard_tui: false
    public_dashboard_forward: false

{section_comment("validate-nemoclaw")}  validate-nemoclaw:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s
    hostname: {host}
    user: {user}
    sandbox_name: "nemoclaw"
    agent_name: "auto"
    state_dir: "~/.dante/nemoclaw"
    dashboard_port: {dashboard_port}
    hermes_api_port: 8642
    hermes_dashboard_port: 9119
    public_dashboard_forward: false
    validation_timeout_seconds: 300
    reboot_before_validation: false
    reboot_timeout_seconds: 1800
    keep_dashboard_forward: true
    nemoclaw_credentials_file: ".nemoclaw_env"

{section_comment("destroy-nemoclaw")}  destroy-nemoclaw:
    hostname: {host}
    user: {user}
    install_dir: "/var/lib/dante/nemoclaw"
    state_dir: "~/.dante/nemoclaw"
    sandbox_name: "nemoclaw"
    dashboard_port: {dashboard_port}
    remove_install_dir: false
    remove_related_docker_artifacts: true
    remove_docker_images: false
    purge_cache: false
    remove_docker_group_membership: false

{section_comment("destroy-nemohermes")}  destroy-nemohermes:
    hostname: {host}
    user: {user}
    state_dir: "~/.dante/nemoclaw"
    sandbox_name: "nemoclaw"
    deployment_name: "nemohermes"
    purge_cache: false
    destroy_command: ""

{section_comment("deploy-ollama")}  deploy-ollama:
    hostname: {host}
    user: {user}
    image: "ollama/ollama:latest"
    container_name: "ollama"
    volume_name: "ollama"
    listen_host: "127.0.0.1"
    port: 11434
    preload_models:
      - "{ollama_model}"
    use_gpus: true
    smoke_test_inference: false
    smoke_test_prompt: "Reply with OK."

{section_comment("destroy-ollama")}  destroy-ollama:
    hostname: {host}
    user: {user}
    container_name: "ollama"
    volume_name: "ollama"
    remove_volume: false

{section_comment("deploy-vllm")}  deploy-vllm:
    hostname: {host}
    user: {user}
    image: "{vllm_image}"
    container_name: "vllm"
    cache_volume_name: "vllm-huggingface"
    listen_host: "0.0.0.0"
    port: 8000
    vllm_args:
      model: "{vllm_model}"
      served_model_name: "{vllm_model}"
      tensor_parallel_size: 1
      trust_remote_code: true
      gpu_memory_utilization: {vllm_gpu_memory_utilization:.2f}
      max_model_len: {vllm_max_model_len}
      max_num_seqs: 8
      max_num_batched_tokens: 4096
      enable_chunked_prefill: true
      enable_prefix_caching: true
{vllm_model_args}
      enable_auto_tool_choice: true
      tool_call_parser: "qwen3_coder"
    use_gpus: true
    use_host_ipc: true
    startup_timeout_seconds: 1800
    smoke_test_inference: true
    smoke_test_prompt: "Reply with OK."

{section_comment("destroy-vllm")}  destroy-vllm:
    hostname: {host}
    user: {user}
    container_name: "vllm"
    cache_volume_name: "vllm-huggingface"
    remove_cache_volume: false

{section_comment("deploy-nim")}  deploy-nim:
    max_retries: 2
    min_successes: 1
    retry_duration: 30s
    hostname: {host}
    user: {user}
    image: "{nim_settings["image"]}"
    container_name: "nim"
    cache_volume_name: "{nim_cache_volume_name}"
    cache_path: "/opt/nim/.cache"
    model_name: "{nim_settings["model"]}"
    nim_served_model_name: "{nim_settings["model"]}"
    listen_host: "0.0.0.0"
    port: 8000
    nim_args: {{}}{nim_container_env_block}
    use_gpus: true
    use_host_ipc: {nim_use_host_ipc}
    shm_size: "{nim_shm_size}"
    startup_timeout_seconds: {nim_startup_timeout_seconds}
    pull_image: true
    smoke_test_inference: true
    smoke_test_prompt: "Reply with OK."

{section_comment("destroy-nim")}  destroy-nim:
    hostname: {host}
    user: {user}
    container_name: "nim"
    cache_volume_name: "{nim_cache_volume_name}"
    remove_cache_volume: false

{render_agent_eval_task(provider_config, agent_config, host=host, user=user)}
"""
    if agent == "nemoclaw":
        tasks += f"\n{render_nemo_deep_code_task(host=host, user=user)}"

    tasks += f"""
{section_comment("aiperf")}  aiperf:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s
    hostname: {host}
    user: {user}
    runner: "docker"
    container_image: "{profile["aiperf_image"]}"
    pull_container_image: {pull_container_image}
    container_use_gpus: true
    state_dir: "~/.dante/nemoclaw"
    artifact_dir: "~/.dante/nemoclaw/aiperf/artifacts"
    skip_unreachable_targets: false
{aiperf_targets_config}
{aiperf_profile}
    tokenizer: ""
{aiperf_tokenizers_config}
    ui: "none"
    extra_args:
{aiperf_extra_args}
    streaming: {streaming}
    fail_on_benchmark_error: false

{section_comment("archive-nemoclaw-run")}  archive-nemoclaw-run:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s
    run_when: always
"""
    return tasks


def render_workflow(name: str, steps: list[str]) -> str:
    return f"  {name}: {', '.join(steps)}"


def indent_block(text: str, spaces: int) -> str:
    prefix = " " * spaces
    return "\n".join(prefix + line if line else line for line in text.splitlines())


def strip_leading_indent(text: str, spaces: int) -> str:
    prefix = " " * spaces
    return "\n".join(line[len(prefix):] if line.startswith(prefix) else line for line in text.splitlines())


def render_deploy_nemoclaw_step_config(
    provider: str,
    profile: dict[str, object],
    *,
    agent_name: str = "",
    policy_presets: str = "",
    openclaw_otel_enabled: bool | None = None,
) -> str:
    provider_config = provider_config_for_profile(provider, profile)
    lines = [
        f"inference_provider: {quote(str(provider_config['inference_provider']))}",
        f"inference_model: {quote(str(provider_config['inference_model']))}",
        f"inference_endpoint_url: {quote(str(provider_config['inference_endpoint_url']))}",
        f"openclaw_provider_timeout_seconds: {OPENCLAW_PROVIDER_TIMEOUT_SECONDS}",
        f"openclaw_context_window: {provider_config.get('openclaw_context_window', 0)}",
    ]
    if "ollama_require_tools" in provider_config:
        lines.append(f"ollama_require_tools: {str(provider_config['ollama_require_tools']).lower()}")
    preferred_api = str(provider_config.get("inference_preferred_api", ""))
    if preferred_api:
        lines.append(f"inference_preferred_api: {quote(preferred_api)}")
    if agent_name:
        lines.append(f"agent_name: {quote(agent_name)}")
    if policy_presets:
        lines.append(f"policy_presets: {quote(policy_presets)}")
    if openclaw_otel_enabled is not None:
        lines.append(f"openclaw_otel_enabled: {str(openclaw_otel_enabled).lower()}")
    return indent_block("\n".join(lines), 8)


def render_aiperf_step_config(provider: str, agent: str, profile: dict[str, object]) -> str:
    provider_config = provider_config_for_profile(provider, profile)
    agent_config = AGENT_CONFIGS[agent]
    targets = strip_leading_indent(render_aiperf_targets(provider_config, agent_config), 6)
    tokenizers = strip_leading_indent(render_aiperf_tokenizers(provider_config, agent_config), 6)
    return f"""        targets:
{indent_block(targets, 10)}
        tokenizers:
{indent_block(tokenizers, 10)}"""


def render_agent_eval_step_config(provider: str, agent: str, profile: dict[str, object]) -> str:
    provider_config = provider_config_for_profile(provider, profile)
    agent_config = AGENT_CONFIGS[agent]
    target_agent = str(agent_config["target_agent"])
    target_model = str(agent_config["target_model"]) or str(provider_config["hermes_aiperf_model"])
    served_model = str(provider_config["inference_model"])
    provider_name = provider_label(provider_config)
    target_base_url = str(agent_config["target_base_url"])
    lines = [
        f"agent: {quote(target_agent)}",
        f"base_url: {quote(target_base_url)}",
        f"model: {quote(target_model)}",
    ]
    if target_agent == "openclaw":
        lines.extend([
            "headers:",
            '  Authorization: "Bearer ${OPENCLAW_GATEWAY_TOKEN}"',
            '  x-openclaw-agent-id: "main"',
        ])
    elif target_agent == "hermes":
        lines.extend([
            "headers:",
            '  Authorization: "Bearer ${HERMES_API_SERVER_KEY}"',
        ])
    request_body_overrides = provider_config.get("request_body_overrides")
    if isinstance(request_body_overrides, dict) and request_body_overrides:
        lines.append("request_body_overrides:")
        lines.append(render_request_body_overrides(request_body_overrides, 2))
    lines.extend([
        "scenarios:",
        '  - name: "provider-agent-summary"',
        '    description: "Verify the agent can follow a structured diagnostic task with supplied provider facts."',
        f'    prompt: "Using only these facts, return exactly five short lines: provider={provider_name}; agent={target_agent}; model={served_model}; endpoint={target_base_url}; purpose=DANTE agent efficacy evaluation."',
        "    required_facts:",
        '      - name: "provider"',
        f"        pattern: {quote(provider_name)}",
        '      - name: "agent"',
        f"        pattern: {quote(target_agent)}",
        '      - name: "model"',
        f"        pattern: {quote(served_model)}",
        '      - name: "endpoint"',
        f"        pattern: {quote(target_base_url)}",
        '      - name: "purpose"',
        '        pattern: "DANTE agent efficacy"',
        "    forbidden_claims:",
        '      - name: "unsupported_external_validation"',
        '        pattern: "I checked external logs"',
        '      - name: "unsupported_internet_claim"',
        '        pattern: "I searched the internet"',
    ])
    return indent_block("\n".join(lines), 8)


def render_all_provider_pass(
    profile: dict[str, object],
    provider: str,
    agent: str,
    *,
    is_last_provider: bool,
) -> str:
    deploy_runtime, destroy_runtime = provider_runtime_tasks(provider)
    agent_config = AGENT_CONFIGS[agent]
    deploy_task = str(agent_config["deploy_task"])
    destroy_task = str(agent_config["destroy_task"])
    label = provider.upper()
    steps = f"""    # {label} pass
    - name: {deploy_runtime}
    - name: {deploy_task}
      config:
{render_deploy_nemoclaw_step_config(provider, profile)}
    - name: validate-nemoclaw
    - name: agent-eval
      config:
{render_agent_eval_step_config(provider, agent, profile)}
    - name: aiperf
      config:
{render_aiperf_step_config(provider, agent, profile)}
    - name: archive-nemoclaw-run"""
    if profile["is_csp"]:
        steps += f"\n    - name: {destroy_task}"
        if not is_last_provider:
            steps += f"\n    - name: {destroy_runtime}"
        return steps
    return steps + f"""
    - name: {destroy_runtime}
    - name: {destroy_task}"""


def all_config_file_name(agent: str) -> str:
    return f"dante-all-{agent}.yaml"


def demo_all_config_file_name(agent: str) -> str:
    return f"dante-demo-all-{agent}.yaml"


def demo_config_file_name(provider: str, agent: str) -> str:
    return f"dante-demo-{provider}-{agent}.yaml"


def legacy_demo_config_file_name(agent: str) -> str:
    return f"dante-demo-{agent}.yaml"


def all_workflow_name(agent: str) -> str:
    return f"deploy-{AGENT_CONFIGS[agent]['workflow_prefix']}-all"


def all_destroy_workflow_name(agent: str) -> str:
    return f"destroy-{AGENT_CONFIGS[agent]['workflow_prefix']}-all"


def all_workflow_comment(agent: str) -> str:
    if agent == "nemoclaw":
        return "  # Continuous OpenClaw/NemoClaw validation across all runtime providers."
    return "  # Continuous NemoHermes validation across all runtime providers."


def all_destroy_workflow_comment(profile: dict[str, object], agent: str) -> str:
    if profile["is_csp"]:
        if agent == "nemoclaw":
            return "  # Archive available OpenClaw/NemoClaw state and deprovision the CSP VM."
        return "  # Archive available NemoHermes state and deprovision the CSP VM."
    if agent == "nemoclaw":
        return "  # Cleanup OpenClaw/NemoClaw state and all runtime providers while leaving the VM intact."
    return "  # Cleanup NemoHermes state and all runtime providers while leaving the VM intact."


def render_all_destroy_workflow(
    profile: dict[str, object], agent: str, *, workflow_name: str | None = None
) -> str:
    agent_config = AGENT_CONFIGS[agent]
    destroy_task = str(agent_config["destroy_task"])
    name = workflow_name or all_destroy_workflow_name(agent)
    steps = ["", all_destroy_workflow_comment(profile, agent), f"  {name}:"]
    if profile["is_csp"]:
        steps.append("    - name: provision-nemoclaw-vm")
        steps.append("    - name: archive-nemoclaw-run")
        steps.append("    - name: deprovision-nemoclaw-vm")
    else:
        steps.append("    - name: archive-nemoclaw-run")
        for _provider, (_deploy_runtime, destroy_runtime) in PROVIDER_RUNTIME_TASKS.items():
            steps.append(f"    - name: {destroy_runtime}")
        steps.append(f"    - name: {destroy_task}")
        steps.append(render_purge_workflow(name, ["archive-nemoclaw-run", *[pair[1] for pair in PROVIDER_RUNTIME_TASKS.values()], destroy_task], agent))
    return "\n".join(steps)


def render_all_workflows(
    profile: dict[str, object],
    agent: str,
    *,
    deploy_name: str | None = None,
    destroy_name: str | None = None,
) -> str:
    name = deploy_name or all_workflow_name(agent)
    steps = ["workflows:", all_workflow_comment(agent), f"  {name}:"]
    if profile["is_csp"]:
        steps.append("    - name: provision-nemoclaw-vm")
    steps.append("    - name: connect-nemoclaw-vm")
    providers = list(LOCAL_PROVIDER_CONFIGS)
    for index, provider in enumerate(providers):
        steps.append("")
        steps.append(render_all_provider_pass(
            profile,
            provider,
            agent,
            is_last_provider=index == len(providers) - 1,
        ))
    if profile["is_csp"]:
        steps.append("    - name: deprovision-nemoclaw-vm")
    steps.append(render_all_destroy_workflow(profile, agent, workflow_name=destroy_name))
    return "\n".join(steps) + "\n"


def render_deep_code_workflow(profile: dict[str, object], provider: str) -> str:
    workflow_name = provider_deep_code_workflow_name(provider)
    steps = ["", f"  # {provider.upper()} Nemo Deep Code workflow", f"  {workflow_name}:"]
    if profile["is_csp"]:
        steps.append("    - name: provision-nemoclaw-vm")
    if provider_has_runtime(provider):
        deploy_runtime, _destroy_runtime = provider_runtime_tasks(provider)
        steps.append(f"    - name: {deploy_runtime}")
    steps.extend([
        "    - name: connect-nemoclaw-vm",
        "    - name: deploy-nemoclaw",
        "      config:",
        render_deploy_nemoclaw_step_config(
            provider,
            profile,
            agent_name=DEEP_CODE_AGENT_NAME,
            policy_presets=DEEP_CODE_POLICY_PRESETS,
            openclaw_otel_enabled=False,
        ),
        "    - name: validate-nemo-deep-code",
        "    - name: archive-nemoclaw-run",
    ])
    return "\n".join(steps)


def render_deep_code_destroy_workflow(profile: dict[str, object], provider: str) -> str:
    steps = ["destroy-nemoclaw"]
    if provider_has_runtime(provider):
        _deploy_runtime, destroy_runtime = provider_runtime_tasks(provider)
        steps = [destroy_runtime, *steps]
    steps.insert(0, "archive-nemoclaw-run")
    workflow_name = provider_deep_code_destroy_workflow_name(provider)
    steps = workflow_steps_for_profile(
        profile,
        workflow_name,
        steps,
    )
    rendered = [
        "",
        f"  # {provider.upper()} Nemo Deep Code cleanup workflow",
        render_workflow(workflow_name, steps),
    ]
    if not profile["is_csp"]:
        rendered.append(render_purge_workflow(workflow_name, steps, "nemoclaw"))
    return "\n".join(rendered)


def workflow_steps_for_profile(profile: dict[str, object], name: str, steps: list[str]) -> list[str]:
    if not profile.get("is_csp"):
        return steps
    if name.startswith("deploy-"):
        return ["provision-nemoclaw-vm", *steps]
    if name.startswith("destroy-"):
        return ["provision-nemoclaw-vm", *steps, "deprovision-nemoclaw-vm"]
    return steps


def workflows_for_provider_agent(provider: str, agent: str) -> list[tuple[str, list[str]]]:
    agent_config = AGENT_CONFIGS[agent]
    deploy_name = provider_agent_workflow_name(provider, agent)
    destroy_name = provider_agent_destroy_workflow_name(provider, agent)
    deploy_steps = []
    destroy_steps = ["archive-nemoclaw-run"]
    if provider_has_runtime(provider):
        deploy_runtime, destroy_runtime = provider_runtime_tasks(provider)
        deploy_steps.append(deploy_runtime)
        destroy_steps.append(destroy_runtime)
    deploy_steps.append("connect-nemoclaw-vm")
    deploy_steps.extend([
        str(agent_config["deploy_task"]),
        "validate-nemoclaw",
        "agent-eval",
        "aiperf",
        "archive-nemoclaw-run",
    ])
    destroy_steps.append(str(agent_config["destroy_task"]))
    return [(deploy_name, deploy_steps), (destroy_name, destroy_steps)]


def provider_agent_kind(agent: str) -> str:
    if agent == "nemohermes":
        return "hermes"
    return "nemoclaw"


def provider_agent_workflow_name(provider: str, agent: str) -> str:
    if provider == "nvidia-hosted":
        return f"deploy-nvidia-hosted-{provider_agent_kind(agent)}"
    prefix = str(AGENT_CONFIGS[agent]["workflow_prefix"])
    return f"deploy-{prefix}-with-{provider}"


def provider_agent_destroy_workflow_name(provider: str, agent: str) -> str:
    if provider == "nvidia-hosted":
        return f"destroy-nvidia-hosted-{provider_agent_kind(agent)}"
    prefix = str(AGENT_CONFIGS[agent]["workflow_prefix"])
    return f"destroy-{prefix}-with-{provider}"


def provider_deep_code_workflow_name(provider: str) -> str:
    if provider == "nvidia-hosted":
        return "deploy-nvidia-hosted-deepcode"
    return f"deploy-nemo-deep-code-with-{provider}"


def provider_deep_code_destroy_workflow_name(provider: str) -> str:
    if provider == "nvidia-hosted":
        return "destroy-nvidia-hosted-deepcode"
    return f"destroy-nemo-deep-code-with-{provider}"


def render_purge_workflow(destroy_name: str, steps: list[str], agent: str) -> str:
    """An explicit purge of agent assets; provider model volumes stay opt-in."""
    name = "purge" if destroy_name == "destroy" else destroy_name.replace("destroy-", "purge-", 1)
    lines = ["", f"  {name}:"]
    for step in steps:
        lines.append(f"    - name: {step}")
        if step == AGENT_CONFIGS[agent]["destroy_task"]:
            lines.extend(["      config:", "        purge_cache: true"])
    return "\n".join(lines)


def render_workflows(profile: dict[str, object], provider: str, agent: str) -> str:
    rendered = ["workflows:"]
    rendered.append(f"  # {provider.upper()} {agent} workflows")
    workflows = workflows_for_provider_agent(provider, agent)
    rendered.extend(render_workflow(name, workflow_steps_for_profile(profile, name, steps)) for name, steps in workflows)
    if not profile["is_csp"]:
        destroy_name, destroy_steps = workflows[1]
        rendered.append(render_purge_workflow(destroy_name, destroy_steps, agent))
    if agent == "nemoclaw":
        rendered.append(render_deep_code_workflow(profile, provider))
        rendered.append(render_deep_code_destroy_workflow(profile, provider))
    return "\n".join(rendered) + "\n"


def render_dante_yaml(profile: dict[str, object], provider: str, agent: str, aiperf_profile_name: str) -> str:
    return (
        YAML_SPDX_HEADER
        + render_header(profile)
        + render_tasks(profile, provider, agent, aiperf_profile_name)
        + "\n"
        + render_workflows(profile, provider, agent)
    )


def render_all_yaml(
    profile: dict[str, object],
    agent: str,
    aiperf_profile_name: str,
    *,
    deploy_name: str | None = None,
    destroy_name: str | None = None,
) -> str:
    return (
        YAML_SPDX_HEADER
        + render_header(profile)
        + render_tasks(
            profile,
            "ollama",
            agent,
            aiperf_profile_name,
            include_aiperf_targets=False,
        )
        + "\n"
        + render_all_workflows(profile, agent, deploy_name=deploy_name, destroy_name=destroy_name)
    )


def config_file_name(provider: str, agent: str) -> str:
    return f"dante-{provider}-{agent}.yaml"


def render_env(profile_name: str) -> str:
    lines = [
        "# DANTE task environment. Fill secrets locally; do not commit real values.",
        "SSH_USER=",
        "SSH_PASSWORD=",
        "NEMOCLAW_SUDO_PASSWORD=",
        "NVIDIA_API_KEY=",
        "NGC_API_KEY=",
        "HF_TOKEN=",
        "HUGGING_FACE_HUB_TOKEN=",
    ]
    return "\n".join(lines) + "\n"


def render_nemoclaw_env(profile_name: str) -> str:
    if profile_name == "csp":
        return "\n".join(
            [
                "NVIDIA_API_KEY=dante-snapshot-nvidia-api-key",
                "NGC_API_KEY=dante-snapshot-ngc-api-key",
            ]
        ) + "\n"
    return "\n".join(
        [
            "# Credentials imported into NemoClaw/OpenClaw. Fill only keys needed by the run.",
            "NVIDIA_API_KEY=",
            "GITHUB_TOKEN=",
        ]
    ) + "\n"


def render_csp_credentials_script() -> str:
    return """#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail
umask 077

# Sourced by dry-run snapshot generation and user-invoked deploy/destroy workflows.
WORKSPACE=${1:-$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)}

mkdir -p "${WORKSPACE}"
chmod 700 "${WORKSPACE}"

export AWS_REGION=us-west-2

if [ "${DANTE_GLOBAL_EXECUTIONMODE:-}" = "dry-run" ]; then
  cat > "${WORKSPACE}/.aws_credentials" <<'EOF'
AWS_ACCESS_KEY_ID=dante-snapshot-access-key
AWS_SECRET_ACCESS_KEY=dante-snapshot-secret-key
AWS_SESSION_TOKEN=dante-snapshot-session-token
EOF
  chmod 600 "${WORKSPACE}/.aws_credentials"

  cat > "${WORKSPACE}/.nemoclaw_env" <<'EOF'
NVIDIA_API_KEY=dante-snapshot-nvidia-api-key
NGC_API_KEY=dante-snapshot-ngc-api-key
EOF
  chmod 600 "${WORKSPACE}/.nemoclaw_env"

  cat > "${WORKSPACE}/terraform.tfstate" <<'EOF'
{
  "version": 4,
  "resources": [
    {
      "mode": "managed",
      "type": "aws_instance",
      "name": "nemoclaw",
      "instances": [
        {
          "attributes": {
            "id": "i-dante-dry-run-nemoclaw",
            "public_ip": "",
            "public_dns": "",
            "private_ip": "10.0.0.10",
            "availability_zone": "us-west-2a"
          }
        }
      ]
    }
  ]
}
EOF
  chmod 600 "${WORKSPACE}/terraform.tfstate"
else
  # Remove credentials emitted only for snapshot generation. Preserve a real
  # OpenTofu state when this script is sourced again for a destroy workflow.
  rm -f "${WORKSPACE}/.aws_credentials"
  if grep -q '"id": "i-dante-dry-run-nemoclaw"' "${WORKSPACE}/terraform.tfstate" 2>/dev/null; then
    rm -f "${WORKSPACE}/terraform.tfstate"
  fi

  # AWS credentials stay in the selected profile or environment chain.
  for aws_var in AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_SESSION_TOKEN; do
    if [ -n "${!aws_var:-}" ]; then
      export "${aws_var}"
    fi
  done

  : "${NGC_API_KEY:?NGC_API_KEY must be set}"
  cat > "${WORKSPACE}/.nemoclaw_env" <<EOF
NVIDIA_API_KEY=${NVIDIA_API_KEY:-}
NGC_API_KEY=${NGC_API_KEY}
EOF
  chmod 600 "${WORKSPACE}/.nemoclaw_env"
fi
"""


def render_docker_workflow_command(
    *,
    workspace_name: str,
    container_name: str,
    workflow: str,
    config_file: str,
    include_aws_config: bool,
    resume: bool = False,
) -> str:
    resume_arg = " --resume" if resume else ""
    return f"""```bash
run_dante {config_file} {workflow}{resume_arg}
```"""


def render_dante_runner_helper(*, workspace_name: str, container_name: str, include_aws_config: bool, visualizer_port: int) -> str:
    aws_config_mount = ""
    iac_mount = ""
    repo_export = ""
    repo_check = ""
    if include_aws_config:
        aws_config_mount = '    --mount type=bind,source="$HOME/.aws",target=/root/.aws,readonly \\\n'
        repo_export = '\nexport DANTE_REPO="${DANTE_REPO:-$HOME/go/src/github.com/nvidia/dante}"\n'
        repo_check = """  if [ ! -d "$DANTE_REPO/iac" ]; then
    printf 'DANTE repo IAC directory does not exist: %s\\n' "$DANTE_REPO/iac" >&2
    return 1
  fi
"""
        iac_mount = '    --mount type=bind,source="${DANTE_REPO:-$HOME/go/src/github.com/nvidia/dante}/iac",target=/iac,readonly \\\n'
    return f"""## Manual Run Helper

Source this helper in the shell where you run manual workflows. Keep one active
DANTE container per workspace name. The workspace keeps Dante running after
execution so its Visualizer and reports remain available on the published port.

```bash
export WORKSPACE="$HOME/{workspace_name}"
{repo_export}

run_dante_exec () {{
  local config="$1"
  shift
  if [ ! -d "$WORKSPACE" ]; then
    printf 'Workspace does not exist: %s\\n' "$WORKSPACE" >&2
    return 1
  fi
  if [ ! -f "$WORKSPACE/$config" ]; then
    printf 'DANTE config does not exist: %s\\n' "$WORKSPACE/$config" >&2
    return 1
  fi
{repo_check}  mkdir -p "$WORKSPACE/reports"
  docker run --rm -it \\
    --name {container_name} \\
    --publish 127.0.0.1:{visualizer_port}:{visualizer_port} \\
{aws_config_mount}{iac_mount}    --mount type=bind,source="$WORKSPACE",target=/workspace \\
    --env-file "$WORKSPACE/.env" \\
    --env-file "$WORKSPACE/.nemoclaw_env" \\
    dante-local-run \\
    execute --workspace /workspace --config "$config" "$@"
}}

run_dante () {{
  local config="$1"
  local workflow="$2"
  shift 2
  run_dante_exec "$config" --workflow "$workflow" "$@"
}}
```

Use `run_dante <config> <workflow>` for named workflows. Use
`run_dante_exec <config> <task> ...` only for custom one-off task sequences.

"""


def render_demo_workflow_commands(
    *,
    workspace_name: str,
    container_name: str,
    agent: str,
    include_aws_config: bool,
) -> str:
    commands = []
    for provider in LOCAL_PROVIDER_CONFIGS:
        deploy_command = render_docker_workflow_command(
            workspace_name=workspace_name,
            container_name=container_name,
            workflow=provider_agent_workflow_name(provider, agent),
            config_file=demo_config_file_name(provider, agent),
            include_aws_config=include_aws_config,
        )
        destroy_command = render_docker_workflow_command(
            workspace_name=workspace_name,
            container_name=container_name,
            workflow=provider_agent_destroy_workflow_name(provider, agent),
            config_file=demo_config_file_name(provider, agent),
            include_aws_config=include_aws_config,
        )
        commands.append(f"{PROVIDER_DISPLAY_NAMES[provider]}:\n\n{deploy_command}\n\n{destroy_command}")
    return "\n\n".join(commands)


def render_demo_deep_code_workflow_commands(
    *,
    workspace_name: str,
    container_name: str,
    include_aws_config: bool,
) -> str:
    commands = []
    for provider in LOCAL_PROVIDER_CONFIGS:
        deploy_command = render_docker_workflow_command(
            workspace_name=workspace_name,
            container_name=container_name,
            workflow=provider_deep_code_workflow_name(provider),
            config_file=demo_config_file_name(provider, "nemoclaw"),
            include_aws_config=include_aws_config,
        )
        destroy_command = render_docker_workflow_command(
            workspace_name=workspace_name,
            container_name=container_name,
            workflow=provider_deep_code_destroy_workflow_name(provider),
            config_file=demo_config_file_name(provider, "nemoclaw"),
            include_aws_config=include_aws_config,
        )
        commands.append(f"{PROVIDER_DISPLAY_NAMES[provider]}:\n\n{deploy_command}\n\n{destroy_command}")
    return "\n\n".join(commands)


def render_demo_workflows_section(*, workspace_name: str, container_name: str, include_aws_config: bool) -> str:
    return f"""## Demo Workflows

Use these for short demo runs. OpenClaw/NemoClaw and NemoHermes demos keep the
normal deploy, validate, `agent-eval`, AIPerf, and archive flow, but use the
demo configs with a smoke-sized AIPerf profile instead of the full comparison
profile. DeepCode demos use the same provider-specific demo NemoClaw configs,
but run `validate-nemo-deep-code` instead of `agent-eval` and AIPerf.

Every archive step automatically generates `analysis/perf-summary.html` and
`analysis/perf-summary.json` for the Visualizer, retaining separate provider
passes. No AI agent or extra reporting command is required. The report records
archive-time state; consult `engine/report.json` for final cleanup outcomes.

Provider-specific demo configs are generated for Ollama, vLLM, and NIM. The
older `dante-demo-nemoclaw.yaml` and `dante-demo-nemohermes.yaml` filenames
remain Ollama aliases for compatibility.

OpenClaw/NemoClaw demos:

{render_demo_workflow_commands(workspace_name=workspace_name, container_name=container_name, agent="nemoclaw", include_aws_config=include_aws_config)}

NemoHermes demos:

{render_demo_workflow_commands(workspace_name=workspace_name, container_name=container_name, agent="nemohermes", include_aws_config=include_aws_config)}

DeepCode demos:

{render_demo_deep_code_workflow_commands(workspace_name=workspace_name, container_name=container_name, include_aws_config=include_aws_config)}

"""


def render_hosted_workflows_section(*, workspace_name: str, container_name: str, include_aws_config: bool) -> str:
    return f"""## Hosted Provider Workflows

Hosted configs do not deploy Ollama, vLLM, or NIM. They connect to the target
host, onboard the selected NemoClaw agent against the hosted provider, run
validation, `agent-eval`, AIPerf, and archive the run.

For NVIDIA-hosted inference, set `NVIDIA_API_KEY` in `.env` or `.nemoclaw_env`:

NemoClaw/OpenClaw:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nvidia-hosted-nemoclaw", config_file="dante-nvidia-hosted-nemoclaw.yaml", include_aws_config=include_aws_config)}

Hermes:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nvidia-hosted-hermes", config_file="dante-nvidia-hosted-nemohermes.yaml", include_aws_config=include_aws_config)}

DeepCode:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nvidia-hosted-deepcode", config_file="dante-nvidia-hosted-nemoclaw.yaml", include_aws_config=include_aws_config)}

"""


def render_cloud_credentials_section(profile: dict[str, object]) -> str:
    if profile["is_csp"]:
        intro = """This CSP workspace provisions AWS resources today. DANTE keeps cloud
credential material outside provider YAML: the YAML selects the provider
identity and region, and the container mounts the provider's local config store."""
        aws_note = """The generated CSP YAML uses the standard `default` AWS profile.
Mount the whole `$HOME/.aws` directory so SSO and CLI caches are visible inside
the Dante container. Change `aws.profile` in the workspace YAML if you use a
different local profile name."""
    else:
        intro = """This Spark workspace uses an existing host and does not provision cloud
resources by default. If you adapt it into a cloud-provisioned workspace, use
the same provider-neutral credential model: keep secrets in mounted provider
config stores and put only non-secret selectors in `dante.yaml`."""
        aws_note = """For AWS-based variants, mount `$HOME/.aws` into the container and select
the profile with `aws.profile`. Mounting the whole directory preserves AWS SSO
and CLI cache files. Generated workspaces use the standard `default` profile;
local workspaces can use any profile name that exists in the mounted config
file."""
    return f"""
## Cloud Credentials

{intro}

```yaml
aws:
  region: "us-west-2"
  profile: "default"
  sdk_load_config: true
  shared_config_file: "/root/.aws/config"
```

{aws_note}

Before running a provisioning workflow, verify the mounted profile from inside
the Dante container:

```bash
docker run --rm -it \\
  --network=host \\
  --mount type=bind,source="$HOME/.aws",target=/root/.aws,readonly \\
  dante-local-run \\
  aws sts get-caller-identity --profile default --region us-west-2
```

If this returns `InvalidClientTokenId`, refresh or replace the host-side AWS
credentials for the profile selected by `aws.profile`, then rerun the preflight.

GCP and Azure should follow the same shape when NemoClaw cloud provisioning
support is added for those providers: mount the provider config directory into
the Dante container, then configure non-secret selectors in `dante.yaml`.

| Provider | Container mount | YAML selectors | Provider env or args |
| --- | --- | --- | --- |
| AWS | `$HOME/.aws` to `/root/.aws` | `aws.profile`, `aws.region`, `aws.shared_config_file` | `AWS_PROFILE`, `AWS_REGION`, `AWS_CONFIG_FILE`, `--profile`, `--region` |
| GCP | `$HOME/.config/gcloud` to `/root/.config/gcloud` | `gcp.project`, `gcp.account`, `gcp.config_dir` or `gcp.application_credentials_file` | `CLOUDSDK_CONFIG`, `GOOGLE_APPLICATION_CREDENTIALS`, `GOOGLE_CLOUD_PROJECT`, `--project` |
| Azure | `$HOME/.azure` to `/root/.azure` | `azure.subscription_id`, `azure.tenant_id`, `azure.config_dir` | `AZURE_CONFIG_DIR`, `ARM_SUBSCRIPTION_ID`, `ARM_TENANT_ID`, `--subscription` |
"""


def render_readme(profile_name: str, profile: dict[str, object], aiperf_profile_name: str) -> str:
    container_name = "dante-local-run-csp" if profile["is_csp"] else f"dante-local-run-{profile_name}"
    aiperf_profile_label = str(AIPERF_PROFILES[aiperf_profile_name]["label"])
    nim_settings = nim_profile_settings(profile)
    ollama_model = str(provider_config_for_profile("ollama", profile)["inference_model"])
    vllm_model = str(provider_config_for_profile("vllm", profile)["inference_model"])
    nim_env = nim_container_env(profile)
    nim_env_note = ""
    if nim_env:
        nim_env_values = ", ".join(f"`{key}={nim_env[key]}`" for key in sorted(nim_env))
        nim_env_note = f"- NIM profile overrides: generated `deploy-nim.container_env` sets {nim_env_values}.\n"
    if profile["is_csp"]:
        workspace_name = "nemoclaw_workspace_csp"
        target = "AWS EC2/CSP provisioned VM"
        secrets_note = """Edit secrets only in `.env` and `.nemoclaw_env` when present. CSP workflows read
AWS profile/config and SSO cache data from the host-mounted `$HOME/.aws` directory."""
        run_notes = f"""## Common Workflows

Run the default NemoClaw Ollama path. The CSP workflow provisions or reuses the
EC2 VM first so the AWS SSM SSH tunnel is available to later tasks, then runs
validation, `agent-eval`, AIPerf, and archiving:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemoclaw-with-ollama", config_file="dante-ollama-nemoclaw.yaml", include_aws_config=True)}

Use `--config dante-vllm-nemoclaw.yaml --workflow deploy-nemoclaw-with-vllm` or
`--config dante-nim-nemoclaw.yaml --workflow deploy-nemoclaw-with-nim` for the other
runtime paths. Use the matching `destroy-nemoclaw-with-*` workflow with the
same provider config after confirming cleanup is intended.

Run the Deep Code Agent through `dcode`. Use the provider-specific NemoClaw
config for Ollama, vLLM, or NIM.

Ollama:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemo-deep-code-with-ollama", config_file="dante-ollama-nemoclaw.yaml", include_aws_config=True)}

vLLM:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemo-deep-code-with-vllm", config_file="dante-vllm-nemoclaw.yaml", include_aws_config=True)}

NIM:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemo-deep-code-with-nim", config_file="dante-nim-nemoclaw.yaml", include_aws_config=True)}

Each Deep Code workflow sets `deploy-nemoclaw.agent_name` to
`langchain-deepagents-code`, runs `validate-nemo-deep-code`, and archives the
`nemo-deep-code/` artifacts. Cleanup uses the matching
`destroy-nemo-deep-code-with-*` workflow in the same provider config.

Resume the latest failed or interrupted NemoClaw run after fixing the issue by
rerunning the same provider config and workflow with `--resume`. Dante selects
the latest compatible incomplete `reports/<run-id>/` folder and restores its
successful workflow boundary checkpoint:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemoclaw-with-ollama", config_file="dante-ollama-nemoclaw.yaml", include_aws_config=True, resume=True)}

SSH forwards opened by `connect-nemoclaw-vm` belong to the Dante process. A
replacement runner loses those listeners even though the checkpoint restores
their task results. Plain `--resume` retries the recorded task; it does not
recreate completed forwards. Retrying a later checkpoint therefore requires
externally re-established tunnels in the new runner's network namespace.

To recreate the forwards with Dante, rewind to the connect task:

```bash
run_dante dante-ollama-nemoclaw.yaml deploy-nemoclaw-with-ollama \\
  --resume-report <run-id> --resume-from connect-nemoclaw-vm
```

This reruns `connect-nemoclaw-vm` and **every subsequent task**, including
successful deployment and validation tasks. For `deploy-nemoclaw-all`, it
restarts all provider passes from the first provider; it does not jump back to
the later failed task after reconnecting. Review that replay before running it.

Use `--resume-report <run-id>` for exact report selection. Add `--resume-from
<task>` to rewind to an earlier task, or `<task>#2` when a task name occurs more
than once. The selected task reruns from its beginning and must be idempotent.

Run all OpenClaw providers in one continuous workflow on the same VM. In the
CSP workspace, `deploy-nemoclaw-all` starts with `provision-nemoclaw-vm`, then
connects to the provisioned EC2 VM before running Ollama, vLLM, and NIM passes
sequentially. Each pass validates the agent, runs `agent-eval`, runs AIPerf,
archives the bundle, destroys Ollama before vLLM and vLLM before NIM to avoid
runtime conflicts, and ends by deprovisioning the EC2 VM:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemoclaw-all", config_file="dante-all-nemoclaw.yaml", include_aws_config=True)}

To retry the recorded task in the latest interrupted all-provider
OpenClaw/NemoClaw run, use `--resume` only after restoring the required local
tunnels in the replacement runner's network namespace:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemoclaw-all", config_file="dante-all-nemoclaw.yaml", include_aws_config=True, resume=True)}

To have Dante recreate the forwards instead, use:

```bash
run_dante dante-all-nemoclaw.yaml deploy-nemoclaw-all \\
  --resume-report <run-id> --resume-from connect-nemoclaw-vm
```

This rewinds to the initial connect task and reruns **all subsequent provider
passes**, including providers that previously succeeded.

If an all-provider OpenClaw run is interrupted and the CSP VM should be
archived and deprovisioned, run:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="destroy-nemoclaw-all", config_file="dante-all-nemoclaw.yaml", include_aws_config=True)}

Run the Hermes path through the same workspace container name by switching the workflow.
This also provisions or reuses the EC2 VM before deploying Ollama and Hermes,
then runs validation, `agent-eval`, AIPerf, and archiving:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemohermes-with-ollama", config_file="dante-ollama-nemohermes.yaml", include_aws_config=True)}

Use `--config dante-vllm-nemohermes.yaml --workflow deploy-nemohermes-with-vllm` or
`--config dante-nim-nemohermes.yaml --workflow deploy-nemohermes-with-nim` for the other
runtime providers, and `destroy-nemohermes-with-*` with the same provider
config for cleanup.

Run all Hermes providers in one continuous workflow on the same VM. In the CSP
workspace, `deploy-nemohermes-all` starts with `provision-nemoclaw-vm`, then
connects to the provisioned EC2 VM before running Ollama, vLLM, and NIM passes
sequentially. Each pass validates Hermes, runs `agent-eval`, runs AIPerf,
archives the bundle, destroys Ollama before vLLM and vLLM before NIM to avoid
runtime conflicts, and ends by deprovisioning the EC2 VM:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemohermes-all", config_file="dante-all-nemohermes.yaml", include_aws_config=True)}

If an all-provider Hermes run is interrupted and the CSP VM should be archived
and deprovisioned, run:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="destroy-nemohermes-all", config_file="dante-all-nemohermes.yaml", include_aws_config=True)}

`deploy-nemohermes` has its own installer and model config, and runs the
NemoClaw installer with `NEMOCLAW_AGENT=hermes`.
Hermes runs do not publish an OpenClaw dashboard link; the shared control/API
root can return HTTP 404 and is not a browser UI.

For a one-off custom Hermes deploy run, pass the task sequence directly so the
provision-managed SSM tunnel stays alive in the same Dante process. Keep
`tasks.deploy-nemohermes` populated with the provider/model fields for that
Hermes path:

```bash
run_dante_exec dante-ollama-nemohermes.yaml provision-nemoclaw-vm deploy-ollama connect-nemoclaw-vm deploy-nemohermes validate-nemoclaw agent-eval aiperf archive-nemoclaw-run
```

Swap `deploy-ollama` for `deploy-vllm` or `deploy-nim` in the task sequence
and use the matching `dante-vllm-nemohermes.yaml` or
`dante-nim-nemohermes.yaml` config when testing those providers.

For manual SSM SSH diagnostics from inside the Dante container:

```bash
ssh -i /workspace/.dante/ssh/nemoclaw-spark_id_ed25519 \\
  -p <ssm-local-port> \\
  -o IdentitiesOnly=yes \\
  -o StrictHostKeyChecking=accept-new \\
  ubuntu@127.0.0.1
```
"""
    else:
        workspace_name = f"nemoclaw_workspace_{profile['target']}"
        target = str(profile["target"])
        secrets_note = "Edit secrets only in `.env` and `.nemoclaw_env` when present."
        run_notes = f"""## Common Workflows

Run the default NemoClaw Ollama path. The workflow deploys the runtime and
agent, then runs validation, `agent-eval`, AIPerf, and archiving:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemoclaw-with-ollama", config_file="dante-ollama-nemoclaw.yaml", include_aws_config=False)}

Use `--config dante-vllm-nemoclaw.yaml --workflow deploy-nemoclaw-with-vllm` or
`--config dante-nim-nemoclaw.yaml --workflow deploy-nemoclaw-with-nim` for the other
runtime paths. Use the matching `destroy-nemoclaw-with-*` workflow with the
same provider config after confirming cleanup is intended.

Run the Deep Code Agent through `dcode`. Use the provider-specific NemoClaw
config for Ollama, vLLM, or NIM.

Ollama:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemo-deep-code-with-ollama", config_file="dante-ollama-nemoclaw.yaml", include_aws_config=False)}

vLLM:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemo-deep-code-with-vllm", config_file="dante-vllm-nemoclaw.yaml", include_aws_config=False)}

NIM:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemo-deep-code-with-nim", config_file="dante-nim-nemoclaw.yaml", include_aws_config=False)}

Each Deep Code workflow sets `deploy-nemoclaw.agent_name` to
`langchain-deepagents-code`, runs `validate-nemo-deep-code`, and archives the
`nemo-deep-code/` artifacts. Cleanup uses the matching
`destroy-nemo-deep-code-with-*` workflow in the same provider config.

Resume the latest failed or interrupted NemoClaw run after fixing the issue by
rerunning the same provider config and workflow with `--resume`. Dante selects
the latest compatible incomplete `reports/<run-id>/` folder and restores its
successful workflow boundary checkpoint:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemoclaw-with-ollama", config_file="dante-ollama-nemoclaw.yaml", include_aws_config=False, resume=True)}

SSH forwards opened by `connect-nemoclaw-vm` belong to the Dante process. A
replacement runner loses those listeners even though the checkpoint restores
their task results. Plain `--resume` retries the recorded task; it does not
recreate completed forwards. Retrying a later checkpoint therefore requires
externally re-established tunnels in the new runner's network namespace.

To recreate the forwards with Dante, rewind to the connect task:

```bash
run_dante dante-ollama-nemoclaw.yaml deploy-nemoclaw-with-ollama \\
  --resume-report <run-id> --resume-from connect-nemoclaw-vm
```

This reruns `connect-nemoclaw-vm` and **every subsequent task**, including
successful deployment and validation tasks. For `deploy-nemoclaw-all`, it
restarts all provider passes from the first provider; it does not jump back to
the later failed task after reconnecting. Review that replay before running it.

Use `--resume-report <run-id>` for exact report selection. Add `--resume-from
<task>` to rewind to an earlier task, or `<task>#2` when a task name occurs more
than once. The selected task reruns from its beginning and must be idempotent.

Run all OpenClaw providers in one continuous workflow on the existing Spark VM.
This workflow starts with `connect-nemoclaw-vm`; it does not provision or
deprovision a VM. It runs Ollama, vLLM, and NIM passes sequentially, archives
each pass after validation, `agent-eval`, and AIPerf, destroys runtime/NemoClaw
state between passes, and leaves the Spark VM intact:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemoclaw-all", config_file="dante-all-nemoclaw.yaml", include_aws_config=False)}

To retry the recorded task in the latest interrupted all-provider
OpenClaw/NemoClaw run, use `--resume` only after restoring the required local
tunnels in the replacement runner's network namespace:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemoclaw-all", config_file="dante-all-nemoclaw.yaml", include_aws_config=False, resume=True)}

To have Dante recreate the forwards instead, use:

```bash
run_dante dante-all-nemoclaw.yaml deploy-nemoclaw-all \\
  --resume-report <run-id> --resume-from connect-nemoclaw-vm
```

This rewinds to the initial connect task and reruns **all subsequent provider
passes**, including providers that previously succeeded.

If an all-provider OpenClaw run is interrupted and cleanup is needed, run:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="destroy-nemoclaw-all", config_file="dante-all-nemoclaw.yaml", include_aws_config=False)}

Run the Hermes path through the same workspace container name by switching the
workflow. It also runs validation, `agent-eval`, AIPerf, and archiving:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemohermes-with-ollama", config_file="dante-ollama-nemohermes.yaml", include_aws_config=False)}

Use `--config dante-vllm-nemohermes.yaml --workflow deploy-nemohermes-with-vllm` or
`--config dante-nim-nemohermes.yaml --workflow deploy-nemohermes-with-nim` for the other
runtime providers, and `destroy-nemohermes-with-*` with the same provider
config for cleanup.

Run all Hermes providers in one continuous workflow on the existing Spark VM.
This workflow starts with `connect-nemoclaw-vm`; it does not provision or
deprovision a VM. It runs Ollama, vLLM, and NIM passes sequentially, archives
each pass after validation, `agent-eval`, and AIPerf, destroys
runtime/NemoHermes state between passes, and leaves the Spark VM intact:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="deploy-nemohermes-all", config_file="dante-all-nemohermes.yaml", include_aws_config=False)}

If an all-provider Hermes run is interrupted and cleanup is needed, run:

{render_docker_workflow_command(workspace_name=workspace_name, container_name=container_name, workflow="destroy-nemohermes-all", config_file="dante-all-nemohermes.yaml", include_aws_config=False)}

`deploy-nemohermes` has its own installer and model config, and runs the
NemoClaw installer with `NEMOCLAW_AGENT=hermes`.
Hermes runs do not publish an OpenClaw dashboard link; the shared control/API
root can return HTTP 404 and is not a browser UI.
"""

    readme = f"""# NemoClaw DANTE Workspace: {profile_name}

Target: {target}

AIPerf image: `{profile["aiperf_image"]}` (default release 0.13.0).

Container name: `{container_name}`. Use this same name for NemoClaw/OpenClaw,
NemoHermes, custom task sequences, and destroy workflows in this workspace.

This workspace is generated by
`src/dante/tasks/nemoclaw/skills/exercise-nemoclaw-workflows/scripts/generate_workspace.py`.
{secrets_note}

Destroy archives evidence first and removes deployment state, credentials and pairing.
On Spark, it keeps provider model volumes, agent images, a cleaned Git checkout and
installer downloads under `/var/cache/dante/nemoclaw`. Use the matching `purge-` workflow
instead of `destroy-` to also delete agent images, checkout and installer downloads.
Purge does not remove provider model volumes or prune shared BuildKit caches. CSP destroy
deprovisions the VM, including its caches. Redeploy still checks for updates and runs
upstream security checks; caching does not imply offline operation.

NemoClaw source: `NVIDIA/NemoClaw`, ref `{profile["nemoclaw_repo_ref"]}`. Each
deploy checks out that ref again and installs from the selected source checkout.
The resolved commit is printed in the deploy log and saved as
`NEMOCLAW_SOURCE_REVISION` in the remote state directory
(`~/.dante/nemoclaw/deploy.env` by default).

## Reproduce This Workspace

From the DANTE repository root:

```bash
python3 src/dante/tasks/nemoclaw/skills/exercise-nemoclaw-workflows/scripts/generate_workspace.py \\
  --profile {profile_name} \\
  --aiperf-profile {aiperf_profile_name} \\
  --output "$HOME/{workspace_name}" \\
  --force
```

The `spark1`, `spark2`, and `csp` profiles reproduce the standard workspace
layout and non-secret configuration deterministically. Fresh output contains
credential placeholders only. On an existing workspace, `--force` preserves
`.env`, `.nemoclaw_env`, `.aws`, `.dante`, reports, Terraform state, and
exported skills instead of copying credential values into generated YAML or
README files.

## Export NemoClaw Skill For Local Agents

Use this when a local agent needs the NemoClaw workspace-generation skill
outside the Dante container. The first container run only copies the skill
collection into the mounted workspace; a second container run can execute the
generated workflow after the local agent finishes creating or updating files.

```bash
mkdir -p "$HOME/{workspace_name}"
docker run --rm \\
  -v "$HOME/{workspace_name}:/out/workspace" \\
  dante-local-run \\
  skills export nemoclaw --workspace /out/workspace
```

This creates
`$HOME/{workspace_name}/skills/nemoclaw/exercise-nemoclaw-workflows/`. After
export, a local agent can read that `SKILL.md` and run the exported generator:

```bash
python3 "$HOME/{workspace_name}/skills/nemoclaw/exercise-nemoclaw-workflows/scripts/generate_workspace.py" \\
  --profile {profile_name} \\
  --aiperf-profile {aiperf_profile_name} \\
  --output "$HOME/{workspace_name}" \\
  --force
```

The generator preserves `$HOME/{workspace_name}/skills`, `.env`,
`.nemoclaw_env`, `.dante`, `.aws`, `reports`, `terraform.tfstate`, and
`dante-actions.jsonl` when `--force` is used.
"""
    if profile["is_csp"]:
        readme += """
The generated CSP profile uses standard execution mode. Terraform reads `/iac`,
and the Docker helper mounts the current repository's `iac/` directory there.
`tofu.output_dir` remains `iac` inside the workspace. To create local
placeholder credential files before filling real values, run:

```bash
bash "$HOME/nemoclaw_workspace_csp/credentials.sh" "$HOME/nemoclaw_workspace_csp"
```
"""
    readme += f"""

{render_cloud_credentials_section(profile)}

## Runtime Defaults

- Generated OpenClaw deployments set `openclaw_cli_admin_policy: "managed-local-cli"`. Running this configuration authorizes the required `operator.admin` grant for the verified primary CLI identity inside the managed sandbox, including a fresh identity after destroy. DANTE matches the device ID and public key, approves only the exact native request, and records the decision without credentials. Browser, unrelated-device, and unexpected-scope requests are excluded. Set the policy to `manual` for operator-reviewed grants.
- Provider configs are split by runtime and agent. Use
  `dante-ollama-nemoclaw.yaml`, `dante-vllm-nemoclaw.yaml`, and
  `dante-nim-nemoclaw.yaml` for OpenClaw/NemoClaw runs; use
  `dante-ollama-nemohermes.yaml`, `dante-vllm-nemohermes.yaml`, and
  `dante-nim-nemohermes.yaml` for NemoHermes runs. Hosted configs use
  `dante-nvidia-hosted-*.yaml`.
  Select one explicitly with Dante's `--config <file-name>` flag. Use
  `dante-all-nemoclaw.yaml` for the continuous OpenClaw all-provider workflow
  and `dante-all-nemohermes.yaml` for the continuous Hermes all-provider
  workflow.
- Ollama: `{ollama_model}` on host loopback `http://127.0.0.1:11434`; NemoClaw owns authenticated sandbox proxy access (https://ollama.com/library/{ollama_model.split(":")[0]})
- vLLM: `{vllm_model}` on `http://host.openshell.internal:8000/v1` for NemoClaw/OpenClaw and `http://127.0.0.1:8000/v1` for host-side checks (https://huggingface.co/{vllm_model}). Spark uses Nemotron 3.5 Lightning with the published ARM64 vLLM recipe; the 24 GB A10G CSP profile retains its smaller model. Spark vLLM/NIM defaults disable thinking in the chat template so short smoke requests have a visible answer; callers may explicitly enable thinking with an adequate output budget.
- The `deploy-nim` task intentionally has no built-in image or model default. Every NIM workspace YAML must set both `tasks.deploy-nim.image` and `tasks.deploy-nim.model_name`; keep `nim_served_model_name`, agent inference models, and AIPerf targets aligned with that selection. This generator owns those profile-specific values.
- NIM: `{nim_settings["model"]}` on `http://host.openshell.internal:8000/v1` for NemoClaw/OpenClaw and `http://127.0.0.1:8000/v1` for host-side checks; generated NIM configs set `nim_served_model_name: "{nim_settings["model"]}"` so NIM exposes the same model alias used by OpenClaw and AIPerf ({nim_settings["model_url"]})
- Hosted NVIDIA: `{NIM_ULTRA_MODEL}` through `{NVIDIA_HOSTED_BASE_URL}` with `NVIDIA_API_KEY`
- NIM cold-cache behavior: generated workspaces set `deploy-nim.startup_timeout_seconds: 3600` and retry `deploy-nim` once because first-run {nim_settings["model_label"]} NIM deployments can spend the initial readiness window downloading model shards into `nim-cache`.
{nim_env_note}- Agent eval: one deterministic provider/agent/model/endpoint scenario before AIPerf; artifacts are archived under `agent-eval/`
- Nemo Deep Code: use the matching provider-specific NemoClaw config and `deploy-nemo-deep-code-with-<provider>` workflow for local Ollama, vLLM, and NIM providers; use `deploy-nvidia-hosted-deepcode` for hosted NVIDIA. These workflows onboard `langchain-deepagents-code`, disable OpenClaw-specific OTEL wiring, run `dcode` through `validate-nemo-deep-code`, and archive artifacts under `nemo-deep-code/`. Use the matching destroy workflow in the same config for cleanup.
- AIPerf: {aiperf_profile_label} profile through the selected agent API and the direct provider API in the chosen config
- AIPerf header-injection proxy timeout: `300s`; AIPerf server metrics probing is disabled with `--no-server-metrics`
- Direct provider AIPerf targets are intentional. They isolate cases where
  Ollama, vLLM, or NIM is healthy, but the OpenClaw/Hermes path fails because
  of agent auth, gateway routing, model aliasing, streaming/response
  normalization, sandbox policy, or timeout behavior.
- OpenClaw/NemoClaw configs rely on `deploy-nemoclaw` to start the
  task-managed OTEL collector by default and pass the `NEMOCLAW_OPENCLAW_OTEL*`
  environment into NemoClaw onboarding. Archive bundles preserve the collector
  output under `telemetry/openclaw-otel/`. NemoHermes configs do not enable the
  OpenClaw-specific collector path by default.

## Build Container Image

From the DANTE repository root, build the local runtime image used by the
commands below:

```bash
docker build --progress=plain -t dante-local-run -f Dockerfile.dante .
```

{render_dante_runner_helper(workspace_name=workspace_name, container_name=container_name, include_aws_config=bool(profile["is_csp"]), visualizer_port=int(profile["visualizer_port"]))}
{render_demo_workflows_section(workspace_name=workspace_name, container_name=container_name, include_aws_config=bool(profile["is_csp"]))}
{render_hosted_workflows_section(workspace_name=workspace_name, container_name=container_name, include_aws_config=bool(profile["is_csp"]))}
{run_notes}
## Local Ports

- Visualizer: `http://127.0.0.1:{profile["visualizer_port"]}`
- OpenClaw proxy: `http://127.0.0.1:{profile["visualizer_port"]}/proxy/openclaw/`
- NemoHermes dashboard proxy: `http://127.0.0.1:{profile["visualizer_port"]}/proxy/nemohermes/`
- Forwarded OpenClaw dashboard: `http://127.0.0.1:{profile["openclaw_local_port"]}`
- Forwarded NemoHermes dashboard: `http://127.0.0.1:{profile["hermes_local_port"]}`
- Forwarded Ollama API: `http://127.0.0.1:{profile["ollama_local_port"]}`
- Forwarded OpenAI-compatible API: `http://127.0.0.1:{profile["openai_local_port"]}`
"""
    return readme


def write_file(path: Path, contents: str) -> None:
    path.write_text(contents, encoding="utf-8")


def write_file_if_missing(path: Path, contents: str) -> None:
    if not path.exists():
        write_file(path, contents)


def reset_output_directory(output: Path, force: bool) -> None:
    if not output.exists():
        output.mkdir(parents=True, exist_ok=True)
        return
    if not force and any(output.iterdir()):
        raise SystemExit(f"{output} already exists and is not empty; pass --force to replace it")
    if not force:
        output.mkdir(parents=True, exist_ok=True)
        return

    preserved_entries: list[tuple[Path, Path]] = []
    preserved_entry_names = PRESERVED_WORKSPACE_ENTRIES
    if is_checked_in_workspace_output(output):
        # A checked-in workspace is a reproducible sample, not an operational
        # workspace. Never carry local credentials, SSH keys, state, or reports
        # across regeneration.
        preserved_entry_names = ("dante-actions.jsonl",)
    for entry_name in preserved_entry_names:
        entry_path = output / entry_name
        if not entry_path.exists():
            continue
        preserved_path = output.parent / f".{output.name}.{entry_name.lstrip('.')}-preserve"
        if preserved_path.exists():
            if preserved_path.is_dir():
                shutil.rmtree(preserved_path)
            else:
                preserved_path.unlink()
        shutil.move(str(entry_path), str(preserved_path))
        preserved_entries.append((preserved_path, output / entry_name))

    shutil.rmtree(output)
    output.mkdir(parents=True, exist_ok=True)
    for preserved_path, restored_path in preserved_entries:
        shutil.move(str(preserved_path), str(restored_path))


def is_checked_in_workspace_output(output: Path) -> bool:
    try:
        return output.resolve().is_relative_to(CHECKED_IN_WORKSPACE_ROOT.resolve())
    except (OSError, RuntimeError):
        return False


def profile_for_output(profile_name: str, output: Path) -> dict[str, object]:
    profile = dict(PROFILES[profile_name])
    if is_checked_in_workspace_output(output):
        profile["exec_mode"] = "dry-run"
    return profile


def generate_workspace(profile_name: str, output: Path, force: bool, aiperf_profile_name: str) -> None:
    profile = profile_for_output(profile_name, output)
    reset_output_directory(output, force)

    default_profile = profile
    if profile["is_csp"] and is_checked_in_workspace_output(output):
        default_profile = dict(profile)
        default_profile["provision_public_key"] = "REPLACE_WITH_SSH_PUBLIC_KEY"

    # dante.yaml is the workspace's default config, driven by `dante deploy`/`dante destroy`,
    # which resolve the workflows literally named "deploy"/"destroy". The standalone
    # dante-all-nemoclaw.yaml keeps the descriptive deploy-nemoclaw-all/destroy-nemoclaw-all names.
    write_file(
        output / "dante.yaml",
        render_all_yaml(
            default_profile,
            "nemoclaw",
            aiperf_profile_name,
            deploy_name="deploy",
            destroy_name="destroy",
        ),
    )
    for provider in PROVIDER_CONFIGS:
        for agent in AGENT_CONFIGS:
            write_file(
                output / config_file_name(provider, agent),
                render_dante_yaml(profile, provider, agent, aiperf_profile_name),
            )
    for agent in AGENT_CONFIGS:
        write_file(output / all_config_file_name(agent), render_all_yaml(profile, agent, aiperf_profile_name))
        write_file(output / demo_all_config_file_name(agent), render_all_yaml(profile, agent, DEMO_AIPERF_PROFILE))
        for provider in LOCAL_PROVIDER_CONFIGS:
            write_file(
                output / demo_config_file_name(provider, agent),
                render_dante_yaml(profile, provider, agent, DEMO_AIPERF_PROFILE),
            )
        write_file(
            output / legacy_demo_config_file_name(agent),
            render_dante_yaml(profile, "ollama", agent, DEMO_AIPERF_PROFILE),
        )
    if not is_checked_in_workspace_output(output):
        write_file_if_missing(output / ".env", render_env(profile_name))
        write_file_if_missing(output / ".nemoclaw_env", render_nemoclaw_env(profile_name))
    write_file(output / "README.md", render_readme(profile_name, profile, aiperf_profile_name))
    if profile["is_csp"]:
        write_file(output / "credentials.sh", render_csp_credentials_script())


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--profile", choices=sorted(PROFILES), required=True)
    parser.add_argument(
        "--aiperf-profile",
        choices=sorted(AIPERF_PROFILES),
        default=DEFAULT_AIPERF_PROFILE,
        help=f"AIPerf profile to render into generated YAMLs (default: {DEFAULT_AIPERF_PROFILE})",
    )
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--force", action="store_true", help="replace an existing output directory")
    return parser.parse_args(argv)


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    generate_workspace(args.profile, args.output, args.force, args.aiperf_profile)
    print(f"generated {args.profile} workspace at {args.output} with aiperf profile {args.aiperf_profile}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
