#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""List tenant instances and journal release of one explicitly selected instance.

No onboarding provenance is required. Plan/check are read-only against NICo;
apply sends only DELETE instance/{id}, once, after caller authorization.
"""

import argparse
import json
import re
import sys
from urllib.parse import quote

from nico_common import atomic_json, locked_file
from nico_read import Reader, ReadError, UUID, http_json, load_connection, route_for
from nico_undo import detail, inventory
from nico_workflow import WorkflowError, matches, now, read_json, run_path, safe_expected, target

IDENTITY = ("id", "name", "siteId", "tenantId", "machineId", "instanceTypeId", "vpcId", "operatingSystemId")
TERMINATING = {"Terminating", "Terminated", "Deleting", "Deleted"}


def list_instances(connection=None, site=None, tenant=None, resolver=load_connection, reader_factory=Reader):
    name, profile = resolver(connection)
    for value in (site, tenant):
        if value is not None and not re.fullmatch(UUID, value):
            raise WorkflowError("Site and tenant filters must be REST UUIDs")
    # Complete same-context inventory, then local scope filtering (no guessed API filters).
    rows = inventory(reader_factory(profile), "instance")
    return {"connection": name, "complete": True, "instances": [
        {**{key: row.get(key) for key in IDENTITY}, "status": row.get("status"),
         "selectable": bool(row.get("machineId")) and row.get("status") not in TERMINATING}
        for row in rows if (site is None or row.get("siteId") == site)
        and (tenant is None or row.get("tenantId") == tenant)
    ]}


class Release:
    def __init__(self, path, resolver=load_connection, reader_factory=Reader, transport=http_json):
        self.path = run_path(path)
        self.resolve, self.reader_factory, self.transport = resolver, reader_factory, transport

    def load(self):
        record = read_json(self.path)
        if record.get("kind") != "nico-instance-release" or record.get("version") != 1:
            raise WorkflowError("Not an instance release record")
        route_for("instance/" + record["instance"]["id"])
        route_for("machine/" + record["instance"]["machineId"])
        return record

    def context(self, saved):
        _, profile = self.resolve(saved["connection"])
        if target(profile, saved["target"]["siteId"]) != saved["target"]:
            raise WorkflowError("Saved connection changed target; reconcile before continuing")
        return self.reader_factory(profile)

    def save(self, record):
        record["updatedAt"] = now()
        atomic_json(self.path, record)

    def observe(self, record):
        reader, provider = self.context(record), self.context(record["provider"])
        expected = record["instance"]
        site = detail(provider, "site/" + expected["siteId"])
        if site is None or site.get("id") != expected["siteId"]:
            raise WorkflowError("Selected Site is no longer visible")
        actual = detail(reader, "instance/" + expected["id"])
        machine = detail(provider, "machine/" + expected["machineId"])
        if machine is None or not matches(machine, record["machine"]):
            raise WorkflowError("Machine identity, site, or Instance Type changed")
        if actual is None:
            if machine.get("instanceId") is not None:
                raise WorkflowError("Machine still has an assigned instance; release is not verified")
            # REST exposes assignment through nullable IDs; allocationStatus is
            # a nico-ui view-model field, not part of the REST Machine contract.
            # Require explicit nulls, and honor contradictory optional evidence.
            unallocated = ("instanceId" in machine and "tenantId" in machine
                           and machine["tenantId"] is None
                           and machine.get("isAssigned", False) is False
                           and ("allocationStatus" not in machine
                                or machine["allocationStatus"] == "Unallocated"))
            return "released" if unallocated and machine.get("status") in {"Ready", "Reset"} else "pending"
        if not matches(actual, expected):
            raise WorkflowError("Selected instance identity or placement changed; review the selection")
        if actual.get("status") in TERMINATING:
            return "pending"
        if (machine.get("instanceId") != expected["id"]
                or ("allocationStatus" in machine and machine["allocationStatus"] != "Allocated")):
            raise WorkflowError("Machine does not confirm the selected instance allocation")
        if machine.get("tenantId") not in (None, expected["tenantId"]):
            raise WorkflowError("Machine tenant differs from the selected instance")
        return "pending" if record.get("attemptedAt") else "ready"

    def plan(self, connection, instance, provider_connection=None, site=None):
        route_for("instance/" + instance)
        name, profile = self.resolve(connection)
        reader = self.reader_factory(profile)
        actual = detail(reader, "instance/" + instance)
        if actual is None or actual.get("id") != instance or not actual.get("machineId"):
            raise WorkflowError("Choose a currently allocated instance from the live list")
        if site is not None and actual.get("siteId") != site:
            raise WorkflowError("Selected instance is outside the requested Site")
        for key in ("siteId", "tenantId"):
            if not isinstance(actual.get(key), str) or not re.fullmatch(UUID, actual[key]):
                raise WorkflowError("Instance site and tenant identity are required")
        route_for("machine/" + actual["machineId"])
        provider_name, provider_profile = self.resolve(provider_connection or name)
        ctx, provider_ctx = target(profile, actual["siteId"]), target(provider_profile, actual["siteId"])
        if any(ctx[key] != provider_ctx[key] for key in ("baseUrl", "apiName")):
            raise WorkflowError("Instance and provider connections must use the same deployment")
        machine = detail(self.reader_factory(provider_profile), "machine/" + actual["machineId"])
        if machine is None or "instanceTypeId" not in machine:
            raise WorkflowError("Provider Machine identity and Instance Type evidence are required")
        expected = {key: actual[key] for key in IDENTITY if key in actual}
        if not safe_expected(expected):
            raise WorkflowError("Instance metadata cannot be safely recorded")
        record = {"kind": "nico-instance-release", "version": 1, "createdAt": now(),
                  "connection": name, "target": ctx, "instance": expected,
                  "provider": {"connection": provider_name, "target": provider_ctx},
                  "machine": {"id": actual["machineId"], "siteId": actual["siteId"],
                              "instanceTypeId": machine["instanceTypeId"]}}
        record["state"] = self.observe(record)
        with locked_file(self.path):
            if self.path.exists():
                raise WorkflowError("Release record already exists; use check instead of replacing it")
            self.save(record)
        return record

    def check(self):
        with locked_file(self.path):
            record = self.load()
            record["state"] = self.observe(record)
            self.save(record)
            return record

    def apply(self, execute=False):
        if not execute:
            raise WorkflowError("apply requires --execute and authorization for this selected instance")
        with locked_file(self.path):
            record = self.load()
            state = self.observe(record)
            if state == "released":
                return record | {"state": state}
            if state != "ready" or record.get("attemptedAt"):
                raise WorkflowError("Release is pending or uncertain; use check without resending DELETE")
            headers = self.context(record).headers()
            record.update(state="uncertain", attemptedAt=now())
            self.save(record)  # Durable before I/O; uncertain results cannot be retried blindly.
            ctx = record["target"]
            url = (ctx["baseUrl"] + "/v2/org/" + quote(ctx["org"], safe="") + "/" + ctx["apiName"]
                   + "/instance/" + record["instance"]["id"])
            try:
                self.transport(url, "DELETE", None, headers)
            except ReadError:
                raise WorkflowError("Release outcome is uncertain; check canonical state without resending") from None
            record.update(state="pending", acceptedAt=now())
            self.save(record)
            return record


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("list", "plan", "apply", "check"))
    parser.add_argument("--connection")
    parser.add_argument("--provider-connection")
    parser.add_argument("--site")
    parser.add_argument("--tenant")
    parser.add_argument("--instance")
    parser.add_argument("--record")
    parser.add_argument("--execute", action="store_true")
    args = parser.parse_args(argv)
    try:
        if args.command == "list":
            result = list_instances(args.connection, args.site, args.tenant)
        else:
            if not args.record:
                raise WorkflowError("Use --record with an absolute path outside the plugin")
            release = Release(args.record)
            if args.command == "plan":
                if not args.instance:
                    raise WorkflowError("Choose --instance from the live list")
                result = release.plan(args.connection, args.instance, args.provider_connection, args.site)
            else:
                result = release.apply(args.execute) if args.command == "apply" else release.check()
        print(json.dumps(result, indent=2))
        return 0
    except (ReadError, WorkflowError) as error:
        print(str(error), file=sys.stderr)
        return 1
    except (OSError, ValueError, KeyError, TypeError, AttributeError):
        print("Cannot release the selected instance; reconcile its record and connection scope", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
