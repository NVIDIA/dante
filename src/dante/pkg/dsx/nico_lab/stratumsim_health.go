// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

func stratumSIMHealthCheckCompatibility(enabled bool) string {
	if !enabled {
		return ""
	}
	return `# The selected NICo hardware-health service serves /livez, not /.
# Change only the dedicated simulator lab copy; retain the HTTP 200 assertion.
health_check = root / 'helm-prereqs/health-check.sh'
content = health_check.read_text()
old = '"http://localhost:9009/"'
new = '"http://localhost:9009/livez"'
if content.count(old) == 1 and new not in content:
    health_check.write_text(content.replace(old, new, 1))
elif old in content or content.count(new) != 1:
    raise RuntimeError('StratumSIM requires one recognized hardware-health HTTP check')
`
}
