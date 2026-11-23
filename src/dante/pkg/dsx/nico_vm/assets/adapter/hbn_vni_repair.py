#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Give an HBN pod's zebra a VRF VNI that its saved FRR configuration declares.

An HBN pod restarts FRR to load a changed configuration. A restart can leave
the previous zebra running ("Cannot stop zebra: pid file not found") beside
the new routing daemons, and that zebra never reads the new configuration.
The VNI of a VRF is zebra's, so the VRF then stays without its L3 VNI and
the admin hosts behind that DPU are never routed. Nothing reloads FRR again
while the saved configuration stays the same.

A VNI is also missing for a few seconds during every ordinary restart, so it
is given to zebra only after it has been missing for a full grace period, and
again only after another one.
"""
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time

# A pod that restarts FRR can leave an exec without an answer; the other pods
# are not held up by it.
EXEC_TIMEOUT = 60
VRF = re.compile(r'^vrf ([\w.-]+)\n(.*?)^exit-vrf$', re.M | re.S)


def vnis(config):
    """Return the (VRF, VNI) pairs an FRR configuration declares."""
    return {(name, vni) for name, body in VRF.findall(config)
            for vni in re.findall(r'^\s*vni (\d+)$', body, re.M)}


def missing(saved, running):
    """Return the saved (VRF, VNI) pairs that zebra is not running."""
    return vnis(saved) - vnis(running)


def step(absent, first_seen, now, grace):
    """Track how long each VNI has been missing; return the ones to give zebra."""
    for item in list(first_seen):
        if item not in absent:
            del first_seen[item]
    due = []
    for item in sorted(absent):
        if now - first_seen.setdefault(item, now) >= grace:
            due.append(item)
    return due


def give(kubectl, due, first_seen, now):
    """Configure each due VNI in its pod's zebra; one that took it waits again."""
    for item in due:
        pod, vrf, vni = item
        print(f'Giving zebra of {pod} VNI {vni} of VRF {vrf}: its saved configuration declares it', flush=True)
        try:
            configured = subprocess.run(
                [*kubectl, 'exec', pod, '-c', 'doca-hbn', '--', 'vtysh', '-c', 'configure terminal', '-c', 'vrf ' + vrf, '-c', 'vni ' + vni],
                text=True, capture_output=True, timeout=EXEC_TIMEOUT)
        except subprocess.TimeoutExpired as error:
            configured = subprocess.CompletedProcess(error.cmd, 1, '', 'no answer from the pod')
        if configured.returncode == 0:
            # A restart can lose the VNI again before it is seen running, so
            # it is given again if it is still missing a grace period from now.
            first_seen[item] = now
        else:
            # Attempted again on the next check; the other pods are not held up.
            print(f'Could not configure VNI {vni} in {pod}: {configured.stderr.strip()}', file=sys.stderr, flush=True)


def absent_vnis(kubectl):
    """Return the (pod, VRF, VNI) triples missing from the running HBN pods."""
    pods = json.loads(subprocess.run([*kubectl, 'get', 'pods', '-o', 'json'],
                                     text=True, capture_output=True, check=True).stdout)['items']
    absent = set()
    for pod in pods:
        name = pod['metadata']['name']
        if pod['metadata'].get('deletionTimestamp') or not any(c['name'] == 'doca-hbn' for c in pod['spec']['containers']):
            continue
        try:
            saved, running = (subprocess.run([*kubectl, 'exec', name, '-c', 'doca-hbn', '--', *command],
                                             text=True, capture_output=True, check=True, timeout=EXEC_TIMEOUT).stdout
                              for command in (['cat', '/etc/frr/frr.conf'], ['vtysh', '-c', 'show running-config']))
        except (subprocess.CalledProcessError, subprocess.TimeoutExpired):
            # The pod is starting or restarting FRR; it is read on the next check.
            continue
        absent.update((name, vrf, vni) for vrf, vni in missing(saved, running))
    return absent


def watch(kubectl, grace, interval):
    first_seen = {}
    while True:
        try:
            now = time.monotonic()
            give(kubectl, step(absent_vnis(kubectl), first_seen, now, grace), first_seen, now)
        except (subprocess.CalledProcessError, ValueError, KeyError) as error:
            # The DPU cluster is unreachable while DPUs install and reboot.
            print(f'HBN VNI check skipped: {error}', file=sys.stderr, flush=True)
            # A VNI seen missing before the outage gets a full grace period after it.
            first_seen.clear()
        time.sleep(interval)


if __name__ == '__main__':
    example = Path(os.environ['DANTE_DPF_SOURCE'])/'examples/nico-local-dpf'
    watch([str(example/'guest-dpu-kubectl.sh'), '--request-timeout=30s', '-n', os.environ.get('NICO_LOCAL_DPF_NAMESPACE', 'dpf-operator-system')],
          int(os.environ.get('DANTE_DPF_VNI_REPAIR_GRACE_SECONDS', '45')),
          int(os.environ.get('DANTE_DPF_VNI_REPAIR_INTERVAL_SECONDS', '10')))
