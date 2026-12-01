#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Read the host boot selection through an authorized workshop NICo REST gateway."""
import argparse
import json
import time
from pathlib import Path
from urllib.parse import quote
from urllib.request import urlopen


def observe(base_url, selection):
    def fields(resource, identity, names):
        url = base_url.rstrip("/") + "/" + resource + "/" + quote(identity, safe="")
        with urlopen(url, timeout=10) as response:
            data = json.load(response)
        return {name: data.get(name) for name in names}

    timestamp = time.time()
    machine = fields("machine", selection["machine"], ("id", "instanceId", "status"))
    instance = fields("instance", selection["instance"],
                      ("id", "machineId", "status", "operatingSystemId", "interfaces", "ipxeScript"))
    os = fields("operating-system", selection["os"],
                ("id", "isActive", "ipxeScript", "ipxeTemplateArtifacts"))
    return dict(observedAt=timestamp, machine=machine, instance=instance, os=os)


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("base_url", help="NICo REST gateway URL through the selected organization's /nico prefix")
    cli.add_argument("selection", type=Path)
    args = cli.parse_args()
    print(json.dumps(observe(args.base_url, json.loads(args.selection.read_bytes()))))
