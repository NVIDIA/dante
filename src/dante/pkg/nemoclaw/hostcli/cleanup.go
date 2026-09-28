// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package hostcli supplies remote CLI cleanup helpers. The SSH client owns
// execution and dry-run behavior; generating this script has no side effects.
package hostcli

// CleanupScript removes only exact upstream installer wrapper templates from
// the supplied local-bin directories, including wrappers with missing targets.
// Unrecognized executables and symlinks are preserved.
const CleanupScript = `
cleanup_nemoclaw_host_cli_wrappers() {
  local cleanup_python
  cleanup_python="$(cat <<'DANTE_HOST_CLI_CLEANUP'
import pathlib
import sys

names = ("nemoclaw", "nemoclaw-acp", "nemohermes", "nemo-deepagents")
bins = ("/usr/bin", "/usr/local/bin")
for directory in dict.fromkeys(sys.argv[1:]):
    base = pathlib.Path(directory)
    if base.is_symlink() or base.parent.is_symlink() or not base.is_dir():
        continue
    for name in names:
        path = base / name
        if path.is_symlink() or not path.is_file():
            continue
        with path.open("rb") as stream:
            content = stream.read(4096)
        expected = set()
        for node_bin in bins:
            for cli_bin in bins:
                for setup in (
                    f'[[ "$(command -v node 2>/dev/null)" == "{node_bin}/node" ]] || export PATH="{node_bin}:$PATH"',
                    f'export PATH="{node_bin}:$PATH"',
                ):
                    expected.add((f'#!/usr/bin/env bash\n{setup}\nexec "{cli_bin}/{name}" "$@"\n').encode())
        if content in expected:
            path.unlink()
            print(f" - removed NemoClaw installer wrapper {path}")
DANTE_HOST_CLI_CLEANUP
)"
  sudo_cmd python3 -c "$cleanup_python" "$@"
}
`
