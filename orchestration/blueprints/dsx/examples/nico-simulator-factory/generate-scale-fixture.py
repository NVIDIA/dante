#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Generate an explicitly synthetic GB200 multi-rack API simulation dataset."""
import argparse
import copy
from pathlib import Path
import yaml


def generate(racks, hosts):
    if not 1 <= racks <= 64 or not 1 <= hosts <= 128 or racks * hosts > 2000:
        raise ValueError('select 1-64 racks, 1-128 hosts per rack and at most 2000 hosts')
    template = yaml.safe_load(Path(__file__).with_name('workshop-equipment.yaml').read_text())
    originals = {item['label']: item for item in template['equipment']}
    equipment = [{'label': 'scale-utility', 'name': 'Synthetic scale utility', 'type': 'utility-substation',
                  'protocols': [], 'children': [f'rack-{r:03}-ac-pdu' for r in range(1, racks + 1)]}]
    port = 17000

    def clone(label, mapping):
        nonlocal port
        def remap(value):
            if isinstance(value, dict):
                return {key: remap(child) for key, child in value.items()}
            if isinstance(value, list):
                return [remap(child) for child in value]
            return mapping.get(value, value) if isinstance(value, str) else value
        item = remap(copy.deepcopy(originals[label]))
        item['name'] = item['label']
        for protocol in item.get('protocols', []):
            for key in ('port', 'ssh_port', 'nmxc_port', 'nmx_c_port'):
                if key in protocol:
                    protocol[key] = port
                    port += 1
        return item

    for rack in range(1, racks + 1):
        root = f'rack-{rack:03}'
        mapping = {'workshop-utility': 'scale-utility', 'workshop-ac-pdu': root + '-ac-pdu',
                   'workshop-rack-1': root, 'workshop-power-shelf-1': root + '-shelf',
                   'workshop-busbar-1': root + '-busbar', 'workshop-nvlink-switch-1': root + '-switch'}
        pdu = clone('workshop-ac-pdu', mapping)
        equipment.extend([pdu, clone('workshop-rack-1', mapping), clone('workshop-power-shelf-1', mapping)])
        busbar = clone('workshop-busbar-1', mapping)
        busbar['children'] = [f'{root}-host-{host:03}' for host in range(1, hosts + 1)] + [root + '-switch']
        equipment.append(busbar)
        equipment.append(clone('workshop-nvlink-switch-1', mapping))
        for host in range(1, hosts + 1):
            selected = {**mapping, 'workshop-host-1': f'{root}-host-{host:03}',
                        'workshop-dpu-1': f'{root}-dpu-{host:03}'}
            compute = clone('workshop-host-1', selected)
            for media in compute.get('storage_media', []):
                media['content_marker'] = f'synthetic-{rack}-{host}'
                media['hardware']['serial'] = f'SIM-MEDIA-{rack:03}-{host:03}'
            equipment.extend([compute, clone('workshop-dpu-1', selected)])
    template.update(name=f'Synthetic {racks}-rack {racks * hosts}-host API fleet', equipment=equipment)
    template['metadata'].update(datacenter_id='synthetic-scale-fleet', datacenter_name='Synthetic scale fleet',
                                location='Simulation lab', description=f'API simulation only: {racks} racks, {hosts} hosts and DPUs per rack, one switch and shelf per rack.')
    return template


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--racks', type=int, default=4)
    parser.add_argument('--hosts-per-rack', type=int, default=25)
    parser.add_argument('--output', type=Path, required=True)
    args = parser.parse_args()
    data = generate(args.racks, args.hosts_per_rack)
    with args.output.open('x', encoding='utf-8') as stream:
        args.output.chmod(0o600)
        stream.write('# SPDX-License-Identifier: Apache-2.0\n')
        yaml.safe_dump(data, stream, sort_keys=False)
    print(f'Created {args.racks * args.hosts_per_rack} synthetic hosts and DPUs across {args.racks} racks: {args.output}')
