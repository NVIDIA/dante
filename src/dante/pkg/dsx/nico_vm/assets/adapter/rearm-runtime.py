#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Reset completed deployment state while retaining verified build artifacts."""
from pathlib import Path
import os
import shutil
import sys

sys.dont_write_bytecode = True
import runtime_artifacts

FILES = ('activated', 'attached-prepared', 'deployed', 'deployment-config.json',
         'kubernetes-api-address', 'launch-vm.yaml', 'prepared', 'provisioned',
         'registry-ca.pem', 'stack-owned', 'units')
DIRECTORIES = ('backups', 'dpf-compatibility', 'dpf-media', 'dpu-kubeconfig', 'networks')


def rearm(runtime):
    if not (runtime / 'destroyed').exists():
        return
    marker = runtime / '.dante-owned'
    if runtime.is_symlink() or runtime.parent.is_symlink() or marker.is_symlink() or marker.read_text().strip() != str(runtime):
        raise ValueError('refusing an unowned destroyed runtime')
    if any((runtime / name).exists() for name in ('bootstrap-auth-owned.json', 'certificate-lock-owned')):
        raise ValueError('host attachment cleanup has not completed')
    runtime_artifacts.main('check', runtime)
    for name in FILES + DIRECTORIES + ('destroyed',):
        if (runtime / name).is_symlink():
            raise ValueError('deployment state must not be a symlink: ' + name)
    for name in FILES:
        (runtime / name).unlink(missing_ok=True)
    for name in DIRECTORIES:
        directory = runtime / name
        if directory.exists():
            shutil.rmtree(directory)
        directory.mkdir(mode=0o700)
        owner = runtime.stat()
        os.chown(directory, owner.st_uid, owner.st_gid)
    # Remove the completion marker last so an interrupted cleanup can resume.
    (runtime / 'destroyed').unlink()


if __name__ == '__main__':
    rearm(Path(sys.argv[1]))
