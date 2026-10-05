#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Reconcile an existing lab's inventory cron jobs with its Helm configuration.

Preview by default. Only --apply stops the site agent, replaces its inventory
cron executions, and updates the Helm release. Tenant and provisioning workflows
are not selected. Credentials stay in the Temporal admin pod's existing mounts.
"""

import argparse
import json
import os
from pathlib import Path
import re
import shlex
import signal
import subprocess
import time
import uuid


def run(command, timeout=240):
    process = subprocess.Popen(command, text=True, stdout=subprocess.PIPE,
                               stderr=subprocess.PIPE, start_new_session=os.name == "posix")
    try:
        stdout, stderr = process.communicate(timeout=timeout)
    except subprocess.TimeoutExpired:
        # A wrapper such as microk8s may fork Helm. Stop the complete local
        # process group before rollback, so the old upgrade cannot write later.
        try:
            if os.name == "posix":
                os.killpg(process.pid, signal.SIGKILL)
            else:
                process.kill()
        except ProcessLookupError:
            pass
        process.communicate()
        raise
    if process.returncode:
        raise RuntimeError(f"Command failed ({process.returncode}): {stderr.strip()}")
    return stdout


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--kubectl", default="kubectl")
    parser.add_argument("--helm", default="helm")
    parser.add_argument("--namespace", default="nico-rest")
    parser.add_argument("--release", default="nico-rest-site-agent")
    parser.add_argument("--chart", required=True, type=Path)
    parser.add_argument("--schedule", default="@every 15s")
    parser.add_argument("--temporal-namespace", default="temporal")
    parser.add_argument("--temporal-admin-deployment", default="temporal-admintools")
    parser.add_argument("--temporal-address", help="Override the admin pod endpoint, keeping its verified mTLS configuration")
    parser.add_argument("--apply", action="store_true")
    args = parser.parse_args()
    match = re.fullmatch(r"@every ([1-9][0-9]*)(s|m)", args.schedule)
    seconds = int(match[1]) * (60 if match[2] == "m" else 1) if match else 0
    if not 5 <= seconds <= 300:
        parser.error("use an @every schedule between 5 seconds and 5 minutes")
    if not (args.chart / "Chart.yaml").is_file():
        parser.error("--chart must be the existing site-agent chart directory")

    kubectl = shlex.split(args.kubectl)
    helm = shlex.split(args.helm)

    def get(kind, name, namespace=args.namespace):
        return json.loads(run(kubectl + ["get", kind, name, "-n", namespace, "-o", "json"]))

    config = get("configmap", args.release + "-config")["data"]
    cluster = str(uuid.UUID(config["CLUSTER_ID"]))
    temporal_namespace = config.get("TEMPORAL_SUBSCRIBE_NAMESPACE") or cluster
    if temporal_namespace != cluster:
        raise RuntimeError("The inventory namespace must match this site's cluster ID")
    old_schedule = config["TEMPORAL_INVENTORY_SCHEDULE"]
    statefulset = get("statefulset", args.release)
    owner_uid = statefulset["metadata"]["uid"]
    replicas = statefulset["spec"].get("replicas", 1)
    if replicas < 1:
        raise RuntimeError("The site agent is paused; refusing to change or start it")
    release = json.loads(run(helm + ["status", args.release, "-n", args.namespace, "-o", "json"]))
    revision = str(release["version"])
    values = json.loads(run(helm + ["get", "values", args.release, "-n", args.namespace,
                                  "--all", "-o", "json"]))
    if values.get("envConfig", {}).get("TEMPORAL_INVENTORY_SCHEDULE") != old_schedule:
        raise RuntimeError("Live inventory cadence differs from Helm; reconcile that configuration drift first")
    admin = get("deployment", args.temporal_admin_deployment, args.temporal_namespace)
    env = {e["name"]: e.get("value") for e in admin["spec"]["template"]["spec"]["containers"][0].get("env", [])}
    required = ["TEMPORAL_CLI_ADDRESS", "TEMPORAL_CLI_TLS_CA", "TEMPORAL_CLI_TLS_CERT", "TEMPORAL_CLI_TLS_KEY", "TEMPORAL_CLI_TLS_SERVER_NAME"]
    if not all(env.get(key) for key in required):
        raise RuntimeError("The existing Temporal admin pod must provide verified mTLS configuration")
    connection = [
        "--address", args.temporal_address or env["TEMPORAL_CLI_ADDRESS"], "--namespace", cluster,
        "--tls-ca-path", env["TEMPORAL_CLI_TLS_CA"],
        "--tls-cert-path", env["TEMPORAL_CLI_TLS_CERT"],
        "--tls-key-path", env["TEMPORAL_CLI_TLS_KEY"],
        "--tls-server-name", env["TEMPORAL_CLI_TLS_SERVER_NAME"],
        "--command-timeout", "120s",
        "--output", "json",
    ]

    def temporal(operation, *extra):
        return run(kubectl + ["exec", "-n", args.temporal_namespace,
                             "deployment/" + args.temporal_admin_deployment,
                             "--", "temporal", "workflow", operation] + connection + list(extra))

    def inventory_ids():
        rows = json.loads(temporal("list", "--query", 'ExecutionStatus="Running"', "--limit", "1000"))
        if len(rows) >= 1000:
            raise RuntimeError("Workflow result limit reached; refusing an incomplete migration")
        pattern = re.compile(r"inventory-[a-z0-9-]+-" + re.escape(cluster))
        return sorted(row["execution"]["workflowId"] for row in rows
                      if pattern.fullmatch(row["execution"]["workflowId"]))

    def cron_schedule(workflow_id):
        history = json.loads(temporal("show", "--workflow-id", workflow_id))
        events = history if isinstance(history, list) else history.get("events", [])
        for event in events:
            started = event.get("workflowExecutionStartedEventAttributes")
            if started is not None:
                return started.get("cronSchedule")
        raise RuntimeError(f"No start event for {workflow_id}")

    expected_ids = inventory_ids()
    if not expected_ids:
        raise RuntimeError("No running inventory cron workflows found for this site")
    schedules = {workflow_id: cron_schedule(workflow_id) for workflow_id in expected_ids}
    if any(schedule != old_schedule for schedule in schedules.values()):
        raise RuntimeError("Existing cron schedules differ from the reported configuration; reconcile that drift first")
    print(json.dumps({"release": args.release, "cluster_id": cluster, "replicas": replicas,
                      "inventory_workflows": len(expected_ids), "old_schedule": old_schedule,
                      "new_schedule": args.schedule, "apply": args.apply}), flush=True)
    if not args.apply or args.schedule == old_schedule:
        return

    def scale(count):
        run(kubectl + ["scale", "statefulset/" + args.release, "-n", args.namespace,
                       "--replicas=" + str(count)])

    def stop_agent():
        scale(0)
        deadline = time.monotonic() + 120
        while time.monotonic() < deadline:
            pods = json.loads(run(kubectl + ["get", "pods", "-n", args.namespace, "-o", "json"]))["items"]
            if not any(any(owner.get("uid") == owner_uid for owner in pod["metadata"].get("ownerReferences", [])) for pod in pods):
                return
            time.sleep(2)
        raise RuntimeError("Site-agent pod did not stop; inventory workflows have not been replaced")

    def terminate_inventory():
        for workflow_id in inventory_ids():
            temporal("terminate", "--workflow-id", workflow_id,
                     "--reason", "Reconcile the lab inventory cadence with its Helm configuration")

    def wait_ready(schedule):
        scale(replicas)
        run(kubectl + ["rollout", "status", "statefulset/" + args.release,
                       "-n", args.namespace, "--timeout=180s"])
        deadline = time.monotonic() + 90
        while time.monotonic() < deadline:
            ids = inventory_ids()
            if ids == expected_ids:
                if all(cron_schedule(workflow_id) == schedule for workflow_id in ids):
                    return
            time.sleep(3)
        raise RuntimeError("Not every expected inventory workflow registered the requested cadence")

    try:
        stop_agent()
        terminate_inventory()
        # This changes an already enrolled site's cadence. Its existing
        # credentials must survive both migration and rollback.
        run(helm + ["upgrade", args.release, str(args.chart), "-n", args.namespace,
                    "--reuse-values", "--no-hooks", "--set-string",
                    "envConfig.TEMPORAL_INVENTORY_SCHEDULE=" + args.schedule])
        wait_ready(args.schedule)
    except Exception as migration_error:
        # Restore both halves of the contract: reported freshness and actual cron cadence.
        try:
            stop_agent()
            terminate_inventory()
            run(helm + ["rollback", args.release, revision, "-n", args.namespace, "--no-hooks"])
            wait_ready(old_schedule)
        except Exception as rollback_error:
            # Even if a Helm/Temporal failure prevents rollback, do not leave the
            # agent intentionally scaled to zero. Surface the incomplete recovery.
            scale(replicas)
            raise RuntimeError(f"Migration and rollback failed: {rollback_error}") from migration_error
        print(json.dumps({"rolled_back": True, "schedule": old_schedule}), flush=True)
        raise
    print(json.dumps({"applied": True, "inventory_workflows": len(expected_ids),
                      "schedule": args.schedule}), flush=True)


if __name__ == "__main__":
    main()
