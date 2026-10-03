#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Restore a pristine vmctl artifact onto an existing, owned NICo PXE server."""
import base64
import hashlib
import json
import os
from pathlib import Path
import shutil
import stat
import subprocess
import tempfile
import time
import urllib.request


class ArtifactError(RuntimeError):
    pass


def regular(path):
    info = path.lstat()
    if not stat.S_ISREG(info.st_mode):
        raise ArtifactError("golden artifact disk must be a regular file, not a symlink")
    return info


def file_digest(path):
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


class Stager:
    def __init__(self, config, key):
        self.c = config
        self.key = key
        self.deadline = time.monotonic() + config["timeout_seconds"]
        self.kubectl = ["microk8s", "kubectl"] if shutil.which("microk8s") else ["kubectl"]
        if os.environ.get("KUBECONFIG"):
            self.kubectl += ["--kubeconfig", os.environ["KUBECONFIG"]]
        self.kubectl += ["-n", config["pxe_namespace"]]

    def remaining(self):
        remaining = self.deadline - time.monotonic()
        if remaining <= 0:
            raise ArtifactError("golden artifact staging exceeded its deadline")
        return remaining

    def command(self, args, *, env=None, stdin=None, missing=False):
        result = subprocess.run(args, env=env, stdin=stdin, capture_output=True, timeout=self.remaining())
        if result.returncode:
            if missing and result.returncode == 3:
                raise ArtifactError("golden artifact is absent; upstream HTTP fallback is disabled")
            # Tool output may contain registry credentials; never echo it.
            raise ArtifactError("golden artifact command failed with exit status " + str(result.returncode))
        return result.stdout

    def get(self, resource, selector=None):
        args = self.kubectl + ["get", resource, "-o", "json"]
        if selector:
            args += ["-l", selector]
        return json.loads(self.command(args))

    def owned_pods(self):
        deployment = self.get("deployment/" + self.c["pxe_deployment"])
        uid = deployment["metadata"]["uid"]
        spec, status = deployment["spec"], deployment.get("status", {})
        replicas = spec.get("replicas", 1)
        if replicas < 1 or status.get("observedGeneration", 0) < deployment["metadata"].get("generation", 1):
            raise ArtifactError("PXE Deployment has no stable observed replicas")
        if any(status.get(key, 0) != replicas for key in ("replicas", "readyReplicas", "updatedReplicas", "availableReplicas")):
            raise ArtifactError("PXE Deployment must be fully ready before disk staging")
        selector = spec.get("selector", {})
        labels = selector.get("matchLabels", {})
        if not labels or selector.get("matchExpressions"):
            raise ArtifactError("PXE Deployment requires an explicit label selector")
        label_selector = ",".join(k + "=" + v for k, v in sorted(labels.items()))
        owned_sets = set()
        for rs in self.get("replicasets", label_selector)["items"]:
            if any(o.get("kind") == "Deployment" and o.get("uid") == uid and o.get("controller") for o in rs["metadata"].get("ownerReferences", [])):
                owned_sets.add(rs["metadata"]["uid"])
        pods = []
        for pod in self.get("pods", label_selector)["items"]:
            meta, p_spec = pod["metadata"], pod["spec"]
            if meta.get("deletionTimestamp"):
                continue
            if not any(o.get("kind") == "ReplicaSet" and o.get("uid") in owned_sets and o.get("controller") for o in meta.get("ownerReferences", [])):
                raise ArtifactError("PXE selector includes a Pod not owned by the selected Deployment")
            ready = any(c.get("type") == "Ready" and c.get("status") == "True" for c in pod.get("status", {}).get("conditions", []))
            if pod.get("status", {}).get("phase") != "Running" or not ready:
                raise ArtifactError("PXE Pod is not ready")
            containers = [c for c in p_spec["containers"] if c["name"] == self.c["pxe_container"]]
            if len(containers) != 1:
                raise ArtifactError("PXE Pod does not contain the configured container")
            mounts = [m for m in containers[0].get("volumeMounts", []) if m.get("mountPath") == "/forge-boot-artifacts" and not m.get("readOnly")]
            if len(mounts) != 1 or not any(v["name"] == mounts[0]["name"] for v in p_spec.get("volumes", [])):
                raise ArtifactError("PXE container lacks its writable boot-artifact volume")
            pods.append((meta["name"], meta["uid"]))
        if len(pods) != replicas:
            raise ArtifactError("PXE replica ownership/count does not match the Deployment")
        return sorted(pods)

    def pod_command(self, pod, script, disk=None):
        args = self.kubectl + ["exec"]
        if disk is not None:
            args.append("-i")
        args += [pod, "-c", self.c["pxe_container"], "--", "sh", "-c", script, "sh", self.c["sha256"]]
        if disk is None:
            return self.command(args)
        with disk.open("rb") as data:
            return self.command(args, stdin=data)

    def stage(self, disk, pods):
        for pod, _ in pods:
            status = self.pod_command(pod, POD_CHECK).decode().strip()
            if status == "missing":
                self.pod_command(pod, POD_STAGE, disk)
            elif status != "present":
                raise ArtifactError("PXE disk preflight returned an unknown result")
            if self.pod_command(pod, POD_CHECK).decode().strip() != "present":
                raise ArtifactError("PXE disk failed verification after staging")

    def verify_http(self, url, expected_size):
        class NoRedirect(urllib.request.HTTPRedirectHandler):
            def redirect_request(self, req, fp, code, msg, headers, newurl):
                raise ArtifactError("PXE HTTP verification must not redirect to another source")
        digest, size = hashlib.sha256(), 0
        opener = urllib.request.build_opener(NoRedirect())
        with opener.open(url, timeout=min(30, self.remaining())) as response:
            while True:
                self.remaining()
                block = response.read(1024 * 1024)
                if not block:
                    break
                size += len(block)
                if size > expected_size:
                    raise ArtifactError("PXE HTTP response exceeds the verified disk size")
                digest.update(block)
        if size != expected_size or digest.hexdigest() != self.c["sha256"]:
            raise ArtifactError("PXE HTTP bytes do not match the pristine disk checksum")

    def run(self):
        c = self.c
        pods = self.owned_pods()
        source = c["http_origin"] + "/public/blobs/internal/vmaas-images/" + c["sha256"] + "/disk.qcow2"
        reference = c["repository"] + "/vmctl-" + c["kind"] + ":inputs-" + c["key"]
        with tempfile.TemporaryDirectory(prefix="dante-golden-artifact-") as temporary:
            private = Path(temporary)
            state, auth, restored = private / "state", private / "docker", private / "restored"
            for directory in (state, auth, restored):
                directory.mkdir(mode=0o700)
            config = {"artifact-registry": c["repository"], "artifact-publish": False}
            (state / ".vm.cfg").write_text(json.dumps(config))
            (state / ".vm.cfg").chmod(0o600)
            credentials = {"auths": {}}
            if c.get("registry_config_file"):
                configured = Path(c["registry_config_file"])
                regular(configured)
                credentials = json.loads(configured.read_text())
                if not isinstance(credentials, dict) or not isinstance(credentials.get("auths", {}), dict) or not isinstance(credentials.get("credHelpers", {}), dict):
                    raise ArtifactError("explicit Docker registry config must be a JSON object")
            if self.key and c["repository"].split("/", 1)[0] == "nvcr.io":
                credentials.setdefault("auths", {})["nvcr.io"] = {"auth": base64.b64encode(("$oauthtoken:" + self.key).encode()).decode()}
                # The explicit invocation key wins over a copied helper for NVCR.
                credentials.get("credHelpers", {}).pop("nvcr.io", None)
                credentials.pop("credsStore", None)
            (auth / "config.json").write_text(json.dumps(credentials))
            (auth / "config.json").chmod(0o600)
            child_env = dict(os.environ)
            child_env.pop("REGISTRY_AUTH_FILE", None)
            child_env.pop("DOCKER_AUTH_CONFIG", None)
            child_env.update(DOCKER_CONFIG=str(auth), XDG_CONFIG_HOME=str(private / "xdg-config"), XDG_RUNTIME_DIR=str(private / "xdg-runtime"))
            self.command([c["vm_binary"], "--state-dir", str(state), "artifacts", "restore", "--kind", c["kind"], "--key", c["key"], "--directory", str(restored)], env=child_env, missing=True)
            disk = restored
            for component in Path(c["file"]).parts:
                disk = disk / component
                if disk.is_symlink():
                    raise ArtifactError("golden artifact disk path must not contain symlinks")
            info = regular(disk)
            if info.st_size == 0 or file_digest(disk) != c["sha256"]:
                raise ArtifactError("restored pristine disk checksum does not match the configured SHA-256")
            self.stage(disk, pods)
            if self.owned_pods() != pods:
                raise ArtifactError("PXE replicas changed during disk staging; retry against a stable Deployment")
            self.verify_http(source, info.st_size)
        return source, reference


# Preflight is read-only; absent intermediate directories are allowed.
POD_CHECK = r'''
set -eu
expected=$1
case "$expected" in *[!a-f0-9]*|'') exit 1;; esac
[ "${#expected}" = 64 ]
root=/forge-boot-artifacts
for component in blobs internal vmaas-images "$expected"; do
  [ ! -L "$root" ] || exit 1
  if [ -e "$root" ]; then [ -d "$root" ] || exit 1; fi
  root="$root/$component"
done
[ ! -L "$root" ] || exit 1
target="$root/disk.qcow2"
if [ ! -e "$target" ] && [ ! -L "$target" ]; then printf 'missing\n'; exit 0; fi
[ -f "$target" ] && [ ! -L "$target" ] || exit 1
actual=$(sha256sum "$target"); actual=${actual%% *}
[ "$actual" = "$expected" ] || exit 1
printf 'present\n'
'''
POD_STAGE = r'''
set -eu
expected=$1
case "$expected" in *[!a-f0-9]*|'') exit 1;; esac
[ "${#expected}" = 64 ]
root=/forge-boot-artifacts
[ -d "$root" ] && [ ! -L "$root" ] || exit 1
for component in blobs internal vmaas-images "$expected"; do
  root="$root/$component"
  [ ! -L "$root" ] || exit 1
  mkdir -p "$root"
  chmod 0755 "$root"
done
target="$root/disk.qcow2"
temporary=$(mktemp "$root/.disk.XXXXXXXX")
trap 'rm -f -- "$temporary"' EXIT HUP INT TERM
cat >"$temporary"
actual=$(sha256sum "$temporary"); actual=${actual%% *}
[ "$actual" = "$expected" ] || exit 1
chmod 0644 "$temporary"
# Hard-link publication is atomic and never replaces existing content.
if ! ln "$temporary" "$target" 2>/dev/null; then
  [ -f "$target" ] && [ ! -L "$target" ] || exit 1
  actual=$(sha256sum "$target"); actual=${actual%% *}
  [ "$actual" = "$expected" ] || exit 1
fi
'''


def main():
    config = json.loads(os.environ["DANTE_GOLDEN_ARTIFACT_CONFIG"])
    source, reference = Stager(config, os.environ.get("DANTE_GOLDEN_NGC_API_KEY", "")).run()
    print("DANTE_GOLDEN_IMAGE_SOURCE=" + source)
    print("DANTE_GOLDEN_ARTIFACT_REFERENCE=" + reference)


if __name__ == "__main__":
    try:
        main()
    except (ArtifactError, OSError, ValueError, KeyError, TypeError, subprocess.TimeoutExpired) as error:
        # OSError/URL exceptions can contain paths or server-controlled messages.
        message = str(error) if isinstance(error, ArtifactError) else type(error).__name__
        raise SystemExit("Golden artifact staging failed: " + message)
