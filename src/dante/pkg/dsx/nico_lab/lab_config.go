// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// nicoLabVPCVNIRangesPython renders nico.VPCVNIPoolRangesTOML as the
// replacement value the site-config Python below writes for the
// `[pools.vpc-vni]` ranges: re-indented for the nico-core.yaml block scalar
// (6 spaces) and newline-escaped for a single-quoted Python string literal.
func nicoLabVPCVNIRangesPython() string {
	lines := strings.Split(nico.VPCVNIPoolRangesTOML, "\n")
	for i, line := range lines {
		lines[i] = "      " + line
	}
	return strings.Join(lines, `\n`)
}

func stratumSIMBMCProxyCompatibility(enabled bool) string {
	if !enabled {
		return ""
	}
	return nicoCoreMutableBMCProxyCompatibilityPython
}

func stratumSIMARM64PrerequisitesCompatibility(enabled bool) string {
	if !enabled {
		return ""
	}
	return `# The upstream 1.11.0 operator image is amd64-only. Keep this
# adjustment in the dedicated ARM64 simulator lab, not the source checkout.
if architecture in ('aarch64', 'arm64'):
    helmfile = root / 'helm-prereqs/helmfile.yaml'
    content = helmfile.read_text()
    blocks = re.findall(r'(?ms)^  - name: postgres-operator[ \t]*\n(?:(?!^  - name:).)*', content)
    releases = [block for block in blocks if '    chart: postgres-operator/postgres-operator\n' in block]
    if len(releases) != 1:
        raise RuntimeError('StratumSIM ARM64 requires one recognized PostgreSQL operator release')
    release = releases[0]
    updated, count = re.subn(r'(?m)^(    version: )"(?:1\.11\.0|1\.15\.1)"[ \t]*$',
                             r'\g<1>"1.15.1"', release)
    if count != 1:
        raise RuntimeError('StratumSIM ARM64 PostgreSQL operator version was not recognized; refusing to override it')
    helmfile.write_text(content.replace(release, updated, 1))
`
}

func stratumSIMHostLifecycleCompatibility(enabled bool) string {
	if !enabled {
		return ""
	}
	return `# Dedicated StratumSIM lab: physical validation is skipped, never forged.
core_values = root / 'helm-prereqs/values/nico-core.yaml'
content = core_values.read_text()
pattern = r'(?m)^(\s*\[machine_validation_config\][ \t]*\n)([ \t]*enabled[ \t]*=[ \t]*)(true|false)([ \t]*(?:#[^\n]*)?$)'
content, count = re.subn(pattern, r'\g<1>\g<2>false\g<4>', content)
if count != 1:
    raise RuntimeError('StratumSIM requires one recognized machine_validation_config enabled setting')
# This is a nested StateControllerConfig, not a machine_state_controller scalar.
# Keep timing defaults and every other controller untouched.
header = r'(?m)^([ \t]*)\[machine_state_controller\.controller\][ \t]*\n'
tables = list(re.finditer(header, content))
if len(tables) > 1:
    raise RuntimeError('duplicate StratumSIM machine controller configuration')
if tables:
    table = tables[0]
    tail = content[table.end():]
    next_table = re.search(r'(?m)^[ \t]*\[', tail)
    stop = next_table.start() if next_table else len(tail)
    section, count = re.subn(r'(?m)^[ \t]*max_concurrency[ \t]*=.*(?:\n|$)', '', tail[:stop])
    if count > 1:
        raise RuntimeError('duplicate machine controller max_concurrency')
    content = content[:table.end()] + table.group(1) + 'max_concurrency = 50\n' + section + tail[stop:]
else:
    # Insert a sibling table immediately before the known validation table.
    marker = re.search(r'(?m)^([ \t]*)\[machine_validation_config\]', content)
    indent = marker.group(1)
    content = content[:marker.start()] + indent + '[machine_state_controller.controller]\n' + indent + 'max_concurrency = 50\n\n' + content[marker.start():]
core_values.write_text(content)
`
}

const nicoCoreDatacenterASNCompatibilityPython = `# Some NICo revisions place the root datacenter_asn assignment after the
# [machine_state_controller] header. TOML keeps that table active until the next
# header, so Core discards the assignment as an unknown machine-controller key
# and silently uses its default ASN. Relocate the assignment, together with its
# comments, into the root scalar block before the first TOML table.
core_values = root / 'helm-prereqs/values/nico-core.yaml'
core_lines = core_values.read_text().splitlines(keepends=True)
site_markers = [
    index for index, line in enumerate(core_lines)
    if line.strip() == 'nicoApiSiteConfig: |'
]
if len(site_markers) != 1:
    raise RuntimeError(f'NICo Core site-config block was not recognized in {core_values}')

site_marker = site_markers[0]
site_indent = len(core_lines[site_marker]) - len(core_lines[site_marker].lstrip())
site_end = len(core_lines)
for index in range(site_marker + 1, len(core_lines)):
    line = core_lines[index]
    if line.strip() and len(line) - len(line.lstrip()) <= site_indent:
        site_end = index
        break

table_pattern = re.compile(r'^\s*\[([^]]+)\]\s*(?:#.*)?$')
asn_pattern = re.compile(r'^\s*datacenter_asn\s*=\s*\d+\s*(?:#.*)?$')
current_table = None
asn_assignments = []
for index in range(site_marker + 1, site_end):
    stripped = core_lines[index].rstrip('\r\n')
    table_match = table_pattern.match(stripped)
    if table_match:
        current_table = table_match.group(1)
    if asn_pattern.match(stripped):
        asn_assignments.append((index, current_table))

if len(asn_assignments) != 1:
    raise RuntimeError(
        f'expected exactly one NICo Core datacenter_asn assignment in {core_values}; '
        f'found {len(asn_assignments)}'
    )

asn_index, asn_table = asn_assignments[0]
if asn_table is not None:
    if asn_table != 'machine_state_controller':
        raise RuntimeError(
            f'NICo Core datacenter_asn has unexpected TOML parent [{asn_table}] in {core_values}'
        )
    next_table = next(
        (
            table_pattern.match(core_lines[index].rstrip('\r\n')).group(1)
            for index in range(asn_index + 1, site_end)
            if table_pattern.match(core_lines[index].rstrip('\r\n'))
        ),
        None,
    )
    if next_table != 'fnn.admin_vpc':
        raise RuntimeError(
            f'NICo Core datacenter_asn relocation expected [fnn.admin_vpc] next, found [{next_table}]'
        )
    if asn_index < 2 or core_lines[asn_index - 2].strip() != '# datacenter_asn' \
            or not core_lines[asn_index - 1].strip().startswith('# Replace '):
        raise RuntimeError(f'NICo Core datacenter_asn comments were not recognized in {core_values}')

    relocated_lines = core_lines[asn_index - 2:asn_index + 1]
    del core_lines[asn_index - 2:asn_index + 1]

    # Recompute the site block and first table after removing the misplaced lines.
    site_end -= len(relocated_lines)
    first_table = next(
        (
            index for index in range(site_marker + 1, site_end)
            if table_pattern.match(core_lines[index].rstrip('\r\n'))
        ),
        None,
    )
    if first_table is None:
        raise RuntimeError(f'NICo Core site-config has no TOML table in {core_values}')

    # Insert before the comment block introducing the first table, leaving the
    # assignment in TOML root scope and preserving the section documentation.
    insert_at = first_table
    while insert_at > site_marker + 1:
        previous = core_lines[insert_at - 1].strip()
        if previous and not previous.startswith('#'):
            break
        insert_at -= 1
    core_lines[insert_at:insert_at] = relocated_lines + ['\n']
    core_values.write_text(''.join(core_lines))
`

const nicoCoreInsecureDiscoveryCompatibilityPython = "discovery_value = 'true'\n" + nicoCoreDiscoveryConfigurationPython

const nicoCoreDPFConfigurationPython = "discovery_value = 'false'\n" + nicoCoreDiscoveryConfigurationPython + `
# Enable only the upstream DPF marker lines inside the Core site TOML.
core_lines = core_values.read_text().splitlines(keepends=True)
site_lines = core_lines[site_marker + 1:site_end]
site_lines = [re.sub(r'^(\s*)#dpf# ', r'\1', line) for line in site_lines]
dpf_tables = [index for index, line in enumerate(site_lines)
              if re.match(r'^\s*\[dpf\]\s*(?:#.*)?$', line)]
if len(dpf_tables) != 1:
    raise RuntimeError(f'expected exactly one NICo Core [dpf] table in {core_values}')
dpf_start = dpf_tables[0] + 1
dpf_end = next((index for index in range(dpf_start, len(site_lines))
                if table_pattern.match(site_lines[index].rstrip('\r\n'))), len(site_lines))
enabled_pattern = re.compile(r'^(\s*enabled\s*=\s*)(true|false)(\s*(?:#.*)?)(\r?\n)?$')
enabled_lines = [index for index in range(dpf_start, dpf_end)
                 if re.match(r'^\s*enabled\b', site_lines[index])]
if len(enabled_lines) != 1 or not enabled_pattern.match(site_lines[enabled_lines[0]]):
    raise RuntimeError(f'expected exactly one boolean NICo Core [dpf].enabled in {core_values}')
index = enabled_lines[0]
site_lines[index] = enabled_pattern.sub(r'\g<1>true\3\4', site_lines[index])
core_lines[site_marker + 1:site_end] = site_lines
core_values.write_text(''.join(core_lines))
`

const nicoCoreDiscoveryConfigurationPython = `# In the single-pod machine-a-tron lab, every simulated machine reaches
# Core from the same Kubernetes pod IP while supplying its own DHCP-selected
# interface ID. Secure discovery intentionally rejects that topology. Make the
# sanctioned test-only escape hatch declarative in the generated site config so
# Core starts with it enabled, before machine-a-tron begins discovery.
core_values = root / 'helm-prereqs/values/nico-core.yaml'
core_lines = core_values.read_text().splitlines(keepends=True)
site_markers = [
    index for index, line in enumerate(core_lines)
    if line.strip() == 'nicoApiSiteConfig: |'
]
if len(site_markers) != 1:
    raise RuntimeError(f'NICo Core site-config block was not recognized in {core_values}')

site_marker = site_markers[0]
site_indent = len(core_lines[site_marker]) - len(core_lines[site_marker].lstrip())
site_end = len(core_lines)
for index in range(site_marker + 1, len(core_lines)):
    line = core_lines[index]
    if line.strip() and len(line) - len(line.lstrip()) <= site_indent:
        site_end = index
        break

table_pattern = re.compile(r'^\s*\[([^]]+)\]\s*(?:#.*)?$')
insecure_pattern = re.compile(
    r'^\s*allow_insecure_discovery\s*=\s*([^#\r\n]*?)\s*(?:#.*)?$'
)
insecure_key_prefix_pattern = re.compile(
    r'^\s*allow_insecure_discovery(?=\s|=|\.|$)'
)
current_table = None
insecure_assignments = []
for index in range(site_marker + 1, site_end):
    stripped = core_lines[index].rstrip('\r\n')
    table_match = table_pattern.match(stripped)
    if table_match:
        current_table = table_match.group(1)
    insecure_match = insecure_pattern.match(stripped)
    if insecure_key_prefix_pattern.match(stripped) and not insecure_match:
        raise RuntimeError(
            f'unexpected NICo Core allow_insecure_discovery occurrence on line '
            f'{index + 1} in {core_values}'
        )
    if insecure_match:
        insecure_assignments.append(
            (index, current_table, insecure_match.group(1).strip())
        )

if len(insecure_assignments) > 1:
    raise RuntimeError(
        f'expected at most one NICo Core allow_insecure_discovery assignment in '
        f'{core_values}; found {len(insecure_assignments)}'
    )

if insecure_assignments:
    _, insecure_table, insecure_value = insecure_assignments[0]
    if insecure_table is not None:
        raise RuntimeError(
            f'NICo Core allow_insecure_discovery must be at TOML root, found under '
            f'[{insecure_table}] in {core_values}'
        )
    if insecure_value not in ('true', 'false'):
        raise RuntimeError(
            f'NICo Core root allow_insecure_discovery has unexpected value '
            f'{insecure_value!r} in {core_values}'
        )
    if insecure_value != discovery_value:
        requirement = 'shared-IP machine-a-tron lab' if discovery_value == 'true' else 'DPF secure discovery'
        raise RuntimeError(
            f'NICo Core root allow_insecure_discovery = {insecure_value} conflicts with the '
            f'{requirement} requirement in {core_values}; refusing '
            'to override it'
        )
else:
    first_table = next(
        (
            index for index in range(site_marker + 1, site_end)
            if table_pattern.match(core_lines[index].rstrip('\r\n'))
        ),
        None,
    )
    if first_table is None:
        raise RuntimeError(f'NICo Core site-config has no TOML table in {core_values}')

    insert_at = first_table
    while insert_at > site_marker + 1:
        previous = core_lines[insert_at - 1].strip()
        if previous and not previous.startswith('#'):
            break
        insert_at -= 1

    indent_width = len(core_lines[first_table]) - len(core_lines[first_table].lstrip())
    indent = core_lines[first_table][:indent_width]
    newline = '\r\n' if core_lines[first_table].endswith('\r\n') else '\n'
    discovery_comment = ('Shared-IP machine-a-tron compatibility; test environments only.'
                         if discovery_value == 'true' else 'DPF uses normal source-IP discovery validation.')
    inserted_lines = [
        f'{indent}# {discovery_comment}{newline}',
        f'{indent}allow_insecure_discovery = {discovery_value}{newline}',
        newline,
    ]
    core_lines[insert_at:insert_at] = inserted_lines
    site_end += len(inserted_lines)
    core_values.write_text(''.join(core_lines))
`

const nicoCoreMutableBMCProxyCompatibilityPython = `# StratumSIM is deployed after the lab worktree is generated, so DANTE
# reconciles Site Explorer's BMC proxy through Forge after NICo starts. The
# server rejects that scoped dynamic setting unless the lab configuration opts
# in explicitly.
core_values = root / 'helm-prereqs/values/nico-core.yaml'
core_lines = core_values.read_text().splitlines(keepends=True)
site_markers = [
    index for index, line in enumerate(core_lines)
    if line.strip() == 'nicoApiSiteConfig: |'
]
if len(site_markers) != 1:
    raise RuntimeError(f'NICo Core site-config block was not recognized in {core_values}')

site_marker = site_markers[0]
site_indent = len(core_lines[site_marker]) - len(core_lines[site_marker].lstrip())
site_end = len(core_lines)
for index in range(site_marker + 1, len(core_lines)):
    line = core_lines[index]
    if line.strip() and len(line) - len(line.lstrip()) <= site_indent:
        site_end = index
        break

table_pattern = re.compile(r'^\s*\[([^]]+)\]\s*(?:#.*)?$')
setting_pattern = re.compile(
    r'^\s*allow_changing_bmc_proxy\s*=\s*([^#\r\n]*?)\s*(?:#.*)?$'
)
site_table = None
site_table_end = None
assignments = []
current_table = None
for index in range(site_marker + 1, site_end):
    stripped = core_lines[index].rstrip('\r\n')
    table_match = table_pattern.match(stripped)
    if table_match:
        if current_table == 'site_explorer' and site_table_end is None:
            site_table_end = index
        current_table = table_match.group(1)
        if current_table == 'site_explorer':
            if site_table is not None:
                raise RuntimeError(f'multiple [site_explorer] tables found in {core_values}')
            site_table = index
    setting_match = setting_pattern.match(stripped)
    if setting_match:
        assignments.append((index, current_table, setting_match.group(1).strip()))
if current_table == 'site_explorer' and site_table_end is None:
    site_table_end = site_end
if site_table is None:
    raise RuntimeError(f'NICo Core [site_explorer] table was not found in {core_values}')
if len(assignments) > 1:
    raise RuntimeError(f'multiple allow_changing_bmc_proxy settings found in {core_values}')
if assignments:
    _, parent, value = assignments[0]
    if parent != 'site_explorer' or value != 'true':
        raise RuntimeError(
            f'NICo Core allow_changing_bmc_proxy must be true under [site_explorer] in {core_values}'
        )
else:
    indent_width = len(core_lines[site_table]) - len(core_lines[site_table].lstrip())
    indent = core_lines[site_table][:indent_width]
    newline = '\r\n' if core_lines[site_table].endswith('\r\n') else '\n'
    core_lines[site_table + 1:site_table + 1] = [
        f'{indent}allow_changing_bmc_proxy = true{newline}'
    ]
    core_values.write_text(''.join(core_lines))
`

const machineATronCompatibilityPython = `# Some NICo revisions renamed the chart's built-in machine-a-tron pod from
# "default" to "mat-0" without updating either the lab values file or the
# installer-generated overlay and resource lookups. Helm deep-merges map keys,
# so that mismatch creates two active pods and the chart rejects override mode
# as a multipod deployment. Keep the inputs and installer aligned with the
# names rendered by the chart. Always make the installer's generated values
# use its runtime namespace when configuring the BMC proxy.
machine_a_tron_chart_values = root / 'helm/charts/nico-machine-a-tron/values.yaml'
machine_a_tron_values = root / 'helm-prereqs/values/machine-a-tron.yaml'
machine_a_tron_installer = root / 'helm-prereqs/setup-machine-a-tron.sh'

def replace_guarded(path, old, new, description):
    content = path.read_text()
    count = content.count(old)
    if count == 1:
        path.write_text(content.replace(old, new, 1))
        return
    if count > 1:
        raise RuntimeError(f'multiple NICo machine-a-tron {description} values found in {path}')
    if new not in content:
        raise RuntimeError(f'NICo machine-a-tron {description} was not recognized in {path}')

chart_content = machine_a_tron_chart_values.read_text()
if re.search(r'^  mat-0:\s*$', chart_content, flags=re.MULTILINE):
    for path in (machine_a_tron_values, machine_a_tron_installer):
        content = path.read_text()
        content, count = re.subn(
            r'^pods:\n  default:\s*$',
            'pods:\n  mat-0:',
            content,
            count=1,
            flags=re.MULTILINE,
        )
        if count == 0 and not re.search(r'^pods:\n  mat-0:\s*$', content, flags=re.MULTILINE):
            raise RuntimeError(f'NICo machine-a-tron pod map was not recognized in {path}')
        path.write_text(content)

    old_bmc_fqdns = (
        'nico-machine-a-tron-bmc-mock.nico-mat.svc.cluster.local',
        'nico-machine-a-tron-default-bmc-mock.nico-mat.svc.cluster.local',
    )
    new_bmc_fqdn = 'nico-machine-a-tron-mat-0-bmc-mock.nico-mat.svc.cluster.local'
    content = machine_a_tron_values.read_text()
    new_bmc_value = f'  configureBmcProxyHost: "{new_bmc_fqdn}"'
    new_bmc_rooted_value = f'  configureBmcProxyHost: "{new_bmc_fqdn}."'
    if new_bmc_value not in content and new_bmc_rooted_value not in content:
        recognized = []
        for host in old_bmc_fqdns:
            for suffix in ('', '.'):
                value = f'  configureBmcProxyHost: "{host}{suffix}"'
                if value in content:
                    recognized.append((value, suffix))
        if len(recognized) != 1:
            raise RuntimeError(
                f'expected one recognized NICo machine-a-tron configureBmcProxyHost in '
                f'{machine_a_tron_values}; found {len(recognized)}'
            )
        old_value, suffix = recognized[0]
        replacement = new_bmc_rooted_value if suffix else new_bmc_value
        content = content.replace(old_value, replacement, 1)
    for host in old_bmc_fqdns:
        content = content.replace(host, new_bmc_fqdn)
    machine_a_tron_values.write_text(content)

    installer_content = machine_a_tron_installer.read_text()
    release_value = 'RELEASE="nico-machine-a-tron"'
    mat_resource_value = 'MAT_RESOURCE="${RELEASE}-mat-0"'
    if mat_resource_value not in installer_content:
        replace_guarded(
            machine_a_tron_installer,
            release_value,
            release_value + '\n' + mat_resource_value,
            'MAT_RESOURCE variable',
        )
        installer_content = machine_a_tron_installer.read_text()

    desired_bmc_service = 'BMC_MOCK_SVC="${BMC_MOCK_SVC:-nico-machine-a-tron-mat-0-bmc-mock}"'
    if desired_bmc_service not in installer_content:
        bmc_service_candidates = (
            'BMC_MOCK_SVC="nico-machine-a-tron-bmc-mock"',
            'BMC_MOCK_SVC="${BMC_MOCK_SVC:-nico-machine-a-tron-default-bmc-mock}"',
        )
        recognized = [value for value in bmc_service_candidates if value in installer_content]
        if len(recognized) != 1:
            raise RuntimeError(
                f'expected one recognized NICo machine-a-tron BMC_MOCK_SVC in '
                f'{machine_a_tron_installer}; found {len(recognized)}'
            )
        installer_content = installer_content.replace(recognized[0], desired_bmc_service, 1)
        machine_a_tron_installer.write_text(installer_content)

    installer_replacements = (
        (
            'kubectl delete secret "${RELEASE}-certificate" -n "$MAT_NAMESPACE"',
            'kubectl delete secret "${MAT_RESOURCE}-tls" -n "$MAT_NAMESPACE"',
            'client certificate Secret lookup',
        ),
        (
            'kubectl rollout status deployment/"$RELEASE" -n "$MAT_NAMESPACE"',
            'kubectl rollout status deployment/"${MAT_RESOURCE}" -n "$MAT_NAMESPACE"',
            'Deployment rollout lookup',
        ),
        (
            'kubectl wait --for=condition=Ready certificate/"${RELEASE}-certificate" -n "$MAT_NAMESPACE"',
            'kubectl wait --for=condition=Ready certificate/"${MAT_RESOURCE}-certificate" -n "$MAT_NAMESPACE"',
            'Certificate readiness lookup',
        ),
        (
            'kubectl logs -n ${MAT_NAMESPACE} deploy/${RELEASE}',
            'kubectl logs -n ${MAT_NAMESPACE} deploy/${MAT_RESOURCE}',
            'Deployment diagnostic lookup',
        ),
    )
    for old, new, description in installer_replacements:
        replace_guarded(machine_a_tron_installer, old, new, description)

replace_guarded(
    machine_a_tron_installer,
    '  tag: "${MAT_IMAGE_TAG}"\nEOF',
    '  tag: "${MAT_IMAGE_TAG}"\n  pullPolicy: Always\nmachineATron:\n  configureBmcProxyHost: "${BMC_MOCK_FQDN}"\nEOF',
    'namespace-aware configureBmcProxyHost overlay',
)
`

const metalLBReleaseParserCompatibilityPython = `# helmfile.yaml contains both a
# metallb repository and a metallb release. Scope setup.sh's chart/version
# lookup to the releases section so it cannot stop at the next repository.
setup_script = root / 'helm-prereqs/setup.sh'
setup_content = setup_script.read_text()
old_release_match = '''    /^  - name:[[:space:]]*metallb[[:space:]]*$/ { release=1; next }
    release && /^  - name:/ { exit }'''
new_release_match = '''    /^releases:[[:space:]]*$/ { releases=1; next }
    releases && /^  - name:[[:space:]]*metallb[[:space:]]*$/ { release=1; next }
    release && /^  - name:/ { exit }'''
match_count = setup_content.count(old_release_match)
if match_count == 2:
    setup_script.write_text(setup_content.replace(old_release_match, new_release_match))
elif 'chart: metallb\\/metallb' in setup_content:
    pass
elif match_count != 0 or setup_content.count(new_release_match) != 2:
    raise RuntimeError(
        f'NICo MetalLB helmfile release parser was not recognized in {setup_script}'
    )
`

const machineATronAbsoluteDNSPython = `# The compatibility pass may rename the
# default Machine-a-Tron pod to mat-0, which also changes the BMC mock Service
# name. Root whichever guarded hostname variant survived that pass.
machine_a_tron_bmc_hosts = (
    'nico-machine-a-tron-bmc-mock.nico-mat.svc.cluster.local',
    'nico-machine-a-tron-default-bmc-mock.nico-mat.svc.cluster.local',
    'nico-machine-a-tron-mat-0-bmc-mock.nico-mat.svc.cluster.local',
)
machine_a_tron_values = root / 'helm-prereqs/values/machine-a-tron.yaml'
content = machine_a_tron_values.read_text()
matched_hosts = [
    host for host in machine_a_tron_bmc_hosts
    if f'configureBmcProxyHost: "{host}"' in content
    or f'configureBmcProxyHost: "{host}."' in content
]
if len(matched_hosts) != 1:
    raise RuntimeError(
        f'expected one recognized NICo machine-a-tron configureBmcProxyHost in '
        f'{machine_a_tron_values}; found {len(matched_hosts)}'
    )
host = matched_hosts[0]
content = content.replace(
    f'configureBmcProxyHost: "{host}"',
    f'configureBmcProxyHost: "{host}."',
    1,
)
machine_a_tron_values.write_text(content)
`

const machineATronRedfishSerialConsoleCompatibilityPython = `# nv-redfish 0.15
# requires both protocol members when a Redfish SerialConsole object is
# present. Machine-a-Tron's dynamically injected SSH console used to emit only
# SSH, which makes NICo reject otherwise healthy simulated BMCs before
# pre-ingestion. Preserve the live SSH port and explicitly report IPMI as
# disabled for this SSH-only simulator path.
serial_console_source = root / 'crates/bmc-mock/src/redfish/serial_console.rs'
if serial_console_source.exists():
    content = serial_console_source.read_text()
    old = '''pub(crate) fn simulated_ssh(port: u16) -> SerialConsole {
    builder()
        .ssh(&protocol_builder().service_enabled(true).port(port).build())
        .build()
}'''
    new = '''pub(crate) fn simulated_ssh(port: u16) -> SerialConsole {
    builder()
        .ssh(&protocol_builder().service_enabled(true).port(port).build())
        .ipmi(&protocol_builder().service_enabled(false).build())
        .build()
}'''
    if old in content:
        serial_console_source.write_text(content.replace(old, new, 1))
    elif new not in '\n'.join(
        line for line in content.splitlines()
        if not line.lstrip().startswith('//')
    ):
        raise RuntimeError(
            f'NICo machine-a-tron simulated SSH SerialConsole source was not '
            f'recognized in {serial_console_source}'
        )
`

func (c Client) PrepareLabConfig(req LabConfigRequest) (LabConfigResult, error) {
	if err := validateRMSConnection(req.RMSAPIURL, req.RMSEnforceTLS); err != nil {
		return LabConfigResult{}, err
	}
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
	labAdminCIDR, labOOBCIDR, err := validateLabNetworks(
		req.LabAdminCIDR,
		req.LabOOBCIDR,
		req.MetalLBInternalRange,
		req.MetalLBExternalRange,
	)
	if err != nil {
		return LabConfigResult{}, err
	}
	script, err := buildPrepareLabConfigScript(req, source, output, siteName)
	if err != nil {
		return LabConfigResult{}, err
	}
	if _, err := c.run(script); err != nil {
		return LabConfigResult{}, fmt.Errorf("prepare NICo lab configuration on remote host: %w", err)
	}
	if err := c.configureLabRMS(output, req.RMSAPIURL, req.RMSEnforceTLS); err != nil {
		return LabConfigResult{}, err
	}
	return LabConfigResult{
		RMSAPIURL: req.RMSAPIURL, RMSEnforceTLS: req.RMSEnforceTLS,
		DPFEnabled: req.DPFEnabled,
		SourcePath: output, SiteName: siteName,
		MetalLBInternalRange: strings.TrimSpace(req.MetalLBInternalRange),
		MetalLBExternalRange: strings.TrimSpace(req.MetalLBExternalRange),
		LabAdminCIDR:         labAdminCIDR,
		LabOOBCIDR:           labOOBCIDR,
		SchedulableNodes:     req.SchedulableNodes,
		PostgresReplicas:     req.PostgresReplicas, VaultReplicas: req.VaultReplicas,
	}, nil
}

func buildPrepareLabConfigScript(req LabConfigRequest, source, output, siteName string) (string, error) {
	serviceConfig, err := renderDPFServicesPython(req)
	if err != nil {
		return "", err
	}
	coreProvisioningConfig := nicoCoreInsecureDiscoveryCompatibilityPython
	if req.DPFEnabled {
		coreProvisioningConfig = nicoCoreDPFConfigurationPython
	}
	machineATronCompatibility := machineATronCompatibilityPython + "\n" +
		machineATronRedfishSerialConsoleCompatibilityPython + "\n" + machineATronAbsoluteDNSPython
	if req.StratumSIMBMCProxy || req.StratumSIMHostLifecycle {
		// Dedicated StratumSIM labs neither build nor deploy Machine-a-Tron.
		// Its source-layout guards must not block this independent workflow.
		machineATronCompatibility = ""
	}
	return fmt.Sprintf(`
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
git -C "${output}" submodule update --init --recursive
remote_arch="$(uname -m)"
python3 - "${output}" %s %s %s %s %s %s %s %s "${remote_arch}" <<'PY'
from pathlib import Path
import ipaddress
import itertools
import re
import sys

root = Path(sys.argv[1])
site_name = sys.argv[2]
internal_range = sys.argv[3]
external_range = sys.argv[4]
lab_admin_cidr = sys.argv[5]
lab_oob_cidr = sys.argv[6]
nodes = int(sys.argv[7])
postgres = int(sys.argv[8])
vault = int(sys.argv[9])
architecture = sys.argv[10]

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
admin_network = ipaddress.ip_network(lab_admin_cidr, strict=True)
oob_network = ipaddress.ip_network(lab_oob_cidr, strict=True)
admin_gateway = str(ipaddress.ip_address(int(admin_network.network_address) + 1))
oob_gateway = str(ipaddress.ip_address(int(oob_network.network_address) + 1))

def scan_scalars(lines):
    stack = {}
    pattern = re.compile(r'^(\s*)([A-Za-z0-9_./-]+):(?:\s*(.*?))?(\n?)$')
    for index, line in enumerate(lines):
        match = pattern.match(line)
        if not match:
            continue
        indent = len(match.group(1))
        stack = {level: key for level, key in stack.items() if level < indent}
        stack[indent] = match.group(2)
        yield index, indent, [stack[level] for level in sorted(stack)], match

def set_scalar_line(lines, index, match, value):
    suffix = match.group(3) or ''
    comment = ''
    if ' #' in suffix:
        comment = suffix[suffix.index(' #'):]
    lines[index] = f"{match.group(1)}{match.group(2)}: {value}{comment}{match.group(4)}"

def replace_scalar(file_path, key_path, value):
    path = root / file_path
    lines = path.read_text().splitlines(keepends=True)
    for index, _indent, keys, match in scan_scalars(lines):
        if keys == key_path:
            set_scalar_line(lines, index, match, value)
            path.write_text(''.join(lines))
            return
    raise RuntimeError(f"NICo lab configuration key {'.'.join(key_path)} not found in {path}")

def upsert_scalar(file_path, key_path, value):
    # Some keys the charts still honour are no longer pre-seeded in the values
    # files NICo ships, so an absent key means "the chart default applies", not
    # "this file is unrecognized". Grafting it under its parent keeps the
    # override in force. The parent must exist: without it the schema moved
    # somewhere this cannot guess, which is worth failing over.
    path = root / file_path
    lines = path.read_text().splitlines(keepends=True)
    parent_path = key_path[:-1]
    parent_index = None
    parent_indent = None
    child_indent = None
    for index, indent, keys, match in scan_scalars(lines):
        if keys == key_path:
            set_scalar_line(lines, index, match, value)
            path.write_text(''.join(lines))
            return
        if keys == parent_path:
            parent_index = index
            parent_indent = indent
            child_indent = None
        elif (parent_index is not None and child_indent is None
                and keys[:-1] == parent_path and indent > parent_indent):
            child_indent = indent
    if parent_index is None:
        raise RuntimeError(
            f"NICo lab configuration parent {'.'.join(parent_path)} not found in {path}"
        )
    insert_indent = child_indent if child_indent is not None else parent_indent + 2
    lines.insert(parent_index + 1, f"{' ' * insert_indent}{key_path[-1]}: {value}\n")
    path.write_text(''.join(lines))

replace_scalar('helm-prereqs/values.yaml', ['siteName'], repr(site_name))
replace_scalar('helm-prereqs/values.yaml', ['postgresql', 'instances'], postgres)
if postgres == 1:
    replace_scalar('helm-prereqs/values.yaml', ['postgresql', 'synchronousMode'], False)
replace_scalar('helm-prereqs/values.yaml', ['vault', 'address'],
               repr('https://vault-0.vault-internal.vault.svc.cluster.local.:8200'))
replace_scalar('helm-prereqs/values.yaml', ['postgresql', 'host'],
               repr('nico-pg-cluster.postgres.svc.cluster.local.'))
replace_scalar('helm-prereqs/operators/values/vault.yaml', ['server', 'ha', 'replicas'], vault)

postgres_operator_values = root / 'helm-prereqs/operators/values/postgres-operator.yaml'
content = postgres_operator_values.read_text()
cluster_domain_value = '  cluster_domain: "cluster.local."'
content, cluster_domain_count = re.subn(
    r'^  cluster_domain:\s*.*$',
    cluster_domain_value,
    content,
    count=1,
    flags=re.MULTILINE,
)
if cluster_domain_count == 0:
    marker = 'configKubernetes:\n'
    if marker not in content:
        raise RuntimeError(f'configKubernetes was not recognized in {postgres_operator_values}')
    content = content.replace(marker, marker + cluster_domain_value + '\n', 1)
postgres_operator_values.write_text(content)

vault_values = root / 'helm-prereqs/operators/values/vault.yaml'
content = vault_values.read_text()
for index in range(3):
    relative_tls_name = f'vault-{index}.vault-internal'
    absolute_tls_name = f'vault-{index}.vault-internal.vault.svc.cluster.local.'
    vault_dns_replacements = {
        f'leader_tls_servername    = "{relative_tls_name}"':
            f'leader_tls_servername    = "{absolute_tls_name}"',
        f'leader_api_addr          = "https://{relative_tls_name}:8200"':
            f'leader_api_addr          = "https://{absolute_tls_name}:8200"',
    }
    for old, new in vault_dns_replacements.items():
        if old in content:
            content = content.replace(old, new)
        elif new not in content:
            raise RuntimeError(f'Vault DNS value {old!r} was not recognized in {vault_values}')
vault_values.write_text(content)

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
upsert_scalar('helm-prereqs/values/nico-core.yaml',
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
        '`+nicoLabVPCVNIRangesPython()+`\n\n      # -----------------------------------------------------------------------\n      # Networks',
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
      prefix = "{admin_network}"
      gateway = "{admin_gateway}"
      mtu = 1500
      reserve_first = 5

      [networks.oob]
      type = "underlay"
      prefix = "{oob_network}"
      gateway = "{oob_gateway}"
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

    unseal_vault = root / 'helm-prereqs/unseal_vault.sh'
    content = unseal_vault.read_text()
    if 'VAULT_REPLICAS' in content:
        # The spark-arm64 fork already derives its pod ordinals from the
        # StatefulSet. Preserve that script rather than applying the legacy
        # three-pod rewrite. Require the known lookup and both replica-bounded
        # loops; a partial match must not silently leave absent-peer waits.
        active_content = '\n'.join(
            line for line in content.splitlines()
            if not line.lstrip().startswith('#')
        ) + '\n'
        replica_aware_blocks = (
            '''VAULT_REPLICAS="$(kubectl get statefulset vault -n "${NAMESPACE}" -o jsonpath='{.spec.replicas}')"
''',
            '''for ORDINAL in $(seq 0 "$((VAULT_REPLICAS - 1))"); do
    POD="vault-${ORDINAL}"
''',
            '''unseal_pod vault-0
if (( VAULT_REPLICAS > 1 )); then
    sleep 10
    for ORDINAL in $(seq 1 "$((VAULT_REPLICAS - 1))"); do
        unseal_pod "vault-${ORDINAL}"
    done
fi
''',
        )
        for block in replica_aware_blocks:
            if len(re.findall('^' + re.escape(block), active_content, re.MULTILINE)) != 1:
                raise RuntimeError(f'Vault unseal replica-aware control flow was not recognized in {unseal_vault}')
        if (len(re.findall(r'^\s*(?:export\s+)?VAULT_REPLICAS=', active_content, re.MULTILINE)) != 1
                or re.search(r'\bvault-[1-9][0-9]*\b', active_content)):
            raise RuntimeError(f'Vault unseal has conflicting replica or fixed-pod configuration in {unseal_vault}')
    else:
        replacements = {
            'Waiting for all 3 Vault pods to be initialized':
                'Waiting for the Vault pod to be initialized',
            'for POD in vault-0 vault-1 vault-2; do':
                'for POD in vault-0; do',
            'All Vault pods are initialized':
                'Vault pod is initialized',
            '''# Wait for vault-0 (leader) to be elected before unsealing followers
sleep 10
unseal_pod vault-1
unseal_pod vault-2
''': '',
        }
        for old, new in replacements.items():
            if old not in content:
                raise RuntimeError(f'Vault unseal value {old!r} was not recognized in {unseal_vault}')
            content = content.replace(old, new, 1)
        unseal_vault.write_text(content)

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
    'helm-prereqs/values/machine-a-tron.yaml': {
        'nicoApiUrl: "https://nico-api.nico-system.svc.cluster.local:1079"':
            'nicoApiUrl: "https://nico-api.nico-system.svc.cluster.local.:1079"',
    },
    'helm-prereqs/values/machine-a-tron-scale.yaml': {
        'nicoApiUrl: "https://nico-api.nico-system.svc.cluster.local:1079"':
            'nicoApiUrl: "https://nico-api.nico-system.svc.cluster.local.:1079"',
    },
    'helm-prereqs/values/machine-a-tron-scale-4500.yaml': {
        'nicoApiUrl: "https://nico-api.nico-system.svc.cluster.local:1079"':
            'nicoApiUrl: "https://nico-api.nico-system.svc.cluster.local.:1079"',
    },
    'helm-prereqs/values/machine-a-tron-multipod.yaml': {
        'nicoApiUrl: https://nico-api.nico-system.svc.cluster.local:1079':
            'nicoApiUrl: https://nico-api.nico-system.svc.cluster.local.:1079',
    },
    'helm/charts/nico-machine-a-tron/values.yaml': {
        'nicoApiUrl: "https://nico-api.nico-system.svc.cluster.local:1079"':
            'nicoApiUrl: "https://nico-api.nico-system.svc.cluster.local.:1079"',
    },
    'helm-prereqs/setup-machine-a-tron.sh': {
        'BMC_MOCK_FQDN="${BMC_MOCK_SVC}.${MAT_NAMESPACE}.svc.cluster.local"':
            'BMC_MOCK_FQDN="${BMC_MOCK_SVC}.${MAT_NAMESPACE}.svc.cluster.local."',
    },
    'helm-prereqs/values/nico-site-agent.yaml': {
        'address: "nico-rest-site-manager.nico-rest:8100"':
            'address: "nico-rest-site-manager.nico-rest.svc.cluster.local.:8100"',
        'DB_ADDR: "nico-pg-cluster.postgres.svc.cluster.local"':
            'DB_ADDR: "nico-pg-cluster.postgres.svc.cluster.local."',
        'TEMPORAL_HOST: "temporal-frontend.temporal"':
            'TEMPORAL_HOST: "temporal-frontend-headless.temporal.svc.cluster.local."',
    },
    'helm/charts/nico-flow/values.yaml': {
        'host: nico-pg-cluster.postgres.svc.cluster.local':
            'host: nico-pg-cluster.postgres.svc.cluster.local.',
        'url: nico-api.nico-system.svc.cluster.local:1079':
            'url: nico-api.nico-system.svc.cluster.local.:1079',
        'host: temporal-frontend-headless.temporal.svc.cluster.local':
            'host: temporal-frontend-headless.temporal.svc.cluster.local.',
        'address: https://vault.vault:8200':
            'address: https://vault.vault.svc.cluster.local.:8200',
    },
    'helm/rest/nico-rest/charts/nico-rest-api/values.yaml': {
        'host: nico-pg-cluster.postgres.svc.cluster.local':
            'host: nico-pg-cluster.postgres.svc.cluster.local.',
        'host: temporal-frontend.temporal':
            'host: temporal-frontend.temporal.svc.cluster.local.',
        'svcEndpoint: "https://nico-rest-site-manager:8100/v1/site"':
            'svcEndpoint: "https://nico-rest-site-manager.nico-rest.svc.cluster.local.:8100/v1/site"',
    },
    'helm/rest/nico-rest/charts/nico-rest-db/values.yaml': {
        'host: nico-pg-cluster.postgres.svc.cluster.local':
            'host: nico-pg-cluster.postgres.svc.cluster.local.',
    },
    'helm/rest/nico-rest/charts/nico-rest-workflow/values.yaml': {
        'host: postgres.postgres':
            'host: nico-pg-cluster.postgres.svc.cluster.local.',
        'host: temporal-frontend.temporal':
            'host: temporal-frontend.temporal.svc.cluster.local.',
    },
    'rest-api/temporal-helm/temporal/values.yaml': {
        'host: "postgres.postgres.svc.cluster.local"':
            'host: "postgres.postgres.svc.cluster.local."',
    },
    'rest-api/temporal-helm/temporal/values-kind.yaml': {
        'host: "postgres.postgres.svc.cluster.local"':
            'host: "postgres.postgres.svc.cluster.local."',
    },
    'helm-prereqs/values/nico-prereqs-dynamic.yaml.gotmpl': {
        'address: "https://vault.vault.svc.cluster.local:8200"':
            'address: "https://vault.vault.svc.cluster.local.:8200"',
    },
    'helm-prereqs/templates/postgresql.yaml': {
        'svc.cluster.local/postgres?sslmode=require':
            'svc.cluster.local./postgres?sslmode=require',
    },
    'helm-prereqs/setup.sh': {
        '_TEMPORAL_ADDR="temporal-frontend.temporal:7233"':
            '_TEMPORAL_ADDR="temporal-frontend.temporal.svc.cluster.local.:7233"',
        'host: "nico-pg-cluster.postgres.svc.cluster.local"':
            'host: "nico-pg-cluster.postgres.svc.cluster.local."',
    },
    'helm-prereqs/health-check.sh': {
        "printf 'https://vault.%%s.svc.cluster.local:8200'":
            "printf 'https://vault.%%s.svc.cluster.local.:8200'",
    },
}
# Flow revisions before infra-controller 856d2e2 configured Vault directly in
# the chart. Current revisions use the chart-managed data-encryption Secret and
# no longer contain that value. Keep rewriting the legacy value when present,
# but do not require an obsolete setting to be reintroduced.
optional_absolute_dns_replacements = {
    ('helm/charts/nico-flow/values.yaml', 'address: https://vault.vault:8200'),
}
absolute_dns_compatible_values = {
    ('helm-prereqs/values/nico-prereqs-dynamic.yaml.gotmpl',
     'address: "https://vault.vault:8200"'): (
        'address: "https://vault.vault.svc.cluster.local:8200"',
    ),
}
for relative, replacements in absolute_dns_replacements.items():
    path = root / relative
    content = path.read_text()
    if relative == 'helm-prereqs/values/nico-prereqs-dynamic.yaml.gotmpl':
        # The spark-arm64 fork uses the namespace-qualified short name here.
        # Expand that known alias before the existing absolute-DNS rewrite;
        # leave the live-token template untouched and reject unknown addresses.
        content = content.replace(
            'address: "https://vault.vault:8200"',
            'address: "https://vault.vault.svc.cluster.local:8200"',
        )
    for old, new in replacements.items():
        if new in content:
            continue
        compatible_values = (old,) + absolute_dns_compatible_values.get((relative, old), ())
        matched = next((value for value in compatible_values if value in content), None)
        if matched is not None:
            content = content.replace(matched, new)
        elif (relative, old) in optional_absolute_dns_replacements:
            continue
        else:
            raise RuntimeError(f'NICo lab DNS value {old!r} was not recognized in {path}')
    path.write_text(content)

%s
PY
cleanup=false
`, shellQuote(source), shellQuote(output), strconv.FormatBool(req.ReplaceExisting),
		shellQuote(siteName), shellQuote(strings.TrimSpace(req.MetalLBInternalRange)),
		shellQuote(strings.TrimSpace(req.MetalLBExternalRange)), shellQuote(strings.TrimSpace(req.LabAdminCIDR)),
		shellQuote(strings.TrimSpace(req.LabOOBCIDR)), strconv.Itoa(req.SchedulableNodes),
		strconv.Itoa(req.PostgresReplicas), strconv.Itoa(req.VaultReplicas),
		nicoCoreDatacenterASNCompatibilityPython+"\n"+
			coreProvisioningConfig+"\n"+serviceConfig+"\n"+
			stratumSIMBMCProxyCompatibility(req.StratumSIMBMCProxy)+"\n"+
			stratumSIMHostLifecycleCompatibility(req.StratumSIMHostLifecycle)+"\n"+
			stratumSIMHealthCheckCompatibility(req.StratumSIMHostLifecycle)+"\n"+
			stratumSIMARM64PrerequisitesCompatibility(req.StratumSIMBMCProxy || req.StratumSIMHostLifecycle)+"\n"+
			metalLBReleaseParserCompatibilityPython+"\n"+
			machineATronCompatibility), nil
}
