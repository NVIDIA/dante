# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Qwen serving lifecycle on the existing MicroK8s host."""
import base64
import fcntl
import hashlib
import json
import os
from pathlib import Path
import platform
import subprocess
import sys
import time
import urllib.error
import urllib.request

OWNER = "dante-qwen"


def write_json(path, value):
    temporary = path.with_suffix(".tmp")
    with temporary.open("w") as output:
        json.dump(value, output, indent=2)
        output.flush()
        os.fsync(output.fileno())
    temporary.replace(path)


class Lifecycle:
    def __init__(self, request):
        self.req = request
        self.state = Path(request["state_dir"])
        self.name = request["instance"]
        self.namespace = request.get("namespace", "")
        self.deadline = time.monotonic() + request["timeout_seconds"]

    def remaining(self):
        remaining = self.deadline - time.monotonic()
        if remaining <= 0:
            raise RuntimeError("Qwen operation exceeded timeout_seconds")
        return remaining

    def run(self, *args, data=None, stream=False, cleanup=False):
        print("Running: " + " ".join(str(a) for a in args), flush=True)
        result = subprocess.run([str(a) for a in args], input=data, text=True,
                                stdout=None if stream else subprocess.PIPE,
                                stderr=None if stream else subprocess.PIPE,
                                timeout=30 if cleanup else self.remaining())
        if result.returncode:
            if not stream:
                print(result.stdout, end="", flush=True)
                print(result.stderr, end="", file=sys.stderr, flush=True)
            raise RuntimeError(f"{args[0]} failed with exit status {result.returncode}")
        return result.stdout or ""

    def kube(self, *args, **kwargs):
        return self.run("microk8s", "kubectl", *args, **kwargs)

    def labels(self):
        return {"app.kubernetes.io/managed-by": OWNER, "dante.nvidia.com/qwen": self.name}

    def metadata(self, name):
        return {"name": name, "namespace": self.namespace, "labels": self.labels()}

    def container(self, name=None, cleanup=False):
        name = name or self.name
        found = self.run("docker", "container", "ls", "--all", "--filter", "name=^/" + name + "$",
                         "--format", "{{.ID}}", cleanup=cleanup).strip()
        if not found:
            return None
        result = json.loads(self.run("docker", "inspect", found, cleanup=cleanup))[0]
        labels = result["Config"].get("Labels") or {}
        if any(labels.get(k) != v for k, v in self.labels().items()):
            raise RuntimeError(f"refusing to modify container {name}: ownership labels do not match")
        return result

    def docker_labels(self):
        return [arg for key, value in self.labels().items() for arg in ("--label", key + "=" + value)]

    def build(self):
        cache = Path(self.req["cache_dir"]) if self.req.get("cache_dir") else self.state / "huggingface"
        if cache.resolve() != cache:
            raise RuntimeError("cache_dir must be canonical without symlinks")
        cache.mkdir(parents=True, exist_ok=True)
        self.run("docker", "pull", self.req["image"], stream=True)
        info = json.loads(self.run("docker", "image", "inspect", self.req["image"]))[0]
        architecture = {"aarch64": "arm64", "x86_64": "amd64"}.get(platform.machine())
        if info["Architecture"] != architecture or info["Os"] != "linux":
            raise RuntimeError("vLLM image does not match the host architecture")
        prepare = self.name + "-prepare"
        if self.container(prepare):
            raise RuntimeError("a Qwen preparation container already exists; inspect the previous build")
        # The public model needs no token. Reuse the cache and pin every download.
        code = ("from huggingface_hub import snapshot_download; "
                "import sys; print(snapshot_download(repo_id=sys.argv[1], revision=sys.argv[2]))")
        try:
            self.run("docker", "run", "--rm", "--name", prepare, *self.docker_labels(),
                     "-v", str(cache) + ":/root/.cache/huggingface",
                     "-e", "HF_HUB_DISABLE_IMPLICIT_TOKEN=1", "--entrypoint", "python3",
                     self.req["image"], "-c", code, self.req["model"], self.req["revision"], stream=True)
        finally:
            if self.container(prepare, cleanup=True):
                self.run("docker", "rm", "-f", prepare, cleanup=True)
        write_json(self.state / "build.json", {"version": 1, "instance": self.name,
                   "image": self.req["image"], "image_id": info["Id"], "architecture": architecture,
                   "model": self.req["model"], "revision": self.req["revision"], "cache_dir": str(cache)})
        print("Qwen runtime and pinned model snapshot are ready", flush=True)

    def cluster_identity(self):
        uid = self.kube("get", "namespace", "kube-system", "-o", "jsonpath={.metadata.uid}").strip()
        identity = self.state / "cluster.json"
        if identity.exists():
            old = json.loads(identity.read_text())
            if old != {"uid": uid, "namespace": self.namespace}:
                raise RuntimeError("Qwen state belongs to a different cluster or namespace")
        return uid

    def resources(self):
        namespace = self.kube("get", "namespace", self.namespace, "--ignore-not-found", "-o", "name")
        if not namespace.strip():
            return None
        found = []
        crd = self.kube("get", "crd", "inferenceendpoints.pylon.nvidia.com", "--ignore-not-found", "-o", "name")
        for kind, name in (("service", self.name), ("endpointslice", self.name + "-external"),
                           ("inferenceendpoint", self.name)):
            if kind == "inferenceendpoint" and not crd.strip():
                continue
            raw = self.kube("-n", self.namespace, "get", kind, name, "--ignore-not-found", "-o", "json")
            if raw.strip():
                obj = json.loads(raw)
                if any(obj["metadata"].get("labels", {}).get(k) != v for k, v in self.labels().items()):
                    raise RuntimeError(f"refusing to modify {kind}/{name}: ownership labels do not match")
                found.append((kind, name))
        return found

    def serving_args(self, build):
        return [build["model"], "--revision", build["revision"],
                "--served-model-name", self.req["model_name"],
                "--host", self.req["backend_address"], "--port", str(self.req["backend_port"]),
                "--tensor-parallel-size", "1", "--max-model-len", str(self.req["max_model_len"]),
                "--kv-cache-dtype", "fp8", "--gpu-memory-utilization", "0.90",
                "--max-num-seqs", "1", "--max-num-batched-tokens", "8192",
                "--language-model-only", "--reasoning-parser", "qwen3",
                "--enable-auto-tool-choice", "--tool-call-parser", "qwen3_coder",
                "--hf-overrides", json.dumps({"text_config": {"rope_parameters": {
                    "mrope_interleaved": True, "mrope_section": [11, 11, 10], "rope_type": "yarn",
                    "rope_theta": 10000000, "partial_rotary_factor": 0.25,
                    "factor": 4.0, "original_max_position_embeddings": 262144}}})]

    def ready(self):
        base = f"http://{self.req['backend_address']}:{self.req['backend_port']}"
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        last_error = ""
        while True:
            self.remaining()
            container = self.container()
            if not container or not container["State"]["Running"]:
                raise RuntimeError("Qwen container stopped before becoming healthy; inspect docker logs " + self.name)
            try:
                with opener.open(base + "/health", timeout=min(5, self.remaining())) as response:
                    response.read()
                with opener.open(base + "/v1/models", timeout=min(5, self.remaining())) as response:
                    models = json.load(response)["data"]
                if not any(m["id"] == self.req["model_name"] and m.get("max_model_len") == self.req["max_model_len"] for m in models):
                    raise RuntimeError("Qwen model ID or context length does not match the requested configuration")
                return
            except (urllib.error.URLError, TimeoutError, ConnectionError) as error:
                last_error = str(error)
            print("Waiting for Qwen health: " + last_error, flush=True)
            time.sleep(min(10, self.remaining()))

    def deploy(self):
        build = json.loads((self.state / "build.json").read_text())
        if build.get("version") != 1 or build.get("instance") != self.name:
            raise RuntimeError("Qwen build manifest does not match this instance")
        uid = self.cluster_identity()
        if self.resources() is None:
            raise RuntimeError("NVCF model namespace is absent; deploy the NVCF gateway and operator first")
        existing = self.container()
        gpu = self.run("nvidia-smi", "--id=" + self.req["gpu_uuid"],
                       "--query-gpu=index,name", "--format=csv,noheader").strip()
        index, product = [part.strip() for part in gpu.split(",", 1)]
        if self.req["gpu_device"] != "/dev/nvidia" + index:
            raise RuntimeError("gpu_device does not correspond to gpu_uuid")
        info = json.loads(self.run("docker", "image", "inspect", build["image"]))[0]
        if info["Id"] != build["image_id"]:
            raise RuntimeError("prepared runtime image changed; run build-qwen again")
        spec = {"build": build, "args": self.serving_args(build), "gpu_uuid": self.req["gpu_uuid"],
                "gpu_device": self.req["gpu_device"]}
        fingerprint = hashlib.sha256(json.dumps(spec, sort_keys=True).encode()).hexdigest()
        # Record cluster identity before the first mutation, including partial deploys.
        write_json(self.state / "cluster.json", {"uid": uid, "namespace": self.namespace})
        if existing and existing["Config"]["Labels"].get("dante.nvidia.com/qwen-spec") != fingerprint:
            self.run("docker", "rm", "-f", self.name)
            existing = None
        if not existing:
            compile_cache = self.state / "vllm-cache"
            compile_cache.mkdir(exist_ok=True)
            self.run("docker", "run", "-d", "--name", self.name, "--restart", "unless-stopped",
                     *self.docker_labels(), "--label", "dante.nvidia.com/qwen-spec=" + fingerprint,
                     "--network", "host", "--gpus", "all", "--device", self.req["gpu_device"],
                     "-e", "CUDA_DEVICE_ORDER=PCI_BUS_ID", "-e", "CUDA_VISIBLE_DEVICES=" + self.req["gpu_uuid"],
                     "-e", "HF_HUB_DISABLE_IMPLICIT_TOKEN=1", "-e", "HF_HUB_OFFLINE=1",
                     "-e", "VLLM_ALLOW_LONG_MAX_MODEL_LEN=1", "--shm-size", "16g",
                     "-v", build["cache_dir"] + ":/root/.cache/huggingface",
                     "-v", str(compile_cache) + ":/root/.cache/vllm",
                     build["image"], *self.serving_args(build))
        elif not existing["State"]["Running"]:
            self.run("docker", "start", self.name)
        self.ready()
        self.register(product)
        for condition in ("Ready", "TransportReady", "Registered"):
            self.kube("-n", self.namespace, "wait", "inferenceendpoint/" + self.name,
                      "--for=condition=" + condition, "--timeout=" + str(max(1, int(self.remaining()))) + "s")
        write_json(self.state / "deployment.json", {"model_name": self.req["model_name"], "namespace": self.namespace,
                   "backend_address": self.req["backend_address"], "backend_port": self.req["backend_port"],
                   "max_model_len": self.req["max_model_len"], "container": self.name})
        print("Qwen is ready and registered with NVCF: " + self.req["model_name"], flush=True)

    def register(self, product):
        # Startup can take minutes; recheck ownership immediately before apply.
        if self.resources() is None:
            raise RuntimeError("NVCF model namespace disappeared during Qwen startup")
        service = {"apiVersion": "v1", "kind": "Service", "metadata": self.metadata(self.name),
                   "spec": {"ports": [{"name": "http", "port": 8000, "targetPort": self.req["backend_port"]}]}}
        slice_metadata = self.metadata(self.name + "-external")
        slice_metadata["labels"].update({"kubernetes.io/service-name": self.name,
                                        "endpointslice.kubernetes.io/managed-by": OWNER})
        endpoint = {"apiVersion": "discovery.k8s.io/v1", "kind": "EndpointSlice", "metadata": slice_metadata,
                    "addressType": "IPv4", "ports": [{"name": "http", "port": self.req["backend_port"], "protocol": "TCP"}],
                    "endpoints": [{"addresses": [self.req["backend_address"]], "conditions": {"ready": True}}]}
        model = {"apiVersion": "pylon.nvidia.com/v1alpha1", "kind": "InferenceEndpoint",
                 "metadata": self.metadata(self.name), "spec": {"modelName": self.req["model_name"],
                 "inferenceAPIFormat": {"type": "chat"}, "service": {"name": self.name, "port": 8000},
                 "health": {"path": "/health"}, "maxEngineConcurrency": 1, "gpu": {"product": product}}}
        self.kube("apply", "-f", "-", data=json.dumps({"apiVersion": "v1", "kind": "List", "items": [service, endpoint, model]}))

    def destroy(self):
        if not self.req["confirm"]:
            raise RuntimeError("destroy requires confirm=true")
        self.cluster_identity()
        found = self.resources()
        container = self.container()
        if found and not (self.state / "cluster.json").exists():
            raise RuntimeError("cannot remove Qwen registration without recorded cluster identity")
        # Check all ownership before deleting anything. Removing the IE drains its transport first.
        for kind, name in sorted(found or [], key=lambda item: item[0] != "inferenceendpoint"):
            self.kube("-n", self.namespace, "delete", kind, name, "--ignore-not-found", "--wait=true",
                      "--timeout=" + str(max(1, int(self.remaining()))) + "s")
        if container:
            self.run("docker", "stop", "--time", "30", self.name)
            self.run("docker", "rm", self.name)
        (self.state / "deployment.json").unlink(missing_ok=True)
        print("Qwen removed; NVCF gateway, other models, and downloaded model cache retained", flush=True)


def main():
    request = json.loads(base64.b64decode(os.environ["DANTE_QWEN_REQUEST"]))
    life = Lifecycle(request)
    state = life.state
    if state.is_symlink() or state.resolve() != state:
        raise RuntimeError("state_dir must be canonical without symlinks")
    state.mkdir(parents=True, exist_ok=True, mode=0o700)
    owner = state / "owner.json"
    if not owner.exists():
        if any(state.iterdir()):
            raise RuntimeError("refusing to adopt a nonempty Qwen state directory")
        with owner.open("x") as output:
            json.dump({"owner": OWNER, "instance": life.name}, output)
    if json.loads(owner.read_text()) != {"owner": OWNER, "instance": life.name}:
        raise RuntimeError("Qwen state directory ownership does not match")
    os.chmod(state, 0o700)
    with (state / "lifecycle.lock").open("w") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        getattr(life, request["operation"])()


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, KeyError, RuntimeError, subprocess.TimeoutExpired) as error:
        print(f"Qwen task failed: {error}", file=sys.stderr)
        sys.exit(1)
