#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Gateways on site-router for each tenant L3 VNI HBN advertises (DANTE's fabric/evpn-gateway.py).

HBN encapsulates only on VNIs it hosts, so each tenant VNI gets a router VRF that imports the services' routes and
routes the default and site-admin out the services VRF's uplink. Run by dsx-fabric-router-gateways.timer.
"""
import json
import re
import subprocess
import sys

ASN = 4266030000
# Every bundle's payload carries this file; the dpf blocks keep the non-DPF payload byte-identical.
SERVICE_RETURN = 50200  # NICo's route target on tenant routes; the VNI's own route target rides along
# NICo's EXTERNAL routing profile (the VMaaS infrastructure VPC) exports :50500 instead of :50200. HBN encapsulates on
# that VPC's VNI too, so the router must host it as well: the profile targets mark tenant routes, and are never a VNI.
EXTERNAL = 50500
TENANT_TARGETS = {SERVICE_RETURN, EXTERNAL}
SERVICES = 50100
PROFILE_TARGETS = TENANT_TARGETS | {SERVICES, 50400}  # also the services and HBN admin route targets
ADMIN_VNIS = {61325, 61326}  # the CSC and data hall NICos' admin VNIs; their gateways are static (frr.conf)
UPLINK, UPLINK_GATEWAY = 'bmcadmin', '10.44.0.1'  # the services VRF's uplink (start.sh)


def run(*args, check=True):
    return subprocess.run(args, check=check, capture_output=True, text=True, timeout=60).stdout


def vtysh(*args):
    return run('podman', 'exec', 'nico-local-router', 'vtysh', *args)


def tenant_vnis():
    routes = json.loads(vtysh('-c', 'show bgp l2vpn evpn route type prefix json'))
    vnis = set()
    for rd in routes.values():
        for route in rd.values() if isinstance(rd, dict) else ():
            for paths in route.get('paths', []) if isinstance(route, dict) else ():
                for path in paths if isinstance(paths, list) else [paths]:
                    community = path.get('extendedCommunity', {}).get('string', '')
                    targets = {int(n) for n in re.findall(rf'RT:{ASN}:(\d+)', community)}
                    # A PRIVILEGED_INTERNAL VPC exports only the services target (:50100); HBN advertises it over
                    # its unnumbered uplinks (link-local peers), the shims from the site fabric.
                    hbn_services = SERVICES in targets and str(path.get('peerId', '')).startswith('fe80:')
                    if targets & TENANT_TARGETS or hbn_services:
                        vnis |= {n for n in targets - PROFILE_TARGETS if 1 <= n <= 16777215 and n not in ADMIN_VNIS}
    return vnis


def ensure_links(vni):
    # VLANs 3002-4001: never the admin VLAN 3001 (start.sh); distinct while the tenant VNIs span under 1000.
    vrf, svi, vid = f'nvr{vni}', f'svi{vni}', 3002 + vni % 1000
    tunnels = json.loads(run('bridge', '-j', 'vlan', 'tunnelshow', 'dev', 'vxlan-evpn'))
    mapped = {t['vlan']: t['tunid'] for entry in tunnels for t in entry.get('tunnels', [])}
    if mapped.get(vid, vni) != vni:
        raise ValueError(f'VLAN {vid} already carries VNI {mapped[vid]}, not {vni}')
    if run('ip', 'link', 'show', vrf, check=False) == '':
        run('ip', 'link', 'add', vrf, 'type', 'vrf', 'table', str(10_000_000 + vni))
    run('bridge', 'vlan', 'add', 'dev', 'br-evpn', 'vid', str(vid), 'self')
    run('bridge', 'vlan', 'add', 'dev', 'vxlan-evpn', 'vid', str(vid))
    run('bridge', 'vni', 'add', 'dev', 'vxlan-evpn', 'vni', str(vni), check=False)
    if vid not in mapped:
        run('bridge', 'vlan', 'add', 'dev', 'vxlan-evpn', 'vid', str(vid), 'tunnel_info', 'id', str(vni))
    if run('ip', 'link', 'show', svi, check=False) == '':
        run('ip', 'link', 'add', svi, 'link', 'br-evpn', 'type', 'vlan', 'id', str(vid))
    mac = '02:00:01:' + ':'.join(f'{b:02x}' for b in vni.to_bytes(3, 'big'))
    run('ip', 'link', 'set', svi, 'master', vrf, 'address', mac, 'addrgenmode', 'none', 'mtu', '1450', 'up')
    run('ip', 'link', 'set', vrf, 'up')
    run('ip', 'route', 'replace', 'table', str(10_000_000 + vni), 'unreachable', 'default', 'metric', '4278198272')
    run('sysctl', '-qw', f'net.ipv4.conf.{svi}.rp_filter=0', f'net.ipv4.conf.{vrf}.rp_filter=0')


def configure(vni):
    vtysh('-c', 'configure terminal',
          '-c', f'vrf nvr{vni}', '-c', f'vni {vni}',
          '-c', f'ip route 0.0.0.0/0 {UPLINK_GATEWAY} {UPLINK} nexthop-vrf services',
          '-c', f'ip route 10.44.0.0/24 {UPLINK} nexthop-vrf services', '-c', 'exit-vrf',
          '-c', f'router bgp {ASN} vrf nvr{vni}', '-c', 'bgp router-id 10.120.0.1',
          '-c', 'address-family ipv4 unicast', '-c', 'network 0.0.0.0/0', '-c', 'network 10.44.0.0/24',
          '-c', 'exit-address-family', '-c', 'address-family l2vpn evpn', '-c', 'advertise ipv4 unicast',
          '-c', f'route-target import {ASN}:50100', '-c', f'route-target export {ASN}:{vni}', '-c', 'end')


def main():
    running, failed = vtysh('-c', 'show running-config'), False
    for vni in sorted(tenant_vnis()):
        try:
            ensure_links(vni)
            if f'router bgp {ASN} vrf nvr{vni}\n' not in running:
                configure(vni)
                print(f'gateway for tenant VNI {vni}')
        except (ValueError, subprocess.SubprocessError) as error:  # one VNI's failure must not block the others
            print(f'tenant VNI {vni}: {error}', file=sys.stderr)
            failed = True
    sys.exit(failed)


if __name__ == '__main__':
    main()
