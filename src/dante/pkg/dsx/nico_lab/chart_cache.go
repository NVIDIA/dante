// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

// The operator checkout is created by setup.sh after lab configuration, so it
// cannot be hydrated together with the pristine NICo worktree. Keep this hook
// after upstream's clone and before its one supported operator installation.
const nicoDPFOperatorChartHydrationPython = `
setup_path = root / 'helm-prereqs/setup.sh'
setup_content = setup_path.read_text()
operator_anchor = '    helm upgrade --install dpf-operator ' + chr(92) + '\n'
operator_chart = '        "${NICO_DPF_SRC_DIR}/deploy/charts/dpf-operator" ' + chr(92) + '\n'
if setup_content.count(operator_anchor + operator_chart) != 1:
    raise RuntimeError('DPF chart cache requires exactly one known local operator Helm installation')
if 'DANTE_DPF_OPERATOR_CHART_HYDRATION' in setup_content:
    raise RuntimeError('DPF chart cache requires an unmodified upstream operator installation')
operator_hook = '''    # DANTE_DPF_OPERATOR_CHART_HYDRATION
    if [[ -n "${DANTE_CHART_HELPER:-}" ]]; then
        python3 "$DANTE_CHART_HELPER" hydrate "${NICO_DPF_SRC_DIR}/deploy/charts/dpf-operator"
    fi
'''
setup_path.write_text(setup_content.replace(operator_anchor, operator_hook + operator_anchor, 1))
`
