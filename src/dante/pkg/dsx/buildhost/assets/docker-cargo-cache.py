#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Apply Cargo cache recipes at the Docker boundary without editing source checkouts."""

import importlib.util
import os
import re
from pathlib import Path
import subprocess
import sys
import tempfile
import uuid


def load_recipes():
    installed = Path(__file__).with_name("cargo-cache.py")
    spec = importlib.util.spec_from_file_location("cargo_cache", installed)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def recipe_name(path, content):
    """Recognize original paths and the temporary copies made by Nico's wrapper."""
    name = path.name
    if name in {
        "Dockerfile.build-container-x86_64", "Dockerfile.build-container-aarch64",
        "Dockerfile.release-container-sa-x86_64", "Dockerfile.release-container-aarch64",
        "Dockerfile.pxe-build-container",
    }:
        return "dev/docker/" + name
    if name == "Dockerfile.rms":
        return "rms-test/Dockerfile.rms"
    if name == "Dockerfile.device-environment":
        return "rms-test/Dockerfile.device-environment"
    if name == "RMS.Dockerfile":
        return "nv-rms/Dockerfile"
    if name != "Dockerfile":
        return None
    for crate, package in (("machine-a-tron", "carbide-machine-a-tron"), ("bmc-mock", "bmc-mock")):
        if path.parent.name == crate or f"cargo build -p {package} " in content:
            return f"crates/{crate}/Dockerfile"
    if "rackmanagementservice" in content and "cargo build" in content:
        return "nv-rms/Dockerfile"
    return None


def build_input(args):
    if args[:2] == ["buildx", "build"]:
        start = 2
    elif args[:1] == ["build"]:
        start = 1
    else:
        return None
    # All supported source recipes use a local directory as the final context.
    # Stdin, remote contexts and unrelated Docker commands pass through unchanged.
    if len(args) <= start or args[-1] == "-" or not Path(args[-1]).is_dir():
        return None
    context = Path(args[-1]).resolve()
    dockerfile, file_index, style = context / "Dockerfile", None, "separate"
    index = start
    while index < len(args) - 1:
        value = args[index]
        if value in ("-f", "--file"):
            index += 1
            if index >= len(args) - 1:
                return None
            dockerfile, file_index, style = Path(args[index]), index, "separate"
        elif value.startswith("--file="):
            dockerfile, file_index, style = Path(value[7:]), index, "equals"
        elif value.startswith("-f") and len(value) > 2:
            dockerfile, file_index, style = Path(value[2:]), index, "short"
        index += 1
    if str(dockerfile) == "-" or not dockerfile.is_file():
        return None
    return start, context, dockerfile.resolve(), file_index, style


def run(args, docker):
    args = list(args)
    is_build = args[:1] == ["build"] or args[:2] == ["buildx", "build"]
    if is_build and os.environ.get("DANTE_BUILD_NO_CACHE") == "true":
        # A new cache-mount scope alone does not invalidate cached RUN layers.
        index = 2 if args[:2] == ["buildx", "build"] else 1
        args.insert(index, "--no-cache")
    selected = build_input(args)
    if selected is None:
        return subprocess.call([docker, *args])
    start, context, source, file_index, style = selected
    content = source.read_text()
    recipe = recipe_name(source, content)
    rebuild = os.environ.get("DANTE_BUILD_REBUILD") == "true"
    if recipe is None and not rebuild:
        return subprocess.call([docker, *args])
    patched = load_recipes().patch_recipe(content, recipe) if recipe else content
    scope = os.environ.get("DANTE_BUILD_CACHE_SCOPE", "")
    if scope:
        if not re.fullmatch(r"[a-f0-9]{16}", scope):
            raise ValueError("invalid build cache scope")
        patched = re.sub(r"id=(dante-cargo-[^,\s]+)", lambda m: m[0] + "-" + scope, patched)
    if rebuild:
        # ARG values participate in RUN cache keys without clearing cache mounts
        # as --no-cache can. Edit only a temporary Dockerfile, never the source.
        nonce = uuid.uuid4().hex
        patched = re.sub(r"(?mi)^(FROM[^\n]*\n)",
                         lambda m: m[0] + "ARG DANTE_BUILD_CACHE_BUST=" + nonce + "\n", patched)
    if patched == content:
        return subprocess.call([docker, *args])
    specific_ignore = Path(str(source) + ".dockerignore")
    ignore = specific_ignore if specific_ignore.is_file() else context / ".dockerignore"
    with tempfile.TemporaryDirectory(prefix="dante-cargo-recipe-") as temporary:
        output = Path(temporary) / source.name
        output.write_text(patched)
        # Dockerfile-specific excludes take precedence over the context excludes.
        # This also preserves Nico's generated target-directory exclusions.
        if ignore.is_file():
            Path(str(output) + ".dockerignore").write_bytes(ignore.read_bytes())
        forwarded = list(args)
        if file_index is None:
            forwarded[start:start] = ["--file", str(output)]
        else:
            forwarded[file_index] = {"separate": "", "equals": "--file=", "short": "-f"}[style] + str(output)
        if recipe:
            print(f"Using shared Cargo caches for {recipe}", flush=True)
        if rebuild:
            print("Rebuilding Docker RUN layers with retained dependency caches", flush=True)
        return subprocess.call([docker, *forwarded])


if __name__ == "__main__":
    try:
        sys.exit(run(sys.argv[1:], os.environ["DANTE_CARGO_DOCKER"]))
    except (ValueError, OSError, KeyError) as error:
        print(f"Cargo cache recipe: {error}", file=sys.stderr)
        sys.exit(1)
