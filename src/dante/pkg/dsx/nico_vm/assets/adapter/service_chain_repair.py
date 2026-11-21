#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Recreate a DPU service pod whose service chain interface never reached OVS.

A pod can report every chain interface attached while one port is missing
from the DPU's OVS bridge. Its ServiceChain then fails forever with "failed
to find matching interface" and the DPU never becomes OperationalReady.
Recreating the pod attaches the interfaces again. The error is also normal
for a few seconds while a pod starts, so a pod is recreated only after the
same error has named it for a full grace period, and only once.
"""
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time

MISSING = re.compile(r'failed to find matching interface with external_ids: map\[dpf-id:([^/\s\]]+)/([^/\s\]]+)/[^/\s\]]+\]')


def blocked_pods(chains):
    """Return the (namespace, pod) pairs named by a missing chain interface."""
    pods = set()
    for chain in chains.get('items', []):
        for condition in chain.get('status', {}).get('conditions', []):
            if condition.get('type') == 'ServiceChainReconciled' and condition.get('status') == 'False':
                match = MISSING.search(condition.get('message', ''))
                if match:
                    pods.add(match.groups())
    return pods


def step(blocked, first_seen, recreated, now, grace):
    """Track how long each pod has been blocked; return the pods to recreate."""
    for pod in list(first_seen):
        if pod not in blocked:
            del first_seen[pod]
    # A replacement that takes the same name can be recreated in its turn.
    recreated.intersection_update(blocked)
    due = []
    for pod in sorted(blocked):
        first_seen.setdefault(pod, now)
        if pod not in recreated and now - first_seen[pod] >= grace:
            due.append(pod)
    return due


def recreate(kubectl, due, recreated):
    """Delete each due pod and record the ones that were deleted."""
    for namespace, pod in due:
        print(f'Recreating {namespace}/{pod}: its service chain interface is missing from OVS', flush=True)
        deleted = subprocess.run([*kubectl, 'delete', 'pod', '-n', namespace, pod, '--wait=false'],
                                 text=True, capture_output=True)
        if deleted.returncode == 0:
            recreated.add((namespace, pod))
        else:
            # Attempted again on the next check; the other pods are not held up.
            print(f'Could not recreate {namespace}/{pod}: {deleted.stderr.strip()}', file=sys.stderr, flush=True)


def watch(kubectl, grace, interval):
    first_seen, recreated = {}, set()
    while True:
        try:
            chains = json.loads(subprocess.run(
                [*kubectl, 'get', 'servicechains', '-A', '-o', 'json'],
                text=True, capture_output=True, check=True).stdout)
            recreate(kubectl, step(blocked_pods(chains), first_seen, recreated, time.monotonic(), grace), recreated)
        except (subprocess.CalledProcessError, ValueError) as error:
            # The DPU cluster is unreachable while DPUs install and reboot.
            print(f'Service chain check skipped: {error}', file=sys.stderr, flush=True)
            # A pod seen before the outage gets a full grace period after it.
            first_seen.clear()
        time.sleep(interval)


if __name__ == '__main__':
    example = Path(os.environ['DANTE_DPF_SOURCE'])/'examples/nico-local-dpf'
    watch([str(example/'guest-dpu-kubectl.sh'), '--request-timeout=30s'],
          int(os.environ.get('DANTE_DPF_CHAIN_REPAIR_GRACE_SECONDS', '45')),
          int(os.environ.get('DANTE_DPF_CHAIN_REPAIR_INTERVAL_SECONDS', '10')))
