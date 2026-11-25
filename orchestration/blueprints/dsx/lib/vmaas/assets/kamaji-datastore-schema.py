# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Add only missing DataStore readiness fields from the selected Kamaji chart."""
import copy
import datetime
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

import yaml

NAME = "datastores.kamaji.clastix.io"
FIELDS = ("conditions", "observedGeneration", "ready")


def plan(selected, existing):
    if selected.get("kind") != "CustomResourceDefinition" or selected.get("metadata", {}).get("name") != NAME:
        raise ValueError("Selected Kamaji chart has an unexpected DataStore CRD")
    versions = [v for v in selected["spec"]["versions"] if v.get("storage")]
    if len(versions) != 1:
        raise ValueError("Selected DataStore CRD requires one storage version")
    selected_version = versions[0]
    wanted = selected_version["schema"]["openAPIV3Schema"]["properties"]["status"].get("properties", {})
    present = set(FIELDS).intersection(wanted)
    if not present:
        return False, []  # Older selected operators do not report this readiness contract.
    if present != set(FIELDS):
        raise ValueError("Selected DataStore readiness schema is incomplete")
    if existing is None:
        return True, []  # Helm's fresh install creates its own CRDs.
    if existing.get("metadata", {}).get("name") != NAME or existing["spec"]["group"] != selected["spec"]["group"]:
        raise ValueError("Existing DataStore CRD identity differs from the selected chart")
    matches = [(i, v) for i, v in enumerate(existing["spec"]["versions"]) if v["name"] == selected_version["name"]]
    if len(matches) != 1 or not matches[0][1].get("served") or not matches[0][1].get("storage"):
        raise ValueError("Existing DataStore CRD storage version is incompatible")
    index, version = matches[0]
    status = version["schema"]["openAPIV3Schema"]["properties"].get("status", {})
    if status.get("type") != "object" or not isinstance(status.get("properties"), dict):
        raise ValueError("Existing DataStore status schema is incompatible")
    additions = []
    for field in FIELDS:
        if field in status["properties"]:
            if status["properties"][field] != wanted[field]:
                raise ValueError("Existing DataStore readiness field conflicts with selected chart: " + field)
        else:
            additions.append({"op": "add", "path": f"/spec/versions/{index}/schema/openAPIV3Schema/properties/status/properties/{field}", "value": copy.deepcopy(wanted[field])})
    if not additions:
        return True, []
    metadata = existing["metadata"]
    return True, [{"op": "test", "path": "/metadata/uid", "value": metadata["uid"]},
                  {"op": "test", "path": "/metadata/resourceVersion", "value": metadata["resourceVersion"]}] + additions


def kubectl(arguments, payload=None):
    result = subprocess.run(["microk8s", "kubectl", *arguments], input=payload, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if result.returncode:
        raise RuntimeError("Kamaji DataStore schema command failed: " + arguments[0])
    return result.stdout


def prepare(directory):
    # Read the individual chart file: `helm show crds` may concatenate files
    # lacking document separators, causing a YAML parser to discard earlier CRDs.
    selected = yaml.safe_load((Path(directory) / "kamaji.clastix.io_datastores.yaml").read_text())
    raw = kubectl(["get", "crd", NAME, "--ignore-not-found", "-o", "json"])
    existing = json.loads(raw) if raw.strip() else None
    required, operations = plan(selected, existing)
    if operations:
        payload = json.dumps(operations)
        args = ["patch", "crd", NAME, "--type=json", "--patch-file=/dev/stdin", "-o", "json"]
        kubectl([*args, "--dry-run=server"], payload)
        backup_dir = Path.home() / ".dante/vmaas/kamaji-crd-backups"
        backup_dir.mkdir(parents=True, exist_ok=True, mode=0o700)
        fd, backup = tempfile.mkstemp(prefix=existing["metadata"]["uid"] + "-", suffix=".json", dir=backup_dir)
        with os.fdopen(fd, "w") as stream:
            stream.write(raw)
        kubectl(args, payload)  # UID and resourceVersion guards reject concurrent changes.
        # A running newer operator may have stopped retrying after readiness
        # writes were pruned. Metadata requests normal reconciliation without
        # changing the DataStore connection or credential settings.
        datastore = os.environ["DANTE_KAMAJI_DATASTORE"]
        current = kubectl(["get", "datastore", datastore, "--ignore-not-found", "-o", "json"])
        if current.strip():
            metadata = json.loads(current)["metadata"]
            annotations = dict(metadata.get("annotations", {}))
            annotations["dante.nvidia.com/kamaji-schema-refresh"] = datetime.datetime.now(datetime.timezone.utc).isoformat()
            reconcile = [{"op": "test", "path": "/metadata/uid", "value": metadata["uid"]},
                         {"op": "test", "path": "/metadata/resourceVersion", "value": metadata["resourceVersion"]},
                         {"op": "add", "path": "/metadata/annotations", "value": annotations}]
            kubectl(["patch", "datastore", datastore, "--type=json", "--patch-file=/dev/stdin"], json.dumps(reconcile))
        print("Kamaji: added missing DataStore readiness fields; original CRD saved to " + backup, file=sys.stderr)
    return required


if __name__ == "__main__":
    print("1" if prepare(sys.argv[1]) else "0")
