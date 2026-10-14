#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Preview, execute one authorized inverse, or check a saved onboarding rollback.

Only acknowledged creations and associations with a captured baseline are owned.
The skill checks deployment contracts and external dependents before execution.
NICo remains authoritative for reference protection; no force/cascade is used.
"""

import argparse
import json
import sys
from urllib.parse import quote

from nico_common import locked_file
from nico_read import ReadError, route_for
from nico_workflow import CREATE_STEPS, Workflow, WorkflowError, matches, now, validate_mutation


def resource_key(action):
    return (action["target"]["baseUrl"], action["target"]["apiName"], action.get("detailPath"))


def rank(action):
    return {"9-ib": 9.1, "9-nvlink": 9.2}.get(action["step"], action["step"])


def inventory(reader, path):
    result = reader.rest(path, all_pages=True)
    if result.get("complete") is not True or not isinstance(result.get("data"), list) or any(not isinstance(x, dict) or not x.get("id") for x in result["data"]):
        raise WorkflowError("Complete inventory is required to establish absence")
    return result["data"]


def detail(reader, path):
    """404 alone is not proof of absence (wrong route/context can also return it)."""
    route_for(path)
    try:
        result = reader.rest(path)
    except ReadError as error:
        if error.status_code != 404:
            raise
        collection, resource_id = path.rsplit("/", 1)
        if any(item["id"] == resource_id for item in inventory(reader, collection)):
            raise WorkflowError("Detail and complete inventory disagree; reconcile before continuing")
        return None
    if result.get("complete") is not True or not isinstance(result.get("data"), dict):
        raise WorkflowError("Canonical detail is unavailable or malformed")
    return result["data"]


class Undo:
    def __init__(self, flow):
        self.flow = flow

    def operations(self, run):
        """Compute inverses from provenance, never from names or live site totals."""
        operations, preserved, blockers = [], [], []
        actions = run["actions"]
        created = {resource_key(a): a for a in actions.values()
                   if a.get("method") == "POST" and a["step"] != 7 and a.get("acceptedAt") and a.get("detailPath")}
        for name, action in actions.items():
            base = {"action": name, "step": action["step"], "detailPath": action.get("detailPath"),
                    "connection": action["connection"]}
            if action.get("state") == "planned" and not action.get("attemptedAt"):
                preserved.append(base | {"reason": "Never executed"})
                continue
            if "method" in action:
                validate_mutation(action)
                if not action.get("acceptedAt") or not action.get("detailPath"):
                    blockers.append(base | {"reason": "Unacknowledged write: reconcile ownership before undo"})
                    continue
                if action["step"] == 7:
                    if action.get("before") != {"instanceTypeId": None}:
                        blockers.append(base | {"reason": "Missing unassociated Machine baseline"})
                        continue
                    machine = action["detailPath"].removeprefix("machine/")
                    route_for("machine/" + machine)
                    if action["detailPath"] != "machine/" + machine or action.get("resourceId") != machine or action["expected"].get("instanceTypeId") != action["path"].split("/")[2]:
                        raise WorkflowError("Association identity does not match its recorded write")
                    operations.append(base | {"kind": "association", "path": action["path"] + "/" + machine})
                elif action["method"] == "PATCH":
                    if resource_key(action) in created:
                        preserved.append(base | {"reason": "Acceptance is removed with this run's new account"})
                    else:
                        blockers.append(base | {"reason": "Acceptance changed a pre-existing account; no verified inverse"})
                else:
                    expected_path = action["path"] + "/" + str(action.get("resourceId", ""))
                    if expected_path != action["detailPath"] or action["path"] not in CREATE_STEPS:
                        raise WorkflowError("Creation identity does not match its recorded write")
                    route_for(expected_path)
                    if action["path"] == "expected-machine":
                        blockers.append(base | {"reason": "Hardware discovery is not reversible by deleting registration; retain for operator recovery"})
                    else:
                        operations.append(base | {"kind": "delete", "path": expected_path})
            elif action.get("disposition") == "derived":
                parents = [actions[d] for d in action.get("dependsOn", []) if d in actions and actions[d].get("path") == "allocation" and actions[d]["step"] == 9]
                if action["step"] != 9 or not action.get("detailPath", "").startswith("ipblock/") or len(parents) != 1 or resource_key(parents[0]) not in created:
                    blockers.append(base | {"reason": "Derived block lacks a proven run-owned network allocation"})
                else:
                    operations.append(base | {"kind": "derived", "parent": parents[0]["name"]})
            elif resource_key(action) in created:
                preserved.append(base | {"reason": "Observation of this run's created resource"})
            elif action.get("disposition") == "reused":
                preserved.append(base | {"reason": "Pre-existing resource"})
            else:
                blockers.append(base | {"reason": "Legacy/external record has unknown ownership; do not infer from its name"})
        operations.sort(key=lambda op: (rank(actions[op["action"]]) - (0.1 if op["kind"] == "derived" else 0)), reverse=True)
        return operations, preserved, blockers

    def identity(self, action, actual, expected=None):
        path = action["detailPath"]
        resource_type, resource_id = path.rsplit("/", 1)
        site = action["target"]["siteId"]
        site_matches = actual.get("siteId") == site
        if resource_type in ("tenant/account", "operating-system"):
            site_matches = actual.get("siteId") in (None, site)
        elif resource_type == "site":
            site_matches = resource_id == site
        if actual.get("id") != resource_id or not site_matches or not matches(actual, action["expected"] if expected is None else expected):
            raise WorkflowError("Resource identity, scope, or recorded settings changed; reconcile before undo")

    def machine_available(self, reader, path, site):
        actual = detail(reader, path)
        if actual is None or actual.get("id") != path.split("/")[1] or actual.get("siteId") != site:
            raise WorkflowError("Cannot verify the released Machine")
        if actual.get("status") not in ("Ready", "Reset") or "instanceId" not in actual or actual["instanceId"] is not None or actual.get("allocationStatus") == "Allocated":
            raise WorkflowError("Machine release is pending; require Ready/Reset and no assigned Instance")
        return actual

    def observe(self, run, op):
        action = run["actions"][op["action"]]
        reader = self.flow.context(action)
        # Verify context is still usable before accepting any absence evidence.
        provider = self.flow.context({"connection": run["connection"], "target": run["target"]})
        site = detail(provider, "site/" + action["target"]["siteId"])
        if site is None or site.get("id") != action["target"]["siteId"]:
            raise WorkflowError("Selected Site is no longer visible")
        actual = detail(reader, action["detailPath"])
        if op["kind"] == "association":
            actual = self.machine_available(reader, action["detailPath"], action["target"]["siteId"])
            expected = {k: v for k, v in action["expected"].items() if k != "instanceTypeId"}
            self.identity(action, actual, expected)
            if "instanceTypeId" not in actual:
                raise WorkflowError("Machine association coverage is unknown")
            if actual["instanceTypeId"] is None:
                return "restored"
            if actual["instanceTypeId"] != action["expected"]["instanceTypeId"]:
                raise WorkflowError("Machine now belongs to another Instance Type; do not detach it")
        elif actual is None:
            machine_id = action.get("undo", {}).get("machineId") or action.get("observedMachineId")
            if op["kind"] == "delete" and action["path"] == "instance" and not machine_id and not action.get("undo", {}).get("placementObserved"):
                raise WorkflowError("Instance is absent but placement/release evidence is missing")
            if machine_id:
                # Provider context is pinned by the run, and may differ from tenant reads.
                self.machine_available(provider, "machine/" + machine_id, run["target"]["siteId"])
            return "restored"
        else:
            self.identity(action, actual)
            if op["kind"] == "delete" and action["path"] == "instance":
                if "machineId" not in actual:
                    raise WorkflowError("Instance placement coverage is unknown")
                action.setdefault("undo", {})["placementObserved"] = True
                machine_id = actual.get("machineId")
                if machine_id:
                    route_for("machine/" + machine_id)
                    action.setdefault("undo", {})["machineId"] = machine_id
            if op["kind"] == "derived":
                return "pending"
            if actual.get("status") in ("Deleting", "Deleted"):
                return "pending"
        return "pending" if action.get("undo", {}).get("attemptedAt") else "ready"

    def inspect(self, run):
        operations, preserved, blockers = self.operations(run)
        for op in operations:
            try:
                op["state"] = self.observe(run, op)
            except (ReadError, WorkflowError) as error:
                op.update(state="blocked", reason=str(error))
        # Preserve and verify only true baseline records, not duplicate observations.
        for item in preserved:
            if item["reason"] != "Pre-existing resource":
                continue
            action = run["actions"][item["action"]]
            try:
                actual = detail(self.flow.context(action), action["detailPath"])
                if actual is None:
                    raise WorkflowError("Baseline resource is absent")
                # A recorded discovery observation can be followed by our own association.
                self.identity(action, actual)
                if self.flow.observe(action, self.flow.context(action))["state"] != "verified":
                    raise WorkflowError("Pre-existing resource no longer passes its recorded readiness gate")
                item["state"] = "preserved"
            except (ReadError, WorkflowError):
                item["state"] = "blocked"
                blockers.append(item | {"reason": "Pre-existing resource is missing, changed, or inaccessible"})
        return {"operations": operations, "preserved": preserved, "blockers": blockers,
                "state": "restored" if not blockers and all(x["state"] == "restored" for x in operations) else "incomplete"}

    def plan(self):
        with locked_file(self.flow.path):
            return self.inspect(self.flow.load())

    def check(self):
        with locked_file(self.flow.path):
            run = self.flow.load()
            report = self.inspect(run)
            for op in report["operations"]:
                run["actions"][op["action"]].setdefault("undo", {}).update(state=op["state"], observedAt=now())
            if run.get("rollback"):
                run["rollback"].update(state=report["state"], checkedAt=now())
            self.flow.save(run)
            return report

    def apply(self, name, execute=False):
        if not execute:
            raise WorkflowError("undo apply needs --execute and authorization for the selected run's concrete reset")
        with locked_file(self.flow.path):
            run = self.flow.load()
            report = self.inspect(run)
            if report["blockers"]:
                raise WorkflowError("Rollback has unresolved ownership or baseline changes; inspect the preview")
            remaining = [op for op in report["operations"] if op["state"] != "restored"]
            selected = next((op for op in report["operations"] if op["action"] == name), None)
            if selected is None:
                raise WorkflowError("Action has no supported inverse")
            if selected["state"] == "restored":
                return selected  # Repeated resets never repeat DELETEs for absent IDs.
            if not remaining or remaining[0]["action"] != name or selected["kind"] == "derived":
                raise WorkflowError("Verify later steps and derived cleanup before removing a prerequisite")
            if selected["state"] != "ready":
                raise WorkflowError("Undo is pending, blocked, or uncertain; check instead of resending")
            action = run["actions"][name]
            if action.get("undo", {}).get("attemptedAt"):
                raise WorkflowError("Undo already attempted; reconcile instead of resending")
            reader = self.flow.context(action)
            headers = reader.headers()
            run.setdefault("rollback", {"startedAt": now(), "state": "incomplete"})
            action.setdefault("undo", {}).update(state="uncertain", attemptedAt=now())
            self.flow.save(run)  # Durable before sending; ambiguous outcomes never retry.
            ctx = action["target"]
            url = ctx["baseUrl"] + "/v2/org/" + quote(ctx["org"], safe="") + "/" + ctx["apiName"] + "/" + selected["path"]
            try:
                self.flow.transport(url, "DELETE", None, headers)
            except ReadError:
                raise WorkflowError("Undo outcome is uncertain; check canonical state without resending") from None
            action["undo"].update(state="pending", acceptedAt=now())
            self.flow.save(run)
            return selected | {"state": "pending"}


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("plan", "apply", "check"))
    parser.add_argument("--run", required=True)
    parser.add_argument("--action")
    parser.add_argument("--execute", action="store_true")
    args = parser.parse_args(argv)
    try:
        undo = Undo(Workflow(args.run))
        result = undo.apply(args.action, args.execute) if args.command == "apply" else getattr(undo, args.command)()
        print(json.dumps(result, indent=2))
        return 0
    except (WorkflowError, ReadError) as error:
        print(str(error), file=sys.stderr)
        return 1
    except (OSError, ValueError, KeyError, TypeError):
        print("Undo could not proceed; inspect the run preview and reconcile its target, ownership, and pending operations", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
