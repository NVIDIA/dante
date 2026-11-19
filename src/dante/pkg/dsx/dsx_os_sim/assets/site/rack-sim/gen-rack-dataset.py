#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Generate the dsx-site-stratum rack: one Vera Rubin NVL72 rack's power shelves and NVLink switch trays
(no compute trays: the data hall's own host is the rack's compute) from rack 01 of Stratum's
vera-rubin-nvl72-5-racks-external-dhcp fixture, plus a device manifest with each management interface's
MAC and its local listener ports.

InfraSim allows only same-generation devices in a rack, and NICo identifies a switch BMC by its
MGX_NVSwitch_0 chassis, which InfraSim serves only for the Vera Rubin switch tray; so the rack is VR.

Usage: gen-rack-dataset.py FIXTURE OUT_DATASET OUT_MANIFEST [RACK_ID]"""
import json, sys, yaml

fixture, out_ds, out_mf = sys.argv[1:4]
rack_id = sys.argv[4] if len(sys.argv) > 4 else "dsx-rack-01"
with open(fixture) as f:
    src = yaml.safe_load(f)
rack = "lab-vera-rubin-rack-01"
keep_types = {"vera-rubin-power-shelf-110kw", "vera-rubin-nvl-switch-tray", "vera-rubin-rack-busbar-5000a"}
eq = [e for e in src["equipment"]
      if e["label"] in ("lab-row-01-rpp", rack) or (e.get("container") == rack and e["type"] in keep_types)]
labels = {e["label"] for e in eq}
devices, port = [], 20000
# Locally administered MACs 02:00:00:04:<role>:<index>: role 01 shelf BMC, 02 switch BMC, 03 switch NVOS.
for e in eq:
    e["children"] = [c for c in e.get("children") or [] if c in labels]
    if e.get("parent") not in labels:
        e["parent"] = None
    e.pop("management_interfaces", None)
    if e["type"] == "vera-rubin-power-shelf-110kw":
        i = int(e["metadata"]["shelf_index"])
        e["protocols"] = [{"type": "Redfish", "address": "0.0.0.0", "port": port}]
        devices.append({"label": e["label"], "kind": "power-shelf", "index": i,
                        "interfaces": [{"id": "bmc", "mac": f"02:00:00:04:01:{i:02x}", "ports": {"443": port}}]})
        port += 1
    elif e["type"] == "vera-rubin-nvl-switch-tray":
        i = int(e["metadata"]["switch_index"])
        rf, nvue, ssh, nmxc, gnmi = range(port, port + 5)
        port += 5
        nvos = [p for p in e["protocols"] if p["type"] == "NVOS"][0]
        serial = f"DSXSIM-NVST-{i:02d}"
        e["protocols"] = [
            {"type": "Redfish", "address": "0.0.0.0", "port": rf},
            {"type": "NVOS", "address": "0.0.0.0", "nvue_port": nvue, "ssh_port": ssh, "nmxc_port": nmxc,
             "hostname": e["label"], "serial_number": serial, "management_mac": f"02:00:00:04:03:{i:02x}",
             "profile_selection": nvos["profile_selection"],
             "tls": {"generated_self_signed": True}, "gnmi": {"enabled": True, "port": gnmi}}]
        devices.append({"label": e["label"], "kind": "switch", "index": i, "nvos_serial": serial, "interfaces": [
            {"id": "bmc", "mac": f"02:00:00:04:02:{i:02x}", "ports": {"443": rf}},
            {"id": "nvos", "mac": f"02:00:00:04:03:{i:02x}",
             "ports": {"443": nvue, "22": ssh, "9370": nmxc, "9339": gnmi}}]})
out = {k: src[k] for k in ("version", "defaults")}
out.update(name="dsx-site-stratum rack",
           description="One Vera Rubin NVL72 rack of power shelves and NVLink switch trays for the dsx-site data hall",
           metadata=dict(src["metadata"], datacenter_id="dsx-site-stratum", datacenter_name="dsx-site-stratum rack"),
           equipment=eq)
with open(out_ds, "w") as f:
    yaml.safe_dump(out, f, sort_keys=False)
with open(out_mf, "w") as f:
    json.dump({"rack_id": rack_id, "rack_label": rack, "devices": devices}, f, indent=1)
print(f"{len(devices)} devices, {sum(len(d['interfaces']) for d in devices)} interfaces")
