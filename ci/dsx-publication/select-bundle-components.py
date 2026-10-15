#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Resolve dispatch checkboxes before fetching publisher history or reserving a tag."""

import importlib.util
import json
import os
from pathlib import Path
import sys


spec = importlib.util.spec_from_file_location("partial_bundle", Path(__file__).with_name("partial-bundle.py"))
partial = importlib.util.module_from_spec(spec)
spec.loader.exec_module(partial)


def resolve(inputs):
    if not isinstance(inputs, dict):
        raise ValueError("Component inputs must be an object")
    selected = []
    for component in partial.COMPONENTS:
        name = component.replace("-", "_")
        value = inputs.get(name)
        if type(value) is not bool:
            raise ValueError(f"{name} must be a boolean checkbox value")
        if value:
            selected.append(component)
    if not selected:
        raise ValueError("Select at least one component checkbox; leave all checked for a full build")
    full = len(selected) == len(partial.COMPONENTS)
    return {"components": "all" if full else ",".join(sorted(selected)),
            "fetch_depth": "1" if full else "0"}


def main():
    result = resolve(json.loads(os.environ["DSX_COMPONENT_INPUTS"]))
    with open(os.environ["GITHUB_OUTPUT"], "a") as stream:
        for name, value in result.items():
            stream.write(f"{name}={value}\n")
    print("Selected components: " + result["components"])


if __name__ == "__main__":
    try:
        main()
    except (KeyError, ValueError) as error:
        print(f"Bundle component selection: {error}", file=sys.stderr)
        sys.exit(2)
