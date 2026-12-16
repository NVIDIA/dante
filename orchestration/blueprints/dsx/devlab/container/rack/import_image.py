#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Import a pinned rack image into the local Incus project and verify its identity."""
import argparse
import json
from pathlib import Path
import re
import subprocess
import tarfile

from build import ROLES, digest


def verify(directory, role, fingerprint):
    if not re.fullmatch(r"[0-9a-f]{64}", fingerprint):
        raise ValueError("expected a full SHA-256 Incus fingerprint")
    receipt = json.loads((directory / "receipt.json").read_bytes())
    metadata = directory / "meta.tar"
    rootfs = directory / ("rootfs.tar.zst" if role == "host-os" else "rootfs.tar.gz")
    if (receipt["fingerprint"] != fingerprint or digest(metadata, rootfs) != fingerprint
            or receipt["architecture"] != "aarch64"):
        raise ValueError("image contents or role differ from the selected build")
    with tarfile.open(metadata) as archive:
        entry = archive.getmember("metadata.yaml")
        if not entry.isfile() or entry.size > 65536:
            raise ValueError("invalid Incus metadata")
        doc = json.load(archive.extractfile(entry))
    properties = doc["properties"]
    if doc["architecture"] != "aarch64" or properties["dsx.role"] != role:
        raise ValueError("Incus metadata differs from the selected build")
    if role == "host-os":
        if (receipt["properties"] != properties
                or not all(re.fullmatch(r"[0-9a-f]{64}", properties.get(key, ""))
                           for key in ("dsx.scout.sha256", "dsx.source.squashfs.sha256"))
                or not re.fullmatch(r"[0-9a-f]{40}", properties.get("dsx.nico.revision", ""))):
            raise ValueError("invalid upstream Scout provenance")
    elif (receipt["role"] != role or properties["dsx.rootfs.sha256"] != receipt["rootfsSHA256"]
          or receipt["rootfsSHA256"] != digest(rootfs) or receipt["metadataSHA256"] != digest(metadata)
          or receipt["packagesSHA256"] != digest(directory / "packages.tsv")):
        raise ValueError("image contents or role differ from the selected build")
    return metadata, rootfs, properties


def install(directory, project, role, fingerprint, *, sudo=False, track_import=False):
    metadata, rootfs, properties = verify(directory, role, fingerprint)
    client = (["sudo", "-n"] if sudo else []) + ["incus", "--project", project, "image"]

    def installed():
        images = json.loads(subprocess.check_output([*client, "list", fingerprint, "--format=json"]))
        return next((image for image in images if image["fingerprint"] == fingerprint), None)

    image = installed()
    if image is None:
        if track_import:
            (directory / "owned-import").write_text(fingerprint)
        imported = subprocess.run([*client, "import", str(metadata), str(rootfs)])
        # Concurrent deploys may have imported the same content.
        image = installed()
        if image is None:
            imported.check_returncode()
            raise RuntimeError("Incus did not return the imported fingerprint")
    if (image["type"] != "container" or image["architecture"] != "aarch64"
            or any(image["properties"].get(key) != value for key, value in properties.items())):
        raise ValueError("imported Incus image differs from the rack role")
    return {"project": project, "role": role, "fingerprint": fingerprint}


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("directory", type=Path)
    cli.add_argument("--project", required=True)
    cli.add_argument("--role", choices=(*ROLES, "host-os"), required=True)
    cli.add_argument("--fingerprint", required=True)
    args = cli.parse_args()
    print(json.dumps(install(args.directory, args.project, args.role, args.fingerprint)))
