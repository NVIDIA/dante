#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Check schema and course inventory without contacting a running lab."""
import argparse
from collections import Counter
import hashlib
import ipaddress
import json
from pathlib import Path
import re
import tomllib

import jsonschema
import yaml


def require(condition, message):
    if not condition:
        raise ValueError(message)


def validate(repo, dataset):
    schema_path = repo / 'schemas/datacenter-schema.yaml'
    raw = dataset.read_bytes()
    config = yaml.safe_load(raw)
    schema = yaml.safe_load(schema_path.read_text())
    jsonschema.Draft202012Validator.check_schema(schema)
    jsonschema.Draft202012Validator(schema).validate(config)
    entries = config['equipment']
    items = {item['label']: item for item in entries}
    require(len(items) == len(entries), 'Equipment labels must be unique')
    counts = Counter(item['type'] for item in entries)
    require(counts == {
        'power-distribution-unit': 1, 'gb200-nvl72-rack': 1,
        'gb200-rack-busbar-1400a': 1, 'gb200-power-shelf-33kw': 1,
        'gb200-compute-tray': 3, 'bluefield-dpu': 3,
        'gb200-nvl-switch-tray': 1,
    }, 'Inventory must remain the agreed three-host rack')
    networks = {n['label']: ipaddress.ip_network(n['cidr'])
                for n in config['management_networks']}
    macs, addresses, ports, serials = set(), set(), set(), set()
    redfish, nvos = [], []
    for item in entries:
        for field in ['parent', 'container']:
            ref = item.get(field)
            if ref:
                require(ref in items, f"{item['label']} has unknown {field}")
                seen, cursor = set(), item['label']
                while cursor:
                    require(cursor not in seen, f'Cyclic {field} relationship')
                    seen.add(cursor)
                    cursor = items[cursor].get(field)
        for child in item.get('children', []):
            require(child in items, 'Unknown power child')
            target = items[child]
            feeds = [f['parent'] for f in target.get('feeds', [])]
            require(target.get('parent') == item['label'] or item['label'] in feeds,
                    f"{child} does not receive power from its declared parent")
        interfaces = {v['id']: v for v in item.get('management_interfaces', [])}
        require(len(interfaces) == len(item.get('management_interfaces', [])),
                'Interface IDs must be unique within their equipment')
        for interface in interfaces.values():
            mac = interface['mac'].lower()
            require(re.fullmatch(r'02(?::[0-9a-f]{2}){5}', mac), 'Use a local unicast MAC')
            require(mac not in macs, f'Duplicate interface MAC {mac}')
            macs.add(mac)
            require(interface['network'] in networks, 'Unknown interface network')
            assignment = interface['assignment']
            if assignment['type'] == 'static':
                address = ipaddress.ip_address(assignment['address'])
                require(address in networks[interface['network']], 'Address outside its network')
                require(str(address) not in addresses, 'Duplicate static interface address')
                addresses.add(str(address))
        for protocol in item.get('protocols', []):
            require(protocol['address'] == '0.0.0.0', 'Listeners must be pod-reachable')
            require(protocol['endpoint_mode'] == 'direct', 'Use DANTE-supported direct listeners')
            require(protocol['management_interface'] in interfaces, 'Unknown protocol interface')
            if protocol['type'] == 'Redfish':
                redfish.append(item['label'])
                require(protocol['scheme'] == 'https', 'BMC endpoint must use HTTPS')
                listener_ports = [protocol['port']]
            else:
                require(protocol['type'] == 'NVOS', 'Unexpected protocol in minimal lab')
                require('port' not in protocol, 'NVOS must use its actual named ports')
                require(protocol['management_mac'] == interfaces['nvos']['mac'],
                        'NVOS MAC must match its selected interface')
                require(protocol['profile_selection'] == {
                    'nvos_version': '25.02', 'hardware_platform': 'gb200-nvl-switch-tray'},
                    'Use the admitted GB200 NVOS version/platform pair')
                nvos.append(item['label'])
                listener_ports = [protocol[key] for key in ['nvue_port', 'ssh_port', 'nmxc_port']]
            for port in listener_ports:
                require(0 < port < 65536 and port not in {8088, 8089}, 'Reserved/invalid port')
                require(port not in ports, f'Duplicate TCP listener port {port}')
                ports.add(port)
        for boot in item.get('boot_options', []):
            source = boot['interface']
            require(source['equipment'] in items, 'Unknown boot-interface equipment')
            require(any(v['id'] == source['id'] and v['kind'] == 'boot'
                        for v in items[source['equipment']]['management_interfaces']),
                    'Boot option must reference a real boot interface')
        require('forge_agent' not in item, 'Unbound agents must not start during equipment load')
        if 'dmi' in item:
            serial = item['dmi']['product_serial']
            require(serial not in serials, 'Each managed host/DPU needs a unique product serial')
            serials.add(serial)
            system = [v['serial_number'] for v in item['hardware_identity'] if v['kind'] == 'system']
            require(system == [serial], 'DMI and authored System identity must agree')
    for i in range(1, 4):
        host, dpu = items[f'host-{i:02}'], items[f'dpu-{i:02}']
        require(host['attachments'] == [{'kind': 'pcie_card', 'slot': '1',
                                        'equipment': dpu['label']}], 'Host/DPU pairing changed')
        require(dpu['container'] == host['label'] and host['container'] == 'rack-01',
                'DPU must belong to its host and selected rack')
        require(host['boot_options'][0]['interface'] == {
            'equipment': dpu['label'], 'id': 'hostpf0'}, 'Host boot must use its paired DPU PF')
    require(len(redfish) == 8 and nvos == ['nvlink-switch-01'], 'Need eight BMCs and one NVOS')
    require(items['busbar-01']['feeds'] == [{
        'parent': 'power-shelf-01', 'role': 'Primary', 'fraction': 1.0, 'label': 'DC bus'}],
        'Busbar must be fed by the contained shelf')
    profile = tomllib.loads((dataset.parent / 'nico-rack-profile.toml').read_text())
    name = items['rack-01']['metadata']['rack_profile_id']
    rack = profile['rack_profiles'][name]
    require(rack['product_family'] == 'gb200', 'RMS product family must match the hardware')
    require(rack['rack_capabilities'] == {
        'compute': {'vendor': 'NVIDIA', 'count': 3},
        'switch': {'vendor': 'NVIDIA', 'count': 1},
        'power_shelf': {'vendor': 'LiteOn', 'count': 1}}, 'NICo expected counts/vendor mismatch')
    require(set(profile['component_manager'].values()) == {'rms'}, 'All hardware roles use RMS')
    require('rack_hardware_topology' not in rack and 'firmware_object' not in rack,
            'Do not imply full NVL72 topology or automatic firmware updates')
    return {
        'status': 'pass', 'equipment_count': len(entries), 'type_counts': dict(counts),
        'redfish_endpoints': len(redfish), 'nvos_runtimes': len(nvos),
        'tcp_listener_count': len(ports), 'unique_interface_macs': len(macs),
        'equipment_sha256': hashlib.sha256(raw).hexdigest(),
        'schema_sha256': hashlib.sha256(schema_path.read_bytes()).hexdigest(),
        'checks': ['StratumSIM JSON Schema', 'training cardinality', 'reference/cycle checks',
                   'power and physical containment', 'three explicit host/DPU attachments',
                   'boot-interface references', 'unique MAC/IP/port identities',
                   'NICo profile counts and RMS role/vendor selection'],
        'not_established': ['native Rust semantic validation', 'runtime listener startup',
                            'image availability', 'Site Explorer discovery',
                            'Scout/DPU enrollment and Ready', 'RMS operation completion',
                            'guest/application readiness'],
    }


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--stratum-repo', type=Path, required=True)
    parser.add_argument('--dataset', type=Path, default=Path(__file__).with_name('equipment.yaml'))
    args = parser.parse_args()
    print(json.dumps(validate(args.stratum_repo, args.dataset), indent=2))
