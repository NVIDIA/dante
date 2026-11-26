#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Claim the new session's controlling terminal, then replace this process.

Kept in a separate process: preexec_fn/pty.fork are unsafe in a threaded server.
"""

import fcntl
import os
import sys
import termios


if __name__ == "__main__":
    fcntl.ioctl(0, termios.TIOCSCTTY, 0)
    try:
        os.execvp(sys.argv[1], sys.argv[1:])
    except OSError as error:
        print(f"Cannot start VM shell: {error.strerror}. Check the configured executable and PATH.", file=sys.stderr)
        sys.exit(127)
