#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
VMCTL_SOURCE_REVISION=de1a24e81989f79da8a84c0a0491466dfc080e4b
sha256=e1c90e09f2782cef8d424f15b7a1ba971475522c709b42d48d14df4ebc930b9f
target=${1:?Expected a new source directory}
mkdir -p "$(dirname "$target")"
work=$(mktemp -d "$target.tmp.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT
curl -fsSL --retry 4 "https://codeload.github.com/dsx-ai-factory/vmctl/tar.gz/$VMCTL_SOURCE_REVISION" -o "$work/source.tgz"
(cd "$work" && echo "$sha256  source.tgz" | sha256sum -c -)
mkdir "$work/source"
tar -xzf "$work/source.tgz" --strip-components=1 -C "$work/source"
mv -T "$work/source" "$target"
