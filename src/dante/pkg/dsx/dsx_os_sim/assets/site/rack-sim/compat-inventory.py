#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""compat-inventory.py INVENTORY: print the rack inventory with dh-host as its only compute tray, the shape bring-up
pipelines from before the simulator's DCIM (`dsx-site-rack dcim`) expect: they declare every listed compute tray as an
existing expected machine, and those pipelines ingest only dh-host. `dsx-site-rack inventory --all` lists every tray."""
import pathlib
import json, sys
inv = json.loads(pathlib.Path(sys.argv[1]).read_text())
for rack in inv["racks"]:
    rack["devices"] = [d for d in rack["devices"] if d["kind"] != "compute" or d["name"] == "dh-host"]
json.dump(inv, sys.stdout, indent=1)
