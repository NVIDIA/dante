#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Add a Core endpoint option to the temporary DPU-agent chart copy."""
from pathlib import Path
import sys


def replace(text, old, new):
    if text.count(old) != 1:
        raise ValueError("unsupported DPU-agent chart: expected one " + old)
    return text.replace(old, new, 1)


def configure(chart):
    values = chart / "values.yaml"
    config = chart / "templates/configmap.yaml"
    daemonset = chart / "templates/daemonset.yaml"
    source = {p: p.read_text() for p in [values, config, daemonset]}
    if "forgeSystem:" in source[values]:
        raise ValueError("DPU-agent chart already defines forgeSystem; review its endpoint contract")
    api = '{{- $apiServer := default "" (get (default (dict) .Values.forgeSystem) "apiServer") -}}\n'
    source[values] += '\n# Empty retains the upstream Core API endpoint.\nforgeSystem:\n  apiServer: ""\n'
    source[config] = api + replace(source[config],
        '{{- if or .Values.fmds.sign_proxy_url $supplementalCmName }}',
        '{{- if or .Values.fmds.sign_proxy_url $supplementalCmName $apiServer }}')
    source[config] = replace(source[config], '  config.toml: |\n',
        '  config.toml: |\n    {{- with $apiServer }}\n'
        '    [forge-system]\n    api-server = {{ . | quote }}\n    {{- end }}\n')
    source[daemonset] = api + replace(source[daemonset],
        '{{- $agentConfigEnabled := or .Values.fmds.sign_proxy_url $supplementalCmName -}}',
        '{{- $agentConfigEnabled := or .Values.fmds.sign_proxy_url $supplementalCmName $apiServer -}}')
    # Validate every expected anchor before changing any file in the copy.
    for path, text in source.items():
        path.write_text(text)


if __name__ == "__main__":
    configure(Path(sys.argv[1]))
