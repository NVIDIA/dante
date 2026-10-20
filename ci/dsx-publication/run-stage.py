#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Run a publication stage with progress output and process-group cleanup."""

import argparse
import os
import re
import signal
import subprocess
import sys
import time


STOP_GRACE_SECONDS = 10


def group_exists(pid):
    try:
        os.killpg(pid, 0)
        return True
    except ProcessLookupError:
        return False
    except PermissionError:
        # Some kernels report EPERM while an exited group leader awaits reaping.
        # Treat this as still present, and let the caller reap/check again.
        return True


def signal_group(pid, selected_signal):
    try:
        os.killpg(pid, selected_signal)
    except ProcessLookupError:
        pass


def stop_group(process, selected_signal=signal.SIGTERM, grace=STOP_GRACE_SECONDS):
    signal_group(process.pid, selected_signal)
    end = time.monotonic() + grace
    while time.monotonic() < end:
        process.poll()  # Reap the leader while still tracking its descendants.
        if not group_exists(process.pid):
            break
        time.sleep(0.05)
    process.poll()
    if group_exists(process.pid):
        signal_group(process.pid, signal.SIGKILL)
    process.wait()


def run_command(command, stage, grace=STOP_GRACE_SECONDS, heartbeat=60):
    if not command:
        raise ValueError("A command is required")
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_. -]{0,79}", stage):
        raise ValueError("Stage must be a short, printable name")
    if grace < 0 or heartbeat <= 0:
        raise ValueError("Cleanup grace must not be negative and heartbeat must be positive")
    started = time.monotonic()
    next_heartbeat = started + heartbeat
    received = []
    previous = {}

    def interrupted(selected_signal, _frame):
        if not received:
            received.append(selected_signal)

    for selected_signal in (signal.SIGINT, signal.SIGTERM):
        previous[selected_signal] = signal.signal(selected_signal, interrupted)
    process = None
    stopped = False
    print(f"[stage] {stage}: starting", flush=True)
    try:
        # The wrapper must never echo command arguments or inherited secrets.
        # Descendants (including the private daemon and Packer) share this group.
        process = subprocess.Popen(command, start_new_session=True)
        while True:
            if received:
                print(f"[stage] {stage}: cancellation received; stopping stage and descendants", file=sys.stderr, flush=True)
                stop_group(process, received[0], grace)
                stopped = True
                return 128 + received[0]
            result = process.poll()
            if result is not None:
                # A failed shell may leave a daemon behind. Bound its cleanup
                # even when the command leader has already exited.
                if group_exists(process.pid):
                    stop_group(process, grace=grace)
                stopped = True
                print(f"[stage] {stage}: finished after {int(time.monotonic() - started)}s (exit {result})", flush=True)
                return result if result >= 0 else 128 - result
            now = time.monotonic()
            if now >= next_heartbeat:
                print(f"[stage] {stage}: running {int(now - started)}s", flush=True)
                next_heartbeat = now + heartbeat
            time.sleep(0.2)
    finally:
        if process is not None and not stopped and group_exists(process.pid):
            stop_group(process, grace=grace)
        for selected_signal, handler in previous.items():
            signal.signal(selected_signal, handler)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--stage", required=True)
    parser.add_argument("command", nargs=argparse.REMAINDER)
    args = parser.parse_args()
    command = args.command[1:] if args.command[:1] == ["--"] else args.command
    return run_command(command, args.stage)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (ValueError, OSError) as error:
        print(f"Bundle publication stage: {error}", file=sys.stderr)
        sys.exit(2)
