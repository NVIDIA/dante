#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Build an ARM64 Incus endpoint image from its explicitly listed source files."""
import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tarfile
import tempfile


ROOT = Path(__file__).resolve().parent
ENDPOINTS = ("power-shelf", "host-bmc", "dpu-bmc", "nvlink-switch-tray")
RUST_BMC_ROLES = ("host-bmc", "dpu-bmc", "power-shelf", "nvlink-switch-tray")
ROLES = (*ENDPOINTS, "dpu-os", "tenant-os")
INPUTS = ("Dockerfile", "configure-endpoint", "eth0.network", "devlab-endpoint@.service")


def digest(*paths):
    value = hashlib.sha256()
    for path in paths:
        with path.open("rb") as stream:
            for block in iter(lambda: stream.read(1024 * 1024), b""):
                value.update(block)
    return value.hexdigest()


def output(*args):
    return subprocess.check_output(args, text=True).strip()


def build(role, destination, bmc_image=None, publish=None, *, recipe_revision=None, created=None,
          worker_image=None, nvos_image=None, bmc_os_image=None):
    if role in ("host-bmc", "dpu-bmc") and not bmc_image:
        raise ValueError("select the pinned infra-controller BMC image with --bmc-image")
    if bmc_image and (role not in RUST_BMC_ROLES or
                      not re.fullmatch(r"[a-z0-9.:-]+/[a-z0-9._/-]+@sha256:[0-9a-f]{64}", bmc_image)):
        raise ValueError("BMC roles require a digest-pinned registry image")
    if role == "nvlink-switch-tray" and bmc_image and not nvos_image:
        raise ValueError("a native switch tray requires its local NVOS runtime image")
    if nvos_image and (role != "nvlink-switch-tray" or not bmc_image or
                       not re.fullmatch(r"[a-z0-9.:-]+/[a-z0-9._/-]+@sha256:[0-9a-f]{64}", nvos_image)):
        raise ValueError("NVOS requires a digest-pinned switch tray image source")
    if publish and not re.fullmatch(r"[a-z0-9.:-]+/[a-z0-9._/-]+:[\w.-]+", publish):
        raise ValueError("--publish requires a registry, repository and tag")
    if destination.exists():
        raise ValueError(f"output already exists: {destination}")
    destination.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=destination.parent) as tmp:
        work = Path(tmp)
        context = work / "context"
        context.mkdir()
        inputs = {}
        sources = {name: ROOT / "endpoint" / name for name in INPUTS}
        if role == "dpu-os":
            sources = {"Dockerfile": ROOT / role / "Dockerfile", "eth0.network": sources["eth0.network"]}
            for name in ("bootstrap-cloud-init.py", "start-provisioner.py", "bluefield.py", "bluefield.conf",
                         "devlab-bluefield.service", "devlab-nico-discovery.service"):
                sources[name] = ROOT / role / name
        if role == "tenant-os":
            sources = {"Dockerfile": ROOT / role / "Dockerfile.incus"}
        options = []
        if worker_image:
            if role != "dpu-os" or not re.fullmatch(r"[a-z0-9.:-]+/[a-z0-9._/-]+@sha256:[0-9a-f]{64}", worker_image):
                raise ValueError("worker tools require a digest-pinned Devlab parent")
            options += ["--build-arg", "WORKER_TOOLS=" + worker_image, "--build-arg", "INSTALL_WORKER_TOOLS=true"]
        if bmc_image:
            sources = {"Dockerfile": ROOT / "bmc-mock/Dockerfile",
                       "bmc-mock/bmc-mock.service": ROOT / "bmc-mock/bmc-mock.service",
                       "endpoint/eth0.network": ROOT / "endpoint/eth0.network"}
            options = ["--build-arg", f"BMC_MOCK_IMAGE={bmc_image}"]
        if bmc_os_image:
            if not bmc_image or not re.fullmatch(r"[a-z0-9.:-]+/[a-z0-9._/-]+@sha256:[0-9a-f]{64}", bmc_os_image):
                raise ValueError("BMC OS image requires a pinned package stage and a Rust BMC parent")
            options += ["--build-arg", "BMC_OS_IMAGE=" + bmc_os_image]
        if nvos_image:
            for filename in ("devlab-nvos.service", "devlab-nvos-ssh.service", "devlab-nvos-control.service", "configure-ssh"):
                name = "nvlink-switch-tray/" + filename
                sources[name] = ROOT / name
            options += ["--build-context", "nvlink-nvos=docker-image://" + nvos_image]
        for name, path in sources.items():
            if not path.is_file() or path.is_symlink():
                raise ValueError(f"invalid build input: {name}")
            (context / name).parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(path, context / name)
            inputs[name] = digest(context / name)
        # Archive the BuildKit rootfs before it acquires any running-container mounts.
        recipe = (context / "Dockerfile").read_text()
        platform = ["docker", "buildx", "build", "--platform", "linux/arm64"]
        archive_source = role
        published_image = None
        if publish:
            push_receipt = work / "published.json"
            subprocess.run([*platform, *options, "--target", role, "--tag", publish, "--push",
                            "--metadata-file", str(push_receipt), str(context)], check=True)
            manifest = json.loads(push_receipt.read_bytes())["containerimage.digest"]
            if not re.fullmatch(r"sha256:[0-9a-f]{64}", manifest):
                raise ValueError("missing published image digest")
            published_image = publish.rsplit(":", 1)[0] + "@" + manifest
            recipe = f"FROM {published_image} AS published-role\n"
            archive_source = "published-role"
        recipe += f"""
FROM {archive_source} AS archive
RUN --mount=from={archive_source},source=/,target=/image,ro mkdir /out && \\
    tar --numeric-owner --acls --xattrs --xattrs-include='*' -C /image -czf /out/rootfs.tar.gz . && \\
    cp /image/usr/share/devlab/packages.tsv /out/packages.tsv
FROM scratch AS incus-image
COPY --from=archive /out/ /
"""
        (context / "Dockerfile").write_text(recipe)
        artifacts = work / "image"
        provenance = work / "buildkit.json"
        build_options = [] if publish else options
        # The DPU OS uses snapshot-scoped APT caches for both registry and
        # local builds. BuildKit's no-cache mode bypasses those mounts.
        cache_options = [] if publish or bmc_image or role == "dpu-os" else ["--no-cache"]
        subprocess.run([*platform, *cache_options, "--target", "incus-image", *build_options, "--metadata-file", str(provenance),
                        "--output", f"type=local,dest={artifacts}", str(context)], check=True,
                       env={**os.environ, "BUILDX_METADATA_PROVENANCE": "max"})
        rootfs = artifacts / "rootfs.tar.gz"
        metadata = artifacts / "meta.tar"
        revision = recipe_revision or output("git", "-C", str(ROOT), "rev-parse", "HEAD")
        created = created if created is not None else int(output("git", "-C", str(ROOT), "show", "-s", "--format=%ct", "HEAD"))
        properties = {"os": "Ubuntu", "release": "noble", "dsx.role": role,
                      "dsx.rootfs.sha256": digest(rootfs)}
        if role == "tenant-os":
            properties.update(os="Debian", release="bookworm")
        if bmc_image:
            properties["dsx.bmc.image"] = bmc_image
        if nvos_image:
            properties["dsx.nvos.image"] = nvos_image
        if published_image:
            properties["dsx.oci.image"] = published_image
        doc = json.dumps({"architecture": "aarch64", "creation_date": created, "properties": properties}).encode()
        with tarfile.open(metadata, "w") as archive:
            entry = tarfile.TarInfo("metadata.yaml")
            entry.size = len(doc)
            archive.addfile(entry, io.BytesIO(doc))
        receipt = {"role": role, "architecture": "aarch64", "checkout": revision, "inputs": inputs,
                   "builderScriptSHA256": digest(Path(__file__)), "recipeSHA256": digest(context / "Dockerfile"),
                   "buildx": output("docker", "buildx", "version"), "buildkit": json.loads(provenance.read_bytes()),
                   "packagesSHA256": digest(artifacts / "packages.tsv"), "rootfsSHA256": properties["dsx.rootfs.sha256"],
                   "metadataSHA256": digest(metadata), "fingerprint": digest(metadata, rootfs)}
        if published_image:
            receipt["publishedImage"] = published_image
        if bmc_image:
            receipt["upstreamBMCImage"] = bmc_image
        if bmc_os_image:
            receipt["bmcOSImage"] = bmc_os_image
        if nvos_image:
            receipt["nvosImage"] = nvos_image
        (artifacts / "receipt.json").write_text(json.dumps(receipt, indent=2) + "\n")
        artifacts.rename(destination)


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("role", choices=ROLES)
    cli.add_argument("output", type=Path)
    cli.add_argument("--bmc-image", help="Spark registry's infra-controller bmc-mock image at its sha256 digest")
    cli.add_argument("--publish", help="Push the role image to this registry tag and package that exact digest for Incus")
    args = cli.parse_args()
    build(args.role, args.output.resolve(), args.bmc_image, args.publish)
