#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""ds9-addr.py DEVICES_JSON IP_DIR: write the DS9 racks' fixed addresses, one <iface>.ip file each.

Compute boot NICs: ds9-host 10.47.0.0/22, address 10.47.0.11 + 18 * rack index + tray - 1. BMC and NVOS interfaces:
ds9-oob 10.48.0.0/21, address 10.48.0.16 + 40 * rack index + position in the rack (compute BMCs, switch BMCs, switch
NVOS, shelf BMCs). ds9-dcim.py declares the same addresses to NICo (fixed expected-record addresses), so the
formulas are the contract between the simulator and the site's DCIM."""
import pathlib
import ipaddress, json, sys
mf = json.loads(pathlib.Path(sys.argv[1]).read_text()); ipdir = sys.argv[2]
racks = {r: i for i, r in enumerate(mf["racks"])}
plan = {}
for d in mf["devices"]:
    for i in d["interfaces"]:
        if i["id"] == "boot-0":
            plan[i["name"]] = ipaddress.ip_address("10.47.0.11") + 18 * racks[d["rack"]] + d["index"] - 1
order = {"compute": 0, "switch": 1, "power-shelf": 3}
for r, ri in racks.items():
    ifs = []
    for d in (d for d in mf["devices"] if d["rack"] == r):
        for i in d["interfaces"]:
            if i["id"] in ("bmc", "nvos"):
                ifs.append((order[d["kind"]] + (1 if i["id"] == "nvos" else 0), d["index"], i["name"]))
    for k, (_, _, name) in enumerate(sorted(ifs)):
        plan[name] = ipaddress.ip_address("10.48.0.16") + 40 * ri + k
nets = (ipaddress.ip_network("10.47.0.0/22"), ipaddress.ip_network("10.48.0.0/21"))
assert all(any(a in n and a != n.broadcast_address for n in nets) for a in plan.values()), "address out of range"
assert len(set(plan.values())) == len(plan), "duplicate address"
for name, addr in plan.items():
    pathlib.Path(f"{ipdir}/{name}.ip").write_text(f"{addr}\n")
print(f"{len(plan)} fixed addresses")
