# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Set recognized database budgets in the detached simulator lab before startup."""

import json
import re


REST_DATABASE = (
    "rest-api/deploy/kustomize/base/postgres/statefulset.yaml",
    ("spec", "template", "spec", "containers", "resources"),
    {"requests": {"cpu": "250m", "memory": "256Mi"}, "limits": {"cpu": "500m", "memory": "512Mi"}},
    {"requests": {"cpu": "1", "memory": "512Mi"}, "limits": {"cpu": "2", "memory": "2Gi"}},
)

DATABASE_RESOURCES = (
    ("helm-prereqs/values.yaml", ("postgresql", "resources"),
     {"requests": {"cpu": "2", "memory": "4Gi"}, "limits": {"cpu": "8", "memory": "16Gi"}},
     {"requests": {"cpu": "4", "memory": "8Gi"}, "limits": {"cpu": "8", "memory": "32Gi"}}),
    REST_DATABASE,
)


def plan_initial_resource_text(source, prefix, baseline, desired, preserve_custom=False):
    # Preserve comments, layout and every unrelated field. Multiple containers
    # or duplicate keys are intentionally ambiguous and fail before any write.
    lines = source.splitlines(keepends=True)
    paths, stack = {}, {}
    for index, line in enumerate(lines):
        match = re.fullmatch(r"( *)([A-Za-z0-9_./-]+):([^\n]*)(\n?)", line)
        if not match:
            continue
        indent = len(match[1])
        stack = {level: name for level, name in stack.items() if level < indent}
        stack[indent] = match[2]
        path = tuple(stack[level] for level in sorted(stack))
        paths.setdefault(path, []).append((index, match))
    for group, values in desired.items():
        for key, value in values.items():
            matches = paths.get((*prefix, group, key), [])
            if len(matches) != 1:
                if preserve_custom:
                    return source
                raise ValueError("missing or ambiguous database resource: " + ".".join((*prefix, group, key)))
            index, match = matches[0]
            scalar, separator, comment = match[3].partition(" #")
            current = scalar.strip().strip("\"'")
            if current not in (baseline[group][key], value):
                if preserve_custom:
                    return source
                raise ValueError("custom database resource budget; refusing overwrite")
            if current != value:
                lines[index] = match[1] + match[2] + ": " + json.dumps(value) + separator + comment + match[4]
    return "".join(lines)


def apply_database_resources(root, targets, preserve_custom=False):
    pending = []
    for relative, prefix, baseline, desired in targets:
        path = root / relative
        if path.is_symlink() or not path.resolve().is_relative_to(root.resolve()):
            raise ValueError("database resource source escapes the detached lab")
        if preserve_custom and not path.exists():
            continue
        source = path.read_text()
        pending.append((path, source, plan_initial_resource_text(source, prefix, baseline, desired, preserve_custom)))
    for path, source, updated in pending:
        if source != updated:
            path.write_text(updated)


def apply_initial_stress_resources(root):
    apply_database_resources(root, DATABASE_RESOURCES)


def apply_nvl72_postgres_cpu(root):
    # REST and Temporal share this StatefulSet during the 36-DPU enrollment.
    relative, prefix, baseline, desired = REST_DATABASE
    cpu = {group: {"cpu": values["cpu"]} for group, values in desired.items()}
    apply_database_resources(root, [(relative, prefix, baseline, cpu)], preserve_custom=True)
