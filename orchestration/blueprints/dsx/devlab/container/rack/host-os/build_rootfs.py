#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Build the pinned upstream ARM64 discovery filesystem from a verified Scout deb.

Run on an ARM64 Docker daemon. mkosi runs in a disposable privileged container
with a new cache; the sole host bind mount is the new output directory.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
INPUTS = ("Dockerfile.scout-rootfs", "build-scout-rootfs", "prefetch-scout-packages.py")


def sha256(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def build(package, package_sha256, revision, destination):
    if not re.fullmatch(r"[0-9a-f]{40}", revision):
        raise ValueError("NICo revision must be a full immutable Git commit")
    if not re.fullmatch(r"[0-9a-f]{64}", package_sha256):
        raise ValueError("Scout package must have an expected SHA-256 digest")
    if not package.is_file() or package.is_symlink() or sha256(package) != package_sha256:
        raise ValueError("Scout package differs from the selected source build")
    # Refuse an existing directory so neither a previous image nor its evidence
    # can be replaced by a partial build. Keep logs if the build fails.
    destination.mkdir(parents=True, exist_ok=False)
    with tempfile.TemporaryDirectory(prefix="scout-context-", dir=destination.parent) as tmp:
        context = Path(tmp)
        hashes = {}
        for name in INPUTS:
            source = HERE / name
            if not source.is_file() or source.is_symlink():
                raise ValueError(f"expected a regular build input: {source}")
            target = context / ("Dockerfile" if name.startswith("Dockerfile") else name)
            shutil.copyfile(source, target)
            hashes[name] = sha256(target)
        shutil.copyfile(package, context / "forge-scout.deb")
        if sha256(context / "forge-scout.deb") != package_sha256:
            raise ValueError("Scout package changed while staging")
        metadata = destination / "buildkit.json"
        image_id = destination / "builder-image-id"
        env = {**os.environ, "BUILDX_METADATA_PROVENANCE": "max"}
        with (destination / "builder.log").open("wb") as log:
            subprocess.run([
                "docker", "buildx", "build", "--platform", "linux/arm64", "--no-cache",
                *(["--label", "io.dsx.devlab.scout-builder=" + os.environ["BUILDX_BUILDER"]]
                   if os.environ.get("BUILDX_BUILDER") else []),
                "--load", "--iidfile", str(image_id), "--metadata-file", str(metadata),
                "--build-arg", f"NICO_REVISION={revision}",
                "--build-arg", f"SCOUT_PACKAGE_SHA256={package_sha256}", str(context),
            ], env=env, stdout=log, stderr=subprocess.STDOUT, check=True)
        image = image_id.read_text().strip()
        if not re.fullmatch(r"sha256:[0-9a-f]{64}", image):
            raise ValueError("Docker did not return an immutable builder image ID")
        with (destination / "rootfs.log").open("wb") as log:
            subprocess.run([
                "docker", "run", "--rm", "--privileged", "--platform", "linux/arm64",
                "--mount", f"type=bind,source={destination},target=/out", image,
            ], stdout=log, stderr=subprocess.STDOUT, check=True)
    if (destination / "nico-revision").read_text().strip() != revision:
        raise ValueError("rootfs builder used another NICo revision")
    squashfs = destination / "scout.squashfs"
    actual = sha256(squashfs)
    if (destination / "SHA256SUMS").read_text().split() != [actual, "scout.squashfs"]:
        raise ValueError("exported discovery rootfs failed its digest check")
    receipt = {
        "role": "host-os-discovery", "architecture": "aarch64",
        "nicoRepository": "https://github.com/dsx-ai-factory/infra-controller.git",
        "nicoRevision": revision,
        "mkosiRevision": (destination / "mkosi-revision").read_text().strip(),
        "scoutPackageSHA256": package_sha256,
        "scoutBinarySHA256": (destination / "scout-binary.sha256").read_text().split()[0],
        "squashfsSHA256": actual, "builderImage": image,
        "builderPackagesSHA256": sha256(destination / "builder-packages.tsv"),
        "rootfsPackagesSHA256": sha256(destination / "rootfs-packages.txt"),
        "inputs": hashes, "builderScriptSHA256": sha256(Path(__file__)),
        "buildkit": json.loads(metadata.read_bytes()),
    }
    (destination / "receipt.json").write_text(json.dumps(receipt, indent=2) + "\n")
    return receipt


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--package", required=True, type=Path)
    cli.add_argument("--package-sha256", required=True)
    cli.add_argument("--nico-revision", required=True)
    cli.add_argument("--output", required=True, type=Path)
    args = cli.parse_args()
    print(json.dumps(build(args.package, args.package_sha256, args.nico_revision,
                           args.output.resolve()), indent=2))
