#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Require fresh successful external FMDS updates from the NICo DPU agent."""
from decimal import Decimal, InvalidOperation
import json
import re
import subprocess
import sys
import time


METRIC = "carbide_dpu_agent_report_total"
LABEL = re.compile(r'\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*("(?:[^"\\\n]|\\.)*")\s*(,|$)')


def success_counter(metrics):
    samples = []
    for line in metrics.splitlines():
        if not re.match(re.escape(METRIC) + r"(?:\{|\s|$)", line):
            continue
        sample = re.fullmatch(re.escape(METRIC) + r"\{([^}]*)\}\s+(\S+)\s*", line)
        if sample is None:
            raise ValueError("malformed DPU agent report metric")
        labels, remaining = {}, sample[1]
        while remaining:
            label = LABEL.match(remaining)
            if label is None or label[1] in labels:
                raise ValueError("malformed DPU agent report labels")
            labels[label[1]] = json.loads(label[2])
            remaining = remaining[label.end():]
            if label[3] == "," and not remaining.strip():
                raise ValueError("malformed DPU agent report labels")
        if labels != {"outcome": "ok", "report_loop": "fmds_push"}:
            continue
        if re.fullmatch(r"\+?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?", sample[2]) is None:
            raise ValueError("invalid external FMDS success counter")
        try:
            value = Decimal(sample[2])
        except InvalidOperation as error:
            raise ValueError("invalid external FMDS success counter") from error
        if not value.is_finite() or value < 0 or value != value.to_integral_value():
            raise ValueError("invalid external FMDS success counter")
        samples.append(value)
    if len(samples) != 1:
        raise ValueError("expected exactly one external FMDS success counter")
    return samples[0]


def observe(fetch, timeout=90, interval=5, clock=time.monotonic, sleep=time.sleep):
    deadline = clock() + timeout
    baseline = success_counter(fetch(min(10, timeout)))
    while clock() < deadline:
        sleep(min(interval, max(0, deadline - clock())))
        remaining = deadline - clock()
        if remaining <= 0:
            break
        current = success_counter(fetch(min(10, remaining)))
        if clock() > deadline:
            break
        if current < baseline:
            raise ValueError("external FMDS success counter reset during verification")
        if current > baseline:
            return
    raise ValueError(f"external FMDS success counter stayed at {baseline} for {timeout} seconds")


def main():
    if len(sys.argv) != 4:
        raise ValueError("usage: external_fmds.py VM_BIN GUEST METRICS_URL")
    vm, guest, url = sys.argv[1:]

    def fetch(timeout):
        result = subprocess.run([vm, "shell", guest, "--", "curl", "--fail", "--silent",
                                 "--show-error", "--max-time", "5", url],
                                capture_output=True, text=True, timeout=timeout)
        if result.returncode:
            raise ValueError("could not scrape the DPU agent metrics endpoint")
        return result.stdout

    observe(fetch)
    print("External FMDS success counter advanced")


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, subprocess.TimeoutExpired) as error:
        print("External FMDS verification failed: " + str(error), file=sys.stderr)
        sys.exit(1)
