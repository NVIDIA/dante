#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Stage verified Scout and NICo container inputs for the standalone VM tasks."""
import argparse
import importlib.util
import os
from pathlib import Path
import re
import struct
import subprocess
import yaml

HERE = Path(__file__).resolve().parent
SPEC = importlib.util.spec_from_file_location("prepare_vm_bundle", HERE / "prepare-bundle.py")
PREPARE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(PREPARE)
SPEC = importlib.util.spec_from_file_location("vm_artifacts", HERE / "vmctl-artifacts.py")
ARTIFACTS = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(ARTIFACTS)


def stage(root, repository, tag, authfile, run=subprocess.run, registry=None):
    root = Path(root).resolve()
    config = yaml.safe_load((root / "bundle.yaml").read_text())
    task = config["tasks"]["build-nico-vm-images"]
    architecture = task.get("architecture", "arm64")
    profile = PREPARE.published_profile(root, repository, tag, task["image_tag"])
    scout_profile = (PREPARE.published_profile(root, repository, tag, task["image_tag"], os.environ["DSX_ARM_IMAGES_REPORT"])
                     if architecture == "amd64" else profile)
    # Only this disposable build's source checkout may receive extracted files.
    source = root / "build/bundle/source"
    scout = source / "target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout"
    if Path(task["scout_binary_path"]) != scout or task["registry"] != "127.0.0.1:5000/dsx-build":
        raise ValueError("VM staging requires the prepared source path and local build registry")
    registry = registry or ARTIFACTS.Registry(authfile)
    pinned = {}
    keys = ["nico", "nico-dpf-build-artifacts"] + (["boot-artifacts-x86_64"] if architecture == "amd64" else [])
    for key in keys:
        selected_profile = scout_profile if key == "nico-dpf-build-artifacts" else profile
        entries = [image for image in selected_profile["images"] if image.get("key") == key]
        if len(entries) != 1:
            raise ValueError("Missing unique VM build input: " + key)
        entry = entries[0]
        reference, digest = entry["reference"], entry["digest"]
        if (not reference.startswith(repository + "/") or not re.fullmatch(r"sha256:[0-9a-f]{64}", digest)
                or registry.resolve(reference) != digest):
            raise ValueError("VM build input digest differs from completed publication: " + key)
        pinned[key] = reference.rsplit(":", 1)[0] + "@" + digest
    # All-cached container publication may never have needed a staging registry.
    existing = run(["docker", "container", "inspect", "dante-dsx-image-registry"], capture_output=True)
    if existing.returncode == 0:
        run(["docker", "start", "dante-dsx-image-registry"], check=True)
    else:
        run(["docker", "run", "-d", "--name", "dante-dsx-image-registry", "--restart", "unless-stopped",
             "-p", "127.0.0.1:5000:5000", "-v", "dante-dsx-image-registry:/var/lib/registry", "registry:2"], check=True)
    for key in ["nico"] + (["boot-artifacts-x86_64"] if architecture == "amd64" else []):
        ARTIFACTS.RETRY.run(["skopeo", "--override-os", "linux", "--override-arch", architecture, "copy", "--src-authfile", str(authfile),
             "--dest-no-creds", "--dest-tls-verify=false", "docker://" + pinned[key],
             "docker://" + task["registry"] + "/" + key + ":" + task["image_tag"]], runner=run, check=True)
    reference = pinned["nico-dpf-build-artifacts"]
    ARTIFACTS.RETRY.run(["docker", "pull", "--platform", "linux/arm64", reference], runner=run, check=True)
    actual = run(["docker", "image", "inspect", "--format", "{{.Os}}/{{.Architecture}}", reference],
                 capture_output=True, text=True, check=True).stdout.strip()
    if actual != "linux/arm64":
        raise ValueError("Published Scout container does not select Linux ARM64")
    container = run(["docker", "create", "--pull=never", "--platform", "linux/arm64", reference, "/bin/true"],
                    capture_output=True, text=True, check=True).stdout.strip()
    try:
        scout.parent.mkdir(parents=True, exist_ok=True)
        run(["docker", "cp", container + ":/release/forge-scout", str(scout)], check=True)
        with scout.open("rb") as stream:
            header = stream.read(20)
        if (scout.is_symlink() or len(header) != 20 or header[:6] != b"\x7fELF\x02\x01"
                or struct.unpack_from("<H", header, 18)[0] != 183):
            raise ValueError("Published Scout is not an ARM64 ELF executable")
        scout.chmod(0o755)
    finally:
        run(["docker", "rm", container], check=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for field in ("root", "repository", "tag", "authfile"):
        parser.add_argument(field)
    stage(**vars(parser.parse_args()))
