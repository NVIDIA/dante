// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package buildhost

// FilterNativeBuildOutputs removes only the exact untracked native-build
// directory entries from checkout_status. Callers set source_path and
// checkout_status, then reject any remaining status. Tracked edits are retained.
const FilterNativeBuildOutputs = `for dante_build_output in target-arm64-local target-amd64-local; do
  dante_build_output_path="${source_path}/${dante_build_output}"
  if [ -L "${dante_build_output_path}" ] || { [ -e "${dante_build_output_path}" ] && [ ! -d "${dante_build_output_path}" ]; }; then
    echo "native build output must be a directory, not a file or symlink: ${dante_build_output_path}" >&2
    exit 1
  fi
done
checkout_status="$(printf '%s\n' "${checkout_status}" | sed -E '\#^\?\? target-(arm64|amd64)-local/$#d')"`
