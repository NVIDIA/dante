#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Start a newly installed DPU pulling its service images as soon as it is up.

A DPU's first boot spends about two minutes configuring its functions before
it starts the kubelet, and only then begins to fetch and unpack the images of
every DPU cluster service. Those images are already known: the services are
defined in the DPU cluster before a DPU joins. Pulling them while the DPU
configures itself lets the services start as soon as the kubelet does.

This only saves time. The kubelet pulls whatever is still missing, so a pull
that fails or never starts here changes nothing else.
"""
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys
import time

GUEST = re.compile(r'^nico-local-dpf-dpu-[0-9]+$')
# Exit status of the guest script on a system that cannot pull yet.
NOT_READY = 3
# A command that has not answered by then is abandoned and tried again.
COMMAND_SECONDS = 120
# Printed by the guest script when it starts the pulls of this boot.
STARTED = 'dante-image-prepull-started'


def images(workloads):
    """Return every image the DPU cluster's daemon sets and deployments run."""
    found = set()
    for workload in workloads.get('items', []):
        pod = workload.get('spec', {}).get('template', {}).get('spec', {})
        for container in [*pod.get('initContainers', []), *pod.get('containers', [])]:
            if container.get('image'):
                found.add(container['image'])
    return sorted(found)


def guest_script(wanted, root='/', parallel=6):
    """Return the script that starts the pulls on a DPU, once per boot."""
    root = Path(root)
    record = shlex.quote(str(root/'run/dante-image-prepull'))
    return f'''set -eu
# Only the installed system has the registry mirrors and a running containerd.
# The installation target and the installer have neither.
[ -S {shlex.quote(str(root/'run/containerd/containerd.sock'))} ] || exit {NOT_READY}
[ -d {shlex.quote(str(root/'etc/containerd/certs.d'))} ] || exit {NOT_READY}
command -v crictl >/dev/null || exit {NOT_READY}
[ ! -e {record} ] || exit 0
printf '%s\\n' {' '.join(shlex.quote(image) for image in wanted)} >{record}.images
systemd-run --quiet --collect --unit=dante-image-prepull \\
  /bin/sh -c 'xargs -r -P {int(parallel)} -n 1 crictl pull <"$1"' sh {record}.images
# Recorded only once the pulls are scheduled, so a failure is tried again.
touch {record}
echo {STARTED}
'''


def running(machines):
    """Return the DPU guests that are running."""
    return sorted(machine['name'] for machine in machines.get('machines', [])
                  if GUEST.match(machine.get('name', '')) and machine.get('state') == 'running')


def watch(kubectl, vm, interval):
    while True:
        try:
            machines = json.loads(subprocess.run(
                [*vm, 'ps', '--format', 'json'], text=True, capture_output=True, check=True,
                timeout=COMMAND_SECONDS).stdout)
            guests = running(machines)
            wanted = images(json.loads(subprocess.run(
                [*kubectl, 'get', 'daemonsets,deployments', '-A', '-o', 'json'],
                text=True, capture_output=True, check=True, timeout=COMMAND_SECONDS).stdout)) if guests else []
            # An installed DPU boots once, restarts with its host, and restarts
            # again for NICo. Each boot is offered the pulls; the guest starts
            # them once per boot, and a boot that has the images finishes at once.
            for guest in guests if wanted else []:
                started = subprocess.run([*vm, 'shell', guest, '--', 'sudo', '-n', 'sh', '-s'],
                                         input=guest_script(wanted), text=True, capture_output=True,
                                         timeout=COMMAND_SECONDS)
                if started.returncode == 0 and STARTED in started.stdout:
                    print(f'Pulling {len(wanted)} service images on {guest} ahead of its kubelet', flush=True)
        except (subprocess.CalledProcessError, subprocess.TimeoutExpired, ValueError) as error:
            print(f'Image pull check skipped: {error}', file=sys.stderr, flush=True)
        time.sleep(interval)


if __name__ == '__main__':
    example = Path(os.environ['DANTE_DPF_SOURCE'])/'examples/nico-local-dpf'
    watch([str(example/'guest-dpu-kubectl.sh'), '--request-timeout=30s'],
          [os.environ['VM_BIN'], '--state-dir', os.environ['VM_STATE_DIR']],
          max(1, int(os.environ.get('DANTE_DPF_IMAGE_PREPULL_INTERVAL_SECONDS', '5'))))
