# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Read firmware once from the selected Stratum pod before creating rack endpoints."""
import base64
import concurrent.futures
import http.client
import json
import os
from pathlib import Path
import re
import select
import ssl
import subprocess


def read_redfish_firmware(get):
    versions = {}
    for key, collection, field in (("managers", "Managers", "FirmwareVersion"),
                                   ("inventory", "UpdateService/FirmwareInventory", "Version")):
        path = "/redfish/v1/" + collection
        listing = get(path)
        if listing is None:
            versions[key] = {}
            continue
        members = listing["Members"]
        if not isinstance(members, list) or len(members) > 1024:
            raise ValueError("invalid Redfish firmware collection")
        found = {}
        for link in members:
            uri = link["@odata.id"]
            if not re.fullmatch(re.escape(path) + r"/[A-Za-z0-9_.-]+", uri):
                raise ValueError("unexpected firmware member link")
            member = get(uri)
            if member is None:
                raise ValueError("listed Redfish firmware member disappeared")
            version = member.get(field)
            if version is not None and not isinstance(version, str):
                raise ValueError("invalid Redfish firmware version")
            if version and version.strip():
                found[uri.rsplit("/", 1)[1]] = version
        versions[key] = found
    return versions


def load_stratum_firmware(cfg, devices):
    if not devices:
        return
    service, namespace, suffix = cfg["upstream"].split(".", 2)
    if suffix != "svc.cluster.local" or not service.endswith("-fleet-runtime"):
        raise ValueError("invalid Stratum runtime service")
    cli = ["microk8s", "kubectl"]
    if config := cfg.get("management_kubeconfig"):
        cli = [str(Path(config).parent / "bin/kubectl"), "--kubeconfig", config]
    cli.extend(["-n", namespace])
    pod_list = json.loads(subprocess.check_output([*cli, "get", "pod", "-l",
        "dante.nvidia.com/stratumsim=" + service.removesuffix("-fleet-runtime"), "-o", "json"], timeout=20))
    pod, = [p["metadata"]["name"] for p in pod_list["items"] if not p["metadata"].get("deletionTimestamp")
            and p["status"]["phase"] == "Running" and any(c["type"] == "Ready" and c["status"] == "True"
                                                         for c in p["status"].get("conditions", []))]
    auth = base64.b64encode((os.environ["MIRAGE_BMC_USER"] + ":" + os.environ["MIRAGE_BMC_PASSWORD"]).encode()).decode()

    def snapshot(device):
        model = device["hardware"]
        port, = [s["port"] for s in model["protocols"] if s["type"] == "Redfish"]
        if port != device["port"] or not 0 < port < 65536:
            raise ValueError("Stratum firmware port differs from " + model["label"])
        # The authenticated Kubernetes stream pins the destination pod. The
        # Redfish listener uses its simulator certificate behind that stream.
        with subprocess.Popen([*cli, "port-forward", "--address=127.0.0.1", "pod/"+pod, f":{port}"],
                              stdout=subprocess.PIPE, text=True) as forward:
            try:
                if not select.select([forward.stdout], [], [], 20)[0]:
                    raise TimeoutError("Stratum Redfish port forward")
                line = forward.stdout.readline().strip()
                match = re.fullmatch(r"Forwarding from 127\.0\.0\.1:(\d+) -> " + str(port), line)
                if not match:
                    raise ValueError("Stratum firmware port forward unavailable")
                conn = http.client.HTTPSConnection("127.0.0.1", int(match[1]), timeout=10,
                                                   context=ssl._create_unverified_context())
                def get(path):
                    conn.request("GET", path, headers={"Authorization": "Basic " + auth})
                    response = conn.getresponse()
                    data = response.read(2**20 + 1)
                    if response.status == 404:
                        return None
                    if response.status != 200 or len(data) > 2**20:
                        raise ValueError(f"{model['label']} firmware read failed at {path}: HTTP {response.status}")
                    return json.loads(data)
                try:
                    model["firmware"] = read_redfish_firmware(get)
                finally:
                    conn.close()
            finally:
                forward.terminate()
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
        list(pool.map(snapshot, devices))
