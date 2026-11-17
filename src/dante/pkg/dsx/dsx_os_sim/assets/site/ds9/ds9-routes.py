#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""ds9-routes.py IFACES IP_DIR UPSTREAM: the DS9 BMC router's routes (ds9-bmc-router.py), as JSON on stdout.

Each DS9 BMC address (a *b interface's fixed ds9-oob address) maps to its StratumSim Redfish port, each switch's NVOS
address (*n) to its NVOS ports (443 NVUE, 22 SSH, 9370 NMX-C, 9339 gNMI); UPSTREAM is the one address of the
simulator's netns ds9 on ds9-oob that StratumSim's listeners answer on."""
import pathlib
import ipaddress, json, sys
ifaces, ipdir, upstream = sys.argv[1:4]
routes = {"upstream": str(ipaddress.IPv4Address(upstream)), "bmcs": {}, "relays": {}}
for line in pathlib.Path(ifaces).read_text().splitlines():
    name, _mac, net, _label, *ports = line.split()
    if net != "oob":
        continue
    address = pathlib.Path(f"{ipdir}/{name}.ip").read_text().strip()
    ports = dict(p.split(":") for p in ports)
    if name.endswith("b"):
        routes["bmcs"][address] = int(ports["443"])
    elif name.endswith("n"):
        routes["relays"][address] = {k: int(v) for k, v in ports.items()}
assert routes["bmcs"] and not set(routes["bmcs"]) & set(routes["relays"])
json.dump(routes, sys.stdout, sort_keys=True)
print()
