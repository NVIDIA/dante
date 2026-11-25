#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Retry source SSH only when DNS fails before a connection is established."""

import re
import subprocess
import sys
import tempfile
import time


DELAYS = (2, 4, 8, 16)
DNS_FAILURE = re.compile(rb"ssh: Could not resolve hostname [^\r\n]+: "
                         rb"(?:Temporary failure in name resolution|"
                         rb"Name or service not known|No address associated with hostname)\r?\n?",
                         re.IGNORECASE)


def run(command, *, runner=None, sleep=None):
    runner, sleep = runner or subprocess.run, sleep or time.sleep
    for attempt in range(len(DELAYS) + 1):
        # Git owns stdin/stdout; never buffer or replay its protocol stream.
        # DNS failure happens before SSH can consume stdin or run a command.
        with tempfile.TemporaryFile() as errors:
            result = runner(command, stderr=errors, check=False)
            errors.seek(0)
            diagnostic = errors.read()
        if diagnostic:
            sys.stderr.write(diagnostic.decode(errors="replace"))
            sys.stderr.flush()
        if (result.returncode != 255 or not DNS_FAILURE.fullmatch(diagnostic)
                or attempt == len(DELAYS)):
            return result.returncode
        print(f"Source SSH DNS lookup failed; retry {attempt + 2}/{len(DELAYS) + 1} "
              f"in {DELAYS[attempt]}s.", file=sys.stderr, flush=True)
        sleep(DELAYS[attempt])
    raise AssertionError("unreachable source SSH retry state")


if __name__ == "__main__":
    if len(sys.argv) < 2:
        sys.exit("Usage: source-ssh.py SSH_EXECUTABLE [ARGUMENT ...]")
    status = run(sys.argv[1:])
    sys.exit(128 - status if status < 0 else status)
