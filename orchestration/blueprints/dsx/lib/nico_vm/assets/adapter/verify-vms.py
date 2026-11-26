#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Run retained VM verification with the stock-BFB artifact contract."""
from pathlib import Path
import subprocess
import sys


def verification_script(path):
    script = path.read_text()
    legacy = 'for artifact in ipxe.efi qcow-imager.efi dpu-qcow-imager.efi scout.efi; do'
    current = 'for artifact in ipxe.efi qcow-imager.efi scout.efi; do'
    counts = (script.count(legacy), script.count(current))
    if counts not in ((1, 0), (0, 1)):
        raise ValueError('unsupported VM verifier: expected one stock-BFB boot artifact check')
    # Preserve prepared topology/readiness checks and the file itself. Only the
    # retired custom DPU installer requirement changes for retained workspaces.
    return script.replace(legacy, current)


if __name__ == '__main__':
    if len(sys.argv) != 2:
        raise SystemExit('usage: verify-vms.py PREPARED_VERIFY_SCRIPT')
    verifier = Path(sys.argv[1]).resolve(strict=True)
    # $0 retains the original script path for its relative helper lookups.
    raise SystemExit(subprocess.run(['sh', '-c', verification_script(verifier), str(verifier)],
                                   stdin=subprocess.DEVNULL).returncode)
