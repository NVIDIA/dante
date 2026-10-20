#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Reuse or publish the immutable native environment for native VM disk builds."""

import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import platform
import re
import subprocess
import tempfile


spec = importlib.util.spec_from_file_location("native_cache", Path(__file__).with_name("docker-native-cache.py"))
CACHE = importlib.util.module_from_spec(spec)
spec.loader.exec_module(CACHE)
DOCKERFILE = Path("src/dante/pkg/dsx/nico_vm/assets/adapter/native-image.Dockerfile")
INPUT_LABEL = "io.dante.native-builder.inputs"
BASE = re.compile(r"[a-z0-9][a-z0-9._:/-]*@sha256:[0-9a-f]{64}\Z")


def build_inputs(source, architecture="arm64"):
    if architecture not in ("amd64", "arm64"):
        raise ValueError("Native builder architecture must be amd64 or arm64")
    source = Path(source).resolve()
    dockerfile = source / DOCKERFILE
    if dockerfile.is_symlink() or not dockerfile.is_file() or not dockerfile.resolve().is_relative_to(source):
        raise ValueError("Selected source has no regular native builder Dockerfile")
    content = dockerfile.read_bytes()
    lines = [line.strip() for line in content.decode().splitlines() if line.strip() and not line.lstrip().startswith("#")]
    bases = [line.split()[1:] for line in lines if line.split()[0].upper() == "FROM"]
    if len(bases) != 1 or len(bases[0]) != 1 or not BASE.fullmatch(bases[0][0]):
        raise ValueError("Native builder requires exactly one digest-pinned base image")
    if any(line.split()[0].upper() in ("ADD", "COPY", "ARG") for line in lines):
        raise ValueError("Native builder Dockerfile must not consume untracked context or build arguments")
    inputs = {"schema": "dante-native-builder-v1", "platform": "linux/" + architecture,
              "dockerfile_sha256": hashlib.sha256(content).hexdigest(), "base_image": bases[0][0]}
    digest = hashlib.sha256(json.dumps(inputs, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
    return content, dict(inputs, digest=digest)


def verify_config(config, expected, architecture="arm64"):
    if (config.get("os"), config.get("architecture")) != ("linux", architecture):
        raise ValueError("Native builder image has the wrong native architecture")
    if config.get("config", {}).get("Labels", {}).get(INPUT_LABEL) != expected:
        raise ValueError("Native builder image does not match the selected Dockerfile inputs")


def verify_pinned(registry, reference, expected, architecture="arm64"):
    pinned = registry.pin(reference, architecture=architecture)
    if pinned is not None:
        verify_config(json.loads(registry._inspect(pinned, config=True)), expected, architecture)
    return pinned


def write_report(path, report):
    path.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(mode="w", dir=path.parent, prefix=".native-builder-", delete=False) as file:
        temporary = Path(file.name)
        json.dump(report, file, indent=2)
        file.write("\n")
    try:
        temporary.replace(path)
    finally:
        temporary.unlink(missing_ok=True)


def prepare(source, repository, output, authfile, architecture="arm64"):
    if not re.fullmatch(r"nvcr\.io/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", repository):
        raise ValueError("Native builder repository must identify an NGC organization/team")
    source, output = Path(source).resolve(), Path(output).resolve()
    if output.is_relative_to(source):
        raise ValueError("Native builder report must be outside the selected source checkout")
    content, inputs = build_inputs(source, architecture)
    canonical = repository + "/nico-vm-native-builder:inputs-" + inputs["digest"]
    report = {"version": 1, "complete": False, "repository": repository,
              "reference": canonical, "platform": "linux/" + architecture, "build_inputs": inputs}
    write_report(output, report)
    try:
        registry = CACHE.Registry(authfile)
        pinned = verify_pinned(registry, canonical, inputs["digest"], architecture)
        status = "reused"
        if pinned is None:
            if platform.system() != "Linux" or {"arm64":"arm64", "aarch64":"arm64", "amd64":"amd64", "x86_64":"amd64"}.get(platform.machine()) != architecture:
                raise RuntimeError("Building the native VM environment requires a matching native Linux runner")
            with tempfile.TemporaryDirectory(prefix="dante-native-builder-") as temporary:
                directory = Path(temporary)
                context = directory / "context"
                context.mkdir()
                (context / "Dockerfile").write_bytes(content)
                archive = directory / "image.tar"
                docker = os.environ.get("DSX_REAL_DOCKER") or "docker"
                # The source tree and credentials are never part of this context.
                # Registry transfers retry individually; this build runs once.
                subprocess.run([docker, "buildx", "build", "--platform", "linux/" + architecture, "--provenance=false",
                                "--output", "type=oci,dest=" + str(archive), "--label",
                                INPUT_LABEL + "=" + inputs["digest"], "--file", str(context / "Dockerfile"),
                                str(context)], check=True)
                transport = "oci-archive:" + str(archive)
                raw = subprocess.run(["skopeo", "inspect", "--raw", transport], check=True, capture_output=True).stdout
                manifest = json.loads(raw)
                if "manifests" in manifest:
                    raise ValueError("Native builder archive must contain a single image manifest")
                expected = "sha256:" + hashlib.sha256(raw).hexdigest()
                config = json.loads(subprocess.run(["skopeo", "inspect", "--config", transport],
                                                   check=True, capture_output=True).stdout)
                verify_config(config, inputs["digest"], architecture)
                # Another job may have published these exact inputs while this
                # job built. Preserve its valid immutable image in that case.
                pinned = verify_pinned(registry, canonical, inputs["digest"], architecture)
                if pinned is None:
                    CACHE.RETRY.run(["skopeo", "copy", "--preserve-digests", "--dest-authfile", str(authfile),
                                     transport, "docker://" + canonical], check=True)
                    pinned = verify_pinned(registry, canonical, inputs["digest"], architecture)
                    if pinned is None or pinned.rsplit("@", 1)[1] != expected:
                        raise ValueError("Published native builder failed manifest digest verification")
                    status = "published"
        report.update(complete=True, pinned_image=pinned, digest=pinned.rsplit("@", 1)[1], status=status)
        write_report(output, report)
        return report
    except Exception as error:
        report["error"] = str(error)
        write_report(output, report)
        raise


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    parser.add_argument("repository")
    parser.add_argument("output", type=Path)
    parser.add_argument("--authfile", type=Path,
                        default=Path(os.environ.get("DOCKER_CONFIG", Path.home() / ".docker")) / "config.json")
    parser.add_argument("--architecture", choices=("amd64", "arm64"), default="arm64")
    args = parser.parse_args()
    result = prepare(args.source, args.repository, args.output, args.authfile, args.architecture)
    print(result["pinned_image"])
