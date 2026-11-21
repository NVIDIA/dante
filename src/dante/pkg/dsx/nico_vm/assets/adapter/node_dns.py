#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Give every DPU its own DPU cluster DNS pod and have it prefer that pod.

The DPU cluster runs two CoreDNS pods, and its control plane keeps it at two.
The first DPU to join receives both, and at best two of the three DPUs have
one. NICo restarts the DPUs as each finishes, so a DPU that is still being
configured loses DNS whenever the DPUs holding the pods restart together, and
its agent then stalls for the two minutes those take to come back.

A daemon set built from the CoreDNS deployment's own pod template adds a DNS
pod on every DPU behind the same service, and the service is set to prefer an
endpoint on the client's node. A DPU then resolves names by itself, and still
falls back to the other DPUs while its own pod is starting.
"""
import copy
import json
import os
from pathlib import Path
import subprocess
import sys
import time

# A command that has not answered by then is abandoned and tried again.
COMMAND_SECONDS = 120
# How the API server answers a trafficDistribution value it does not know.
REJECTED = 'Unsupported value'
NAME = 'dante-node-dns'
LABEL = 'dante.nvidia.com/node-dns'


def daemon_set(deployment):
    """Return a daemon set that runs the deployment's pods on every node."""
    template = copy.deepcopy(deployment['spec']['template'])
    # The deployment's label keeps the pods behind its service. The extra one
    # keeps them apart from the deployment's own pods.
    template['metadata'] = {'labels': {**template.get('metadata', {}).get('labels', {}), LABEL: 'true'}}
    # One pod per node needs no placement preference among the pods.
    template['spec'].pop('affinity', None)
    template['spec'].pop('topologySpreadConstraints', None)
    return {
        'apiVersion': 'apps/v1', 'kind': 'DaemonSet',
        'metadata': {'name': NAME, 'namespace': deployment['metadata']['namespace']},
        'spec': {'selector': {'matchLabels': {LABEL: 'true'}}, 'template': template},
    }


def configure(kubectl):
    deployment = json.loads(subprocess.run(
        [*kubectl, 'get', 'deployment', 'coredns', '-n', 'kube-system', '-o', 'json'],
        text=True, capture_output=True, check=True, timeout=COMMAND_SECONDS).stdout)
    subprocess.run([*kubectl, 'apply', '-f', '-'], input=json.dumps(daemon_set(deployment)),
                   text=True, capture_output=True, check=True, timeout=COMMAND_SECONDS)
    print('Every DPU runs its own DPU cluster DNS pod', flush=True)
    # Kubernetes before 1.34 rejects this value. The added pods alone still
    # leave a DPU with DNS while the others restart, at the cost of lookups
    # that first try a pod on a restarting DPU.
    preferred = subprocess.run(
        [*kubectl, 'patch', 'service', 'kube-dns', '-n', 'kube-system', '--type', 'merge',
         '-p', json.dumps({'spec': {'trafficDistribution': 'PreferSameNode'}})],
        text=True, capture_output=True, timeout=COMMAND_SECONDS)
    if preferred.returncode == 0:
        print('Each DPU prefers its own DPU cluster DNS pod', flush=True)
    elif REJECTED in preferred.stderr:
        print(f'The DPU cluster DNS service does not prefer the same node: {preferred.stderr.strip()}',
              file=sys.stderr, flush=True)
    else:
        # Anything but a rejected value is tried again.
        raise subprocess.CalledProcessError(preferred.returncode, preferred.args, preferred.stdout, preferred.stderr)


def run(kubectl, interval, attempts=None):
    """Configure the DNS pods, retrying until it works or attempts run out."""
    attempt = 0
    while attempts is None or attempt < attempts:
        attempt += 1
        try:
            configure(kubectl)
            return True
        except (subprocess.CalledProcessError, subprocess.TimeoutExpired, ValueError, KeyError) as error:
            detail = getattr(error, 'stderr', '') or error
            print(f'DPU cluster DNS setup failed (attempt {attempt}): {str(detail).strip()}',
                  file=sys.stderr, flush=True)
            time.sleep(interval)
    return False


if __name__ == '__main__':
    example = Path(os.environ['DANTE_DPF_SOURCE'])/'examples/nico-local-dpf'
    # Retried for as long as the observation that started this runs.
    run([str(example/'guest-dpu-kubectl.sh'), '--request-timeout=30s'],
        max(1, int(os.environ.get('DANTE_DPF_NODE_DNS_INTERVAL_SECONDS', '10'))))
