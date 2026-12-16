#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Prepare private native-agent state directories before the Scout starts."""
import os
import stat
import sys
from pathlib import Path


def prepare_state(directory, uid, gid, *, dpf_certificates=False):
    root = Path(directory)
    if not stat.S_ISDIR(os.lstat(root).st_mode):
        raise ValueError("Scout state root must be a real directory")
    names = ["forge"]
    if dpf_certificates:
        names.append("dpu-certificates")
    directories = [root]
    for name in names:
        path = root / name
        try:
            os.mkdir(path, 0o700)
        except FileExistsError:
            pass
        if not stat.S_ISDIR(os.lstat(path).st_mode):
            raise ValueError(f"{name} state must be a real directory")
        directories.append(path)
    for path in directories:
        os.chown(path, uid, gid, follow_symlinks=False)
        os.chmod(path, 0o700, follow_symlinks=False)


if __name__ == "__main__":
    prepare_state(sys.argv[1], int(sys.argv[2]), int(sys.argv[3]),
                  dpf_certificates=sys.argv[4:] == ["--dpf-certificates"])
