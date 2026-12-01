#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Stage the Mirage pod executable and build its OCI image without the orchestration tree."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
DSX = HERE.parents[3]
ORCHESTRATION = DSX.parents[1]

# The map is explicit so an additional file in a shared package triggers review.
PACKAGES = {
    "cmd/dsx-scout": ("mirage/container/scout", "main.go simulator.go"),
    "pkg/dsx/mirage/supervisor": ("lib/mirage/supervisor", "supervisor.go"),
    "pkg/dsx/mirage/simproxy": ("lib/mirage/simproxy", "chassis_power.go dpf_image.go dpf_pki.go expand.go firmware.go nmxc.go proxy.go"),
    "pkg/dsx/mirage/simscout": ("lib/mirage/simscout", "agent.go boot.go config.go dpu.go nodes.go probe.go rpc.go runtime.go server.go store.go validation.go"),
    "pkg/dsx/nico/reflection": ("lib/nico/reflection", "reflection.go"),
    "pkg/dsx/simulatorruntime": ("lib/simulatorruntime", "runtime.go"),
    "pkg/dsx/stratumsim/api": ("lib/stratumsim/api", "client.go dataset.go projection.go types.go"),
}


def stage(context):
    inputs = {"Dockerfile": HERE / "Dockerfile", "go.mod": HERE / "go.mod.in",
              "go.sum": HERE / "go.sum", "LICENSE": ORCHESTRATION.parent / "LICENSE"}
    for dest, (directory, files) in PACKAGES.items():
        candidates = {p.name for p in (DSX / directory).glob("*.go") if not p.name.endswith("_test.go")}
        if candidates != set(files.split()):
            raise ValueError(f"review source changes to {directory}: {candidates ^ set(files.split())}")
        for filename in files.split():
            inputs[f"{dest}/{filename}"] = DSX / directory / filename
    inputs["pkg/dsx/stratumsim/api/hardware.go"] = DSX / "mirage/container/inventory/hardware.go"
    hashes = {}
    for name, source in inputs.items():
        if source.is_symlink():
            raise ValueError(f"expected regular source file: {source}")
        target = context / name
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(source, target)
        hashes[name] = hashlib.sha256(target.read_bytes()).hexdigest()
    return hashes


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--tag", required=True)
    cli.add_argument("--receipt", type=Path, required=True)
    args = cli.parse_args()
    with tempfile.TemporaryDirectory() as tmp:
        work = Path(tmp)
        inputs = stage(work / "context")
        metadata = work / "build.json"
        subprocess.run(["docker", "buildx", "build", "--platform", "linux/arm64", "--no-cache",
                        "--load", "--tag", args.tag, "--metadata-file", str(metadata), str(work / "context")],
                       env={**os.environ, "BUILDX_METADATA_PROVENANCE": "max"}, check=True)
        args.receipt.write_text(json.dumps({"inputs": inputs, "build": json.loads(metadata.read_bytes())}, indent=2) + "\n")
