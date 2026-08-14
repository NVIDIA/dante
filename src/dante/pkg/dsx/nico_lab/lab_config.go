// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

func (c Client) PrepareLabConfig(req LabConfigRequest) (LabConfigResult, error) {
	if req.SchedulableNodes < 1 || req.PostgresReplicas < 1 || req.VaultReplicas < 1 {
		return LabConfigResult{}, fmt.Errorf("schedulable_nodes, postgres_replicas, and vault_replicas must be positive")
	}
	if req.SchedulableNodes < 3 && (req.PostgresReplicas > 1 || req.VaultReplicas > 1) {
		return LabConfigResult{}, fmt.Errorf("a sub-three-node lab requires explicit non-HA PostgreSQL and Vault replica counts of 1")
	}
	source := cleanRemotePath(req.SourcePath)
	output := cleanRemotePath(req.OutputPath)
	if source == "" || output == "" {
		return LabConfigResult{}, fmt.Errorf("NICo source_path and output_path are required")
	}
	siteName := strings.TrimSpace(req.SiteName)
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`).MatchString(siteName) {
		return LabConfigResult{}, fmt.Errorf("site_name must contain lowercase letters, digits, and hyphens")
	}
	if strings.TrimSpace(req.MetalLBInternalRange) == "" || strings.TrimSpace(req.MetalLBExternalRange) == "" {
		return LabConfigResult{}, fmt.Errorf("metallb_internal_range and metallb_external_range are required")
	}
	script := fmt.Sprintf(`
source=%s
output=%s
[ -d "${source}/.git" ] || { echo "NICo lab configuration requires a git checkout: ${source}" >&2; exit 1; }
if [ -e "${output}" ]; then
  if [ %s != true ]; then
    echo "NICo lab output already exists: ${output}" >&2
    exit 1
  fi
  git -C "${source}" worktree list --porcelain | grep -Fqx "worktree ${output}" || {
    echo "Refusing to replace output that is not a registered worktree of ${source}: ${output}" >&2
    exit 1
  }
  git -C "${source}" worktree remove --force "${output}"
fi
git -C "${source}" worktree add --detach "${output}" HEAD
cleanup=true
trap 'if ${cleanup}; then git -C "${source}" worktree remove --force "${output}" || true; fi' EXIT
remote_arch="$(uname -m)"
python3 - "${output}" %s %s %s %s %s %s "${remote_arch}" <<'PY'
from pathlib import Path
import ipaddress
import itertools
import re
import sys

root = Path(sys.argv[1])
site_name = sys.argv[2]
internal_range = sys.argv[3]
external_range = sys.argv[4]
nodes = int(sys.argv[5])
postgres = int(sys.argv[6])
vault = int(sys.argv[7])
architecture = sys.argv[8]

def range_addresses(value, count):
    if '-' in value:
        start, end = value.split('-', 1)
        start_ip = ipaddress.ip_address(start)
        end_ip = ipaddress.ip_address(end)
        if start_ip.version != 4 or end_ip.version != 4 or int(start_ip) > int(end_ip):
            raise RuntimeError(f'invalid MetalLB IPv4 range: {value}')
        addresses = [ipaddress.ip_address(number) for number in range(int(start_ip), min(int(end_ip) + 1, int(start_ip) + count))]
    else:
        network = ipaddress.ip_network(value, strict=False)
        if network.version != 4:
            raise RuntimeError(f'invalid MetalLB IPv4 CIDR: {value}')
        addresses = list(itertools.islice(network.hosts(), count))
    if len(addresses) < count:
        raise RuntimeError(f'MetalLB range {value} must provide at least {count} usable addresses')
    return [str(address) for address in addresses]

internal_addresses = range_addresses(internal_range, 6)
external_addresses = range_addresses(external_range, 3)
if '-' in internal_range:
    internal_network = ipaddress.ip_network(f'{internal_addresses[0]}/24', strict=False)
else:
    internal_network = ipaddress.ip_network(internal_range, strict=False)
admin_gateway = str(ipaddress.ip_address(int(internal_network.network_address) + 1))

def replace_scalar(file_path, key_path, value):
    path = root / file_path
    lines = path.read_text().splitlines(keepends=True)
    stack = {}
    pattern = re.compile(r'^(\s*)([A-Za-z0-9_./-]+):(?:\s*(.*?))?(\n?)$')
    for index, line in enumerate(lines):
        match = pattern.match(line)
        if not match:
            continue
        indent = len(match.group(1))
        stack = {level: key for level, key in stack.items() if level < indent}
        stack[indent] = match.group(2)
        keys = [stack[level] for level in sorted(stack)]
        if keys == key_path:
            suffix = match.group(3) or ''
            comment = ''
            if ' #' in suffix:
                comment = suffix[suffix.index(' #'):]
            lines[index] = f"{match.group(1)}{match.group(2)}: {value}{comment}{match.group(4)}"
            path.write_text(''.join(lines))
            return
    raise RuntimeError(f"NICo lab configuration key {'.'.join(key_path)} not found in {path}")

replace_scalar('helm-prereqs/values.yaml', ['siteName'], repr(site_name))
replace_scalar('helm-prereqs/values.yaml', ['postgresql', 'instances'], postgres)
replace_scalar('helm-prereqs/values.yaml', ['vault', 'address'],
               repr('https://vault-0.vault-internal.vault.svc.cluster.local:8200'))
replace_scalar('helm-prereqs/operators/values/vault.yaml', ['server', 'ha', 'replicas'], vault)
api_hostname = 'nico-api.nico-system.svc.cluster.local'
replace_scalar('helm-prereqs/values/nico-core.yaml', ['nico-api', 'hostname'], repr(api_hostname))
replace_scalar('helm-prereqs/values/nico-core.yaml',
               ['nico-api', 'externalService', 'annotations', 'metallb.universe.tf/loadBalancerIPs'],
               repr(external_addresses[0]))
replace_scalar('helm-prereqs/values/nico-core.yaml',
               ['nico-dhcp', 'externalService', 'annotations', 'metallb.universe.tf/loadBalancerIPs'],
               repr(internal_addresses[0]))
replace_scalar('helm-prereqs/values/nico-core.yaml',
               ['nico-pxe', 'externalService', 'annotations', 'metallb.universe.tf/loadBalancerIPs'],
               repr(internal_addresses[1]))
replace_scalar('helm-prereqs/values/nico-core.yaml',
               ['nico-ssh-console-rs', 'externalService', 'annotations', 'metallb.universe.tf/loadBalancerIPs'],
               repr(internal_addresses[2]))
replace_scalar('helm-prereqs/values/nico-core.yaml',
               ['nico-dhcp', 'config', 'kea', 'hookParameters', 'nameservers'],
               repr(external_addresses[1]))
replace_scalar('helm-prereqs/values/nico-core.yaml',
               ['nico-dhcp', 'config', 'kea', 'hookParameters', 'ntpServer'],
               repr(','.join(internal_addresses[3:6])))
replace_scalar('helm-prereqs/values/nico-core.yaml',
               ['nico-dhcp', 'config', 'kea', 'hookParameters', 'provisioningServer'],
               repr(internal_addresses[1]))
if architecture == 'aarch64':
    dhcp_hook_path = '/usr/lib/aarch64-linux-gnu/kea/hooks/libdhcp.so'
elif architecture == 'x86_64':
    dhcp_hook_path = '/usr/lib/x86_64-linux-gnu/kea/hooks/libdhcp.so'
else:
    raise RuntimeError(f'unsupported NICo DHCP architecture: {architecture}')
replace_scalar('helm-prereqs/values/nico-core.yaml',
               ['nico-dhcp', 'config', 'kea', 'hookLibraryPath'],
               repr(dhcp_hook_path))
core_values = root / 'helm-prereqs/values/nico-core.yaml'
content = core_values.read_text()
required_replacements = {
    '      - ""                             # REQUIRED: your external hostname (match nico-api.hostname above)':
        f'      - "{api_hostname}"           # DANTE lab in-cluster API hostname',
    '      sitename = ""                              # REQUIRED: short site identifier':
        f'      sitename = "{site_name}"',
    '      initial_domain_name = ""                   # REQUIRED: base DNS domain for the site':
        f'      initial_domain_name = "{site_name}.local"',
    '      dhcp_servers = []                          # REQUIRED: e.g. ["<dhcp-vip>"]':
        f'      dhcp_servers = ["{internal_addresses[0]}"]',
    '      ranges = []                                # REQUIRED: e.g. [{ start = "...", end = "..." }]':
        '      ranges = [{ start = "10.255.248.1", end = "10.255.248.254" }]',
    '      ranges = []                                # REQUIRED: your VLAN ID range, e.g. [{ start = "100", end = "501" }]':
        '      ranges = [{ start = "2000", end = "2099" }]',
    '      ranges = []                                # REQUIRED: your VXLAN VNI range, e.g. [{ start = "1024500", end = "1024800" }]':
        '      ranges = [{ start = "1024500", end = "1024599" }]',
    '      ranges = []\n\n      # -----------------------------------------------------------------------\n      # Networks':
        '      ranges = [{ start = "60000", end = "60099" }]\n\n      # -----------------------------------------------------------------------\n      # Networks',
    '      - metallb.universe.tf/loadBalancerIPs: ""  # REQUIRED: DNS instance-0 VIP (external pool)':
        f'      - metallb.universe.tf/loadBalancerIPs: "{external_addresses[1]}"',
    '      - metallb.universe.tf/loadBalancerIPs: ""  # REQUIRED: DNS instance-1 VIP (external pool)':
        f'      - metallb.universe.tf/loadBalancerIPs: "{external_addresses[2]}"',
    '      - metallb.universe.tf/loadBalancerIPs: ""  # REQUIRED: NTP instance-0 VIP (internal pool)':
        f'      - metallb.universe.tf/loadBalancerIPs: "{internal_addresses[3]}"',
    '      - metallb.universe.tf/loadBalancerIPs: ""  # REQUIRED: NTP instance-1 VIP (internal pool)':
        f'      - metallb.universe.tf/loadBalancerIPs: "{internal_addresses[4]}"',
    '      - metallb.universe.tf/loadBalancerIPs: ""  # REQUIRED: NTP instance-2 VIP (internal pool)':
        f'      - metallb.universe.tf/loadBalancerIPs: "{internal_addresses[5]}"',
    '      # -----------------------------------------------------------------------\n      # InfiniBand (disabled unless your site has an IB fabric)':
        f'''      [networks.admin]
      type = "admin"
      prefix = "{internal_network}"
      gateway = "{admin_gateway}"
      mtu = 1500
      reserve_first = 5

      # -----------------------------------------------------------------------
      # InfiniBand (disabled unless your site has an IB fabric)''',
}
for old, new in required_replacements.items():
    if old not in content:
        raise RuntimeError(f'NICo lab placeholder {old!r} was not recognized in {core_values}')
    content = content.replace(old, new, 1)
core_values.write_text(content)

ssh_console_config = root / 'helm/charts/nico-ssh-console-rs/files/ssh-console-rs-config.toml'
content = ssh_console_config.read_text()
relative_api_url = 'https://nico-api.nico-system.svc.cluster.local:1079'
absolute_api_url = 'https://nico-api.nico-system.svc.cluster.local.:1079'
if relative_api_url not in content:
    raise RuntimeError(f'NICo SSH console API URL was not recognized in {ssh_console_config}')
ssh_console_config.write_text(content.replace(relative_api_url, absolute_api_url))

if vault == 1:
    vault_values = root / 'helm-prereqs/operators/values/vault.yaml'
    content = vault_values.read_text()
    retry_join_pattern = re.compile(
        r'^          retry_join \{\n.*?^          \}\n?',
        re.MULTILINE | re.DOTALL,
    )
    content, retry_join_count = retry_join_pattern.subn('', content)
    if retry_join_count == 0:
        raise RuntimeError(f'no Vault retry_join blocks found in {vault_values}')
    if 'retry_join {' in content:
        raise RuntimeError(f'Vault retry_join blocks remain in single-replica config {vault_values}')
    content, quorum_count = re.subn(
        r'(^\s*min_quorum\s*=\s*)\d+(\s*$)',
        r'\g<1>1\g<2>',
        content,
        count=1,
        flags=re.MULTILINE,
    )
    if quorum_count != 1:
        raise RuntimeError(f'Vault min_quorum was not recognized in {vault_values}')
    vault_values.write_text(content)

metallb = root / 'helm-prereqs/values/metallb-config.yaml'
metallb.write_text(f'''apiVersion: metallb.io/v1beta1
kind: IPAddressPool
metadata:
  name: vip-pool-internal
  namespace: metallb-system
spec:
  addresses:
    - "{internal_range}"
---
apiVersion: metallb.io/v1beta1
kind: IPAddressPool
metadata:
  name: vip-pool-external
  namespace: metallb-system
spec:
  addresses:
    - "{external_range}"
---
apiVersion: metallb.io/v1beta1
kind: L2Advertisement
metadata:
  name: dante-lab
  namespace: metallb-system
spec:
  ipAddressPools:
    - vip-pool-internal
    - vip-pool-external
''')

comment_replacements = [
    ('helm-prereqs/values.yaml',
     'PostgreSQL — Zalando postgres-operator HA cluster (3-node Patroni)',
     f'PostgreSQL — explicit DANTE lab profile ({postgres} replica)'),
    ('helm-prereqs/operators/values/vault.yaml',
     'HA Raft — 3-node cluster',
     f'DANTE lab Raft profile — {vault} replica'),
]
for relative, old, new in comment_replacements:
    path = root / relative
    content = path.read_text()
    if old not in content:
        raise RuntimeError(f'NICo lab comment {old!r} was not recognized in {path}')
    path.write_text(content.replace(old, new, 1))

preflight = root / 'helm-prereqs/preflight.sh'
content = preflight.read_text()
old = 'if [[ "${_schedulable}" -lt 3 ]]; then'
if old not in content:
    raise RuntimeError(f'NICo preflight schedulable-node condition was not recognized in {preflight}')
content = content.replace(old, f'if [[ "${{_schedulable}}" -lt {nodes} ]]; then', 1)
content = content.replace('at least 3 required for HA Vault and Postgres',
                          f'at least {nodes} required by the DANTE lab profile', 1)
content = content.replace('at least 3 schedulable (Ready + untainted) nodes',
                          f'at least {nodes} schedulable (Ready + untainted) nodes', 1)
content = content.replace('at least 3 schedulable nodes required',
                          f'at least {nodes} schedulable nodes required by the DANTE lab profile', 1)
for assignment in ('_node_label', '_bridge_nf', '_ip_fwd', '_dns'):
    pattern = re.compile(rf'^(\s*{re.escape(assignment)}=\$?\(.*\))$', re.MULTILINE)
    content, count = pattern.subn(r'\1 || true', content, count=1)
    if count != 1:
        raise RuntimeError(f'NICo preflight {assignment} parser was not recognized in {preflight}')
preflight.write_text(content)
preflight.chmod(0o700)

absolute_dns_replacements = {
    'helm-prereqs/values/nico-site-agent.yaml': {
        'TEMPORAL_HOST: "temporal-frontend.temporal"':
            'TEMPORAL_HOST: "temporal-frontend-headless.temporal.svc.cluster.local."',
    },
    'helm/charts/nico-flow/values.yaml': {
        'host: temporal-frontend-headless.temporal.svc.cluster.local':
            'host: temporal-frontend-headless.temporal.svc.cluster.local.',
    },
    'rest-api/temporal-helm/temporal/values.yaml': {
        'host: "postgres.postgres.svc.cluster.local"':
            'host: "postgres.postgres.svc.cluster.local."',
    },
}
for relative, replacements in absolute_dns_replacements.items():
    path = root / relative
    content = path.read_text()
    for old, new in replacements.items():
        if old in content:
            content = content.replace(old, new)
        elif new not in content:
            raise RuntimeError(f'NICo lab DNS value {old!r} was not recognized in {path}')
    path.write_text(content)
PY
cleanup=false
`, shellQuote(source), shellQuote(output), strconv.FormatBool(req.ReplaceExisting),
		shellQuote(siteName), shellQuote(strings.TrimSpace(req.MetalLBInternalRange)),
		shellQuote(strings.TrimSpace(req.MetalLBExternalRange)), strconv.Itoa(req.SchedulableNodes),
		strconv.Itoa(req.PostgresReplicas), strconv.Itoa(req.VaultReplicas))
	if _, err := c.run(script); err != nil {
		return LabConfigResult{}, fmt.Errorf("prepare NICo lab configuration on remote host: %w", err)
	}
	return LabConfigResult{
		SourcePath: output, SiteName: siteName,
		MetalLBInternalRange: strings.TrimSpace(req.MetalLBInternalRange),
		MetalLBExternalRange: strings.TrimSpace(req.MetalLBExternalRange),
		SchedulableNodes:     req.SchedulableNodes,
		PostgresReplicas:     req.PostgresReplicas, VaultReplicas: req.VaultReplicas,
	}, nil
}
