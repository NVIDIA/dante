#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Stage native AMD64 recipes without changing the pinned upstream checkout."""
import pathlib
import sys


def stage(source: pathlib.Path, destination: pathlib.Path) -> None:
    replacements = {
        "carbide-fmds": {"target/aarch64-unknown-linux-gnu/": "target/x86_64-unknown-linux-gnu/"},
        "forge-dhcp-server": {"target/aarch64-unknown-linux-gnu/": "target/x86_64-unknown-linux-gnu/", "--platform=linux/arm64": "--platform=linux/amd64"},
        "otelcol-contrib": {"GOARCH=arm64": "GOARCH=amd64", "/lib/aarch64-linux-gnu/": "/lib/x86_64-linux-gnu/"},
        "transceiver-exporter": {"linux-arm64.tar.gz": "linux-amd64.tar.gz", "--platform=linux/arm64": "--platform=linux/amd64"},
    }
    for service, substitutions in replacements.items():
        text = (source / "bluefield" / "containers" / service / "Dockerfile").read_text()
        for original, replacement in substitutions.items():
            if original not in text:
                raise ValueError(f"{service}: expected upstream architecture selector {original!r} is missing")
            text = text.replace(original, replacement)
        target = destination / service / "Dockerfile"
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(text)


if __name__ == "__main__":
    stage(pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2]))
