#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
[[ $(uname -s) == Linux && $(uname -m) =~ ^(aarch64|x86_64)$ && $(id -u) == 0 ]] || {
  echo 'Native image provisioning requires a privileged Linux AMD64 or ARM64 container.' >&2
  exit 1
}
# All mounts belong to this disposable container, including on failed builds.
mount --make-rprivate /
exec python3 /tool/native-image-builder.py --inside "$1"
