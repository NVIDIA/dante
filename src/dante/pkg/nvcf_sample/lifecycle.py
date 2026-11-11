# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Embedded MicroK8s lifecycle driver; invoked through DANTE's SSH client."""
import base64
import fcntl
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import platform
import re
import tarfile
import tempfile
import urllib.request
import secrets
import shutil
import subprocess
import sys
import time
import uuid

OWNER = "dante-nvcf-sample"
OWNER_LABEL = "app.kubernetes.io/managed-by"
INSTANCE_LABEL = "dante.nvidia.com/nvcf-sample"
COMPONENTS = {
    "operator": "src/compute-plane-services/pylon-operator",
    "gateway": "src/invocation-plane-services/llm-api-gateway",
    "pylon": "src/libraries/rust/stargate/crates/pylon",
    "router": "src/libraries/rust/stargate/crates/stargate",
}


def sha256_stream(stream):
    """SHA-256 of a binary stream; hashlib.file_digest needs Python 3.11."""
    checksum = hashlib.sha256()
    for block in iter(lambda: stream.read(1 << 20), b""):
        checksum.update(block)
    return checksum.hexdigest()


def write_json(path, value):
    temporary = path.with_name(path.name + ".tmp")
    with open(temporary, "w", encoding="utf-8", opener=lambda p, f: os.open(p, f, 0o600)) as out:
        json.dump(value, out, indent=2)
        out.flush()
        os.fsync(out.fileno())
    os.replace(temporary, path)


class Lifecycle:
    def __init__(self, request):
        self.req = request
        self.state = Path(request["state_dir"])
        self.instance = request["instance"]
        self.deadline = time.monotonic() + request["timeout_seconds"]
        self.namespaces = {key: self.instance + "-" + key for key in ("stack", "operator", "models")}

    def run(self, *args, data=None, cwd=None, private=False, stream=False):
        remaining = self.deadline - time.monotonic()
        if remaining <= 0:
            raise RuntimeError("NVCF sample operation exceeded timeout_seconds")
        print("Running: " + " ".join(str(a) for a in args), flush=True)
        result = subprocess.run([str(a) for a in args], input=data, text=True,
                                stdout=None if stream else subprocess.PIPE, stderr=None if stream else subprocess.PIPE,
                                timeout=remaining, cwd=cwd)
        if result.returncode:
            if not private and not stream:
                print(result.stdout, end="", flush=True)
                print(result.stderr, end="", file=sys.stderr, flush=True)
            raise RuntimeError(f"{args[0]} failed with exit status {result.returncode}")
        return result.stdout or ""

    def kube(self, *args, **kwargs):
        return self.run("microk8s", "kubectl", *args, **kwargs)

    def helm(self, *args):
        return self.run(*self.helm_command(), "--kubeconfig", self.state / "kubeconfig", *args, private=True)

    def require_single_node(self):
        nodes = json.loads(self.kube("get", "nodes", "-o", "json"))["items"]
        if len(nodes) != 1:
            raise RuntimeError("local image import requires a single-node MicroK8s cluster")

    def cluster_uid(self):
        return self.kube("get", "namespace", "kube-system", "-o", "jsonpath={.metadata.uid}").strip()

    def labels(self):
        return {OWNER_LABEL: OWNER, INSTANCE_LABEL: self.instance}

    def metadata(self, name, namespace=None):
        result = {"name": name, "labels": self.labels()}
        if namespace:
            result["namespace"] = namespace
        return result

    def apply(self, *objects, private=False):
        self.kube("apply", "-f", "-", data=json.dumps({"apiVersion": "v1", "kind": "List", "items": objects}), private=private)

    def check_namespaces(self):
        found = []
        for namespace in self.namespaces.values():
            raw = self.kube("get", "namespace", namespace, "--ignore-not-found", "-o", "json")
            if not raw.strip():
                continue
            item = json.loads(raw)
            labels = item["metadata"].get("labels", {})
            if any(labels.get(k) != v for k, v in self.labels().items()):
                raise RuntimeError(f"refusing to modify namespace {namespace}: ownership labels do not match")
            found.append(namespace)
        return found

    def configure_helm(self):
        config = self.run("microk8s", "config", private=True)
        target = self.state / "kubeconfig"
        with open(target, "w", opener=lambda p, f: os.open(p, f, 0o600)) as out:
            out.write(config)
        os.chmod(target, 0o600)

    def prepare_source(self):
        if self.req.get("source_path"):
            return Path(self.req["source_path"])
        commit = self.req["source_commit"]
        if not re.fullmatch(r"[0-9a-f]{40}", commit):
            raise RuntimeError("invalid source commit")
        archive = Path(self.req["source_archive"])
        with archive.open("rb") as stream:
            digest = sha256_stream(stream)
        if digest != self.req["source_sha256"]:
            raise RuntimeError("source archive checksum mismatch")
        sources = self.state / "sources"
        sources.mkdir(exist_ok=True)
        target = sources / commit
        if target.exists():
            return target
        with tempfile.TemporaryDirectory(dir=sources) as temporary:
            with tarfile.open(archive, "r:gz") as bundle:
                # Reject traversal, devices, and links escaping the extraction root.
                bundle.extractall(temporary, filter="data")
            roots = list(Path(temporary).iterdir())
            if len(roots) != 1 or not roots[0].is_dir() or roots[0].is_symlink():
                raise RuntimeError("source archive must contain one repository directory")
            roots[0].rename(target)
        return target

    def download(self, url, destination):
        remaining = self.deadline - time.monotonic()
        if remaining <= 0:
            raise RuntimeError("NVCF sample operation exceeded timeout_seconds")
        with urllib.request.urlopen(url, timeout=min(60, remaining)) as response:
            with destination.open("wb") as output:
                while chunk := response.read(1024 * 1024):
                    if time.monotonic() >= self.deadline:
                        raise RuntimeError("NVCF sample operation exceeded timeout_seconds")
                    output.write(chunk)

    def ensure_build_tools(self, source):
        packages = set()
        for command, package in (("capnp", "capnproto"), ("gcc", "build-essential"),
                                 ("g++", "build-essential"), ("make", "build-essential"),
                                 ("pkg-config", "pkg-config"), ("git", "git"),
                                 ("zip", "zip"), ("unzip", "unzip")):
            if not shutil.which(command):
                packages.add(package)
        if packages:
            if not shutil.which("apt-get"):
                raise RuntimeError("automatic native build-tool setup requires an apt-based host")
            prefix = [] if os.geteuid() == 0 else ["sudo", "-n"]
            self.run(*prefix, "apt-get", "update", stream=True)
            self.run(*prefix, "env", "DEBIAN_FRONTEND=noninteractive", "apt-get",
                     "install", "-y", "--no-install-recommends", *sorted(packages), stream=True)
        version = (source / ".bazelversion").read_text().strip()
        if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
            raise RuntimeError("unsupported pinned Bazel version")
        architecture = {"aarch64": "arm64", "x86_64": "x86_64"}.get(platform.machine())
        if architecture is None:
            raise RuntimeError("unsupported host architecture for Bazel")
        tools = self.state / "tools"
        tools.mkdir(exist_ok=True)
        name = f"bazel-{version}-linux-{architecture}"
        binary = tools / name
        checksum = tools / (name + ".sha256")
        url = f"https://github.com/bazelbuild/bazel/releases/download/{version}/{name}"
        # Always verify the cached executable against the release checksum.
        self.download(url + ".sha256", checksum)
        expected = checksum.read_text().split()[0]
        if not re.fullmatch(r"[0-9a-f]{64}", expected):
            raise RuntimeError("invalid Bazel release checksum")
        if not binary.exists():
            temporary = tools / (name + ".download")
            self.download(url, temporary)
            with temporary.open("rb") as stream:
                actual = sha256_stream(stream)
            if actual != expected:
                temporary.unlink()
                raise RuntimeError("Bazel release checksum mismatch")
            temporary.chmod(0o700)
            temporary.replace(binary)
        with binary.open("rb") as stream:
            if sha256_stream(stream) != expected:
                raise RuntimeError("cached Bazel checksum mismatch")
        return binary

    def helm_command(self):
        return ["helm"] if shutil.which("helm") else ["microk8s", "helm3"]

    def build(self):
        source = self.prepare_source()
        for required in (".bazelversion", "deploy/helm/pylon-operator/pylon-operator/Chart.yaml",
                         "deploy/helm/llm-gateway-stack/llm-gateway-stack/Chart.yaml",
                         "examples/function-samples/openai-compatible-sample/Dockerfile"):
            if not (source / required).is_file():
                raise RuntimeError(f"NVCF source is missing {required}; use a checkout containing the inference-endpoints quickstart")
        for command in ("docker", "microk8s"):
            if not shutil.which(command):
                raise RuntimeError(f"missing build prerequisite: {command}")
        self.require_single_node()
        cluster_uid = self.cluster_uid()
        bazel = self.ensure_build_tools(source)
        build = self.state / ("build-" + uuid.uuid4().hex)
        build.mkdir(mode=0o700)
        empty_config = build / "docker-config"
        empty_config.mkdir()
        images = {}
        for name, package in COMPONENTS.items():
            # Protobuf's upb registry requires section retention with Zig's lld.
            self.run(bazel, "run", "--host_linkopt=-Wl,--no-gc-sections",
                     "--linkopt=-Wl,--no-gc-sections", "--repo_env=DOCKER_CONFIG=" + str(empty_config),
                     "//" + package + ":image_load", cwd=source, stream=True)
            images[name] = self.import_image(package + ":latest", name, build)
        self.run("docker", "build", "-t", "openai-compatible-sample:dante-build",
                 source / "examples/function-samples/openai-compatible-sample", stream=True)
        images["sample"] = self.import_image("openai-compatible-sample:dante-build", "sample", build)
        charts = build / "helm"
        charts.mkdir()
        for name in ("llm-gateway-stack", "llm-api-gateway", "llm-request-router", "pylon-operator"):
            shutil.copytree(source / "deploy/helm" / name, charts / name)
        for name in ("llm-gateway-stack", "pylon-operator"):
            self.run(*self.helm_command(), "dependency", "build", "--skip-refresh", charts / name / name)
        write_json(self.state / "build.json", {"version": 1, "instance": self.instance,
                   "cluster_uid": cluster_uid, "directory": str(build), "images": images,
                   "source_commit": self.req.get("source_commit"), "source_repository": self.req.get("source_repository"),
                   "source_sha256": self.req.get("source_sha256")})
        print("Build complete; images imported into the existing MicroK8s containerd", flush=True)

    def import_image(self, original, name, build):
        info = json.loads(self.run("docker", "image", "inspect", original))[0]
        expected = {"aarch64": "arm64", "x86_64": "amd64"}.get(platform.machine())
        if expected is None or info["Architecture"] != expected or info["Os"] != "linux":
            raise RuntimeError(f"{name} image architecture does not match the MicroK8s host")
        digest = info["Id"].removeprefix("sha256:")
        if len(digest) != 64 or any(c not in "0123456789abcdef" for c in digest):
            raise RuntimeError(f"invalid Docker image ID for {name}")
        image = f"docker.io/dante-nvcf-sample/{name}:{digest}"
        archive = build / (name + ".tar")
        self.run("docker", "tag", original, image)
        self.run("docker", "save", "-o", archive, image)
        self.run("microk8s", "ctr", "image", "import", archive)
        return image

    def load_build(self):
        manifest = json.loads((self.state / "build.json").read_text())
        if manifest.get("version") != 1 or manifest.get("instance") != self.instance:
            raise RuntimeError("build manifest does not match this sample instance")
        if manifest["cluster_uid"] != self.cluster_uid():
            raise RuntimeError("MicroK8s cluster changed since build; run build-nvcf-sample again")
        directory = Path(manifest["directory"])
        if directory.parent != self.state or not directory.name.startswith("build-"):
            raise RuntimeError("build directory is outside the sample state directory")
        return manifest

    def credentials(self):
        location = self.state / "credentials.json"
        if location.exists():
            return json.loads(location.read_text())
        values = {"cluster_token": secrets.token_hex(24), "api_key": secrets.token_hex(32)}
        write_json(location, values)
        return values

    def deploy(self):
        self.require_single_node()
        build = self.load_build()
        # Validate ALL namespaces before performing the first cluster mutation.
        self.check_namespaces()
        self.configure_helm()
        creds = self.credentials()
        self.apply(*[{"apiVersion": "v1", "kind": "Namespace", "metadata": self.metadata(ns)}
                     for ns in self.namespaces.values()])
        stack, operator, models = [self.namespaces[k] for k in ("stack", "operator", "models")]
        self.apply({"apiVersion": "v1", "kind": "Secret", "metadata": self.metadata("sample-cluster-credential", operator),
                    "stringData": {"cluster-token": creds["cluster_token"]}}, private=True)
        images = build["images"]
        def image_value(name, registry=False):
            repo, tag = images[name].rsplit(":", 1)
            result = {"repository": repo, "tag": tag, "pullPolicy": "IfNotPresent"}
            if registry:
                result["registry"], result["repository"] = repo.split("/", 1)
            return result
        values = {
            "clusterId": self.instance,
            "clusterCredential": {"sha256Hashes": ["sha256:" + hashlib.sha256(creds["cluster_token"].encode()).hexdigest()]},
            "apiKeys": [{"id": self.instance, "sha256": hashlib.sha256(creds["api_key"].encode()).hexdigest()}],
            "llm-request-router": {"llmRequestRouter": {"replicaCount": 1, "image": image_value("router", True)}},
            "llm-api-gateway": {"llmApiGateway": {"replicaCount": 1, "image": image_value("gateway", True),
                                                  "olric": {"env": "local"}}},
        }
        chart_root = Path(build["directory"]) / "helm"
        self.install("llm-gateway-stack", stack, chart_root, values)
        ca = self.kube("-n", stack, "get", "configmap", "llm-gateway-stack-ca", "-o", "json")
        ca_data = json.loads(ca)["data"]
        self.apply({"apiVersion": "v1", "kind": "ConfigMap", "metadata": self.metadata("llm-gateway-stack-ca", operator), "data": ca_data})
        (self.state / "ca.crt").write_text(ca_data["ca.crt"])
        values = {"image": image_value("operator"), "clusterId": self.instance,
                  "router": {"grpcAddress": f"http://llm-request-router.{stack}.svc.cluster.local:50071"},
                  "pylon": {"image": image_value("pylon")}, "watchNamespaces": [models],
                  "credential": {"existingSecret": "sample-cluster-credential"},
                  "trustBundle": {"configMap": "llm-gateway-stack-ca"},
                  "devInsecureTransport": False, "transport": {"replicas": 1}}
        self.install("pylon-operator", operator, chart_root, values)
        self.backend(images["sample"])
        for condition in ("Ready", "TransportReady", "Registered"):
            self.kube("-n", models, "wait", "inferenceendpoint/model", "--for=condition=" + condition,
                      "--timeout=" + str(self.req["timeout_seconds"]) + "s")
        write_json(self.state / "deployment.json", {"instance": self.instance, "cluster_uid": build["cluster_uid"],
                   "model": self.req["model_name"] or "test-model", "gateway_namespace": stack})
        print(f"Sample ready. Gateway: llm-api-gateway.{stack}.svc:8080; credentials file: {self.state / 'credentials.json'}", flush=True)

    def install(self, release, namespace, chart_root, values):
        location = self.state / (release + "-values.json")
        write_json(location, values)
        self.helm("upgrade", "--install", release, chart_root / release / release,
                  "--namespace", namespace, "--values", location, "--wait",
                  "--timeout", str(self.req["timeout_seconds"]) + "s")

    def backend(self, sample_image):
        namespace = self.namespaces["models"]
        external = self.req["backend_address"]
        # Reconcile mode switches without leaving an obsolete backend routable.
        self.kube("-n", namespace, "delete", "endpointslice", "model-external", "--ignore-not-found")
        if external:
            self.kube("-n", namespace, "delete", "deployment", "sample-backend", "--ignore-not-found", "--wait=true")
        service = {"apiVersion": "v1", "kind": "Service", "metadata": self.metadata("model", namespace),
                   "spec": {"selector": None, "ports": [{"name": "http", "port": 8000, "targetPort": 8000}]}}
        objects = []
        if external:
            ip = ipaddress.ip_address(external)
            endpoint = {"apiVersion": "discovery.k8s.io/v1", "kind": "EndpointSlice", "metadata": self.metadata("model-external", namespace),
                        "addressType": "IPv4" if ip.version == 4 else "IPv6",
                        "ports": [{"name": "http", "port": self.req["backend_port"], "protocol": "TCP"}],
                        "endpoints": [{"addresses": [external], "conditions": {"ready": True}}]}
            endpoint["metadata"]["labels"].update({"kubernetes.io/service-name": "model", "endpointslice.kubernetes.io/managed-by": OWNER})
            objects.append(endpoint)
        else:
            selector = {"app": "dante-nvcf-sample-backend"}
            service["spec"]["selector"] = selector
            objects.append({"apiVersion": "apps/v1", "kind": "Deployment", "metadata": self.metadata("sample-backend", namespace),
                            "spec": {"replicas": 1, "selector": {"matchLabels": selector},
                                     "template": {"metadata": {"labels": selector}, "spec": {"containers": [{
                                         "name": "backend", "image": sample_image, "imagePullPolicy": "IfNotPresent",
                                         "ports": [{"name": "http", "containerPort": 8000}],
                                         "readinessProbe": {"httpGet": {"path": "/health", "port": "http"}},
                                         "resources": {"requests": {"cpu": "100m", "memory": "64Mi"}, "limits": {"memory": "256Mi"}}
                                     }]}}}})
        spec = {"modelName": self.req["model_name"] or "test-model", "inferenceAPIFormat": {"type": "chat"},
                "service": {"name": "model", "port": 8000}, "health": {"path": "/health"}, "maxEngineConcurrency": 1}
        if self.req["gpu_product"]:
            spec["gpu"] = {"product": self.req["gpu_product"]}
        self.apply(service, *objects, {"apiVersion": "pylon.nvidia.com/v1alpha1", "kind": "InferenceEndpoint",
                                      "metadata": self.metadata("model", namespace), "spec": spec})

    def destroy(self):
        if not self.req["confirm"]:
            raise RuntimeError("destroy requires confirm=true")
        # The ownership check covers partial deploys too; no build manifest is required.
        existing = self.check_namespaces()
        if not existing:
            self.remove_runtime_files()
            print("Sample namespaces are already absent", flush=True)
            return
        identity = self.state / "cluster.json"
        if not identity.exists() or json.loads(identity.read_text())["uid"] != self.cluster_uid():
            raise RuntimeError("MicroK8s cluster identity differs from this sample's recorded cluster")
        self.configure_helm()
        models = self.namespaces["models"]
        if models in existing:
            crd = self.kube("get", "crd", "inferenceendpoints.pylon.nvidia.com", "--ignore-not-found", "-o", "name")
            if crd.strip():
                self.kube("-n", models, "delete", "inferenceendpoint", "model", "--ignore-not-found", "--wait=true")
        for release, key in (("pylon-operator", "operator"), ("llm-gateway-stack", "stack")):
            namespace = self.namespaces[key]
            if namespace in existing:
                releases = json.loads(self.helm("list", "--namespace", namespace, "--all", "-o", "json"))
                if any(item["name"] == release for item in releases):
                    self.helm("uninstall", release, "--namespace", namespace, "--wait", "--timeout", str(self.req["timeout_seconds"]) + "s")
        self.kube("delete", "namespace", *existing, "--wait=true", "--timeout=" + str(self.req["timeout_seconds"]) + "s")
        self.remove_runtime_files()
        print("Sample destroyed; cluster, CRD, external model server, and build cache retained", flush=True)

    def remove_runtime_files(self):
        for name in ("credentials.json", "deployment.json", "kubeconfig", "ca.crt", "pylon-operator-values.json", "llm-gateway-stack-values.json"):
            (self.state / name).unlink(missing_ok=True)


def main():
    request = json.loads(base64.b64decode(os.environ["DANTE_NVCF_REQUEST"]))
    lifecycle = Lifecycle(request)
    state = lifecycle.state
    if state.is_symlink() or state.resolve() != state:
        raise RuntimeError("state_dir must be a canonical path without symlinks")
    state.mkdir(mode=0o700, parents=True, exist_ok=True)
    owner = state / "owner.json"
    if not owner.exists():
        if any(state.iterdir()):
            raise RuntimeError("refusing to adopt a nonempty state directory")
        with owner.open("x") as out:
            json.dump({"owner": OWNER, "instance": lifecycle.instance}, out)
    if json.loads(owner.read_text()) != {"owner": OWNER, "instance": lifecycle.instance}:
        raise RuntimeError("state directory belongs to another sample instance")
    os.chmod(state, 0o700)
    with (state / "lifecycle.lock").open("w") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        if request["operation"] == "deploy":
            uid = lifecycle.cluster_uid()
            identity = state / "cluster.json"
            if identity.exists() and json.loads(identity.read_text())["uid"] != uid:
                raise RuntimeError("sample state belongs to another MicroK8s cluster")
            write_json(identity, {"uid": uid})
        getattr(lifecycle, request["operation"])()


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, KeyError, RuntimeError, subprocess.TimeoutExpired, tarfile.TarError) as error:
        print(f"NVCF sample failed: {error}", file=sys.stderr)
        sys.exit(1)
