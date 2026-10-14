# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Read-only workload status through local or remote kubectl, without DANTE."""

import json
import math
import os
import re
import selectors
import shlex
import signal
import subprocess
import threading
import time


PROXY_PATH = "/proxy/nico-k8s/"
COLLECTIONS = {
    "apis/apps/v1/deployments": ("deployments.apps", "Deployment"),
    "apis/apps/v1/statefulsets": ("statefulsets.apps", "StatefulSet"),
    "apis/apps/v1/daemonsets": ("daemonsets.apps", "DaemonSet"),
    "apis/batch/v1/jobs": ("jobs.batch", "Job"),
    "api/v1/pods": ("pods", "Pod"),
}
MAX_OUTPUT = 64 * 1024 * 1024


class KubernetesError(Exception):
    def __init__(self, message, status=502):
        super().__init__(message)
        self.status = status


class Settings:
    def __init__(self, env, timeout):
        self.mode = env.get("NICO_K8S_MODE", "off")
        if self.mode not in ("off", "local", "ssh"):
            raise ValueError("NICO_K8S_MODE must be off, local or ssh")
        self.enabled = self.mode != "off"
        self.timeout = timeout
        if not self.enabled:
            return
        self.kubeconfig = env.get("NICO_K8S_KUBECONFIG", "").strip()
        if not self.kubeconfig:
            raise ValueError("Set NICO_K8S_KUBECONFIG to the kubeconfig path where kubectl runs")
        self.context = env.get("NICO_K8S_CONTEXT", "").strip()
        try:
            self.command = shlex.split(env.get("NICO_K8S_COMMAND", "kubectl"))
            if not self.command or self.command[0].startswith("-"):
                raise ValueError()
        except ValueError:
            raise ValueError("NICO_K8S_COMMAND must be a quoted executable and optional arguments") from None
        if any(any(ord(c) < 32 for c in part) for part in [*self.command, self.kubeconfig, self.context]):
            raise ValueError("Kubernetes command, kubeconfig and context must not contain control characters")
        self.host = env.get("NICO_K8S_HOST", "")
        self.jump = env.get("NICO_K8S_PROXY_JUMP", "")
        if self.mode == "ssh":
            if not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_@.:%+\[\]-]*", self.host):
                raise ValueError("Set NICO_K8S_HOST to an SSH alias or user@host")
            if self.jump and not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_@.:%+,\[\]-]*", self.jump):
                raise ValueError("NICO_K8S_PROXY_JUMP must be an SSH host or comma-separated chain")
        try:
            self.cache_seconds = float(env.get("NICO_K8S_CACHE_SECONDS", "10"))
            if not math.isfinite(self.cache_seconds) or not 0 <= self.cache_seconds <= 300:
                raise ValueError()
        except ValueError:
            raise ValueError("NICO_K8S_CACHE_SECONDS must be between 0 and 300") from None

    def argv(self, resource):
        args = [*self.command, "--kubeconfig=" + self.kubeconfig,
                *(["--context=" + self.context] if self.context else []),
                f"--request-timeout={self.timeout:g}s", "get", resource, "--all-namespaces", "--output=json"]
        if self.mode == "local":
            return args
        return ["ssh", "-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
                "-o", f"ConnectTimeout={max(1, math.ceil(self.timeout))}",
                *(["-J", self.jump] if self.jump else []), self.host, shlex.join(args)]


def run_command(args, timeout):
    # The command comes only from trusted demo.env and fixed resource names.
    # Neither browser input nor NICo credentials are passed to kubectl / SSH.
    env = {key: value for key, value in os.environ.items()
           if not key.startswith("NICO_") and key != "KUBECONFIG"}
    try:
        process = subprocess.Popen(args, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                                   stderr=subprocess.DEVNULL, env=env, start_new_session=True)
    except OSError:
        raise KubernetesError("Cannot start Kubernetes status collection. Check NICO_K8S_COMMAND and SSH installation.") from None
    output = bytearray()
    deadline = time.monotonic() + timeout
    try:
        with selectors.DefaultSelector() as selector:
            selector.register(process.stdout, selectors.EVENT_READ)
            while selector.get_map():
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    raise subprocess.TimeoutExpired(args, timeout)
                for key, _ in selector.select(remaining):
                    chunk = os.read(key.fd, 65536)
                    if not chunk:
                        selector.unregister(key.fileobj)
                        continue
                    output.extend(chunk)
                    if len(output) > MAX_OUTPUT:
                        raise KubernetesError("Kubernetes workload response exceeded 64 MiB.")
        result = process.wait(timeout=max(0, deadline - time.monotonic()))
        if result:
            raise KubernetesError("Kubernetes status command failed. Check the command, kubeconfig/context, list permissions and SSH access in demo.env; run bash run.sh --check after updating.")
        return bytes(output)
    except subprocess.TimeoutExpired:
        raise KubernetesError("Kubernetes status collection timed out. Check cluster/SSH connectivity and NICO_REQUEST_TIMEOUT.", 504) from None
    finally:
        # Kill the process group even if a wrapper exited before its children.
        try:
            os.killpg(process.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        process.wait()
        process.stdout.close()


def workload_status(raw, kind):
    """Return only the metadata and readiness fields consumed by the web UI."""
    try:
        document = json.loads(raw)
        if (not isinstance(document, dict) or not isinstance(document.get("items"), list)
                or document.get("metadata", {}).get("continue")):
            raise ValueError()
        items = []
        for item in document["items"]:
            metadata = item.get("metadata", {})
            spec = item.get("spec", {})
            status = item.get("status", {})
            clean = {"kind": kind,
                     "metadata": {key: metadata[key] for key in
                                  ("name", "namespace", "uid", "creationTimestamp", "labels", "ownerReferences") if key in metadata},
                     "spec": {key: spec[key] for key in ("replicas", "completions", "selector") if key in spec},
                     "status": {key: status[key] for key in
                                ("desiredNumberScheduled", "numberReady", "succeeded", "failed", "readyReplicas") if key in status}}
            if kind == "Pod":
                clean["status"]["containerStatuses"] = [
                    {key: container[key] for key in ("name", "restartCount") if key in container}
                    for container in status.get("containerStatuses", [])]
            items.append(clean)
        return json.dumps({"apiVersion": "v1", "kind": "List", "items": items}).encode()
    except (ValueError, TypeError, AttributeError, KeyError):
        raise KubernetesError("Kubernetes returned invalid or incomplete workload JSON. NICO_K8S_COMMAND must output kubectl JSON without shell banners.") from None


class Client:
    def __init__(self, settings):
        self.settings = settings
        self.cache = {}
        self.locks = {path: threading.Lock() for path in COLLECTIONS}

    def get(self, path):
        if path not in COLLECTIONS:
            raise KubernetesError("Only workload status collections are available.", 403)
        if not self.settings.enabled:
            raise KubernetesError("Kubernetes status is disabled. Set NICO_K8S_MODE in demo.env.", 503)
        with self.locks[path]:
            cached = self.cache.get(path)
            if cached and time.monotonic() < cached[0]:
                return cached[1]
            resource, kind = COLLECTIONS[path]
            try:
                payload = workload_status(run_command(self.settings.argv(resource), self.settings.timeout), kind)
            except KubernetesError as error:
                raise KubernetesError(f"{kind}: {error}", error.status) from None
            self.cache[path] = (time.monotonic() + self.settings.cache_seconds, payload)
            return payload


def serve(handler, parsed):
    if handler.command not in ("GET", "HEAD"):
        handler.error(405, "Kubernetes status is read-only.")
        return
    if parsed.query:
        handler.error(403, "Kubernetes status does not accept query parameters.")
        return
    try:
        handler.send_bytes(200, handler.server.kubernetes.get(parsed.path[len(PROXY_PATH):]))
    except KubernetesError as error:
        handler.error(error.status, str(error))
