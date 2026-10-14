#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Shared by both launchers. Configuration belongs in the selected demo.env,
# not whichever NICO_* values happen to be exported by the calling shell.
load_demo_env() {
  local config_file="$1" config_dir config_name variable
  if [[ ! -f "$config_file" ]]; then
    printf 'Missing configuration: %s\n' "$config_file" >&2
    printf '%s\n' 'Copy demo.env.example to demo.env, edit it, and run again.' >&2
    return 1
  fi
  config_dir="$(cd -- "$(dirname -- "$config_file")" && pwd)"
  config_name="${config_file##*/}"
  for variable in ${!NICO_@}; do
    unset "$variable"
  done
  for variable in ${!DSX_CODEX_@}; do
    unset "$variable"
  done
  # Relative secret, CA, executable and helper paths are relative to demo.env.
  cd -- "$config_dir"
  set -a
  source "$config_dir/$config_name"
  set +a
  set +x
}
