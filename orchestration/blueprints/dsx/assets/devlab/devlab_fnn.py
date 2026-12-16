# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""ifupdown2 platform addon for the guestless HBN IPv4 host PF."""
import ipaddress
import json
from pathlib import Path
import re
import subprocess

try:
    from ifupdown2.ifupdownaddons.modulebase import moduleBase
except ModuleNotFoundError as exc:
    if exc.name != "ifupdown2":
        raise
    from ifupdownaddons.modulebase import moduleBase

HOST = "pf0hpf_if"
STATE = Path("/run/devlab-fnn-peer")


def allocation(stanzas):
    for stanza in stanzas or []:
        vrf = stanza.get_attr_value_first("vrf") or ""
        if not re.fullmatch(r"vpc_[0-9]+", vrf):
            continue
        for address in stanza.get_attr_value("address") or []:
            local = ipaddress.ip_interface(address)
            if local.version == 4 and local.network.prefixlen == 31:
                return vrf, str(ipaddress.IPv4Address(int(local.ip) ^ 1))
    return None


def neighbor(peer):
    rows = json.loads(subprocess.check_output(["ip", "-j", "-4", "neigh", "show", "to", peer, "dev", HOST]))
    return rows[0] if rows else {}


def set_peer(peer):
    # Release only a managed entry installed by this addon on this link.
    index = int(Path("/sys/class/net", HOST, "ifindex").read_text())
    if STATE.exists():
        old_index, old = json.loads(STATE.read_text())
        if old_index == index and old != peer and "managed" in neighbor(old):
            subprocess.run(["ip", "-4", "neigh", "del", old, "dev", HOST], check=True)
        if old_index != index or old != peer:
            STATE.unlink()
    if peer is None:
        return
    current = neighbor(peer)
    if ("managed" in current or "extern_learn" in current or "extern_valid" in current or
            {"PERMANENT", "NOARP"}.intersection(current.get("state", []))):
        return
    # The kernel solicits the peer over the dedicated virtual wire and refreshes
    # it while idle. No IP-to-MAC mapping or NICo firewall rule is synthesized.
    subprocess.run(["ip", "-4", "neigh", "replace", peer, "dev", HOST, "nud", "none", "managed"], check=True)
    tmp = STATE.with_suffix(".tmp")
    tmp.write_text(json.dumps([index, peer]))
    tmp.replace(STATE)


class devlab_fnn(moduleBase):
    def get_ops(self):
        return ["pre-up", "post-up", "pre-down"]

    def run(self, ifaceobj, operation, ifaceobj_getfunc=None, **kwargs):
        name = ifaceobj.name
        if operation == "pre-down":
            if name == HOST and STATE.exists():
                set_peer(None)
            return
        link = allocation(ifaceobj_getfunc(HOST))
        if not link:
            if name == HOST and operation == "post-up" and STATE.exists():
                set_peer(None)
            return
        vrf, peer = link
        svi = (ifaceobj.get_attr_value_first("vrf") == vrf and
               ifaceobj.get_attr_value_first("vlan-raw-device") == "br_default")
        if name not in (HOST, vrf) and not svi:
            return
        if operation == "pre-up":
            # Stock address configuration consumes this attribute during ifup.
            # Tenant transit goes through HBN's programmed OVS forwarding path.
            ifaceobj.replace_config("ip-forward", "off")
        elif name == HOST and operation == "post-up":
            set_peer(peer)
