#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""ds9-dcim.py DEVICES_JSON IP_DIR [RACK...]: the DCIM declaration of the DS9 racks to the data hall NICo, one
nico-admin-cli command per line (as dcim-plan.py does for dsx-rack-01). Per rack: the rack group (topology
vr_nvl72r1_c2g4 selects VR_NVL72R1_C2G4_NVIDIA: 18 compute, 9 switches, 4 power shelves), the expected rack, its
switches and power shelves, and each compute tray as an expected machine without a DPU whose boot NIC is its primary
host interface on ds9-host. Every address is the fixed one ds9-addr.py wrote (ds9-oob and ds9-host have no DHCP).
Serials come from each device's Redfish (its InfraSim port on the upstream address, with the DS9 BMC router's serial
fix), as NICo reads them through the router: compute System_0, switch MGX_NVSwitch_0, power shelf PowerShelf_0.
RACK...: only these racks. DS9_UPSTREAM: InfraSim's address (default 10.48.0.2)."""
import pathlib
import base64, hashlib, json, os, re, shlex, ssl, sys, urllib.request

mf = json.loads(pathlib.Path(sys.argv[1]).read_text()); ipdir = sys.argv[2]; only = set(sys.argv[3:])
BMC = ("root", "0penBmc"); NVOS = ("admin", "admin")
ctx = ssl._create_unverified_context()
q = lambda *a: " ".join(shlex.quote(str(x)) for x in a)
UPSTREAM = os.environ.get("DS9_UPSTREAM", "10.48.0.2")
SERIAL = re.compile(rb"(?:STRATUMSIM|INFRASIM)-(?:CHS|SYS)-[A-Z0-9-]+")  # as ds9-bmc-router.py rewrites them
def get(port, path):
    r = urllib.request.Request(f"https://{UPSTREAM}:{port}/redfish/v1{path}",
                               headers={"Authorization": "Basic " + base64.b64encode(":".join(BMC).encode()).decode()})
    with urllib.request.urlopen(r, context=ctx, timeout=15) as response:
        data = response.read()
    return json.loads(SERIAL.sub(lambda m: b"SIM-" + hashlib.sha256(m.group(0)).hexdigest()[:16].upper().encode(), data))
ip = lambda name: pathlib.Path(f"{ipdir}/{name}.ip").read_text().strip()
TYPES = {"compute": "Compute", "switch": "Switch", "power-shelf": "PowerShelf"}
def placement(d):  # NVL72 layout, top to bottom: shelves 1-2, compute 1-10, switches 1-9, compute 11-18, shelves 3-4
    i, kind = d["index"], d["kind"]
    slot = (i if i <= 2 else 28 + i) if kind == "power-shelf" else (2 + i if i <= 10 else 11 + i) if kind == "compute" else 12 + i
    # NICo keeps rack placement as these labels on the expected record (the UI's Slot/Tray/Host); hostId is 1 for compute.
    return ["--label", f"slot_id:{slot}", "--label", f"tray_idx:{i}", "--label", f"host_id:{1 if kind == 'compute' else 0}"]
for rack in mf["racks"]:
    if only and rack not in only: continue
    devs = [d for d in mf["devices"] if d["rack"] == rack]
    for d in devs:
        i = {x["id"]: x for x in d["interfaces"]}
        d["_bmc_ip"] = ip(i["bmc"]["name"])
        path = {"compute": "/Systems/System_0", "switch": "/Chassis/MGX_NVSwitch_0", "power-shelf": "/Chassis/PowerShelf_0"}[d["kind"]]
        r = get(i["bmc"]["ports"]["443"], path)
        d["_serial"], d["_mfr"] = r["SerialNumber"], r.get("Manufacturer") or "NVIDIA"
    members = [{"type": TYPES[d["kind"]], "manufacturer": d["_mfr"], "id": d["_serial"]} for d in devs]
    print(q("expected-rack-group", "add", rack + "-group", "NVLINK_V6", "vr_nvl72r1_c2g4",
            "--rack", json.dumps({"rack_id": rack, "members": members}, separators=(",", ":"))))
    # The rack ID stays the fixture's label; the name is what the UI shows (rack-<row>-<position>, gen-ds9-subset.py).
    name = mf.get("rack_names", {}).get(rack, rack)
    print(q("expected-rack", "add", rack, "--meta-name", name,
            # NICo REST stores expected racks with a NOT NULL description; without one its site worker fails every
            # inventory sync ("null value in column description of relation expected_rack").
            "--meta-description", f"DS9 VR NVL72 rack {name} ({rack})"))
    for d in devs:
        i = {x["id"]: x for x in d["interfaces"]}
        if d["kind"] == "compute":
            nics = [{"mac_address": i["boot-0"]["mac"], "role": "host", "primary": True, "ip_allocation": "fixed",
                     "network_segment_type": 3, "fixed_ip": ip(i["boot-0"]["name"]), "fixed_mask": "255.255.252.0",
                     "fixed_gateway": "10.47.0.1"}]
            print(q("expected-machine", "add", "-a", i["bmc"]["mac"], "-u", BMC[0], "-p", BMC[1], "-s", d["_serial"],
                    "--rack_id", rack, "--meta-name", d.get("name", d["label"]), *placement(d), "--interfaces", json.dumps(nics, separators=(",", ":")),
                    "--dpu-policy", "ignore", "--dpf-enabled", "false", "--bmc-ip-address", d["_bmc_ip"],
                    "--bmc-ip-allocation", "fixed", "--bmc-retain-credentials", "true"))
        elif d["kind"] == "switch":
            print(q("expected-switch", "add", "-a", i["bmc"]["mac"], "-u", BMC[0], "-p", BMC[1], "-s", d["_serial"],
                    "--nvos-mac-address", i["nvos"]["mac"], "--nvos-username", NVOS[0], "--nvos-password", NVOS[1],
                    "--rack_id", rack, "--meta-name", d.get("name", d["label"]), *placement(d), "--bmc-retain-credentials", "true",
                    "--bmc-ip-address", d["_bmc_ip"], "--nvos-ip-address", ip(i["nvos"]["name"])))
        else:
            print(q("expected-power-shelf", "add", "-a", i["bmc"]["mac"], "-u", BMC[0], "-p", BMC[1], "-s", d["_serial"],
                    "--rack_id", rack, "--meta-name", d.get("name", d["label"]), *placement(d), "--bmc-retain-credentials", "true",
                    "--bmc-ip-address", d["_bmc_ip"]))
