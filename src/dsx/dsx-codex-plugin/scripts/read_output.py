#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Compact projections of already-sanitized reader evidence, without hiding coverage."""

from collections import Counter
import json
import os
from pathlib import Path


FIELDS = {"id", "name", "status", "state", "siteId", "tenantId", "tenantOrg",
          "tenantOrgId", "orgId", "instanceTypeId", "machineId", "vpcId",
          "isActive", "isReady", "isCloudInit", "created", "updated",
          "createdAt", "updatedAt", "description", "version", "error",
          "instance_id", "request_id", "vpc_id", "image_id", "org_id", "type"}


def summarize(result, limit=20):
    """Keep coverage and request metadata; label every omitted row/field."""
    data = result.get("data")
    rows = data if isinstance(data, list) else [data]
    shown = []
    omitted_fields = set()
    for row in rows[:limit]:
        if not isinstance(row, dict):
            shown.append(row if isinstance(row, (int, float, bool, type(None))) else str(row)[:240])
            continue
        projected = {}
        for key, value in row.items():
            if key in FIELDS and not isinstance(value, (dict, list)):
                projected[key] = value[:240] if isinstance(value, str) else value
            else:
                omitted_fields.add(key)
        shown.append(projected)
    counts = Counter(str(row.get("status", row.get("state", "unknown")))[:240]
                     for row in rows if isinstance(row, dict))
    return {**{key: value for key, value in result.items() if key != "data"},
            "data": shown if isinstance(data, list) else shown[0],
            "projection": {"collected_rows": len(rows), "displayed_rows": len(shown),
                           "omitted_rows": max(0, len(rows) - len(shown)),
                           "omitted_fields_in_displayed_rows": sorted(omitted_fields),
                           "string_limit": 240, "status_counts_in_collected_rows": dict(counts),
                           "note": "Projection only; complete describes collection coverage, not displayed rows. Use detail reads for omitted fields."}}


def emit(result, compact=False, output=None):
    """Optionally retain full evidence in a new owner-readable file."""
    if output:
        path = Path(output)
        if not path.is_absolute():
            raise ValueError("Evidence output must be an absolute path")
        with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as stream:
            json.dump(result, stream, indent=2)
            stream.write("\n")
    displayed = summarize(result) if compact else dict(result)
    if output:
        displayed["full_evidence_file"] = str(path)
    print(json.dumps(displayed, indent=2))
