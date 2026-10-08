#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Record and verify the artifacts required before VM deployment mutates a host."""
import hashlib
import json
from pathlib import Path
import sys

REQUIRED = (
    'config.json', 'source/examples/nico-local-dpf/vm.yaml',
    'source/examples/nico-local-dpf/deploy-vm.yaml',
    'source/examples/nico-local-dpf/deploy-vm.source.sha256',
    'bin/bmc-proxy', 'bin/dhcp-relay', 'bin/registry-proxy', 'bin/installer-media',
    'bin/oci-append', 'boot-artifacts/firmware-installer',
    'boot-artifacts/host-firmware-installer', 'boot-artifacts/nico-local-tftpd',
    'boot-artifacts/dpu-installer-template.img',
    'install-images/dpu/top-hash', 'install-images/dpu/layer-sha256',
    'install-images/host/top-hash', 'install-images/host/layer-sha256',
    'cni/cni-cluster.ref', 'cni/cni-image.id', 'cni/cni-image.ref', 'cni/cni-image.tar.gz', 'cni/.complete',
)


def inventory(runtime):
    result = {}
    names = set(REQUIRED)
    names.update(str(path.relative_to(runtime)) for path in (runtime / "boot-artifacts").rglob("*") if path.is_file())
    for name in sorted(names):
        path = runtime / name
        if not path.is_file() or (name != 'cni/.complete' and path.stat().st_size == 0):
            raise ValueError(f'missing runtime artifact {name}; run build-nico-vm-runtime')
        digest = hashlib.sha256()
        with path.open('rb') as content:
            for chunk in iter(lambda: content.read(1024 * 1024), b''):
                digest.update(chunk)
        result[name] = digest.hexdigest()
    return result


def main(mode, runtime):
    receipt = runtime / 'runtime-artifacts.json'
    actual = {'version': 'v1', 'sha256': inventory(runtime)}
    if mode == 'record':
        temporary = receipt.with_suffix('.tmp')
        temporary.write_text(json.dumps(actual, sort_keys=True) + '\n')
        temporary.replace(receipt)
    elif mode == 'check':
        if json.loads(receipt.read_text()) != actual:
            raise ValueError('runtime artifacts changed; run build-nico-vm-runtime before deployment')
    else:
        raise ValueError('expected record or check')


if __name__ == '__main__':
    main(sys.argv[1], Path(sys.argv[2]))
