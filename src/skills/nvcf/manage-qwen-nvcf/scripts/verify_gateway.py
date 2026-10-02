#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Run on the MicroK8s host; verify Qwen through NVCF without exposing its API key."""
import argparse
import json
import os
from pathlib import Path
import signal
import socket
import ssl
import subprocess
import sys
import time
import urllib.error
import urllib.request


def verify(args):
    state = Path(args.state_dir)
    credentials = json.loads((state / "credentials.json").read_text())
    context = ssl.create_default_context(cafile=str(state / "ca.crt"))
    # Fail on a port collision instead of testing an unrelated listener.
    with socket.socket() as probe:
        probe.bind(("127.0.0.1", args.port))
    forward = subprocess.Popen(
        ["microk8s", "kubectl", "-n", args.namespace, "port-forward",
         "--address=127.0.0.1", "svc/llm-api-gateway", f"{args.port}:8080"],
        stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, start_new_session=True)
    opener = urllib.request.build_opener(
        urllib.request.ProxyHandler({}), urllib.request.HTTPSHandler(context=context))

    def request(path, payload=None):
        if forward.poll() is not None:
            raise RuntimeError("gateway port-forward exited; check the gateway Service and pods")
        data = None if payload is None else json.dumps(payload).encode()
        req = urllib.request.Request(
            f"https://127.0.0.1:{args.port}" + path, data=data,
            headers={"Authorization": "Bearer " + credentials["api_key"],
                     "Content-Type": "application/json"})
        with opener.open(req, timeout=60) as response:
            body = response.read(1024 * 1024 + 1)
        if len(body) > 1024 * 1024:
            raise RuntimeError("smoke response exceeded 1 MiB")
        return body.decode()

    try:
        for attempt in range(40):
            try:
                models = json.loads(request("/v1/models"))["data"]
                break
            except urllib.error.URLError as error:
                if isinstance(error.reason, ssl.SSLError) or isinstance(error, urllib.error.HTTPError):
                    raise
                if attempt == 39:
                    raise RuntimeError("gateway did not become reachable") from error
                time.sleep(0.5)
        if not any(model["id"] == args.model for model in models):
            raise RuntimeError("requested model is absent from gateway discovery")
        print("PASS: TLS-verified model discovery", flush=True)
        registry = json.loads(request("/v1/registry"))["data"]
        if not any(model["model"] == args.model and model["inferenceServers"] > 0 for model in registry):
            raise RuntimeError("requested model has no registered inference server")
        print("PASS: registered inference server", flush=True)
        body = {"model": args.model, "messages": [{"role": "user", "content": "Reply with QWEN_CONNECTED."}],
                "max_tokens": 64, "temperature": 0, "stream": False,
                "chat_template_kwargs": {"enable_thinking": False}}
        response = json.loads(request("/v1/chat/completions", body))
        content = response["choices"][0]["message"]["content"]
        if not content or not content.strip():
            raise RuntimeError("chat completion contained no text")
        print("PASS: non-streaming chat completion", flush=True)
        body["stream"] = True
        stream = request("/v1/chat/completions", body)
        chunks = [line[6:] for line in stream.splitlines() if line.startswith("data: ")]
        if "[DONE]" not in chunks:
            raise RuntimeError("stream did not finish with [DONE]")
        text = "".join(choice.get("delta", {}).get("content") or ""
                       for chunk in chunks if chunk != "[DONE]"
                       for choice in json.loads(chunk).get("choices", []))
        if not text.strip():
            raise RuntimeError("stream contained no generated text")
        print("PASS: streaming chat completion", flush=True)
    finally:
        # microk8s launches wrapper children: terminating only Popen leaves
        # kubectl alive, holding the port and causing later tests to hit it.
        try:
            os.killpg(forward.pid, signal.SIGTERM)
        except ProcessLookupError:
            pass
        try:
            forward.wait(timeout=10)
        except subprocess.TimeoutExpired:
            try:
                os.killpg(forward.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            forward.wait(timeout=10)
        forward.stderr.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--state-dir", default="/var/tmp/dante-nvcf-sample")
    parser.add_argument("--namespace", default="dante-nvcf-stack")
    parser.add_argument("--model", default="qwen3.8-27b")
    parser.add_argument("--port", type=int, default=28443)
    args = parser.parse_args()
    if not 1024 <= args.port <= 65535:
        parser.error("--port must be between 1024 and 65535")
    try:
        verify(args)
    except (OSError, ValueError, KeyError, RuntimeError, subprocess.TimeoutExpired) as error:
        print(f"Gateway verification failed: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
