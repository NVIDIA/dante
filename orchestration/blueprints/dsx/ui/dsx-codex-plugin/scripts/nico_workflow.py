#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Journal authorized NICo REST operations; verify and resume with read-only calls.

This is bookkeeping around NICo, not a second scheduler or schema authority.
The skill chooses the guided step, validates the deployed schema and obtains any
missing authorization. An explicit apply --execute sends exactly one request.
"""

import argparse
import hashlib
import json
import math
from pathlib import Path
import re
import stat
import sys
import time
from datetime import datetime, timezone
from urllib.parse import quote

from nico_common import atomic_json, locked_file
from nico_read import Reader, ReadError, UUID, MACHINE_ID, SENSITIVE, http_json, load_connection, route_for, sensitive_payload_field


class WorkflowError(Exception):
    """Nonsecret user-facing workflow failure."""


CREATE_STEPS = {
    "ipblock": (2,), "expected-machine": (3,), "tenant/account": (5,),
    "instance/type": (6,), "allocation": (8, 9),
    "infiniband-partition": ("9-ib",), "nvlink-logical-partition": ("9-nvlink",),
    "vpc": (10,), "vpc-prefix": (11,), "subnet": (11,),
    "operating-system": (12,), "instance": (13,),
}
READY = {"Ready", "Registered", "Invited", "Reset", "InUse"}
NAME = re.compile(r"[a-z0-9][a-z0-9_-]{0,63}\Z")
MAX_JSON = 2 * 1024 * 1024
IDENTITY_FIELDS = ("name", "siteId", "tenantId", "tenantOrg", "vpcId", "instanceTypeId",
                   "operatingSystemId", "machineId", "bmcMacAddress", "chassisSerialNumber")
# Step 9 records the tenant block derived by an allocation; only Step 2 creates a block.
RECORD_STEPS = CREATE_STEPS | {"site": (1,), "machine": (4, 7), "expected-machine": (3, 4),
                             "ipblock": (2, 9)}


def now():
    return datetime.now(timezone.utc).isoformat()


def read_json(path, private=False):
    path = Path(path).expanduser()
    if private and (not path.is_file() or path.stat().st_mode & (stat.S_IRWXG | stat.S_IRWXO)):
        raise WorkflowError("Request files must be owner-only regular files (chmod 600)")
    with path.open("rb") as stream:
        raw = stream.read(MAX_JSON + 1)
    if len(raw) > MAX_JSON:
        raise WorkflowError("JSON file exceeds the size limit")
    return json.loads(raw, parse_constant=lambda value: (_ for _ in ()).throw(WorkflowError("Nonfinite JSON numbers are unsupported")))


def run_path(value):
    path = Path(value).expanduser().resolve()
    plugin = Path(__file__).resolve().parents[1]
    if path == plugin or plugin in path.parents:
        raise WorkflowError("Store runs outside the plugin checkout/cache, for example ~/.local/state/nico/onboarding/")
    return path


def target(profile, site):
    return {"baseUrl": profile["rest"]["base_url"].rstrip("/"),
            "org": profile["rest"]["org"], "apiName": profile["rest"].get("api_name", "nico"),
            "siteId": site}


def safe_expected(value):
    """Reject secret-bearing intent; persist selected comparisons, never raw bodies."""
    if isinstance(value, dict):
        return all(isinstance(k, str) and not sensitive_payload_field(k, v) and safe_expected(v) for k, v in value.items())
    if isinstance(value, list):
        return len(value) <= 100 and all(safe_expected(v) for v in value)
    if isinstance(value, str):
        return len(value) <= 256 and not re.search(r"https?://|eyJ[A-Za-z0-9_-]+\.|-----BEGIN|[\r\n]", value)
    return value is None or isinstance(value, (bool, int)) or isinstance(value, float) and math.isfinite(value)


def matches(actual, expected):
    if isinstance(expected, dict):
        return isinstance(actual, dict) and all(k in actual and matches(actual[k], v) for k, v in expected.items())
    if isinstance(expected, list):
        # NICo may enrich entries with response-only fields; preserve list cardinality.
        return isinstance(actual, list) and len(actual) == len(expected) and all(matches(a, e) for a, e in zip(actual, expected))
    return type(actual) is type(expected) and actual == expected


def body_digest(body):
    return hashlib.sha256(json.dumps(body, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()).hexdigest()


def validate_mutation(action):
    method, path, step = action.get("method"), action.get("path", ""), action.get("step")
    create = method == "POST" and path in CREATE_STEPS and step in CREATE_STEPS[path]
    accept = method == "PATCH" and step == 5 and re.fullmatch(r"tenant/account/" + UUID, path)
    association = method == "POST" and step == 7 and re.fullmatch(r"instance/type/" + UUID + r"/machine", path)
    if not (create or accept or association):
        raise WorkflowError("Unsupported guided mutation; use the verified CLI/API and record its exact resource")


def association_machine(action, body):
    """Journal each link separately so partial batch acceptance is unambiguous."""
    ids = body.get("machineIds")
    if set(body) != {"machineIds"} or not isinstance(ids, list) or len(ids) != 1 or not isinstance(ids[0], str) or not re.fullmatch(MACHINE_ID, ids[0]):
        raise WorkflowError("Journal one association at a time with exactly one machineIds entry")
    if action["expected"].get("instanceTypeId") != action["path"].split("/")[2]:
        raise WorkflowError("Association expectation must name the target Instance Type")
    return ids[0]


def same_intent(first, second):
    if any(first.get(k) != second.get(k) for k in ("target", "method", "path")):
        return False
    if first.get("requestDigest") == second.get("requestDigest"):
        return True
    a, b = first.get("expected", {}), second.get("expected", {})
    keys = ["name", "siteId"] if a.get("name") else ["tenantOrg"] if a.get("tenantOrg") else ["bmcMacAddress", "chassisSerialNumber", "siteId"]
    return any(k in a for k in keys) and all(a.get(k) == b.get(k) for k in keys)


class Workflow:
    def __init__(self, path, resolver=load_connection, reader_factory=Reader, transport=http_json):
        self.path = run_path(path)
        self.resolve = resolver
        self.reader_factory = reader_factory
        self.transport = transport

    def load(self):
        run = read_json(self.path)
        if not isinstance(run, dict) or run.get("version") != 1 or run.get("kind") != "nico-workflow" or not isinstance(run.get("actions"), dict):
            raise WorkflowError("Not a supported NICo workflow journal")
        return run

    def save(self, run):
        run["updatedAt"] = now()
        atomic_json(self.path, run)

    @staticmethod
    def require_forward(run):
        if run.get("rollback"):
            raise WorkflowError("Rollback has started; finish undo and initialize a new onboarding run")

    def init(self, connection, site, scope="full"):
        if not re.fullmatch(UUID, site):
            raise WorkflowError("Use the selected REST Site UUID")
        if scope not in ("full", "tenant-capacity", "instance"):
            raise WorkflowError("Choose full, tenant-capacity, or instance scope")
        name, profile = self.resolve(connection)
        with locked_file(self.path):
            if self.path.exists():
                raise WorkflowError("Run already exists; use show or resume")
            run = {"version": 1, "kind": "nico-workflow", "createdAt": now(),
                   "connection": name, "target": target(profile, site), "scope": scope,
                   "actions": {}, "skippedSteps": [], "rollbackTracking": 1}
            self.save(run)
            return run

    def skip(self, step, reason):
        if step not in ("9-ib", "9-nvlink", 11) or not isinstance(reason, str) or not reason.strip() or not safe_expected(reason):
            raise WorkflowError("Record a nonsecret reason for an optional fabric step or FLAT address-space step 11")
        with locked_file(self.path):
            run = self.load()
            if any(action["step"] == step for action in run["actions"].values()):
                raise WorkflowError("A step with recorded operations cannot be marked skipped")
            run["skippedSteps"] = [s for s in run.get("skippedSteps", []) if s["step"] != step]
            run["skippedSteps"].append({"step": step, "reason": reason, "recordedAt": now()})
            self.save(run)
            return run

    def plan(self, spec, external=False):
        with locked_file(self.path):
            run = self.load()
            self.require_forward(run)
            if not isinstance(spec, dict) or set(spec) - {"name", "step", "connection", "method", "path", "requestFile", "expected", "readyStates", "dependsOn", "detailPath", "requireFields", "disposition"}:
                raise WorkflowError("Invalid action fields")
            name, step = spec.get("name", ""), spec.get("step")
            if not isinstance(name, str) or not NAME.fullmatch(name) or name in run["actions"]:
                raise WorkflowError("Choose a distinct lowercase action name; existing actions are never overwritten")
            if type(step) is not int and step not in ("9-ib", "9-nvlink") or type(step) is int and not 1 <= step <= 13:
                raise WorkflowError("Use the original guided step number (or 9-ib / 9-nvlink)")
            if any(item["step"] == step for item in run.get("skippedSteps", [])):
                raise WorkflowError("This step is recorded as inapplicable; review the saved scope before planning")
            expected = spec.get("expected")
            if not isinstance(expected, dict) or not expected or not safe_expected(expected):
                raise WorkflowError("Provide nonsecret expected identity/scope fields; never boot content, credentials, or URLs")
            if "siteId" in expected and expected["siteId"] != run["target"]["siteId"]:
                raise WorkflowError("Action Site differs from this run")
            connection, profile = self.resolve(spec.get("connection", run["connection"]))
            context = target(profile, run["target"]["siteId"])
            if any(context[k] != run["target"][k] for k in ("baseUrl", "apiName")):
                raise WorkflowError("All run connections must address the same REST deployment")
            dependencies = spec.get("dependsOn", [])
            if not isinstance(dependencies, list) or any(not isinstance(d, str) or d not in run["actions"] for d in dependencies):
                raise WorkflowError("Dependencies must name existing actions")
            states = spec.get("readyStates", ["Ready"])
            fields = spec.get("requireFields", [])
            if not isinstance(states, list) or any(s not in READY for s in states) or not isinstance(fields, list) or any(not isinstance(f, str) or not re.fullmatch(r"[A-Za-z][A-Za-z0-9]*", f) or SENSITIVE.search(f) for f in fields):
                raise WorkflowError("Invalid readiness states or required evidence fields")
            if not states and not fields:
                raise WorkflowError("A resource needs a readiness state or a required evidence field")
            action = {"name": name, "step": step, "connection": connection, "target": context,
                      "expected": expected, "readyStates": states, "requireFields": fields,
                      "dependsOn": dependencies, "state": "planned", "createdAt": now(),
                      "disposition": "external" if external else "created"}
            if external:
                disposition = spec.get("disposition", "unknown")
                if disposition not in ("reused", "derived", "unknown"):
                    raise WorkflowError("Records must declare reused, derived, or unknown ownership; journal writes before executing")
                action["disposition"] = disposition
                path, _ = route_for(spec.get("detailPath", ""))
                if not self.is_detail(path):
                    raise WorkflowError("Record an exact resource detail path, not a collection")
                if step not in RECORD_STEPS.get(path.rsplit("/", 1)[0], ()):
                    raise WorkflowError("Recorded resource does not belong to this guided step")
                if disposition == "derived" and not (step == 9 and path.startswith("ipblock/") and any(run["actions"][d].get("path") == "allocation" and run["actions"][d]["step"] == 9 for d in dependencies)):
                    raise WorkflowError("A derived tenant block must depend on its journaled network allocation")
                action.update(detailPath=path, state="pending")
            else:
                method, path = spec.get("method"), spec.get("path", "")
                validate_mutation(spec)
                request_file = Path(spec.get("requestFile", "")).expanduser().resolve()
                if Path(__file__).resolve().parents[1] in request_file.parents:
                    raise WorkflowError("Keep request bodies outside the plugin checkout/cache")
                body = read_json(request_file, private=True)
                if not isinstance(body, dict):
                    raise WorkflowError("REST request body must be a JSON object")
                for field in IDENTITY_FIELDS:
                    if field in body and expected.get(field) != body[field]:
                        raise WorkflowError("Expected fields must include every requested identity and scope field")
                if body.get("siteId", run["target"]["siteId"]) != run["target"]["siteId"]:
                    raise WorkflowError("Request Site differs from this run")
                action.update(method=method, path=path, requestFile=str(request_file), requestDigest=body_digest(body))
                if method == "PATCH":
                    action["disposition"] = "modified"
                if step == 7:
                    machine = association_machine(action, body)
                    action.update(disposition="modified", resourceId=machine)
                if any("method" in existing and same_intent(existing, action) for existing in run["actions"].values()):
                    raise WorkflowError("This request identity already has an action; check or reconcile it instead of replanning")
            run["actions"][name] = action
            self.save(run)
            return action

    @staticmethod
    def is_detail(path):
        _, route = route_for(path)
        return route.endswith("}")

    def context(self, action):
        _, profile = self.resolve(action["connection"])
        if target(profile, action["target"]["siteId"]) != action["target"]:
            raise WorkflowError("Saved connection changed target; reconcile explicitly before continuing")
        return self.reader_factory(profile)

    def verify_dependencies(self, run, action, visiting=None, verified=None):
        visiting = set() if visiting is None else visiting
        verified = set() if verified is None else verified
        name = action["name"]
        if name in visiting:
            raise WorkflowError("Cyclic workflow dependencies; repair the journal before execution")
        visiting.add(name)
        for dependency in action["dependsOn"]:
            prior = run["actions"][dependency]
            if dependency in verified:
                continue
            self.verify_dependencies(run, prior, visiting, verified)
            if "detailPath" not in prior:
                raise WorkflowError("Verify every declared dependency before applying")
            prior.update(self.observe(prior, self.context(prior)))
            self.save(run)
            if prior["state"] != "verified":
                raise WorkflowError("A declared dependency no longer passes its canonical check")
            verified.add(dependency)
        visiting.remove(name)

    def apply(self, name, execute=False):
        if not execute:
            raise WorkflowError("apply needs --execute and previously established user authorization")
        with locked_file(self.path):
            run = self.load()
            self.require_forward(run)
            action = run["actions"][name]
            if action["state"] != "planned" or "method" not in action:
                raise WorkflowError("Action already attempted or recorded; check/reconcile instead of resending")
            validate_mutation(action)
            if not isinstance(action.get("expected"), dict) or not safe_expected(action["expected"]):
                raise WorkflowError("Invalid expected identity in journal")
            if any(other_name != name and "method" in existing and same_intent(existing, action) for other_name, existing in run["actions"].items()):
                raise WorkflowError("An equivalent request already exists; reconcile before retrying")
            self.verify_dependencies(run, action)
            reader = self.context(action)
            body = read_json(action["requestFile"], private=True)
            if body_digest(body) != action["requestDigest"]:
                raise WorkflowError("Request changed after planning; restore the prepared request before applying")
            if any(field in body and action["expected"].get(field) != body[field] for field in IDENTITY_FIELDS):
                raise WorkflowError("Journal identity no longer matches the prepared request")
            if body.get("siteId", run["target"]["siteId"]) != run["target"]["siteId"]:
                raise WorkflowError("Request Site differs from this run")
            if action["step"] == 7:
                machine = association_machine(action, body)
                result = reader.rest("machine/" + machine)
                actual = result.get("data")
                if result.get("complete") is not True or not isinstance(actual, dict) or actual.get("id") != machine or actual.get("siteId") != run["target"]["siteId"]:
                    raise WorkflowError("Cannot capture the exact Machine baseline")
                if "instanceTypeId" not in actual or actual["instanceTypeId"] is not None or actual.get("status") not in ("Ready", "Reset") or "instanceId" not in actual or actual["instanceId"] is not None or actual.get("allocationStatus") == "Allocated":
                    raise WorkflowError("Association requires an explicitly unassociated, available Machine")
                action.update(before={"instanceTypeId": None}, detailPath="machine/" + machine)
            elif action["method"] == "PATCH":
                # Acceptance cannot generally be reversed on a pre-existing invitation.
                result = reader.rest(action["path"])
                actual = result.get("data")
                if result.get("complete") is not True or not isinstance(actual, dict) or actual.get("id") != action["path"].rsplit("/", 1)[1]:
                    raise WorkflowError("Cannot capture the Tenant Account baseline")
                action["before"] = {"status": actual.get("status") if actual.get("status") in READY else "Unknown"}
            # Resolve credentials before marking a request uncertain: no API write yet.
            headers = reader.headers() | {"Content-Type": "application/json"}
            action.update(state="uncertain", attemptedAt=now(), nextCheck="Reconcile the exact scoped resource before retrying")
            self.save(run)  # Durable before the first network byte; crashes cannot cause a blind retry.
            ctx = action["target"]
            url = ctx["baseUrl"] + "/v2/org/" + quote(ctx["org"], safe="") + "/" + ctx["apiName"] + "/" + action["path"]
            try:
                result, _ = self.transport(url, action["method"], json.dumps(body).encode(), headers)
                if action["step"] == 7:
                    # This endpoint returns an association list, not a resource object.
                    if not isinstance(result, list) or len(result) != 1 or not isinstance(result[0], dict) or result[0].get("machineId") != action["resourceId"] or result[0].get("instanceTypeId") != action["expected"]["instanceTypeId"]:
                        raise WorkflowError("Association response did not match the exact Machine/type; reconcile before continuing")
                    action.update(state="pending", acceptedAt=now(), nextCheck="Read the exact Machine association")
                    self.save(run)
                    return action
                resource_id = result.get("id") if isinstance(result, dict) else None
                if not isinstance(resource_id, str) or not re.fullmatch(UUID, resource_id):
                    raise WorkflowError("Response did not contain a valid resource ID; reconcile before retrying")
                if action["method"] == "PATCH" and resource_id != action["path"].rsplit("/", 1)[1]:
                    raise WorkflowError("Response resource differs from PATCH target; reconcile before continuing")
                detail = action["path"] + "/" + resource_id if action["method"] == "POST" else action["path"]
                route_for(detail)
                action.update(resourceId=resource_id, detailPath=detail, state="pending", acceptedAt=now(),
                              nextCheck="Read canonical detail and verify requested fields and readiness")
                self.save(run)  # Save acceptance before any status read.
            except (ReadError, WorkflowError) as error:
                action["lastError"] = str(error)
                self.save(run)
                raise WorkflowError("Write outcome requires reconciliation; no automatic retry and response details withheld") from None
            return action

    def observe(self, action, reader):
        result = reader.rest(action["detailPath"])
        actual = result.get("data")
        if result.get("complete") is not True or not isinstance(actual, dict):
            raise WorkflowError("Canonical detail is unavailable or malformed")
        expected_id = action["detailPath"].rsplit("/", 1)[1]
        resource_type = action["detailPath"].rsplit("/", 1)[0]
        site = action["target"]["siteId"]
        if resource_type == "site":
            site_matches = actual.get("id") == site
        elif resource_type in ("tenant/account", "operating-system"):
            site_matches = actual.get("siteId") in (None, site)
        else:
            site_matches = actual.get("siteId") == site
        if action["step"] not in RECORD_STEPS.get(resource_type, ()):
            raise WorkflowError("Recorded resource does not belong to this guided step")
        if not site_matches or actual.get("id") != expected_id or not matches(actual, action["expected"]):
            return {"state": "mismatch", "observedAt": now(), "nextCheck": "Resolve resource identity/scope or requested-field mismatch"}
        status = actual.get("status")
        evidence = {"observedAt": now(), "observedStatus": status if isinstance(status, str) and status in READY | {"Pending", "Provisioning", "Error", "Failed", "Deleting"} else "Unknown"}
        if resource_type == "instance" and actual.get("machineId"):
            route_for("machine/" + actual["machineId"])
            evidence["observedMachineId"] = actual["machineId"]
        if status in ("Error", "Failed", "Deleting"):
            return evidence | {"state": "failed", "nextCheck": "Inspect status history and dependencies; do not resubmit creation"}
        ready = (not action["readyStates"] or status in action["readyStates"]) and all(actual.get(f) is not None and actual[f] != "" for f in action["requireFields"])
        if resource_type == "site":
            ready = ready and actual.get("isOnline") is True
        return evidence | {"state": "verified" if ready else "pending", "nextCheck": "Resource gate verified; continue guided checks" if ready else "Wait or inspect status history and dependencies"}

    def check(self, name, wait_seconds=0, interval=3):
        if not 0 <= wait_seconds <= 720 or not 0.01 <= interval <= 60:
            raise WorkflowError("Wait must be 0–720 seconds and interval 0.01–60 seconds")
        deadline = time.monotonic() + wait_seconds
        reader = None
        while True:
            with locked_file(self.path):
                run = self.load()
                action = run["actions"][name]
                if "detailPath" not in action:
                    return action
                checked_reader = self.context(action)
                reader = reader or checked_reader
                try:
                    action.update(self.observe(action, reader))
                except (ReadError, WorkflowError):
                    action.update(state="unavailable", observedAt=now(), nextCheck="Resolve canonical-read access/coverage, then check again")
                self.save(run)
                result = dict(action)
            if result["state"] in ("verified", "failed", "mismatch") or time.monotonic() >= deadline:
                return result
            time.sleep(min(interval, max(0, deadline - time.monotonic())))

    def reconcile(self, name, detail_path):
        """Bind an independently discovered exact resource; never send a write."""
        with locked_file(self.path):
            run = self.load()
            action = run["actions"][name]
            path, _ = route_for(detail_path)
            if not self.is_detail(path) or action["state"] == "planned":
                raise WorkflowError("Reconcile an attempted/recorded action with an exact detail path")
            if "detailPath" in action and action["detailPath"] != path:
                raise WorkflowError("A recorded resource cannot be replaced by reconciliation")
            association = action["step"] == 7 and path == "machine/" + action.get("resourceId", "")
            if "path" in action and not association and path != action["path"] and not (action.get("method") == "POST" and path.rsplit("/", 1)[0] == action["path"]):
                raise WorkflowError("Reconciliation resource type differs from the planned operation")
            candidate = dict(action, detailPath=path)
            evidence = self.observe(candidate, self.context(action))
            if evidence["state"] == "mismatch":
                raise WorkflowError("Candidate does not match the exact requested identity/scope")
            action.update(detailPath=path, resourceId=path.rsplit("/", 1)[1], **evidence)
            self.save(run)
            return action

    def resume(self):
        with locked_file(self.path):
            names = list(self.load()["actions"])
        for name in names:
            self.check(name)
        with locked_file(self.path):
            return self.load()


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    for name in ("init", "plan", "record", "apply", "check", "reconcile", "resume", "show", "skip"):
        p = commands.add_parser(name)
        p.add_argument("--run", required=True, type=Path)
        if name == "init":
            p.add_argument("--connection")
            p.add_argument("--site", required=True)
            p.add_argument("--scope", choices=("full", "tenant-capacity", "instance"), default="full")
        if name == "skip":
            p.add_argument("--step", choices=("9-ib", "9-nvlink", "11"), required=True)
            p.add_argument("--reason", required=True)
        if name in ("plan", "record"):
            p.add_argument("--action-file", required=True, type=Path)
        if name in ("apply", "check", "reconcile"):
            p.add_argument("--action", required=True)
        if name == "apply":
            p.add_argument("--execute", action="store_true")
        if name == "check":
            p.add_argument("--wait-seconds", type=float, default=0)
            p.add_argument("--interval", type=float, default=3)
        if name == "reconcile":
            p.add_argument("--detail-path", required=True)
    args = parser.parse_args(argv)
    try:
        workflow = Workflow(args.run)
        if args.command == "init":
            result = workflow.init(args.connection, args.site, args.scope)
        elif args.command == "skip":
            result = workflow.skip(11 if args.step == "11" else args.step, args.reason)
        elif args.command in ("plan", "record"):
            result = workflow.plan(read_json(args.action_file), external=args.command == "record")
        elif args.command == "apply":
            result = workflow.apply(args.action, args.execute)
        elif args.command == "check":
            result = workflow.check(args.action, args.wait_seconds, args.interval)
        elif args.command == "reconcile":
            result = workflow.reconcile(args.action, args.detail_path)
        elif args.command == "resume":
            result = workflow.resume()
        else:
            with locked_file(workflow.path):
                result = workflow.load()
        print(json.dumps(result, indent=2, allow_nan=False))
        return 0
    except (OSError, ValueError, KeyError, TypeError, ReadError, WorkflowError) as error:
        message = str(error) if isinstance(error, (ReadError, WorkflowError)) else "Invalid local workflow/input; check schema and permissions (details withheld)"
        print("nico-workflow: " + message, file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
