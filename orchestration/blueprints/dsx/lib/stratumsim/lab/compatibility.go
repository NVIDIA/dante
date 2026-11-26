// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package lab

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
