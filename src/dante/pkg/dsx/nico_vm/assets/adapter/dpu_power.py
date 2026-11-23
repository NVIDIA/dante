#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Start a DPU that powered off after its host had already come back.

DPF reboots a newly installed DPU by having it shut down while NICo power
cycles its host. The board power device starts the DPU when the host powers
on, and leaves a DPU that is still running alone. A DPU whose shutdown
outlasts the host's time off therefore powers down afterwards and stays off,
where a real DPU would have lost power with its host and restarted with it.
"""
import json
import os
import re
import subprocess
import sys
import time

# DPF phases in which the DPU restarts with its host. Earlier phases power the
# DPU off on purpose to install it.
RESTARTING = ('Rebooting', 'DPU Cluster Config')
# A command that has not answered by then is abandoned and tried again.
COMMAND_SECONDS = 120
DEVICE = re.compile(r'^device-02-00-00-0([123])-00-01$')


def left_off(dpus, machines):
    """Return the DPU guests that are off while their host is on."""
    states = {machine.get('name'): machine.get('state') for machine in machines.get('machines', [])}
    found = []
    for dpu in dpus.get('items', []):
        device = DEVICE.match(dpu.get('spec', {}).get('dpuDeviceName', ''))
        if not device or dpu.get('status', {}).get('phase') not in RESTARTING:
            continue
        number = device.group(1)
        if states.get(f'nico-local-dpf-dpu-{number}') == 'stopped' and states.get(f'nico-local-dpf-host-{number}') == 'running':
            found.append(f'nico-local-dpf-dpu-{number}')
    return found


def step(off, previous):
    """Return the guests to start: those off on two consecutive checks."""
    # NICo and the board power device restart a DPU within a few seconds.
    return sorted(set(off) & set(previous))


def watch(kubectl, vm, interval):
    previous = []
    while True:
        try:
            dpus, machines = (json.loads(subprocess.run(
                command, text=True, capture_output=True, check=True, timeout=COMMAND_SECONDS).stdout)
                              for command in ([*kubectl, 'get', 'dpus', '-n', 'dpf-operator-system', '-o', 'json'],
                                              [*vm, 'ps', '--format', 'json']))
            off = left_off(dpus, machines)
            for guest in step(off, previous):
                print(f'Starting {guest}: it powered off after its host had come back', flush=True)
                subprocess.run([*vm, 'start', guest], text=True, capture_output=True, check=True,
                               timeout=COMMAND_SECONDS)
                off.remove(guest)
            previous = off
        except (subprocess.CalledProcessError, subprocess.TimeoutExpired, ValueError) as error:
            previous = []
            print(f'DPU power check skipped: {error}', file=sys.stderr, flush=True)
        time.sleep(interval)


if __name__ == '__main__':
    watch([os.environ['KUBECTL_BIN'], '--kubeconfig', os.environ['KUBECONFIG'], '--request-timeout=30s'],
          [os.environ['VM_BIN'], '--state-dir', os.environ['VM_STATE_DIR']],
          max(1, int(os.environ.get('DANTE_DPF_DPU_POWER_INTERVAL_SECONDS', '10'))))
