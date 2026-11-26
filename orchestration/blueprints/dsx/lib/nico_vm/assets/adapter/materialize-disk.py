#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Copy the single disk from a verified vm image export without extracting paths."""
import json
import os
from pathlib import Path
import re
import sys
import tarfile
import tempfile


def materialize(archive, destination):
    destination.parent.mkdir(parents=True, exist_ok=True)
    temporary = None
    try:
        with tarfile.open(archive, "r|gz") as bundle:
            entry = bundle.next()
            if entry is None or entry.name != "manifest.json" or not entry.isfile() or entry.size > 1024 * 1024:
                raise ValueError("VM export requires a bounded manifest")
            manifest = json.load(bundle.extractfile(entry))
            layers = manifest.get("layers", [])
            if manifest.get("schema") != "vm.image/v2" or len(layers) != 1:
                raise ValueError("VM export must contain one flattened image layer")
            layer = layers[0]
            digest = manifest.get("topHash", "")
            if not re.fullmatch(r"sha256:[a-f0-9]{64}", digest) or layer.get("hash") != digest:
                raise ValueError("VM export has an invalid image identity")
            expected = "layers/" + digest.removeprefix("sha256:") + "/disk.qcow2"
            disk = layer.get("disk", {})
            if disk.get("name") != expected or disk.get("format") != "qcow2":
                raise ValueError("VM export disk path or format is invalid")
            entry = bundle.next()
            if entry is None or entry.name != expected or not entry.isfile() or entry.size != disk.get("sizeBytes"):
                raise ValueError("VM export disk is missing or has an unexpected size")
            with tempfile.NamedTemporaryFile(dir=destination.parent, prefix=".disk-", delete=False) as output:
                temporary = Path(output.name)
                source = bundle.extractfile(entry)
                size = 0
                while block := source.read(1024 * 1024):
                    size += len(block)
                    if block.strip(b"\0"):
                        output.write(block)
                    else:
                        output.seek(len(block), os.SEEK_CUR)
                output.truncate(size)
                if size != entry.size:
                    raise ValueError("VM export disk is truncated")
            if bundle.next() is not None:
                raise ValueError("VM export has unexpected additional entries")
        temporary.replace(destination)
        temporary = None
    finally:
        if temporary is not None:
            temporary.unlink(missing_ok=True)


if __name__ == "__main__":
    materialize(Path(sys.argv[1]), Path(sys.argv[2]))
