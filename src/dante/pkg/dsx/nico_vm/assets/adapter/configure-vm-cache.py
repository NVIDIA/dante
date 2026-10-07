#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Adapt copied NICo recipes to vmctl's portable artifact cache contract."""
import json
import os
from pathlib import Path
import re
import sys
import tempfile
import yaml


def configure_project(state):
    state.mkdir(parents=True, exist_ok=True, mode=0o700)
    path = state / ".vm.cfg"
    config = yaml.safe_load(path.read_text()) if path.exists() else {}
    if config is None:
        config = {}
    if not isinstance(config, dict):
        raise ValueError("vmctl project configuration must be a mapping")
    config["artifact-registry"] = os.environ.get("DANTE_VM_ARTIFACT_REGISTRY", "")
    publish = os.environ.get("DANTE_VM_ARTIFACT_PUBLISH", "false")
    if publish not in ("true", "false"):
        raise ValueError("artifact publication must be true or false")
    config["artifact-publish"] = publish == "true"
    tag = os.environ.get("DANTE_VM_ARTIFACT_TAG", "")
    if tag and (not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}", tag) or not config["artifact-registry"]):
        raise ValueError("artifact tag requires a valid OCI tag and artifact registry")
    if tag and config["artifact-publish"]:
        raise ValueError("published artifact bundles are read-only")
    if tag:
        config["artifact-tag"] = tag
    else:
        config.pop("artifact-tag", None)
    with tempfile.NamedTemporaryFile(mode="w", dir=state, prefix=".vm.cfg-", delete=False) as output:
        temporary = Path(output.name)
        yaml.safe_dump(config, output, sort_keys=False)
    try:
        temporary.replace(path)
    finally:
        temporary.unlink(missing_ok=True)


def configure_recipe(recipe):
    text = recipe.read_text()
    # These pinned recipes use literal relative paths for external files and
    # scripts. Variable-valued binaries are hashed by vmctl from PKR_VAR/--arg.
    inputs = set(re.findall(r'^\s*(?:source|script)\s*=\s*"(\.\./[^"\n]+)"', text, re.M))
    inputs.update(re.findall(r'"(/usr/share/[^"\n]+\.fd)"', text))
    inputs = sorted(inputs)
    for relative in inputs:
        if "${" in relative:
            raise ValueError("dynamic external recipe input requires an explicit cache declaration")
    existing = re.search(r'vm_cache_inputs\s*=\s*jsonencode\((\[[^\]]*\])\)', text)
    if existing:
        inputs = sorted(set(inputs + json.loads(existing.group(1))))
        text = text[:existing.start(1)] + json.dumps(inputs) + text[existing.end(1):]
    elif "vm_cache_inputs" not in text:
        text += "\nlocals {\n  vm_cache_inputs = jsonencode(" + json.dumps(inputs) + ")\n}\n"
    else:
        raise ValueError("vm_cache_inputs must be a literal list of paths")
    if re.search(r'^\s*variable\s+"ubuntu_image_checksum"\s*\{', text, re.M):
        if not re.search(r'^\s*vm_cache_remote_inputs\s*=', text, re.M):
            text += '\nlocals {\n  vm_cache_remote_inputs = jsonencode([var.ubuntu_image_checksum])\n}\n'
    if "vm_ssh_identity" not in text:
        text += '\nlocals {\n  vm_ssh_identity = "instance"\n}\n'
    # Remove build-time authorization only in the final SSH command, so Packer
    # can finish provisioning and request shutdown before the connection closes.
    text = re.sub(r'shutdown_command\s*=\s*"sudo shutdown -P now"',
                  'shutdown_command = "sudo sh -c \'rm -f /home/vm/.ssh/authorized_keys; shutdown -P now\'"', text)
    recipe.write_text(text)


def configure(source, state, profile):
    configure_project(state)
    if profile == "legacy":
        directories = ["examples/nico-local/" + name for name in
                       ("node", "node-arm64", "bmc", "dpu", "dpu-target", "blank-host")]
    elif profile == "dpf":
        directories = ["library/roots/" + name + "/build" for name in
                       ("ubuntu-24.04-arm64", "ubuntu-26.04-arm64", "ubuntu-26.04-amd64")]
        directories += ["library/network/tor/" + arch + "/build" for arch in ("amd64", "arm64")]
        directories += ["library/dpu/build", "examples/nico-local/bmc"]
        directories += ["examples/nico-local-dpf/" + name for name in
                        ("fabric", "host-os", "host", "dpu", "dpu-target")]
        # The DPF image replaces the root image's first-boot hook. Keep its
        # shared authorization step before running any topology-specific work.
        dpu = source / "examples/nico-local-dpf/dpu/Image.pkr.hcl"
        text = dpu.read_text()
        hook = "      /usr/local/libexec/vm-library-authorize-key\n"
        marker = "      . /etc/vm/environment\n"
        if hook not in text:
            if text.count(marker) != 1:
                raise ValueError("DPF first-boot environment contract changed")
            dpu.write_text(text.replace(marker, marker + hook))
    else:
        raise ValueError("unknown NICo image profile")
    for directory in directories:
        configure_recipe(source / directory / "Image.pkr.hcl")


if __name__ == "__main__":
    configure(Path(sys.argv[1]), Path(sys.argv[2]), sys.argv[3])
