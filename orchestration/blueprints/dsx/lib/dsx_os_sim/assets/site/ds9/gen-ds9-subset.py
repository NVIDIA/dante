#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""gen-ds9-subset.py: build a InfraSim configuration for a subset of the DS9 dataset (Stratum fixture
tests/fixtures/brickyard/brickyard-s115-pdn-nvl72-cooling.yaml, 82 Vera Rubin NVL72 racks) for the dsx-site
data hall, plus the device manifest that ds9-up.sh uses to give every management interface its own MAC,
fixed address and listener ports.

Selected racks keep their compute trays, NVLink switch trays, power shelves, busbar and rack power panel.
Every compute tray gets a BMC interface on ds9-oob and a boot NIC on ds9-host (NICo's host-inband segment for
DPU-less hosts); with --scout the boot NIC is the source of InfraSim's native simulated Scout (forge_agent role
scout), which calls the data hall NICo's DiscoverMachine. Switch trays get an NVOS protocol (NVUE, SSH, NMX-C,
gNMI, chassis location) as DANTE's RMS test topology declares them. Addresses are the fixed ones ds9-addr.py
writes (NICo's expected records declare the same).

MACs (locally administered): 02:00:00:<0x10 + rack index>:<role>:<index>; role 01 shelf BMC, 02 switch BMC,
03 switch NVOS, 04 compute BMC, 05 compute boot NIC.

Usage:
  gen-ds9-subset.py manifest FIXTURE OUT_DEVICES_JSON RACK [RACK...]
  gen-ds9-subset.py config FIXTURE DEVICES_JSON IP_DIR OUT_CONFIG_JSON [--scout] [--forge-endpoint URL] [--lite-on-shelves]

The power shelves are one of InfraSim's vendor Vera Rubin shelves, BMCs with no Systems (InfraSim's generic shelf, the
fixture's type, has no Systems either, and NICo 2.4 does not ingest it): the Delta shelf (DELTA_SHELF: PMC
firmware 3.3.8), which NICo 2.4 and later ingest by its manufacturer, or with --lite-on-shelves the Lite-On shelf
(LITE_ON_SHELF: PMC firmware 2.3.4), which NICo 2.5 and later ingest."""
import pathlib
import json, os, sys, yaml, argparse

# BMC and NVOS interfaces: NICo underlay segment ds9-oob (42 racks x 40 addresses do not fit the data hall's dh-oob).
OOB_NET = {"label": "ds9-oob", "family": "ipv4", "cidr": "10.48.0.0/21", "mtu": 1500, "gateway": "10.48.0.1"}
# Compute tray host NICs: NICo host-inband segment ds9-host (the data hall admin segment lives behind the DPUs).
ADMIN_NET = {"label": "ds9-host", "family": "ipv4", "cidr": "10.47.0.0/22", "mtu": 1500, "gateway": "10.47.0.1"}
NVOS_PROFILE = {"nvos_version": "25.03.0762", "hardware_platform": "vera-rubin-nvl-switch-tray"}
# InfraSim listener ports (one per protocol per device; 42 racks use 2814): all below 32768, where Linux's ephemeral
# range starts (InfraSim listeners there failed to bind at 42 racks).
PORT0 = int(os.environ.get("DS9_PORT0", "28000"))
DELTA_SHELF = {"type": "vera-rubin-power-shelf-110kw-delta", "firmware_version": "3.3.8"}
LITE_ON_SHELF = {"type": "vera-rubin-power-shelf-110kw-liteon", "firmware_version": "2.3.4"}


def load(fixture):
    return yaml.safe_load(pathlib.Path(fixture).read_text())


def selected(src, racks):
    eq = src["equipment"]
    keep = set(racks)
    by = {e["label"]: e for e in eq}
    for r in racks:
        if r not in by or by[r]["type"] != "vera-rubin-nvl72-rack":
            sys.exit(f"not a DS9 rack: {r}")
        if by[r].get("parent"):
            keep.add(by[r]["parent"])  # rack power panel
    for e in eq:
        if e.get("container") in racks:
            keep.add(e["label"])
    return [e for e in eq if e["label"] in keep]


def rack_names(src):
    """Display names as the demo dataset shows them: rack-<row>-<position>. Brickyard racks are s115-nvl72-<row>-<pos>
    (rows a1..f4); row is the rank of the row among all of the fixture's rows, so a name never depends on the selection.
    Rack 0 is the simulator's own rack (dsx-site-rack: the data hall hosts)."""
    racks = [e["label"] for e in src["equipment"] if e["type"] == "vera-rubin-nvl72-rack"]
    rows = sorted({r.rsplit("-", 2)[1] for r in racks})
    return {r: f"rack-{rows.index(r.rsplit('-', 2)[1]) + 1}-{r.rsplit('-', 1)[1]}" for r in racks}


NAMES = {"compute": "compute-tray", "switch": "switch-tray", "power-shelf": "power-shelf"}


def manifest(args):
    src = load(args.fixture)
    eq = selected(src, args.racks)
    names = rack_names(src)
    devices, port = [], PORT0
    for ri, rack in enumerate(args.racks):
        rb = 0x10 + ri
        tag = f"r{ri}"
        items = sorted((e for e in eq if e.get("container") == rack), key=lambda e: e["label"])
        for e in items:
            t, label = e["type"], e["label"]
            idx = int(label.rsplit("-", 1)[1])
            if t == "vera-rubin-power-shelf-110kw":
                devices.append({"label": label, "rack": rack, "kind": "power-shelf", "index": idx, "ports": {"redfish": port},
                                "interfaces": [{"name": f"{tag}ps{idx}b", "id": "bmc", "net": "oob",
                                                "mac": f"02:00:00:{rb:02x}:01:{idx:02x}", "ports": {"443": port}}]})
                port += 1
            elif t == "vera-rubin-nvl-switch-tray":
                rf, nvue, ssh, nmxc, gnmi = range(port, port + 5)
                port += 5
                devices.append({"label": label, "rack": rack, "kind": "switch", "index": idx,
                                "nvos_serial": f"DS9-{rack.split('-', 2)[2].upper()}-NVST{idx}",
                                "ports": {"redfish": rf, "nvue": nvue, "ssh": ssh, "nmxc": nmxc, "gnmi": gnmi},
                                "interfaces": [
                                    {"name": f"{tag}sw{idx}b", "id": "bmc", "net": "oob",
                                     "mac": f"02:00:00:{rb:02x}:02:{idx:02x}", "ports": {"443": rf}},
                                    {"name": f"{tag}sw{idx}n", "id": "nvos", "net": "oob",
                                     "mac": f"02:00:00:{rb:02x}:03:{idx:02x}",
                                     "ports": {"443": nvue, "22": ssh, "9370": nmxc, "9339": gnmi}}]})
            elif t == "vera-rubin-compute-tray":
                devices.append({"label": label, "rack": rack, "kind": "compute", "index": idx, "ports": {"redfish": port},
                                "interfaces": [
                                    {"name": f"{tag}ct{idx:02d}b", "id": "bmc", "net": "oob",
                                     "mac": f"02:00:00:{rb:02x}:04:{idx:02x}", "ports": {"443": port}},
                                    {"name": f"{tag}ct{idx:02d}h", "id": "boot-0", "net": "admin",
                                     "mac": f"02:00:00:{rb:02x}:05:{idx:02x}", "ports": {}}]})
                port += 1
    for d in devices:
        d["name"] = f"{names[d['rack']]}-{NAMES[d['kind']]}-{d['index']}"
    with open(args.out, "w") as handle:
        json.dump({"racks": args.racks, "rack_names": {r: names[r] for r in args.racks}, "devices": devices},
                  handle, indent=1)
    n = sum(len(d["interfaces"]) for d in devices)
    print(f"{len(devices)} devices, {n} interfaces, ports {PORT0}-{port - 1}")


def config(args):
    src = load(args.fixture)
    mf = json.loads(pathlib.Path(args.devices).read_text())
    eq = selected(src, mf["racks"])
    labels = {e["label"] for e in eq}
    devs = {d["label"]: d for d in mf["devices"]}
    ip = lambda name: pathlib.Path(f"{args.ipdir}/{name}.ip").read_text().strip()
    for e in eq:
        e["children"] = [c for c in e.get("children") or [] if c in labels]
        if e.get("parent") not in labels:
            e["parent"] = None
        if e.get("feeds"):
            e["feeds"] = [f for f in e["feeds"] if f.get("parent") in labels]
        d = devs.get(e["label"])
        if not d:
            continue
        mis = []
        for i in d["interfaces"]:
            net = OOB_NET if i["net"] == "oob" else ADMIN_NET
            assign = {"type": "static", "address": ip(i["name"]), "prefix": int(net["cidr"].split("/")[1]),
                      "gateway": net["gateway"]}
            mis.append({"id": i["id"], "kind": "boot" if i["id"].startswith("boot") else "bmc", "network": net["label"],
                        "mac": i["mac"], "assignment": assign})
        p = d["ports"]
        if d["kind"] == "switch":
            # NVOS owns its own management MAC; only the BMC is a InfraSim management interface.
            e["management_interfaces"] = [m for m in mis if m["id"] == "bmc"]
            e["protocols"] = [
                {"type": "Redfish", "address": "0.0.0.0", "port": p["redfish"], "management_interface": "bmc"},
                {"type": "NVOS", "address": "0.0.0.0", "nvue_port": p["nvue"], "ssh_port": p["ssh"],
                 "nmxc_port": p["nmxc"], "hostname": e["label"], "serial_number": d["nvos_serial"],
                 "management_mac": d["interfaces"][1]["mac"], "profile_selection": NVOS_PROFILE,
                 # NVUE platform/chassis-location: RMS reads the tray index to configure the NMX cluster (null -> error).
                 # As DANTE (rms_test/topology/config.go): switch N has tray index N-1 and slot number N.
                 "chassis_location": {"tray_index": str(d["index"] - 1), "slot_number": str(d["index"]),
                                      "chassis_sn": d["rack"].upper(), "topology_id": "VR NVL72"},
                 "tls": {"generated_self_signed": True}, "gnmi": {"enabled": True, "port": p["gnmi"]},
                 # As DANTE: the NMX controller endpoint (RMS ConfigureScaleUpFabricManager) and remote file transfer.
                 "nmxc": {"enabled": True, "accepted_minor_versions": [20, 5]},
                 "remote_transfer": {"enabled": True, "allowed_schemes": ["ftp", "http", "https", "scp", "sftp"]}}]
        else:
            e["management_interfaces"] = mis
            if d["kind"] == "power-shelf":
                e.update(LITE_ON_SHELF if args.lite_on_shelves else DELTA_SHELF)
            e["protocols"] = [{"type": "Redfish", "address": "0.0.0.0", "port": p["redfish"],
                               "management_interface": "bmc"}]
        if d["kind"] == "compute":
            e["dmi"] = {"board_name": "Vera Rubin Compute Tray", "product_name": "VR NVL72 Compute Tray",
                        "system_vendor": "NVIDIA", "product_serial": f"DS9-{e['label'].upper()}"}
            # Scout's DiscoveryInfo needs machine_arch (NICo rejects discovery without it): authored hardware facts.
            # A VR NVL72 compute tray: two NVIDIA Vera CPUs (88 cores, 176 threads each).
            e["hardware"] = {"architecture": "aarch64", "cpus": [{"model": "NVIDIA Vera", "vendor": "NVIDIA", "sockets": 2,
                                                                   "cores_per_socket": 88, "threads_per_socket": 176}]}
            # No modeled TPM: the data hall NICo runs with attestation off (as DANTE), because InfraSim's Scout
            # cannot answer NICo's attest-key challenge on a re-discovery.
            if args.scout:
                e["forge_agent"] = {"role": "scout", "service": "dh-nico", "source_interface": "boot-0"}
    out = {k: src[k] for k in ("version", "defaults") if k in src}
    md = dict(src["metadata"])
    md["last_updated"] = str(md.get("last_updated", ""))
    out.update(name=f"dsx-site DS9 subset ({len(mf['racks'])} racks)",
               description="DS9 (Brickyard s115) Vera Rubin NVL72 racks for the dsx-site data hall: " + ", ".join(mf["racks"]),
               metadata=dict(md, datacenter_id="dsx-site-ds9", datacenter_name="dsx-site DS9 subset"),
               management_networks=[OOB_NET, ADMIN_NET], equipment=eq)
    if args.scout:
        out["forge_services"] = [{"label": "dh-nico", "endpoint": args.forge_endpoint,
                                  "server_verification": "insecure"}]
    with open(args.out, "w") as handle:
        json.dump(out, handle, default=str)
    print(f"{len(eq)} equipment, scout={'on' if args.scout else 'off'}")


ap = argparse.ArgumentParser()
sp = ap.add_subparsers(dest="cmd", required=True)
m = sp.add_parser("manifest"); m.add_argument("fixture"); m.add_argument("out"); m.add_argument("racks", nargs="+")
c = sp.add_parser("config"); c.add_argument("fixture"); c.add_argument("devices"); c.add_argument("ipdir"); c.add_argument("out")
c.add_argument("--scout", action="store_true")
c.add_argument("--lite-on-shelves", action="store_true")
# The data hall NICo API's address (the data hall site configuration: nico-api's load-balancer VIP).
c.add_argument("--forge-endpoint", default="https://10.46.1.12:443")
a = ap.parse_args()
manifest(a) if a.cmd == "manifest" else config(a)
