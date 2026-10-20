#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Prepare the pinned NICo PXE compiler recipe without changing its checkout."""

import argparse
from pathlib import Path
import re


def prepare(content):
    # Cross binutils creates this directory on ARM. Native AMD packages do not
    # promise it, although the same GCC linker-selection path is configured.
    pattern = r"(?m)^([ \t]*)ln -sf /usr/bin/ld\.lld /usr/x86_64-linux-gnu/bin/ld\.lld;[ \t]*\\$"
    matches = list(re.finditer(pattern, content))
    if len(matches) != 1:
        raise ValueError("Unsupported PXE linker setup; review the selected NICo source recipe")
    match = matches[0]
    directory = match[1] + "mkdir -p /usr/x86_64-linux-gnu/bin; \\\n"
    if content[:match.start()].endswith(directory):
        return content
    return content[:match.start()] + directory + content[match.start():]


def write_recipe(source, output):
    source, output = Path(source), Path(output)
    if source.resolve() == output.resolve():
        raise ValueError("PXE builder output must preserve the original source recipe")
    prepared = prepare(source.read_text())
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text(prepared)
    return output


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    parser.add_argument("output", type=Path)
    arguments = parser.parse_args()
    write_recipe(arguments.source, arguments.output)
