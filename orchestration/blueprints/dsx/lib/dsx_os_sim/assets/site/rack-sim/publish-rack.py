#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""publish-rack.py DEVICES_JSON IFACES_DIR: print the rack inventory the simulator publishes (`dsx-site-rack inventory`),
in the bring-up's rack-inventory format: the rack, its group (topology dsxsim_vr selects the DSXSIM_VR_NVIDIA rack
profile), factory credentials, and per device its kind, name, manufacturer, chassis serial (read from the device's own
Redfish) and management MACs. The data hall hosts (dh-host, and dh2-host on BareMetal) are the rack's compute trays."""
import base64, json, ssl, sys, urllib.request
with open(sys.argv[1]) as f:
    mf = json.load(f)
ifdir = sys.argv[2]
ctx = ssl._create_unverified_context()
def get(ip, path):
    r = urllib.request.Request(f"https://{ip}/redfish/v1{path}",
                               headers={"Authorization": "Basic " + base64.b64encode(b"root:0penBmc").decode()})
    return json.load(urllib.request.urlopen(r, context=ctx, timeout=15))
devices = [{"kind": "compute", "name": "dh-host", "manufacturer": "HPE", "serial": "DSX-DH-0001",
            "bmc_mac": "02:00:00:03:00:04"}]
devices.append({"kind": "compute", "name": "dh2-host", "manufacturer": "HPE", "serial": "DSX-DH-0002",
                "bmc_mac": "02:00:00:04:00:04"})
devices.append({"kind": "compute", "name": "dh3-host", "manufacturer": "HPE", "serial": "DSX-DH-0003",
                "bmc_mac": "02:00:00:05:00:04"})
for d in mf["devices"]:
    n = ("ps" if d["kind"] == "power-shelf" else "sw") + str(d["index"])
    with open(f"{ifdir}/{n}-bmc.ip") as f:
        ip = f.read().strip()
    c = get(ip, "/Chassis/" + ("PowerShelf_0" if d["kind"] == "power-shelf" else "MGX_NVSwitch_0"))
    e = {"kind": d["kind"], "name": d["label"], "manufacturer": c["Manufacturer"], "serial": c["SerialNumber"],
         "bmc_mac": d["interfaces"][0]["mac"]}
    if d["kind"] == "switch":
        e["nvos_mac"] = d["interfaces"][1]["mac"]
    devices.append(e)
rack = {"rack_id": mf["rack_id"]}
# The data hall rack was named rack-0-0 to sort first in multi-rack inventories.
# Keep that name so the rack, power shelves and switch trays retain their display names.
rack["name"] = "rack-0-0"
# Hosts occupy the first NVL72 compute tray slots (U3, U4). They keep their VM names
# because the NICo UI terminal runs `vm shell <expected-machine name>`.
compute = 0
for d in devices:
    if d["kind"] == "compute":
        compute += 1
        d["labels"] = [f"slot_id:{2 + compute}", f"tray_idx:{compute}", "host_id:1"]
    else:
        i = int(d["name"].rsplit("-", 1)[1])
        d["name"] = f"rack-0-0-{'power-shelf' if d['kind'] == 'power-shelf' else 'switch-tray'}-{i}"
json.dump({"racks": [{**rack,
                      "group": {"id": mf["rack_id"] + "-group", "protocol": "NVLINK_V6", "topology": "dsxsim_vr"},
                      "bmc_credentials": {"username": "root", "password": "0penBmc"},
                      "nvos_credentials": {"username": "admin", "password": "admin"},
                      "retain_bmc_credentials": True, "devices": devices}]}, sys.stdout, indent=1)
