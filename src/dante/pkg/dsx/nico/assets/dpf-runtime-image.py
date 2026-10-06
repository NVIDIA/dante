#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Prepare an isolated, input-addressed DPF runtime image build; never publish."""
import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
import tarfile

SOURCE_REVISION = "8551df0d3ac4ed51a67d4a5148a7646493a30e10"
SOURCE_IMAGE = "nvcr.io/nvidia/doca/dpf-system:v26.4.0"
GO_TOOLCHAIN = "go1.25.11"
SERVICE_ACCOUNT = "dante-dpf-control-plane"
ALPINE = "docker.io/library/alpine:3.20.3@sha256:1e42bbe2508154c9126d48c2b8a75420c3544343bf86fd041fb7527e017a4b4a"
BUSYBOX = "docker.io/library/busybox:1.36"
COMPONENTS = ("kube-apiserver", "kube-controller-manager", "kube-scheduler")


def inputs(config, base_image, architecture, recipe_bytes):
    if architecture not in ("arm64", "amd64") or config.get("architecture") != architecture:
        raise ValueError("runtime mapping and build architecture must match arm64 or amd64")
    if not re.fullmatch(r"[^\s@]+@sha256:[0-9a-f]{64}", base_image):
        raise ValueError("base image must be pinned to the verified DPF release digest")
    images = config.get("images", {})
    selected = {}
    for source in (ALPINE, BUSYBOX, *("registry.k8s.io/" + c + ":v1.34.0" for c in COMPONENTS)):
        value = images.get(source, "")
        if not re.fullmatch(r"[a-zA-Z0-9_./:@+-]+", value) or "/" not in value:
            raise ValueError("missing or invalid explicit DPF runtime mapping: " + source)
        selected[source] = value
    repositories = []
    for component in COMPONENTS:
        value = selected["registry.k8s.io/" + component + ":v1.34.0"]
        suffix = "/" + component + ":v1.34.0"
        if not value.endswith(suffix):
            raise ValueError("DPF control-plane mirrors must preserve component names and v1.34.0 tags")
        repositories.append(value[:-len(suffix)])
    if len(set(repositories)) != 1:
        raise ValueError("DPF control-plane images require one common registry/repository prefix")
    record = {"schema": 1, "source_revision": SOURCE_REVISION, "source_image": SOURCE_IMAGE,
              "base_image": base_image, "architecture": architecture, "go_toolchain": GO_TOOLCHAIN,
              "recipe_sha256": hashlib.sha256(recipe_bytes).hexdigest(), "images": selected,
              "control_plane_repository": repositories[0], "control_plane_service_account": SERVICE_ACCOUNT}
    record["key"] = hashlib.sha256(json.dumps(record, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
    return record


def replace_once(path, before, after):
    value = path.read_text()
    if value.count(before) != 1:
        raise ValueError("selected DPF source no longer matches the reviewed recipe: " + str(path))
    path.write_text(value.replace(before, after))


def patch_source(root, record):
    replace_once(root / "internal/clustermanager/kamaji/manifests/keepalived.yaml",
                 ALPINE.removeprefix("docker.io/library/"), record["images"][ALPINE])
    replace_once(root / "internal/operator/inventory/dpu_provisioning_controller_manifests.go",
                 '"busybox:1.36"', json.dumps(record["images"][BUSYBOX]))
    # RegistrySettings is the selected Kamaji API's supported control-plane image override.
    # A dedicated service account carries the namespace-local registry credential.
    replace_once(root / "internal/clustermanager/kamaji/handler.go",
                 "Deployment: kamajiv1.DeploymentSpec{",
                 "Deployment: kamajiv1.DeploymentSpec{\n" +
                 "RegistrySettings: kamajiv1.RegistrySettings{Registry: " + json.dumps(record["control_plane_repository"]) +
                 ', APIServerImage: "kube-apiserver", ControllerManagerImage: "kube-controller-manager", SchedulerImage: "kube-scheduler"},\n' +
                 "ServiceAccountName: " + json.dumps(SERVICE_ACCOUNT) + ",")


def prepare(source, output, record):
    actual = subprocess.check_output(["git", "-C", str(source), "rev-parse", "HEAD"], text=True).strip()
    if actual != SOURCE_REVISION:
        raise ValueError("DPF source must be the exact supported v26.4.0 revision")
    if output.exists():
        raise ValueError("build output already exists; use a fresh isolated directory")
    output.mkdir(parents=True, mode=0o755)
    root = output / "source"
    root.mkdir(mode=0o755)
    # Git archive reads the pinned tree, excluding untracked files and working-tree edits.
    archive = subprocess.check_output(["git", "-C", str(source), "archive", SOURCE_REVISION])
    with tarfile.open(fileobj=io.BytesIO(archive)) as stream:
        stream.extractall(root, filter="data")
    patch_source(root, record)
    metadata = output / "dante-runtime-images.json"
    metadata.write_text(json.dumps(record, indent=2, sort_keys=True) + "\n")
    # Preserve the upstream source archive in the base image and add the precise modified source.
    with tarfile.open(output / "dante-runtime-source.tar.gz", "w:gz") as archive:
        for name in ("internal/clustermanager/kamaji/manifests/keepalived.yaml",
                     "internal/operator/inventory/dpu_provisioning_controller_manifests.go",
                     "internal/clustermanager/kamaji/handler.go"):
            archive.add(root / name, arcname=name)
        archive.add(metadata, arcname=metadata.name)
    (output / "Dockerfile").write_text(
        "FROM " + record["base_image"] + "\n" +
        'LABEL org.opencontainers.image.revision="' + SOURCE_REVISION + '"\n' +
        'LABEL com.nvidia.dante.dpf-runtime-inputs="' + record["key"] + '"\n' +
        "COPY --chown=65532:65532 --chmod=755 source/bin/operator /operator\n" +
        "COPY --chown=65532:65532 --chmod=755 source/bin/kamaji-cluster-manager /kamaji-cluster-manager\n" +
        "COPY --chown=65532:65532 --chmod=644 dante-runtime-images.json dante-runtime-source.tar.gz /\n")
    (output / "build.sh").write_text("""#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")"
unset GOROOT
export GOENV=off GOFLAGS=-mod=readonly GOEXPERIMENT= GOARM64=v8.0 GOAMD64=v1
export GOTOOLCHAIN=go1.25.11 CGO_ENABLED=0 GOOS=linux GOARCH=""" + record["architecture"] + "\n" + """
cd source
[ "$(go version | awk '{print $3}')" = "$GOTOOLCHAIN" ]
make binary-operator binary-kamaji-cluster-manager OS=linux ARCH="$GOARCH"
cd ..
docker build --platform "linux/$GOARCH" --tag "dante-dpf-runtime:inputs-""" + record["key"] + """" .
""")
    os.chmod(output / "build.sh", 0o755)
    return record


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--runtime-config", type=Path, required=True, help="JSON runtime_images configuration (no credentials)")
    parser.add_argument("--base-image", required=True, help="verified selected release image pinned by digest")
    parser.add_argument("--architecture", choices=("arm64", "amd64"), required=True)
    args = parser.parse_args()
    record = inputs(json.loads(args.runtime_config.read_text()), args.base_image, args.architecture, Path(__file__).read_bytes())
    prepare(args.source, args.output, record)
    print(json.dumps({"key": record["key"], "output": str(args.output), "local_image": "dante-dpf-runtime:inputs-" + record["key"]}))


if __name__ == "__main__":
    main()
