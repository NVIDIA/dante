#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd -P)"

# Go's VCS discovery can skip a linked worktree's .git file and discover an
# ancestor repository instead. Bind metadata collection to this checkout.
# Source archives and Docker contexts without .git retain normal Go behavior.
if [[ -f "$repo_root/.git" ]]; then
    git_dir="$(env -u GIT_DIR -u GIT_WORK_TREE git -C "$repo_root" rev-parse --absolute-git-dir)"
    export GIT_DIR="$git_dir"
    export GIT_WORK_TREE="$repo_root"
fi

exec go build "$@"
