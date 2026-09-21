# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Add only explicitly named DANTE simulator rack profiles to NICo's config."""

import copy
import json
import re
import subprocess
import sys
import time
import tomllib

LAB_RMS_URL = "https://rms-api-server.rack-manager.svc.cluster.local:8801"
RMS_RECEIPT = "# DANTE_STRATUMSIM_SUSPENDED_RMS "

# Upper-end simulator dataset profile, not an unlimited/production-safe maximum.
DATASET_SITE_PROFILE = {
    "run_interval": "5s",
    "concurrent_explorations": 200,
    "explorations_per_run": 720,
    "machines_created_per_run": 500,
    "switches_created_per_run": 250,
    "power_shelves_created_per_run": 128,
}
DATASET_CONTROLLER_PROFILE = {
    "max_concurrency": 200,
    "iteration_time": "5s",
    "processor_dispatch_interval": "200ms",
}
STRESS_SITE_PROFILE = {
    "run_interval": "2s",
    "concurrent_explorations": 200,
    "explorations_per_run": 3000,
    "machines_created_per_run": 2000,
    "switches_created_per_run": 1000,
    "power_shelves_created_per_run": 500,
}
STRESS_CONTROLLER_PROFILE = {
    "max_concurrency": 400,
    "iteration_time": "2s",
    "processor_dispatch_interval": "50ms",
}
STRESS_ADMISSION_PROFILE = {
    "enabled": True,
    "max_work_in_flight": 256,
    "max_pending": 1024,
    "max_work_in_flight_per_client": 128,
    "max_pending_per_client": 128,
    "pending_timeout": "5s",
}
ADMISSION_RECEIPT = "# DANTE_STRATUMSIM_ADMISSION_ORIGINAL "
STRESS_PREINGESTION_PROFILE = {"concurrency_limit": 200, "run_interval": "2s"}
PREINGESTION_RECEIPT = "# DANTE_STRATUMSIM_PREINGESTION_ORIGINAL "
DHCP_RECEIPT = "dante.nvidia.com/stratumsim-dhcp-original"
STRESS_DHCP_PROFILE = {"enable-multi-threading": True, "thread-pool-size": 16, "packet-queue-size": 256}

# Only the explicitly selected dataset stress profile owns these increases.
# Do not lower memory limits automatically on a populated database.
STRESS_RESOURCES = (
    ("postgres", "postgresql", "nico-pg-cluster", "postgres", "nico-prereqs",
     {"requests": {"cpu": "2", "memory": "4Gi"}, "limits": {"cpu": "8", "memory": "16Gi"}},
     {"requests": {"cpu": "4", "memory": "8Gi"}, "limits": {"cpu": "8", "memory": "32Gi"}}),
    ("postgres", "statefulset", "postgres", "postgres", None,
     {"requests": {"cpu": "250m", "memory": "256Mi"}, "limits": {"cpu": "500m", "memory": "512Mi"}},
     {"requests": {"cpu": "1", "memory": "512Mi"}, "limits": {"cpu": "2", "memory": "2Gi"}}),
    ("nico-rest", "statefulset", "nico-rest-site-agent", "site-agent", "nico-rest-site-agent",
     {"requests": {"cpu": "100m", "memory": "128Mi"}, "limits": {"cpu": "500m", "memory": "512Mi"}},
     {"requests": {"cpu": "500m", "memory": "256Mi"}, "limits": {"cpu": "2", "memory": "1Gi"}}),
)


def resource_patch(current, target):
    namespace, kind, name, container, release, baseline, desired = target
    metadata = current["metadata"]
    if metadata.get("name") != name or metadata.get("namespace") != namespace:
        raise ValueError("unexpected stress resource target")
    if release:
        if metadata.get("annotations", {}).get("meta.helm.sh/release-name") != release:
            raise ValueError("unexpected stress resource Helm ownership")
    elif (metadata.get("labels", {}).get("app") != "postgres"
          or current["spec"].get("serviceName") != "postgres"):
        raise ValueError("unexpected Temporal PostgreSQL ownership")
    if kind == "postgresql":
        path, resources = "/spec/resources", current["spec"]["resources"]
    else:
        containers = current["spec"]["template"]["spec"]["containers"]
        indices = [i for i, value in enumerate(containers) if value["name"] == container]
        if len(indices) != 1:
            raise ValueError("missing or duplicate stress resource container")
        path = f"/spec/template/spec/containers/{indices[0]}/resources"
        resources = containers[indices[0]]["resources"]
    updated = copy.deepcopy(resources)
    for group, values in desired.items():
        for key, value in values.items():
            if resources.get(group, {}).get(key) not in (baseline[group][key], value):
                raise ValueError("custom resource budget; refusing to overwrite: " + name)
            updated[group][key] = value
    if resources == updated:
        return None
    return [{"op": "test", "path": "/metadata/resourceVersion", "value": metadata["resourceVersion"]},
            {"op": "replace", "path": path, "value": updated}]


def plan_stress_resources(kube):
    # Read and validate every target before the first write; replicas, sidecars,
    # storage and database parameters are deliberately outside this patch.
    return [(target, resource_patch(json.loads(kube("get", target[1], target[2],
                                                   "-n", target[0], "-o", "json")), target))
            for target in STRESS_RESOURCES]


def apply_stress_resources(kube, plan):
    for target, patch in plan:
        namespace, kind, name, container, _, _, desired = target
        if patch:
            kube("patch", kind, name, "-n", namespace, "--type=json", "--patch-file=/dev/stdin",
                 data=json.dumps(patch))
        # The operator updates its StatefulSet asynchronously. Wait for its
        # template first so rollout status cannot report the previous generation.
        deadline = time.monotonic() + 300
        while True:
            state = json.loads(kube("get", "statefulset", name, "-n", namespace, "-o", "json"))
            containers = state["spec"]["template"]["spec"]["containers"]
            if any(c["name"] == container and all(
                    c.get("resources", {}).get(group, {}).get(key) == value
                    for group, values in desired.items() for key, value in values.items())
                   for c in containers):
                break
            if time.monotonic() >= deadline:
                raise TimeoutError("resource template did not reconcile: " + name)
            time.sleep(2)
        if kind != "postgresql":
            kube("rollout", "status", "statefulset/" + name, "-n", namespace, "--timeout=300s")
            if name == "postgres":
                # Pod readiness does not prove Temporal recovered its database
                # connections. Site Agent registers inventory schedules once at
                # startup, so do not restart it until persistence reads work.
                wait_temporal_persistence(kube)
            continue
        # Zalando owns pod replacement and deliberately uses OnDelete. kubectl
        # rollout status rejects that strategy; verify actual ready pods instead.
        while True:
            ready = True
            for ordinal in range(state["spec"]["replicas"]):
                raw = kube("get", "pod", f"{name}-{ordinal}", "-n", namespace,
                           "--ignore-not-found", "-o", "json")
                pod = json.loads(raw) if raw.strip() else {}
                ready = ready and not pod.get("metadata", {}).get("deletionTimestamp") and any(
                    c["name"] == container and all(
                        c.get("resources", {}).get(group, {}).get(key) == value
                        for group, values in desired.items() for key, value in values.items())
                    for c in pod.get("spec", {}).get("containers", [])) and any(
                        c.get("type") == "Ready" and c.get("status") == "True"
                        for c in pod.get("status", {}).get("conditions", []))
            if ready:
                break
            if time.monotonic() >= deadline:
                raise TimeoutError("operator database pods did not become ready: " + name)
            time.sleep(2)


def wait_temporal_persistence(kube):
    deadline = time.monotonic() + 120
    while True:
        try:
            kube("exec", "-n", "temporal", "deployment/temporal-admintools", "--",
                 "temporal", "operator", "namespace", "list", "--command-timeout", "10s",
                 "--address", "temporal-frontend.temporal.svc.cluster.local.:7233",
                 "--tls-cert-path", "/var/secrets/temporal/certs/server-interservice/tls.crt",
                 "--tls-key-path", "/var/secrets/temporal/certs/server-interservice/tls.key",
                 "--tls-ca-path", "/var/secrets/temporal/certs/server-interservice/ca.crt",
                 "--tls-server-name", "interservice.server.temporal.local")
            return
        except subprocess.CalledProcessError:
            if time.monotonic() >= deadline:
                raise TimeoutError("Temporal persistence did not recover after database rollout") from None
            time.sleep(2)


def dhcp_tuning_patch(config, stress, sha256):
    """Own only Kea's threading block; preserve NICo's actual lease authority."""
    annotations = config["metadata"].get("annotations", {})
    receipt = annotations.get(DHCP_RECEIPT)
    if not stress and not receipt:
        return None
    if annotations.get("meta.helm.sh/release-name") != "nico":
        raise ValueError("unexpected NICo DHCP config map ownership")
    source = json.loads(config["data"]["kea_config.json"])
    current = source["Dhcp4"].get("multi-threading")
    if receipt:
        saved = json.loads(receipt)
        if (set(saved) != {"sha256", "original"} or saved["sha256"] != sha256
                or (saved["original"] is not None and not isinstance(saved["original"], dict))):
            raise ValueError("invalid or foreign simulator DHCP tuning receipt")
        expected = dict(saved["original"] or {}, **STRESS_DHCP_PROFILE)
        if current != expected:
            raise ValueError("DHCP threading changed outside the simulator; refusing overwrite")
        if stress:
            return None
        if saved["original"] is None:
            source["Dhcp4"].pop("multi-threading", None)
        else:
            source["Dhcp4"]["multi-threading"] = saved["original"]
        receipt = None
    else:
        if current is not None and not isinstance(current, dict):
            raise ValueError("invalid DHCP threading configuration")
        receipt = json.dumps({"sha256": sha256, "original": current}, sort_keys=True)
        source["Dhcp4"]["multi-threading"] = dict(current or {}, **STRESS_DHCP_PROFILE)
    return {"metadata": {"resourceVersion": config["metadata"]["resourceVersion"],
                         "annotations": {DHCP_RECEIPT: receipt}},
            "data": {"kea_config.json": json.dumps(source, indent=2) + "\n"}}


def reconcile_tuning_receipt(source, stress, table_name, values, receipt):
    """Restore only owned scheduling knobs when leaving a stress experiment."""
    receipts = [line for line in source.splitlines() if line.startswith(receipt)]
    if len(receipts) > 1:
        raise ValueError("duplicate simulator tuning receipt")
    original = tomllib.loads(source)
    if stress:
        if receipts:
            return source
        table = original.get(table_name, {})
        saved = {key: table[key] for key in values if key in table}
        return source.rstrip() + "\n" + receipt + json.dumps(saved, sort_keys=True) + "\n"
    if not receipts:
        return source
    saved = json.loads(receipts[0][len(receipt):])
    if not isinstance(saved, dict) or set(saved) - set(values):
        raise ValueError("invalid simulator tuning receipt")
    current = original.get(table_name, {})
    if any(current.get(key) != value for key, value in values.items()):
        raise ValueError("tuning limits changed outside the simulator; refusing restoration")
    expected = copy.deepcopy(original)
    for key in values:
        expected[table_name].pop(key, None)
    expected[table_name].update(saved)
    source = source.replace(receipts[0] + "\n", "")
    table = re.search(r"(?m)^\[" + re.escape(table_name) + r"\][ \t]*(?:#[^\n]*)?\n", source)
    if not table:
        raise ValueError("missing owned tuning table")
    tail = source[table.end():]
    next_table = re.search(r"(?m)^\[", tail)
    stop = next_table.start() if next_table else len(tail)
    keys = "|".join(re.escape(key) for key in values)
    body = re.sub(r"(?m)^[ \t]*(?:" + keys + r")[ \t]*=.*(?:\n|$)", "", tail[:stop])
    body = "".join(key + " = " + json.dumps(value) + "\n" for key, value in saved.items()) + body
    header = source[table.start():table.end()]
    if not expected[table_name]:
        expected.pop(table_name)
        header = ""
    result = source[:table.start()] + header + body + tail[stop:]
    if tomllib.loads(result) != expected:
        raise ValueError("tuning restoration changed unrelated settings")
    return result


def performance_profiles(profile):
    if profile in ("", "standard"):
        return DATASET_SITE_PROFILE, DATASET_CONTROLLER_PROFILE
    if profile == "stress":
        return STRESS_SITE_PROFILE, STRESS_CONTROLLER_PROFILE
    raise ValueError("unknown dataset performance profile")


def merge_dataset_tuning(source, performance_profile="standard"):
    """Override only dataset throughput knobs in the higher-priority site TOML."""
    site_profile, controller_profile = performance_profiles(performance_profile)
    for name, values, receipt in (
        ("api_admission_control", STRESS_ADMISSION_PROFILE, ADMISSION_RECEIPT),
        ("firmware_global", STRESS_PREINGESTION_PROFILE, PREINGESTION_RECEIPT),
    ):
        source = reconcile_tuning_receipt(source, performance_profile == "stress", name, values, receipt)
    expected = copy.deepcopy(tomllib.loads(source))
    result = source
    tables = [("site_explorer", site_profile),
              ("machine_state_controller.controller", controller_profile)]
    if performance_profile == "stress":
        tables.append(("api_admission_control", STRESS_ADMISSION_PROFILE))
        tables.append(("firmware_global", STRESS_PREINGESTION_PROFILE))
    for table_name, values in tables:
        table = re.search(r"(?m)^\[" + re.escape(table_name) + r"\][ \t]*(?:#[^\n]*)?\n", result)
        assignments = "".join(key + " = " + json.dumps(value) + "\n" for key, value in values.items())
        if table:
            tail = result[table.end():]
            end = re.search(r"(?m)^\[", tail)
            stop = end.start() if end else len(tail)
            keys = "|".join(re.escape(key) for key in values)
            section = re.sub(r"(?m)^[ \t]*(?:" + keys + r")[ \t]*=.*(?:\n|$)", "", tail[:stop])
            result = result[:table.end()] + assignments + section + tail[stop:]
        else:
            result += "\n[" + table_name + "]\n" + assignments
        target = expected
        for part in table_name.split("."):
            target = target.setdefault(part, {})
        target.update(values)
    if tomllib.loads(result) != expected:
        raise ValueError("dataset throughput profile changed unrelated configuration")
    return result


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


def merge_profiles(source, profiles, proxy=None, rms_unavailable=False, performance_profile="standard"):
    site_profile, _ = performance_profiles(performance_profile)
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
                   **site_profile}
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
    performance_profile = request.get("performance_profile", "standard")
    performance_profiles(performance_profile)  # Reject unknown profiles before any remote action.
    if performance_profile == "stress" and not proxy:
        raise ValueError("stress profile requires an owned dataset proxy")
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
            merged = merge_profiles(config["data"][key], profiles, proxy, rms_unavailable, performance_profile)
            if merged != config["data"][key]:
                updates[key] = merged
    if "nico-api-config.toml" not in config["data"]:
        raise ValueError("missing active NICo configuration")
    pending = [("nico-api-config-files", config, updates)]
    if proxy:
        # Site configuration has higher precedence than the base ConfigMap.
        # Validate every input before changing either ConfigMap.
        if not any(v.get("configMap", {}).get("name") == "nico-api-site-config-files" for v in volumes):
            raise ValueError("NICo does not mount the expected site config map")
        site = json.loads(kube("get", "configmap", "nico-api-site-config-files", "-o", "json"))
        if site["metadata"].get("annotations", {}).get("meta.helm.sh/release-name") != "nico":
            raise ValueError("unexpected NICo site config map ownership")
        if "nico-api-site-config.toml" not in site["data"]:
            raise ValueError("missing active NICo site configuration")
        site_updates = {}
        for key in ("nico-api-site-config.toml", "carbide-api-site-config.toml"):
            if key in site["data"]:
                merged = merge_dataset_tuning(site["data"][key], performance_profile)
                if merged != site["data"][key]:
                    site_updates[key] = merged
        pending.append(("nico-api-site-config-files", site, site_updates))
    dhcp_patch = None
    if proxy:
        dhcp = json.loads(kube("get", "configmap", "nico-dhcp-config", "-o", "json"))
        dhcp_patch = dhcp_tuning_patch(dhcp, performance_profile == "stress", request["sha256"])
        if dhcp_patch:
            dhcp_deployment = json.loads(kube("get", "deployment", "nico-dhcp", "-o", "json"))
            if not any(v.get("configMap", {}).get("name") == "nico-dhcp-config"
                       for v in dhcp_deployment["spec"]["template"]["spec"]["volumes"]):
                raise ValueError("NICo DHCP does not mount the expected config map")
    resources = plan_stress_resources(kube) if performance_profile == "stress" else []
    if any(update for _, _, update in pending) or dhcp_patch or resources:
        if not proxy:
            raise ValueError("refusing NICo restart without a verified persistent simulator proxy")
        namespace = proxy.split(".")[1]
        router = json.loads(kube("get", "deployment", "stratumsim-dataset-router", "-n", namespace, "-o", "json"))
        if (router["metadata"].get("labels", {}).get("app.kubernetes.io/managed-by") != "DANTE"
                or router["metadata"].get("annotations", {}).get("dante.nvidia.com/dataset-sha256") != request["sha256"]
                or router.get("status", {}).get("availableReplicas", 0) != (4 if performance_profile == "stress" else 1)):
            raise ValueError("simulator proxy ownership/readiness mismatch")
        if dhcp_patch:
            # Parse with the installed Kea binary before any configuration mutation.
            kube("exec", "-i", "deployment/nico-dhcp", "--", "kea-dhcp4", "-t", "/dev/stdin",
                 data=dhcp_patch["data"]["kea_config.json"])
        apply_stress_resources(kube, resources)
        # The resource-version precondition fails instead of overwriting a
        # concurrent Helm/operator change. Never print configuration contents.
        for name, current, update in pending:
            if update:
                patch = {"metadata": {"resourceVersion": current["metadata"]["resourceVersion"]}, "data": update}
                kube("patch", "configmap", name, "--type=merge", "--patch-file=/dev/stdin",
                     data=json.dumps(patch))
        if any(update for _, _, update in pending):
            kube("rollout", "restart", "deployment/nico-api")
        if dhcp_patch:
            kube("patch", "configmap", "nico-dhcp-config", "--type=merge", "--patch-file=/dev/stdin",
                 data=json.dumps(dhcp_patch))
            kube("rollout", "restart", "deployment/nico-dhcp")
    # Also wait on retries following a previously interrupted rollout.
    kube("rollout", "status", "deployment/nico-api", "--timeout=300s")
    if proxy:
        kube("rollout", "status", "deployment/nico-dhcp", "--timeout=300s")
    if rms_unavailable:
        print("DANTE_DATASET_RMS_UNAVAILABLE: optional lab RMS lookup suspended; rack-management readiness is not verified")
    print("DANTE_DATASET_PROFILES_READY")


if __name__ == "__main__":
    main(json.loads(sys.argv[1]))
