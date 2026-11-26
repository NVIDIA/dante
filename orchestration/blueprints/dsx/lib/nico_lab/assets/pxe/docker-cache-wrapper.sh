#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu

if [ "${1:-}" = buildx ] && [ "${2:-}" = build ]; then
  selected_tag=
  tag_count=0
  expect_tag=false
  for argument in "$@"; do
    if [ "$expect_tag" = true ]; then
      selected_tag=$argument
      tag_count=$((tag_count + 1))
      expect_tag=false
      continue
    fi
    case "$argument" in
      -t|--tag) expect_tag=true ;;
      --tag=*) selected_tag=${argument#--tag=}; tag_count=$((tag_count + 1)) ;;
    esac
  done
  if [ "$tag_count" -eq 1 ] && [ "$expect_tag" = false ]; then
    for cached_tag in ${DANTE_NICO_CACHED_BUILD_TAGS:-}; do
      if [ "$selected_tag" = "$cached_tag" ]; then
        printf 'Using restored source build image %s\n' "$selected_tag"
        exit 0
      fi
    done
  fi
  # Dante's native VM compiler writes a separate Cargo target directory that
  # the upstream context ignore file does not know about. Preserve upstream
  # inputs, including its explicit binary exceptions and generated boot blobs.
  if [ -n "${DANTE_NICO_BUILD_SOURCE:-}" ]; then
    exec python3 -c '
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

args = sys.argv[1:]
docker = os.environ["DANTE_NICO_DOCKER"]
root = Path(os.environ["DANTE_NICO_BUILD_SOURCE"]).resolve()
packaging_builder = None

def forward():
    forwarded = list(args)
    if packaging_builder:
        found_builder = False
        index = 2
        while index < len(forwarded):
            value = forwarded[index]
            if value == "--builder":
                if index + 1 >= len(forwarded):
                    return subprocess.call([docker, *args])
                forwarded[index + 1] = packaging_builder
                found_builder = True
                index += 2
                continue
            if value.startswith("--builder="):
                forwarded[index] = "--builder=" + packaging_builder
                found_builder = True
            index += 1
        if not found_builder:
            forwarded[2:2] = ["--builder", packaging_builder]
    return subprocess.call([docker, *forwarded])

# The upstream build commands put their local context last. Leave remote,
# stdin, secondary and adapter contexts byte-for-byte unchanged.
context = Path(args[-1])
if not context.is_dir() or context.resolve() != root:
    sys.exit(forward())

file_index = None
file_equals = False
dockerfile = root / "Dockerfile"
index = 2
while index < len(args) - 1:
    value = args[index]
    if value in ("-f", "--file"):
        index += 1
        if index >= len(args) - 1:
            sys.exit(forward())
        file_index, file_equals = index, False
        dockerfile = Path(args[index])
    elif value.startswith("--file="):
        file_index, file_equals = index, True
        dockerfile = Path(value[len("--file="):])
    index += 1

if not dockerfile.is_file():
    sys.exit(forward())
dockerfile = dockerfile.resolve()
if root not in dockerfile.parents or any(output in dockerfile.read_bytes() for output in (b"target-arm64-local", b"target-amd64-local")):
    sys.exit(forward())

# These five source recipes only package existing artifacts (plus tar). Keep
# Rust/Go compilation on its existing builder and preserve requested platforms.
packaging_recipes = {
    "Dockerfile.machine-validation-runner",
    "Dockerfile.machine-validation-config",
    "Dockerfile.machine-validation-config-aarch64",
    "Dockerfile.release-artifacts-x86_64",
    "Dockerfile.release-artifacts-aarch64",
}
if dockerfile.parent == root / "dev" / "docker" and dockerfile.name in packaging_recipes:
    packaging_builder = os.environ.get("DANTE_NICO_PACKAGING_BUILDER")

specific_ignore = Path(str(dockerfile) + ".dockerignore")
ignore = specific_ignore if specific_ignore.is_file() else root / ".dockerignore"
ignore_data = ignore.read_bytes() if ignore.is_file() else b""
with tempfile.TemporaryDirectory(prefix="dante-nico-context-") as temporary:
    copied_file = Path(temporary) / dockerfile.name
    shutil.copyfile(dockerfile, copied_file)
    Path(str(copied_file) + ".dockerignore").write_bytes(ignore_data + b"\ntarget-arm64-local/\ntarget-amd64-local/\n")
    if file_index is None:
        args[2:2] = ["--file", str(copied_file)]
    else:
        args[file_index] = ("--file=" if file_equals else "") + str(copied_file)
    result = forward()
sys.exit(result)
' "$@"
  fi
fi
exec "${DANTE_NICO_DOCKER:?original Docker executable required}" "$@"
