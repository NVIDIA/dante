#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Restore a complete host-specific NICo disk bundle without running its Packer recipes."""
import copy
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

import yaml


TAGS = {
    "host-blank": "nico-local-dpf/host",
    "host-os": "nico-local-dpf/host-os",
    "dpu-target": "nico-local-dpf/dpu-target",
    "dpu-os": "nico-local-dpf/dpu-os",
    "fabric": "nico-local-dpf/fabric:latest",
    "bmc-arm64": "nico-local/bmc-aarch64",
}


def tags_for(architecture, bfb_mode="repository"):
    if architecture not in ("amd64", "arm64"):
        raise ValueError("published NICo VM images require an AMD64 or ARM64 host")
    tags = dict(TAGS)
    if bfb_mode not in ("repository", "stock-rshim"):
        raise ValueError("unsupported published VM provisioning mode: " + bfb_mode)
    if bfb_mode == "stock-rshim":
        if architecture != "arm64":
            raise ValueError("stock-BFB VM catalogs require ARM64")
        tags.pop("dpu-os")
    if architecture == "amd64":
        tags.pop("bmc-arm64")
        tags["bmc-amd64"] = "nico-local/bmc-x86_64"
    return tags


def selection(raw, architecture, bfb_mode="repository"):
    images = json.loads(raw)
    tags = tags_for(architecture, bfb_mode)
    if not isinstance(images, dict) or set(images) != set(tags):
        raise ValueError("published NICo VM images must contain the complete " + bfb_mode
                         + " catalog; stock-rshim requires five images without dpu-os, repository requires six")
    for reference in images.values():
        if not isinstance(reference, str) or not re.fullmatch(
                r"nvcr\.io/[a-z0-9]+(?:[._-][a-z0-9]+)*(?:/[a-z0-9]+(?:[._-][a-z0-9]+)*)+@sha256:[0-9a-f]{64}", reference):
            raise ValueError("published NICo VM images must use immutable NGC digest references")
    return images


def prepared_stack(stack, architecture="arm64", bfb_mode="repository"):
    result = copy.deepcopy(stack)
    if result.get("version") != "0.6" or not result.get("name") or not result.get("vms"):
        raise ValueError("published NICo VM images require a native stack version 0.6")
    for machine in result["vms"].values():
        image = machine.get("image")
        tag = image.get("tag") if isinstance(image, dict) else image
        if tag not in tags_for(architecture, bfb_mode).values():
            raise ValueError("stack image is outside the published NICo VM catalog: " + str(tag))
        machine["image"] = tag
    return result


def verify_rshim_bmc(image, recipe):
    """Reject legacy BMC disks, even if manually placed into a five-image map."""
    inputs = image.get("build_input", {}).get("manifest", {}).get("inputs", [])
    recorded = {(item.get("path"), item.get("hash")) for item in inputs if item.get("kind") == "file"}
    for name in ("dante-rshim-bmc-proxy", "run-rshim-proxy.sh",
                 "vm-nico-rshim-proxy.service", "first-boot.sh",
                 "rshim/install-bmc-rshim.sh", "rshim/stock-bfb.json"):
        digest = "sha256:" + hashlib.sha256((recipe / name).read_bytes()).hexdigest()
        if (name, digest) not in recorded:
            raise ValueError("published BMC does not match the selected RShim installation inputs: "
                             + name + "; rebuild and republish the stock-rshim BMC")


def restore(source, runtime, images, architecture="arm64", bfb_mode="repository"):
    stack_path = source / "examples/nico-local-dpf/vm.yaml"
    tags = tags_for(architecture, bfb_mode)
    stack = prepared_stack(yaml.safe_load(stack_path.read_text()), architecture, bfb_mode)
    vm = [os.environ["VM_BIN"], "--state-dir", os.environ["VM_STATE_DIR"]]
    for name, tag in tags.items():
        subprocess.run(vm + ["image", "pull", images[name], "--tag", tag], check=True)
    catalog = json.loads(subprocess.check_output(vm + ["image", "list", "--json"], text=True))
    current = {image["tag"]: image for image in catalog if image.get("current")}
    for name, tag in tags.items():
        image = current.get(tag, {})
        expected = "aarch64" if name in ("dpu-os", "dpu-target") or architecture == "arm64" else "x86_64"
        if image.get("arch") != expected or not image.get("managed"):
            raise ValueError("published NICo image has the wrong guest architecture: " + tag)
    if bfb_mode == "stock-rshim":
        verify_rshim_bmc(current[tags["bmc-arm64"]], source / "examples/nico-local/bmc")
    # Keep the original stack name and native devices. Only remove disk recipes,
    # so vm stack build prepares device/firmware packages without rebuilding VMs.
    with tempfile.NamedTemporaryFile(mode="w", prefix=".bundle-vm-", suffix=".yaml",
                                     dir=stack_path.parent, delete=False) as output:
        temporary = Path(output.name)
        yaml.safe_dump(stack, output, sort_keys=False)
    try:
        subprocess.run(vm + ["stack", "build", "-f", str(temporary)], check=True)
    finally:
        temporary.unlink(missing_ok=True)
    for name in ("dpu", "host"):
        output = runtime / "inputs" / (name + "-image.vmi")
        output.unlink(missing_ok=True)
        if name == "dpu" and bfb_mode == "stock-rshim":
            continue
        subprocess.run(vm + ["image", "export", "--flatten", "nico-local-dpf/" + name + "-os",
                             "--output", str(output)], check=True)
    subprocess.run([sys.executable, str(source / "dante/deployment_stack.py"),
                    str(stack_path), str(stack_path.with_name("deploy-vm.yaml"))], check=True)


if __name__ == "__main__":
    mode = os.environ.get("DANTE_DPF_BFB_MODE", "repository")
    selected = selection(os.environ["DANTE_VM_IMAGES_JSON"], os.environ["NICO_LOCAL_IMAGE_ARCH"], mode)
    restore(Path(sys.argv[1]), Path(sys.argv[2]), selected, os.environ["NICO_LOCAL_IMAGE_ARCH"], mode)
