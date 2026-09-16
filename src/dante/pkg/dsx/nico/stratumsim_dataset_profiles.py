# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Add only explicitly named DANTE simulator rack profiles to NICo's config."""

import json
import re
import subprocess
import sys
import tomllib

LAB_RMS_URL = "https://rms-api-server.rack-manager.svc.cluster.local:8801"
RMS_RECEIPT = "# DANTE_STRATUMSIM_SUSPENDED_RMS "


def reconcile_lab_rms(source, unavailable):
    """Omit only the absent lab service, retaining its exact line for recovery.

    NICo performs optional RMS slot lookup after each machine insertion. A
    configured-but-absent service blocks the whole ingestion pass on retries.
    This does not enable mock backends or assert component-manager readiness.
    """
    table = re.search(r"(?m)^\[rms\]\s*\n", source)
    if not table:
        return source
    tail = source[table.end():]
    end = re.search(r"(?m)^\[", tail)
    stop = end.start() if end else len(tail)
    lines = tail[:stop].splitlines(keepends=True)
    for index, line in enumerate(lines):
        suspended = line.startswith(RMS_RECEIPT)
        candidate = line[len(RMS_RECEIPT):] if suspended else line
        if not re.match(r"^\s*api_url\s*=", candidate):
            continue
        if tomllib.loads(candidate).get("api_url") != LAB_RMS_URL:
            continue
        if unavailable and not suspended:
            lines[index] = RMS_RECEIPT + line
        elif not unavailable and suspended:
            lines[index] = candidate
    result = source[:table.end()] + "".join(lines) + tail[stop:]
    before, after = tomllib.loads(source), tomllib.loads(result)
    expected = dict(before)
    expected["rms"] = dict(before.get("rms", {}))
    if unavailable:
        if expected["rms"].get("api_url") == LAB_RMS_URL:
            expected["rms"].pop("api_url")
    elif RMS_RECEIPT in source and RMS_RECEIPT not in result:
        expected["rms"]["api_url"] = LAB_RMS_URL
    if after != expected:
        raise ValueError("RMS reconciliation changed unrelated configuration")
    return result


def merge_profiles(source, profiles, proxy=None, rms_unavailable=False):
    if proxy:
        source = reconcile_lab_rms(source, rms_unavailable)
    original = tomllib.loads(source)
    existing = original.get("rack_profiles", {})
    additions = []
    for name, profile in sorted(profiles.items()):
        if not name.startswith("DANTE_STRATUMSIM_") or not name.replace("_", "").isalnum():
            raise ValueError("invalid owned profile name")
        if name in existing:
            if existing[name] != profile:
                raise ValueError("existing simulator rack profile differs; refusing replacement")
            continue
        additions.append("\n[rack_profiles." + name + "]")
        for key in ("product_family", "rack_hardware_topology"):
            additions.append(key + " = " + json.dumps(profile[key]))
        for role in ("compute", "switch", "power_shelf"):
            capability = profile["rack_capabilities"][role]
            additions.extend(["[rack_profiles." + name + ".rack_capabilities." + role + "]",
                              "count = " + str(capability["count"]),
                              "vendor = " + json.dumps(capability["vendor"])])
    result = source + "\n".join(additions) + ("\n" if additions else "")
    expected = dict(original)
    if profiles or "rack_profiles" in original:
        expected["rack_profiles"] = dict(existing, **profiles)
    if proxy:
        if not re.fullmatch(r"stratumsim-dataset-router\.[a-z0-9-]+\.svc\.cluster\.local:443", proxy):
            raise ValueError("invalid simulator proxy endpoint")
        # Persist routing and bounded dataset ingestion limits together. These
        # limits apply only to the simulator lab, not the single-host/VM flow.
        table = re.search(r"(?m)^\[site_explorer\]\s*\n", result)
        routing = {"bmc_proxy": proxy, "create_machines": True,
                   "create_switches": True, "create_power_shelves": True,
                   "machines_created_per_run": 200,
                   "switches_created_per_run": 90,
                   "power_shelves_created_per_run": 32}
        assignment = "".join(key + " = " + json.dumps(value) + "\n" for key, value in routing.items())
        if table:
            tail = result[table.end():]
            end = re.search(r"(?m)^\[", tail)
            stop = end.start() if end else len(tail)
            keys = "|".join(re.escape(key) for key in routing)
            section = re.sub(r"(?m)^\s*(?:" + keys + r")\s*=.*\n?", "", tail[:stop])
            result = result[:table.end()] + assignment + section + tail[stop:]
        else:
            result += "\n[site_explorer]\n" + assignment
        expected["site_explorer"] = dict(original.get("site_explorer", {}), **routing)
    if tomllib.loads(result) != expected:
        raise ValueError("rack profile addition changed unrelated NICo configuration")
    return result


def main(request):
    profiles, proxy = request["profiles"], request.get("proxy")
    def kube(*args, data=None):
        return subprocess.run(["sudo", "-n", "microk8s", "kubectl", "-n", "nico-system", *args],
                              input=data, text=True, check=True, capture_output=True).stdout

    deployment = json.loads(kube("get", "deployment", "nico-api", "-o", "json"))
    volumes = deployment["spec"]["template"]["spec"]["volumes"]
    if not any(v.get("configMap", {}).get("name") == "nico-api-config-files" for v in volumes):
        raise ValueError("NICo does not mount the expected config map")
    config = json.loads(kube("get", "configmap", "nico-api-config-files", "-o", "json"))
    if config["metadata"].get("annotations", {}).get("meta.helm.sh/release-name") != "nico":
        raise ValueError("unexpected NICo config map ownership")
    # Never suspend an existing service, even if unhealthy. An operator may be
    # repairing it. Only the exact missing service shipped in the lab config
    # is eligible; unrelated/custom RMS endpoints are left untouched.
    rms_service = kube("get", "service", "rms-api-server", "-n", "rack-manager",
                       "--ignore-not-found", "-o", "json") if proxy else ""
    rms_unavailable = bool(proxy) and not rms_service.strip()
    updates = {}
    for key in ("nico-api-config.toml", "carbide-api-config.toml"):
        if key in config["data"]:
            merged = merge_profiles(config["data"][key], profiles, proxy, rms_unavailable)
            if merged != config["data"][key]:
                updates[key] = merged
    if "nico-api-config.toml" not in config["data"]:
        raise ValueError("missing active NICo configuration")
    if updates:
        if not proxy:
            raise ValueError("refusing NICo restart without a verified persistent simulator proxy")
        namespace = proxy.split(".")[1]
        router = json.loads(kube("get", "deployment", "stratumsim-dataset-router", "-n", namespace, "-o", "json"))
        if (router["metadata"].get("labels", {}).get("app.kubernetes.io/managed-by") != "DANTE"
                or router["metadata"].get("annotations", {}).get("dante.nvidia.com/dataset-sha256") != request["sha256"]
                or router.get("status", {}).get("availableReplicas", 0) != 1):
            raise ValueError("simulator proxy ownership/readiness mismatch")
        # The resource-version precondition fails instead of overwriting a
        # concurrent Helm/operator change. Never print configuration contents.
        patch = {"metadata": {"resourceVersion": config["metadata"]["resourceVersion"]}, "data": updates}
        kube("patch", "configmap", "nico-api-config-files", "--type=merge", "--patch-file=/dev/stdin",
             data=json.dumps(patch))
        kube("rollout", "restart", "deployment/nico-api")
    # Also wait on retries following a previously interrupted rollout.
    kube("rollout", "status", "deployment/nico-api", "--timeout=300s")
    if rms_unavailable:
        print("DANTE_DATASET_RMS_UNAVAILABLE: optional lab RMS lookup suspended; rack-management readiness is not verified")
    print("DANTE_DATASET_PROFILES_READY")


if __name__ == "__main__":
    main(json.loads(sys.argv[1]))
