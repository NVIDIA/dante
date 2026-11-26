#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""dcim-plan.py [INVENTORY]: the simulator's DCIM. Prints the nico-admin-cli arguments, one command per line and
shell-quoted, that declare the data hall's racks to its NICo the way a site's DCIM does: the rack group (whose topology
selects the rack profile), each expected rack, its NVLink switches and power shelves, and the rack ID on its compute
hosts' expected machines. INVENTORY defaults to the rack's published inventory (`dsx-site-rack inventory`).
INVENTORY (JSON):
  {"racks": [{"rack_id": "...", "name": "...",                              # name: optional display name
              "group": {"id": "...", "protocol": "NVLINK_V6", "topology": "..."},
              "bmc_credentials": {"username": "...", "password": "..."},   # factory BMC login
              "nvos_credentials": {"username": "...", "password": "..."},
              "retain_bmc_credentials": false,                             # true: NICo keeps the factory login
              "devices": [{"kind": "compute|switch|power-shelf", "name": "...", "manufacturer": "...",
                           "serial": "...", "bmc_mac": "...", "nvos_mac": "...",
                           "labels": ["slot_id:3", ...]}]}]}                # labels: optional, compute hosts
Compute hosts must already be expected machines (machineIngest); they are matched by BMC MAC."""
import pathlib
import json, shlex, sys

TYPES = {"compute": "Compute", "switch": "Switch", "power-shelf": "PowerShelf"}
q = lambda *a: " ".join(shlex.quote(str(x)) for x in a)
for rack in json.loads(pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else "/var/lib/dsx-site-rack/rack-inventory.json").read_text())["racks"]:
    rid, group, devices = rack["rack_id"], rack["group"], rack["devices"]
    bmc, nvos = rack["bmc_credentials"], rack.get("nvos_credentials") or {}
    retain = "true" if rack.get("retain_bmc_credentials") else "false"
    members = [{"type": TYPES[d["kind"]], "manufacturer": d["manufacturer"], "id": d["serial"]} for d in devices]
    print(q("expected-rack-group", "add", group["id"], group["protocol"], group["topology"],
            "--rack", json.dumps({"rack_id": rid, "members": members}, separators=(",", ":"))))
    name = rack.get("name", rid)
    print(q("expected-rack", "add", rid, "--meta-name", name,
            # NICo REST stores expected racks with a NOT NULL description; without one its site worker fails every
            # inventory sync ("null value in column description of relation expected_rack").
            "--meta-description", "Simulator rack " + name))
    for d in devices:
        labels = [a for label in d.get("labels", []) for a in ("--label", label)]
        if d["kind"] == "compute":
            # A rack with a display name ("name") names its compute hosts too (their VM names).
            named = ["--meta-name", d["name"]] if "name" in rack else []
            print(q("expected-machine", "patch", "-a", d["bmc_mac"], "--rack-id", rid, *named, *labels))
        elif d["kind"] == "switch":
            print(q("expected-switch", "add", "-a", d["bmc_mac"], "-u", bmc["username"], "-p", bmc["password"],
                    "-s", d["serial"], "--nvos-mac-address", d["nvos_mac"], "--nvos-username", nvos["username"],
                    "--nvos-password", nvos["password"], "--rack_id", rid, "--meta-name", d["name"],
                    "--bmc-retain-credentials", retain))
        else:
            print(q("expected-power-shelf", "add", "-a", d["bmc_mac"], "-u", bmc["username"], "-p", bmc["password"],
                    "-s", d["serial"], "--rack_id", rid, "--meta-name", d["name"], "--bmc-retain-credentials", retain))
