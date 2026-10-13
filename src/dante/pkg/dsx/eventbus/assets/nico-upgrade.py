# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Preserve only existing NICo deployment strategies and unrelated extraEnv."""

import copy
import json
import os
from pathlib import Path
import subprocess
import sys

import yaml


class GuardError(Exception):
    pass


def read_json(command):
    result = subprocess.run(command, capture_output=True, text=True, check=False)
    if result.returncode:
        raise GuardError("failed to read the selected release or deployment")
    return json.loads(result.stdout)


def owned(obj, release, namespace):
    metadata = obj.get("metadata", {})
    annotations = metadata.get("annotations", {})
    return (
        metadata.get("namespace") == namespace
        and metadata.get("labels", {}).get("app.kubernetes.io/managed-by") == "Helm"
        and annotations.get("meta.helm.sh/release-name") == release
        and annotations.get("meta.helm.sh/release-namespace") == namespace
    )


def deployment_name(obj, namespace):
    if not isinstance(obj, dict) or obj.get("apiVersion") != "apps/v1" or obj.get("kind") != "Deployment":
        return None
    metadata = obj.get("metadata", {})
    if metadata.get("namespace", namespace) != namespace:
        return None
    return metadata.get("name")


def snapshot(manifests, deployments, release, namespace, revision):
    selected = {deployment_name(obj, namespace) for obj in manifests}
    result = {"release": release, "namespace": namespace, "revision": revision, "deployments": {}}
    for obj in deployments:
        name = deployment_name(obj, namespace)
        if not name or name not in selected:
            continue
        if not owned(obj, release, namespace):
            raise GuardError("existing release deployment has conflicting Helm ownership")
        uid = obj["metadata"].get("uid")
        strategy = obj.get("spec", {}).get("strategy")
        if not uid or not isinstance(strategy, dict) or strategy.get("type") not in ("Recreate", "RollingUpdate"):
            raise GuardError("existing release deployment has no valid UID or strategy")
        result["deployments"][name] = {"uid": uid, "strategy": copy.deepcopy(strategy)}
    return result


def merge_values(values, config, secret, site_toml=None):
    """Overlay for helm upgrade --reuse-values: the event-bus environment plus,
    when the live ConfigMap still has one, the NICo site TOML the labs edit after
    Helm (DPF bfb_url, site_fabric_prefixes); re-rendering it from the stored
    value would silently discard those edits."""
    if not isinstance(values, dict):
        raise GuardError("Helm values must be a mapping")
    api = values.get("nico-api")
    if api is None:
        api = {}
    if not isinstance(api, dict):
        raise GuardError("nico-api values must be a mapping")
    existing = api.get("extraEnv")
    if existing is None:
        existing = []
    if not isinstance(existing, list):
        raise GuardError("nico-api.extraEnv must be a list")
    managed = {
        "CARBIDE_CREDENTIALS_ENV_ENABLED": {"name": "CARBIDE_CREDENTIALS_ENV_ENABLED", "value": "true"},
        "CARBIDE_STATIC_CREDENTIAL__MQTT_AUTH_BY_CREDENTIAL_TYPE": {
            "name": "CARBIDE_STATIC_CREDENTIAL__MQTT_AUTH_BY_CREDENTIAL_TYPE",
            "valueFrom": {"secretKeyRef": {"name": secret, "key": "mqtt_auth_by_credential_type"}},
        },
    }
    merged, seen = [], set()
    for entry in existing:
        if not isinstance(entry, dict) or not isinstance(entry.get("name"), str) or not entry["name"]:
            raise GuardError("nico-api.extraEnv contains an invalid entry")
        name = entry["name"]
        if name in seen:
            raise GuardError("nico-api.extraEnv contains duplicate names")
        seen.add(name)
        merged.append(copy.deepcopy(managed.get(name, entry)))
    merged.extend(copy.deepcopy(entry) for name, entry in managed.items() if name not in seen)
    overlay = {"nico-api": {"dsxExchangeEventBusConfig": config, "extraEnv": merged}}
    if isinstance(site_toml, str) and site_toml.strip():
        overlay["nico-api"]["siteConfig"] = {"nicoApiSiteConfig": site_toml}
    return overlay


def render(manifests, state, lookup):
    output, seen = copy.deepcopy(manifests), set()
    for obj in output:
        name = deployment_name(obj, state["namespace"])
        before = state["deployments"].get(name)
        if before is None:
            continue
        if name in seen:
            raise GuardError("rendered release contains a duplicate deployment")
        seen.add(name)
        live = lookup(name)
        if (
            not owned(live, state["release"], state["namespace"])
            or live["metadata"].get("uid") != before["uid"]
            or live.get("spec", {}).get("strategy") != before["strategy"]
        ):
            raise GuardError("release deployment ownership, UID or strategy changed during upgrade preparation")
        obj.setdefault("spec", {})["strategy"] = copy.deepcopy(before["strategy"])
    return output


def main():
    os.umask(0o077)
    mode, work = sys.argv[1], Path(sys.argv[2])
    release, namespace = os.environ["DANTE_NICO_RELEASE"], os.environ["DANTE_NICO_NAMESPACE"]
    revision = read_json(["helm", "status", release, "-n", namespace, "-o", "json"])["version"]
    if mode == "prepare":
        before = json.loads((work / "release.json").read_text())
        if revision != before["version"]:
            raise GuardError("Helm release revision changed during upgrade preparation")
        manifests = list(yaml.safe_load_all((work / "manifest.yaml").read_text()))
        deployments = read_json(["microk8s", "kubectl", "-n", namespace, "get", "deployments", "-o", "json"])["items"]
        state = snapshot(manifests, deployments, release, namespace, revision)
        (work / "strategies.json").write_text(json.dumps(state))
        site_file = work / "site.toml"
        site_toml = site_file.read_text() if site_file.exists() else ""
        values = merge_values(json.loads((work / "values.json").read_text()) or {}, os.environ["DANTE_WIRE_CONFIG"], os.environ["DANTE_NICO_EVENT_BUS_SECRET_NAME"], site_toml)
        (work / "overlay.json").write_text(json.dumps(values))
    elif mode == "render":
        state = json.loads((work / "strategies.json").read_text())
        if (state["release"], state["namespace"], state["revision"]) != (release, namespace, revision):
            raise GuardError("Helm release identity or revision changed before rendering")
        documents = list(yaml.safe_load_all(sys.stdin))
        def lookup(name):
            return read_json(["microk8s", "kubectl", "-n", namespace, "get", "deployment", name, "-o", "json"])
        yaml.safe_dump_all(render(documents, state, lookup), sys.stdout, sort_keys=False)
    else:
        raise GuardError("unsupported NICo upgrade helper mode")


if __name__ == "__main__":
    try:
        main()
    except GuardError as error:
        sys.exit(str(error))
    except Exception:
        # Parser/CLI exceptions can include values containing credentials.
        sys.exit("NICo upgrade preparation or rendering failed; no credential values printed")
