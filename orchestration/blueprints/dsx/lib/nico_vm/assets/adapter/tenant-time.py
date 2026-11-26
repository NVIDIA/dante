#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Bake the configured NICo time servers into the modeled tenant OS."""
import ipaddress
import json
from pathlib import Path
import sys

import yaml


def configure(runtime):
    config = json.loads((runtime / 'config.json').read_text())
    values = yaml.safe_load((Path(config['source_path']) / 'helm-prereqs/values/nico-core.yaml').read_text())
    servers = values['nico-dhcp']['config']['kea']['hookParameters']['ntpServer']
    servers = [str(ipaddress.IPv4Address(server.strip())) for server in servers.split(',')]
    if not servers or any(ipaddress.IPv4Address(server).is_unspecified or
                          ipaddress.IPv4Address(server).is_multicast for server in servers):
        raise ValueError('NICo tenant time requires unicast IPv4 NTP servers')
    example = runtime / 'source/examples/nico-local-dpf/host-os'
    recipe = example / 'Image.pkr.hcl'
    original = recipe.read_text()
    provisioner = '''  provisioner "file" {
    source      = "90-nico-local.sources"
    destination = "/tmp/90-nico-local.sources"
  }
'''
    install = '''      "sudo install -m 0644 /tmp/90-nico-local.sources /etc/chrony/sources.d/90-nico-local.sources",
      "sudo mv /etc/chrony/sources.d/ubuntu-ntp-pools.sources /etc/chrony/sources.d/ubuntu-ntp-pools.sources.disabled",
'''
    if provisioner not in original:
        anchor = '  provisioner "file" {\n    source      = "91-nico-local-fmds.cfg"'
        packages = 'curl frr netcat-openbsd iproute2 ethtool'
        clean = '      "sudo cloud-init clean --logs",\n'
        if any(original.count(value) != 1 for value in (anchor, packages, clean)):
            raise ValueError('modeled tenant OS recipe contract changed')
        updated = original.replace(anchor, provisioner + anchor).replace(packages, packages + ' chrony')
        updated = updated.replace(clean, install + clean)
    else:
        if original.count(provisioner) != 1 or original.count(install) != 1:
            raise ValueError('incomplete modeled tenant time configuration')
        updated = original
    (example / '90-nico-local.sources').write_text(''.join(f'server {server} iburst\n' for server in servers))
    recipe.write_text(updated)


if __name__ == '__main__':
    configure(Path(sys.argv[1]))
