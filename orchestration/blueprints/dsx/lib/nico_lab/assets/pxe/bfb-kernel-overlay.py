#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Pin the two physical ARM boot kernels without changing tracked recipes."""

import configparser
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile


def main():
    root = Path(sys.argv[1]).resolve()
    version = sys.argv[2]
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+-[0-9]+-nvidia-64k", version):
        raise ValueError("invalid explicit NVIDIA 64K kernel ABI")
    meta = "linux-nvidia-64k-hwe-24.04"
    outputs = {}
    provenance = {}
    for profile, output_name in (("scout-oss-aarch64", "scout"), ("scout-loader-aarch64", "loader")):
        relative = f"pxe/mkosi.profiles/{profile}/mkosi.conf"
        source = root / relative
        current = root
        for component in Path(relative).parts:
            current /= component
            if current.is_symlink():
                raise ValueError(f"kernel profile must not use a symlink: {relative}")
        original = subprocess.check_output(["git", "-C", str(root), "show", "HEAD:" + relative])
        if source.read_bytes() != original:
            raise ValueError(f"kernel profile has uncommitted changes: {relative}")
        subprocess.run(["git", "-C", str(root), "diff", "--cached", "--quiet", "--", relative], check=True)
        parsed = configparser.ConfigParser(interpolation=None)
        parsed.read_string(original.decode())
        expected = {
            ("Distribution", "Distribution"): "ubuntu",
            ("Distribution", "Release"): "noble",
            ("Distribution", "Architecture"): "arm64",
            ("Output", "Output"): output_name,
        }
        if any(parsed.get(section, key, fallback="") != value for (section, key), value in expected.items()):
            raise ValueError(f"unsupported physical ARM kernel profile: {relative}")
        packages = parsed.get("Content", "Packages", fallback="").split()
        if [package for package in packages if package.startswith("linux-")] != [meta]:
            raise ValueError(f"kernel profile must contain exactly the expected moving kernel meta-package: {relative}")

        lines = original.splitlines(keepends=True)
        indices = [index for index, line in enumerate(lines) if line.strip() == meta.encode()]
        if len(indices) != 1:
            raise ValueError(f"kernel meta-package line is not uniquely recognized: {relative}")
        index = indices[0]
        line = lines[index]
        indent = line[:len(line) - len(line.lstrip())]
        newline = b"\r\n" if line.endswith(b"\r\n") else b"\n"
        lines[index] = indent + f"linux-image-{version}".encode() + newline + indent + f"linux-headers-{version}".encode() + newline
        generated = b"".join(lines)
        outputs[profile + ".mkosi.conf"] = generated
        provenance[relative] = {
            "source_sha256": hashlib.sha256(original).hexdigest(),
            "generated_sha256": hashlib.sha256(generated).hexdigest(),
        }

    # Validate both tracked recipes before writing any generated configuration.
    directory = root / "target/dante-pxe/bfb-kernel-overlay" / version
    current = root
    for component in directory.relative_to(root).parts:
        current /= component
        if current.is_symlink():
            raise ValueError("kernel overlay output must not use a symlink")
    directory.mkdir(parents=True, exist_ok=True)
    metadata = {
        "recipe_version": 1,
        "kernel_version": version,
        "source_revision": subprocess.check_output(["git", "-C", str(root), "rev-parse", "HEAD"]).decode().strip(),
        "profiles": provenance,
    }
    outputs["metadata.json"] = (json.dumps(metadata, indent=2, sort_keys=True) + "\n").encode()
    for name, contents in outputs.items():
        with tempfile.NamedTemporaryFile(dir=directory, delete=False) as output:
            output.write(contents)
            temporary = Path(output.name)
        temporary.chmod(0o444)
        os.replace(temporary, directory / name)
    print(directory)


try:
    main()
except (OSError, ValueError, configparser.Error, subprocess.CalledProcessError) as error:
    print(f"BFB kernel override rejected: {error}", file=sys.stderr)
    sys.exit(1)
