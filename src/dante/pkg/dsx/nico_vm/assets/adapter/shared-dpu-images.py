#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Reuse verified ARM DPU disks while building a native AMD64 host profile."""
import json
import os
from pathlib import Path
import re
import subprocess
import sys

import yaml

TAGS = {"dpu-os": "nico-local-dpf/dpu-os", "dpu-target": "nico-local-dpf/dpu-target"}


def restore(source, images, run=subprocess.run):
    if set(images) != set(TAGS) or os.environ.get("NICO_LOCAL_IMAGE_ARCH") != "amd64":
        raise ValueError("Shared DPU images require a complete pair for an AMD64 host")
    vm = [os.environ["VM_BIN"], "--state-dir", os.environ["VM_STATE_DIR"]]
    for name, tag in TAGS.items():
        reference = images[name]
        if not re.fullmatch(r"nvcr\.io/[a-z0-9_./-]+@sha256:[a-f0-9]{64}", reference):
            raise ValueError("Shared DPU image must be an immutable NGC reference")
        run(vm + ["image", "pull", reference, "--tag", tag], check=True)
        metadata = json.loads(run(vm + ["image", "inspect", reference], check=True,
                                  capture_output=True, text=True).stdout)
        if metadata.get("arch") not in ("aarch64", "arm64") or metadata.get("manifest_digest") != reference.rsplit("@", 1)[1]:
            raise ValueError("Shared DPU disk does not match its verified ARM64 identity")
    # stack build must consume the pulled DPU disks without evaluating their
    # original ARM provisioning recipes on this AMD64 machine.
    path = Path(source) / "examples/nico-local-dpf/vm.yaml"
    stack = yaml.safe_load(path.read_text())
    for machine in stack["vms"].values():
        image = machine.get("image")
        if isinstance(image, dict) and image.get("tag") in TAGS.values():
            machine["image"] = image["tag"]
    path.write_text(yaml.safe_dump(stack, sort_keys=False))


if __name__ == "__main__":
    restore(Path(sys.argv[1]), json.loads(os.environ["DANTE_VM_SHARED_DPU_IMAGES_JSON"]))
