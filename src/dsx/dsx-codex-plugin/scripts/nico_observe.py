#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Read NICo once, retain evidence, and report diagnosis or booth readiness.

All infrastructure access goes through nico_read.Reader. Fixtures are an explicit
offline rehearsal mode; they never resolve a saved connection or acquire a token.
"""

import argparse
from collections import Counter
from datetime import datetime, timezone
import html
import json
import os
from pathlib import Path
import re
import sys
import tempfile

sys.path.insert(0, str(Path(__file__).resolve().parent))
from nico_read import Reader, ReadError, UUID, load_connection, redact, route_for


VERSION = 1
MAX_READS = 40
MAX_FILE = 16 * 1024 * 1024
NETWORK_TYPES = ("FNN", "ETHERNET_VIRTUALIZER", "FLAT")
COLLECTIONS = ("machine", "instance", "instance/type", "allocation", "ipblock", "vpc")
SCALARS = (
    "id", "name", "status", "org", "siteId", "tenantId", "infrastructureProviderId",
    "instanceId", "machineId", "instanceTypeId", "vpcId", "operatingSystemId",
    "controllerInstanceId", "controllerMachineId", "created", "updated", "isOnline",
    "isUsableByTenant", "networkVirtualizationType", "routingProfile", "phoneHomeEnabled",
    "autoNetwork", "ipBlockId", "ipv4BlockId", "prefixLength", "prefix", "version",
    "siteControllerVersion", "siteAgentVersion", "nvLinkLogicalPartitionId",
    "customBootSourcePresent",
)
NESTED = {
    "capabilities": ("nativeNetworking", "nvLinkPartition", "networkSecurityGroup", "imageBasedOperatingSystem"),
    "allocationConstraints": ("id", "resourceType", "resourceTypeId", "constraintType", "constraintValue", "derivedResourceId"),
    "interfaces": ("id", "subnetId", "vpcPrefixId", "vpcId", "isPhysical", "status"),
    "infinibandInterfaces": ("id", "partitionId", "status"),
    "nvLinkInterfaces": ("id", "nvLinkLogicalPartitionId", "status"),
    "machineCapabilities": ("type", "name", "count", "capacity", "vendor"),
}


def now_text():
    return datetime.now(timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z")


def timestamp(value):
    if not isinstance(value, str):
        raise ValueError("Expected an ISO observation time")
    result = datetime.fromisoformat(value.replace("Z", "+00:00"))
    if result.tzinfo is None:
        raise ValueError("Observation time must include its timezone")
    return result


def load_json(path):
    try:
        with Path(path).open("rb") as handle:
            raw = handle.read(MAX_FILE + 1)
        if len(raw) > MAX_FILE:
            raise ReadError("Observation file exceeds the bounded size")
        value = json.loads(raw)
        if not isinstance(value, dict):
            raise ReadError("Observation file must contain an object")
        return value
    except (OSError, ValueError):
        raise ReadError("Could not read a valid observation JSON file") from None


def select_fields(value, fields):
    return {key: value[key] for key in fields if key in value and
            (value[key] is None or isinstance(value[key], (str, int, float, bool)))}


def project(value):
    """Export an explicit evidence schema, never an arbitrary API response body."""
    result = select_fields(value, SCALARS)
    if not isinstance(result.get("status"), str):
        result.pop("status", None)
    if isinstance(value.get("secondaryVpcIds"), list):
        result["secondaryVpcIds"] = [item for item in value["secondaryVpcIds"] if isinstance(item, str)]
    for key, fields in NESTED.items():
        data = value.get(key)
        if isinstance(data, dict):
            result[key] = select_fields(data, fields)
        elif isinstance(data, list):
            result[key] = [select_fields(item, fields) for item in data if isinstance(item, dict)]
    health = value.get("health")
    if isinstance(health, dict):
        result["health"] = select_fields(health, ("source", "observedAt"))
        if isinstance(health.get("alerts"), list):
            result["health"]["alerts"] = [select_fields(item, ("id", "target", "inAlertSince"))
                                           for item in health["alerts"] if isinstance(item, dict)]
    # Keep state/timestamps, not arbitrary status messages that can echo requests.
    history = value.get("statusHistory")
    if isinstance(history, list):
        result["statusHistory"] = [select_fields(item, ("status", "created", "updated"))
                                   for item in history if isinstance(item, dict)]
    if "ipxeScript" in value:
        # Reader redacts even null sensitive fields, so a redaction marker cannot
        # establish the presence of a custom boot source.
        result["customBootSourcePresent"] = None if value["ipxeScript"] == "[REDACTED]" else bool(value["ipxeScript"])
    return redact(result)


class FixtureReader:
    def __init__(self, fixture):
        if fixture.get("schemaVersion") != VERSION or not isinstance(fixture.get("responses"), dict):
            raise ReadError("Expected an explicit version-1 observation fixture")
        self.fixture = fixture
        self.calls = []

    def rest(self, path, query=None, all_pages=False):
        route_for(path)
        self.calls.append((path, query, all_pages))
        response = self.fixture["responses"].get(path)
        if not isinstance(response, dict):
            raise ReadError("Fixture has no response for this read")
        if "data" not in response:
            # No arbitrary fixture error text is copied into the report.
            code = response.get("httpStatus")
            raise ReadError("HTTP " + str(code) if type(code) is int else "Fixture read unavailable")
        response = dict(response)
        if isinstance(response["data"], list) and query:
            response["data"] = [item for item in response["data"] if not isinstance(item, dict) or
                                all(item.get(key) == value for key, value in query.items())]
        return redact(response)


def new_document(kind, target, source, observed_at=None):
    target = dict(target)
    target.setdefault("apiName", "nico")
    return {"schemaVersion": VERSION, "kind": kind, "observedAt": observed_at or now_text(),
            "source": source, "target": target, "resources": {}, "coverage": [],
            "findings": [], "checks": [], "limitations": [
                "Snapshot of permitted REST observations; no infrastructure changes were made.",
                "NICo readiness does not establish SSH reachability, workload health, or full hardware health."]}


def finding(doc, code, state, resource_type, resource_id, message, action, evidence=None):
    item = {"code": code, "state": state, "resourceType": resource_type,
            "resourceId": resource_id, "message": message, "nextAction": action,
            "evidence": evidence or []}
    if item not in doc["findings"]:
        doc["findings"].append(item)


class Collector:
    def __init__(self, reader, document):
        self.reader = reader
        self.doc = document
        self.cache = {}

    def read(self, path, resource_type, *, query=None, collection=False, resource_id=None, site_id=None):
        key = (path, json.dumps(query or {}, sort_keys=True))
        if key in self.cache:
            return self.cache[key]
        self.doc["resources"].setdefault(resource_type, [])
        coverage = {"resourceType": resource_type, "path": path, "query": query or {},
                    "collection": collection, "state": "unavailable", "count": 0}
        self.doc["coverage"].append(coverage)
        try:
            if len(self.cache) >= MAX_READS:
                raise ReadError("Bounded observation read limit reached; narrow the requested scope")
            response = self.reader.rest(path, query=query, all_pages=collection)
            data = response.get("data") if isinstance(response, dict) else None
            if (collection and not isinstance(data, list)) or (not collection and not isinstance(data, dict)):
                raise ReadError("Read returned an unexpected response shape")
            records = data if collection else [data]
            valid = []
            malformed = False
            for item in records:
                if not isinstance(item, dict):
                    malformed = True
                    continue
                if resource_type not in ("metadata", "instance-history") and (not isinstance(item.get("id"), str) or not item["id"]):
                    malformed = True
                    continue
                if resource_id and item.get("id") != resource_id:
                    malformed = True
                    continue
                if site_id and item.get("siteId") != site_id:
                    malformed = True
                    continue
                valid.append(item)
            complete = response.get("complete") is True and not malformed
            coverage.update(state="complete" if complete else "partial", count=len(valid))
            if not complete:
                finding(self.doc, "partial-coverage", "pending", resource_type, resource_id,
                        "The collection or returned identity could not be completely verified.",
                        "Resolve the failed read or scope mismatch before treating missing records as absent.",
                        [{"path": path, "field": "complete", "observed": False}])
            exported = self.doc["resources"][resource_type]
            for item in valid:
                record = project(item)
                if resource_type == "instance-history":
                    record = select_fields(item, ("status", "created", "updated"))
                if record not in exported:
                    exported.append(record)
            self.cache[key] = valid if collection else (valid[0] if valid else None)
        except ReadError as error:
            token = getattr(self.reader, "token", None)
            safe = redact(str(error), (token,) if isinstance(token, str) else ())
            coverage["reason"] = safe
            finding(self.doc, "read-unavailable", "pending", resource_type, resource_id,
                    "Evidence could not be read: " + safe,
                    "Check access and the deployed schema for this exact target; retain the coverage gap.",
                    [{"path": path, "field": "coverage", "observed": "unavailable"}])
            self.cache[key] = [] if collection else None
        return self.cache[key]


def inspect_status(doc, kind, resource):
    status = resource.get("status")
    rid = resource.get("id")
    if status == "Error":
        finding(doc, "resource-error", "issue", kind, rid, "NICo reports Error.",
                "Inspect this resource's status history and its first unsatisfied dependency.",
                [{"field": "status", "observed": status}])
    elif status in ("Pending", "Provisioning", "Configuring", "Updating", "Repairing", "Rebooting", "Initializing"):
        finding(doc, "resource-transition", "pending", kind, rid, "NICo reports " + status + ".",
                "Compare status history and elapsed time with the expected transition; do not recreate it.",
                [{"field": "status", "observed": status}, {"field": "updated", "observed": resource.get("updated")}])
    elif not isinstance(status, str):
        finding(doc, "status-unknown", "pending", kind, rid, "Resource status was not returned.",
                "Read canonical detail before making a readiness claim.")
    if kind == "site" and resource.get("isOnline") is False:
        finding(doc, "site-offline", "issue", kind, rid, "NICo reports the site offline.",
                "Inspect Site Agent connectivity before submitting dependent operations.")
    alerts = resource.get("health", {}).get("alerts", []) if isinstance(resource.get("health"), dict) else []
    if alerts:
        finding(doc, "machine-health-alert", "issue", kind, rid, "Machine has reported health alerts.",
                "Inspect the named health probes and existing validation results; do not launch validation implicitly.",
                [{"field": "health.alerts", "observed": [item.get("id") for item in alerts if isinstance(item, dict)]}])


def finish(doc):
    for kind, resources in doc["resources"].items():
        if kind not in ("metadata", "instance-history"):
            for resource in resources:
                inspect_status(doc, kind, resource)
    states = {item["state"] for item in doc["findings"]} | {item["state"] for item in doc["checks"]}
    outcome = "issues" if "issue" in states else "pending" if "pending" in states else "observed"
    if doc["kind"] == "preflight" and outcome == "observed":
        outcome = "ready-within-checked-scope"
    doc["summary"] = {"outcome": outcome, "counts": {
        kind: dict(sorted(Counter(item.get("status", "Unknown") for item in resources).items()))
        for kind, resources in doc["resources"].items() if kind not in ("metadata", "instance-history")}}
    doc["completedAt"] = now_text()
    return redact(doc)


def snapshot(reader, target, source, site_id, observed_at=None):
    doc = new_document("snapshot", target | {"siteId": site_id}, source, observed_at)
    collector = Collector(reader, doc)
    collector.read("metadata", "metadata")
    collector.read("site/" + site_id, "site", resource_id=site_id)
    for kind in COLLECTIONS:
        collector.read(kind, kind, query={"siteId": site_id}, collection=True, site_id=site_id)
    return finish(doc)


def verify_owner(doc, kind, resource, instance):
    """Check ownership explicitly, including the supported provider-owned OS path."""
    expected = instance.get("tenantId")
    if not isinstance(expected, str) or not re.fullmatch(UUID, expected):
        return  # The missing Instance owner already has a pending finding.
    owner = resource.get("tenantId")
    field = "tenantId"
    if kind == "operating-system" and owner is None and resource.get("infrastructureProviderId"):
        field = "infrastructureProviderId"
        owner = resource[field]
        expected = instance.get(field)
        if not expected:
            site = next((item for item in doc["resources"].get("site", []) if item.get("id") == instance.get("siteId")), {})
            expected = site.get(field)
    known = all(isinstance(value, str) and re.fullmatch(UUID, value) for value in (expected, owner))
    if not known:
        finding(doc, "dependency-owner-unverified", "pending", kind, resource.get("id"),
                "The selected dependency's ownership could not be verified.",
                "Read the exact tenant or provider relationship before making a readiness claim.",
                [{"field": field, "observed": owner, "expected": expected}])
    elif owner != expected:
        finding(doc, "dependency-tenant-mismatch" if field == "tenantId" else "dependency-provider-mismatch",
                "issue", kind, resource.get("id"), "Dependency ownership does not match the selected instance.",
                "Resolve the ownership relationship using canonical detail before any write.",
                [{"field": field, "observed": owner, "expected": expected}])


def boot_evidence(instance, history, complete):
    """A previous boot cannot confirm a later provisioning or reboot lifecycle.

    NICo StatusDetail.created records the transition time; updated may refresh an
    older observation and must not make that event count as a new transition.
    """
    starts, boots = [], []
    ordered = True
    try:
        starts.append((timestamp(instance.get("created")), instance["created"]))
    except (ValueError, TypeError, KeyError):
        ordered = False
    for event in history:
        status = event.get("status")
        if not isinstance(status, str):
            ordered = False
            continue
        if status not in ("Pending", "Provisioning", "Rebooting", "BootCompleted"):
            continue
        try:
            observed = (timestamp(event.get("created")), event["created"])
        except (ValueError, TypeError, KeyError):
            ordered = False
            continue
        (boots if status == "BootCompleted" else starts).append(observed)
    latest_start = max(starts, default=None)
    latest_boot = max(boots, default=None)
    current = bool(complete and ordered and latest_boot and latest_start and latest_boot[0] > latest_start[0])
    return {"instanceReady": instance.get("status") == "Ready", "phoneHomeEnabled": instance.get("phoneHomeEnabled"),
            "bootCompletedObserved": any(item.get("status") == "BootCompleted" for item in history),
            "currentBootCompletedObserved": current, "latestBootStartedAt": latest_start[1] if latest_start else None,
            "bootCompletedAt": latest_boot[1] if latest_boot else None, "historyComplete": complete,
            "orderingComplete": ordered, "workloadVerified": False}


def diagnose(reader, target, source, instance_id, observed_at=None):
    doc = new_document("diagnosis", target | {"instanceId": instance_id}, source, observed_at)
    collector = Collector(reader, doc)
    instance = collector.read("instance/" + instance_id, "instance", resource_id=instance_id)
    if instance is None:
        return finish(doc)
    site_id = instance.get("siteId")
    if isinstance(site_id, str):
        doc["target"]["siteId"] = site_id
    history = collector.read("instance/" + instance_id + "/status-history", "instance-history", collection=True)
    tenant_id = instance.get("tenantId")
    tenant_verified = isinstance(tenant_id, str) and re.fullmatch(UUID, tenant_id) is not None
    if not tenant_verified:
        finding(doc, "tenant-identity-unverified", "pending", "instance", instance_id,
                "The instance did not return a valid tenant identity.",
                "Resolve the exact tenant before checking dependency ownership and allocations.")
    if not instance.get("operatingSystemId") and (not instance.get("ipxeScript") or instance["ipxeScript"] == "[REDACTED]"):
        finding(doc, "boot-source-unverified", "pending", "instance", instance_id,
                "Neither an Operating System reference nor a custom boot source was returned.",
                "Verify the selected boot source without exporting boot content.")
    if not instance.get("machineId"):
        finding(doc, "machine-assignment-unverified", "pending", "instance", instance_id,
                "The instance has no returned machine assignment.", "Read its placement and capacity status before claiming the launch is complete.")
    dependencies = (("siteId", "site"), ("vpcId", "vpc"), ("operatingSystemId", "operating-system"),
                    ("instanceTypeId", "instance/type"), ("machineId", "machine"))
    for field, kind in dependencies:
        rid = instance.get(field)
        if not isinstance(rid, str) or not rid:
            if field in ("siteId", "vpcId"):
                finding(doc, "missing-dependency-reference", "pending", "instance", instance_id,
                        "The instance response omitted " + field + ".", "Resolve the canonical dependency before proceeding.")
            continue
        dependency = collector.read(kind + "/" + rid, kind, resource_id=rid,
                                    site_id=site_id if kind in ("vpc", "instance/type", "machine") else None)
        if dependency is not None and kind in ("vpc", "operating-system", "machine"):
            verify_owner(doc, kind, dependency, instance)
        if dependency is not None and kind in ("vpc", "operating-system", "instance/type") and dependency.get("status") != "Ready":
            finding(doc, "dependency-not-ready", "pending", kind, rid,
                    "The selected dependency is not verified Ready.", "Resolve this dependency before advancing the instance.",
                    [{"field": "status", "observed": dependency.get("status")}])
        if dependency is not None and kind == "machine":
            assigned = dependency.get("instanceId")
            if assigned != instance_id:
                finding(doc, "machine-assignment-mismatch" if assigned else "machine-assignment-unverified",
                        "issue" if assigned else "pending", kind, rid,
                        "Machine assignment does not confirm the selected instance.",
                        "Reconcile canonical Machine and Instance relationships before any write.",
                        [{"field": "instanceId", "observed": assigned, "expected": instance_id}])
            if instance.get("status") == "Ready" and dependency.get("status") != "InUse":
                finding(doc, "machine-state-inconsistent", "pending", kind, rid,
                        "The Ready instance's machine is not reported InUse.",
                        "Inspect current placement and machine history before presenting launch completion.",
                        [{"field": "status", "observed": dependency.get("status")}])
    secondary = instance.get("secondaryVpcIds", [])
    if not isinstance(secondary, list):
        finding(doc, "secondary-vpcs-unverified", "pending", "instance", instance_id,
                "Secondary VPC references had an unexpected shape.", "Read the instance's complete network relationships.")
        secondary = []
    used_vpcs = list(secondary)
    interfaces = instance.get("interfaces", [])
    for interface in interfaces if isinstance(interfaces, list) else []:
        if isinstance(interface, dict) and interface.get("vpcId"):
            used_vpcs.append(interface["vpcId"])
    for rid in used_vpcs:
        if not isinstance(rid, str) or not rid:
            finding(doc, "secondary-vpcs-unverified", "pending", "instance", instance_id,
                    "A used VPC reference was missing or malformed.", "Resolve every used VPC before claiming network readiness.")
            continue
        dependency = collector.read("vpc/" + rid, "vpc", resource_id=rid, site_id=site_id)
        if dependency is not None:
            verify_owner(doc, "vpc", dependency, instance)
            if dependency.get("status") != "Ready":
                finding(doc, "dependency-not-ready", "pending", "vpc", rid,
                        "A used VPC is not verified Ready.", "Resolve this exact VPC before advancing the instance.",
                        [{"field": "status", "observed": dependency.get("status")}])
    for group in ("interfaces", "infinibandInterfaces", "nvLinkInterfaces"):
        for interface in instance.get(group, []) if isinstance(instance.get(group, []), list) else []:
            if not isinstance(interface, dict):
                finding(doc, "interface-unverified", "pending", group, instance_id,
                        "An interface entry had an unexpected shape.", "Read canonical interface state before claiming readiness.")
                continue
            state = interface.get("status")
            if state != "Ready":
                finding(doc, "interface-error" if state == "Error" else "interface-not-ready",
                        "issue" if state == "Error" else "pending", group, interface.get("id", instance_id),
                        "The instance interface is not verified Ready.",
                        "Inspect this interface and its exact address-space or fabric dependency.",
                        [{"field": "status", "observed": state}])
    for group, field, kind in (("interfaces", "vpcPrefixId", "vpc-prefix"), ("interfaces", "subnetId", "subnet"),
                               ("infinibandInterfaces", "partitionId", "infiniband-partition"),
                               ("nvLinkInterfaces", "nvLinkLogicalPartitionId", "nvlink-logical-partition")):
        for interface in instance.get(group, []) if isinstance(instance.get(group, []), list) else []:
            rid = interface.get(field) if isinstance(interface, dict) else None
            if isinstance(rid, str) and rid:
                dependency = collector.read(kind + "/" + rid, kind, resource_id=rid, site_id=site_id)
                if dependency is not None and kind in ("infiniband-partition", "nvlink-logical-partition"):
                    verify_owner(doc, kind, dependency, instance)
                if dependency is not None and dependency.get("status") != "Ready":
                    state = "issue" if dependency.get("status") in ("Error", "Deleting", "Terminating", "Decommissioning", "Decommissioned") else "pending"
                    finding(doc, "network-dependency-not-ready", state, kind, rid,
                            "The referenced address-space or fabric dependency is not Ready.",
                            "Resolve this exact network dependency before presenting the instance as ready.",
                            [{"field": "status", "observed": dependency.get("status")}])
                secondary = instance.get("secondaryVpcIds")
                vpcs = [instance.get("vpcId")] + (secondary if isinstance(secondary, list) else [])
                if dependency and kind in ("vpc-prefix", "subnet") and dependency.get("vpcId") not in vpcs:
                    finding(doc, "dependency-vpc-mismatch", "issue", kind, rid,
                            "Address space does not belong to the selected primary or secondary VPCs.",
                            "Check secondary VPC/interface placement and exact network relationships before making changes.")
    if isinstance(site_id, str) and tenant_verified:
        allocations = collector.read("allocation", "allocation", query={"siteId": site_id, "tenantId": instance["tenantId"]},
                                     collection=True, site_id=site_id)
        coverage = next(item for item in doc["coverage"] if item["path"] == "allocation")
        type_id = instance.get("instanceTypeId")
        matching = [allocation for allocation in allocations if allocation.get("tenantId") == instance["tenantId"] and
                    allocation.get("status") == "Registered" and isinstance(allocation.get("allocationConstraints"), list) and any(
                        constraint.get("resourceType") == "InstanceType" and constraint.get("resourceTypeId") == type_id
                        for constraint in allocation.get("allocationConstraints", []) if isinstance(constraint, dict))]
        if type_id and not matching and coverage["state"] == "complete":
            finding(doc, "compute-allocation-unverified", "pending", "instance/type", type_id,
                    "No returned Registered compute allocation matches this tenant, site, and Instance Type.",
                    "Verify provider/tenant visibility and the selected capacity allocation; do not grant capacity merely to clear a check.")
    history_complete = next(item["state"] == "complete" for item in doc["coverage"] if item["resourceType"] == "instance-history")
    doc["boot"] = boot_evidence(instance, history, history_complete)
    if instance.get("status") == "Ready" and instance.get("phoneHomeEnabled") is True and not doc["boot"]["currentBootCompletedObserved"]:
        finding(doc, "boot-confirmation-pending", "pending", "instance", instance_id,
                "Instance Ready; confirmation of its latest boot lifecycle is pending.",
                "Obtain complete timestamped history and a BootCompleted after the latest provisioning/reboot transition; do not relaunch the instance.",
                [{"field": key, "observed": doc["boot"][key]} for key in
                 ("latestBootStartedAt", "bootCompletedAt", "historyComplete", "orderingComplete")])
    return finish(doc)


def check(doc, name, state, evidence, next_action):
    doc["checks"].append({"name": name, "state": state, "evidence": evidence, "nextAction": next_action})


def preflight(reader, target, source, site_id, network_type, instance_id=None, core_evidence=None,
              require_boot=False, hardware="unknown", observed_at=None, max_evidence_age=900):
    doc = diagnose(reader, target, source, instance_id, observed_at) if instance_id else snapshot(reader, target, source, site_id, observed_at)
    doc["kind"] = "preflight"
    actual_site = doc["target"].get("siteId")
    doc["target"].update(siteId=site_id, networkType=network_type)
    doc["hardware"] = {"mode": hardware, "basis": "operator declaration"}
    check(doc, "live NICo observations", "pass" if source.get("mode") == "live" else "pending",
          {"mode": source.get("mode")}, "Run this check against the actual booth deployment." if source.get("mode") != "live" else None)
    site = next((item for item in doc["resources"].get("site", []) if item.get("id") == site_id), None)
    if actual_site != site_id:
        check(doc, "exact site", "issue", {"requested": site_id, "observed": actual_site}, "Choose the instance at the intended site.")
    check(doc, "site Registered and online", "pass" if site and site.get("status") == "Registered" and site.get("isOnline") is True else "pending",
          {"siteId": site_id, "status": site.get("status") if site else None, "isOnline": site.get("isOnline") if site else None},
          None if site and site.get("status") == "Registered" and site.get("isOnline") is True else "Verify site readiness and Site Agent connectivity.")
    if network_type == "FNN":
        advertised = site.get("capabilities", {}).get("nativeNetworking") if site else None
        check(doc, "FNN advertised support", "pass" if advertised is True else "issue" if advertised is False else "pending",
              {"nativeNetworking": advertised}, None if advertised is True else "Verify supported networking for this site.")
        valid = False
        if isinstance(core_evidence, dict):
            expected = {key: doc["target"].get(key) for key in ("restBase", "organization", "apiName", "siteId")}
            try:
                age = (timestamp(doc["observedAt"]) - timestamp(core_evidence.get("observedAt"))).total_seconds()
                valid = (core_evidence.get("schemaVersion") == VERSION and core_evidence.get("source") == source.get("mode") and
                         core_evidence.get("target") == expected and 0 <= age <= max_evidence_age and
                         type(core_evidence.get("fnnConfigured")) is bool and
                         isinstance(core_evidence.get("evidenceRef"), str) and Path(core_evidence["evidenceRef"]).is_absolute())
            except (ValueError, TypeError):
                pass
        state = "pending" if not valid else "pass" if core_evidence["fnnConfigured"] else "issue"
        check(doc, "Core FNN configuration", state,
              {"verified": valid, "fnnConfigured": core_evidence["fnnConfigured"] if valid else None,
               "basis": "supplied scoped observation" if valid else "missing, stale, or mismatched observation",
               "observedAt": core_evidence.get("observedAt") if valid else None,
               "evidenceRef": core_evidence.get("evidenceRef") if valid else None},
              None if state == "pass" else "Inspect the actual Core configuration at this site and record a current nonsecret observation; advertised support alone is insufficient.")
    if instance_id:
        instance = next((item for item in doc["resources"].get("instance", []) if item.get("id") == instance_id), None)
        vpc = next((item for item in doc["resources"].get("vpc", []) if instance and item.get("id") == instance.get("vpcId")), None)
        observed_type = vpc.get("networkVirtualizationType") if vpc else None
        check(doc, "selected VPC networking", "pass" if observed_type == network_type else "issue" if observed_type else "pending",
              {"requested": network_type, "observed": observed_type}, None if observed_type == network_type else "Resolve the actual VPC type before presenting this launch path.")
        interfaces = instance.get("interfaces", []) if instance else []
        if not isinstance(interfaces, list):
            interfaces = []
        if network_type == "FLAT":
            network_verified = instance is not None and instance.get("autoNetwork") is True and not interfaces
        else:
            fields = ("vpcPrefixId", "vpcId") if network_type == "FNN" else ("subnetId",)
            network_verified = any(isinstance(item, dict) and any(isinstance(item.get(field), str) and item[field] for field in fields) for item in interfaces)
        check(doc, "selected instance address space", "pass" if network_verified else "pending",
              {"networkType": network_type, "verified": bool(network_verified)},
              None if network_verified else "Verify the instance's actual interface references or FLAT autoNetwork configuration.")
        ready = instance is not None and instance.get("status") == "Ready"
        check(doc, "NICo instance Ready", "pass" if ready else "pending", {"instanceId": instance_id, "status": instance.get("status") if instance else None},
              None if ready else "Resolve the first unsatisfied dependency, then resume bounded checks of this accepted instance.")
    else:
        check(doc, "exact instance outcome", "pending", {"instanceId": None},
              "Choose and verify the exact booth instance after authorized launch; environment inventory cannot prove a successful launch.")
    if require_boot:
        booted = doc.get("boot", {}).get("currentBootCompletedObserved") is True
        verified = (booted and doc.get("boot", {}).get("instanceReady") is True and
                    doc.get("boot", {}).get("phoneHomeEnabled") is True and
                    hardware == "physical" and source.get("mode") == "live")
        check(doc, "physical boot confirmation", "pass" if verified else "pending",
              {"bootCompletedObserved": doc.get("boot", {}).get("bootCompletedObserved"), "currentBootCompletedObserved": booted,
               "latestBootStartedAt": doc.get("boot", {}).get("latestBootStartedAt"), "bootCompletedAt": doc.get("boot", {}).get("bootCompletedAt"),
               "phoneHomeEnabled": doc.get("boot", {}).get("phoneHomeEnabled"),
               "hardwareMode": hardware, "hardwareBasis": "operator declaration"},
              None if verified else "Use verified physical hardware and observe BootCompleted; simulation or NICo Ready alone cannot prove OS boot.")
    if hardware == "simulated":
        doc["limitations"].append("Operator selected simulated hardware: this demonstration does not establish real OS boot or SSH access.")
    return finish(doc)


def compare(before, after):
    for value in (before, after):
        if (value.get("schemaVersion") != VERSION or not isinstance(value.get("resources"), dict) or
                not isinstance(value.get("coverage"), list) or not all(isinstance(item, dict) for item in value["coverage"]) or
                not isinstance(value.get("source"), dict) or value["source"].get("mode") not in ("live", "fixture") or
                not isinstance(value.get("target"), dict) or
                not all(isinstance(value["target"].get(key), str) for key in ("restBase", "organization")) or
                not isinstance(value.get("observedAt"), str) or
                not all(isinstance(records, list) and all(isinstance(item, dict) for item in records) for records in value["resources"].values())):
            raise ReadError("Diff requires version-1 observation snapshots")
    for key in ("restBase", "organization", "apiName", "siteId", "instanceId"):
        if before.get("target", {}).get(key) != after.get("target", {}).get(key):
            raise ReadError("Cannot compare snapshots from different targets or scopes")
    if before.get("source", {}).get("mode") != after.get("source", {}).get("mode"):
        raise ReadError("Cannot compare live observations with fixture rehearsal")
    target = select_fields(after["target"], ("restBase", "organization", "apiName", "connection", "siteId", "instanceId", "networkType"))
    source = select_fields(after["source"], ("mode", "scenario"))
    doc = new_document("diff", target, source, after["observedAt"])
    doc["comparison"] = {"before": before["observedAt"], "after": after["observedAt"], "changes": [], "coverageChanges": []}
    coverage_by_observation = {}
    for observation, value in (("before", before), ("after", after)):
        coverage_by_observation[observation] = {}
        for item in value["coverage"]:
            safe = select_fields(item, ("resourceType", "path", "collection", "state", "count"))
            for field, default in (("path", "unknown"), ("resourceType", "unknown"), ("state", "unavailable")):
                if not isinstance(safe.get(field), str):
                    safe[field] = default
            if type(safe.get("count")) is not int or safe["count"] < 0:
                safe["count"] = 0
            safe["collection"] = safe.get("collection") is True
            query = item.get("query")
            safe["query"] = select_fields(query, ("siteId", "tenantId", "status", "instanceTypeId")) if isinstance(query, dict) else {}
            safe["observation"] = observation
            safe["observedAt"] = value["observedAt"]
            doc["coverage"].append(safe)
            key = (safe["resourceType"], safe["path"], json.dumps(safe["query"], sort_keys=True), safe.get("collection"))
            coverage_by_observation[observation][key] = safe
            if safe["state"] != "complete":
                finding(doc, "comparison-coverage-incomplete", "pending", safe["resourceType"], None,
                        "The " + observation + " observation has incomplete coverage for " + safe["path"] + ".",
                        "Restore comparable collection coverage before concluding that no other resources changed.",
                        [{"field": "coverage", "observation": observation, "observed": safe["state"], "path": safe["path"]}])
        if not value["coverage"]:
            finding(doc, "comparison-coverage-unverified", "pending", "observation", None,
                    "The " + observation + " snapshot contains no collection coverage evidence.",
                    "Repeat a scoped observation before making an exhaustive comparison.")
    for key in sorted(set(coverage_by_observation["before"]) | set(coverage_by_observation["after"]), key=str):
        old_coverage, new_coverage = (coverage_by_observation[side].get(key) for side in ("before", "after"))
        old_state, new_state = (item["state"] if item else "not-recorded" for item in (old_coverage, new_coverage))
        if old_state != new_state:
            change = {"resourceType": key[0], "path": key[1], "query": json.loads(key[2]),
                      "before": old_state, "after": new_state}
            doc["comparison"]["coverageChanges"].append(change)
        if old_coverage is None or new_coverage is None:
            missing = "before" if old_coverage is None else "after"
            finding(doc, "comparison-coverage-unverified", "pending", key[0], None,
                    "The " + missing + " snapshot has no matching coverage record for " + key[1] + ".",
                    "Repeat this exact read and query in both observations before treating their coverage as comparable.",
                    [{"path": key[1], "query": json.loads(key[2]), "observation": missing,
                      "field": "coverage", "observed": "not-recorded"}])

    def covers_resource(kind, resource, coverage):
        if coverage["resourceType"] != kind:
            return False
        if kind == "metadata":
            return coverage["path"] == "metadata"
        if kind == "instance-history":
            return coverage["path"] == "instance/" + str(target.get("instanceId")) + "/status-history"
        if coverage["collection"]:
            return coverage["path"] == kind and all(resource.get(key) == val for key, val in coverage["query"].items())
        return isinstance(resource.get("id"), str) and coverage["path"] == kind + "/" + resource["id"]

    for observation, value in (("before", before), ("after", after)):
        observed_coverage = list(coverage_by_observation[observation].values())
        for kind, records in value["resources"].items():
            missing = [record.get("id") for record in records
                       if not any(covers_resource(kind, record, item) for item in observed_coverage)]
            if missing or not records and not any(item["resourceType"] == kind for item in observed_coverage):
                finding(doc, "comparison-resource-coverage-unverified", "pending", kind,
                        missing[0] if len(missing) == 1 else None,
                        "The " + observation + " snapshot has resource data without matching coverage evidence.",
                        "Repeat the exact resource or scoped collection read before relying on this comparison's completeness.",
                        [{"observation": observation, "field": "unverifiedResourceCount", "observed": len(missing)}])
    for kind in sorted(set(before["resources"]) | set(after["resources"])):
        if kind in ("metadata", "instance-history"):
            continue
        old = {item["id"]: project(item) for item in before["resources"].get(kind, []) if isinstance(item.get("id"), str) and item["id"]}
        new = {item["id"]: project(item) for item in after["resources"].get(kind, []) if isinstance(item.get("id"), str) and item["id"]}
        def exhaustive_for(resource):
            # Absence only has meaning across the same complete collection query.
            # A different filter can hide an unchanged resource between snapshots.
            return any(item["collection"] and item["state"] == "complete" and covers_resource(kind, resource, item)
                       and coverage_by_observation["after"].get(key, {}).get("state") == "complete"
                       for key, item in coverage_by_observation["before"].items())
        for rid in sorted(set(old) | set(new)):
            if rid not in old:
                disposition = "added-to-scope" if exhaustive_for(new[rid]) else "newly-observed"
                fields = {"after": project(new[rid])}
            elif rid not in new:
                # Detail-only diagnosis does not prove deletion, even if its other reads passed.
                disposition = "removed-from-scope" if exhaustive_for(old[rid]) else "not-observed"
                fields = {"before": project(old[rid])}
            else:
                keys = set(old[rid]) | set(new[rid])
                changed = {key: {"before": old[rid].get(key), "after": new[rid].get(key)} for key in sorted(keys)
                           if key not in ("created", "updated", "statusHistory") and old[rid].get(key) != new[rid].get(key)}
                if not changed:
                    continue
                disposition, fields = "changed", {"fields": changed}
            doc["comparison"]["changes"].append({"resourceType": kind, "resourceId": rid, "disposition": disposition, **fields})
    incomplete = bool(doc["findings"])
    doc["summary"] = {"outcome": "pending" if incomplete else "compared",
                      "coverage": "partial" if incomplete else "complete", "changes": len(doc["comparison"]["changes"]),
                      "coverageChanges": len(doc["comparison"]["coverageChanges"])}
    doc["limitations"].append("Removed-from-scope means absent from a complete matching collection, not proof of deletion; visibility can change.")
    return redact(doc)


def markdown(doc):
    def escaped(value):
        return html.escape(str(value)).replace("|", "\\|").replace("\n", " ").replace("`", "\\`").replace("[", "\\[").replace("]", "\\]")
    lines = ["# NICo " + doc["kind"], "", "Source: **" + escaped(doc["source"].get("mode")) + "**. Observed: " + escaped(doc["observedAt"]) + ".",
             "", "Target: " + escaped(json.dumps(doc["target"], sort_keys=True)), "", "Outcome: **" + escaped(doc["summary"]["outcome"]) + "**.", ""]
    if doc["source"].get("mode") == "fixture":
        lines += ["**Synthetic rehearsal; this report is not evidence of a live NICo outcome.**", ""]
    lines += ["| Check or finding | State | Evidence / next action |", "| --- | --- | --- |"]
    for item in doc.get("checks", []):
        lines.append("| " + escaped(item["name"]) + " | " + escaped(item["state"]) + " | " + escaped(json.dumps(item["evidence"])) + " " + escaped(item.get("nextAction") or "") + " |")
    for item in doc.get("findings", []):
        lines.append("| " + escaped(item["resourceType"] + " " + str(item.get("resourceId") or "")) + " | " + escaped(item["state"]) + " | " + escaped(item["message"] + " " + item["nextAction"]) + " |")
    if doc.get("comparison"):
        for item in doc["comparison"]["changes"]:
            details = item.get("fields")
            if details is None:
                details = {side: project(item[side]) for side in ("before", "after") if isinstance(item.get(side), dict)}
            lines.append("| " + escaped(item["resourceType"] + " " + item["resourceId"]) + " | " + escaped(item["disposition"]) + " | " + escaped(json.dumps(redact(details))) + " |")
    lines += ["", "## Counts by observed state", ""]
    for kind, counts in doc["summary"].get("counts", {}).items():
        lines.append("- " + escaped(kind) + ": " + escaped(json.dumps(counts, sort_keys=True)))
    lines += ["", "## Coverage", ""]
    for item in doc.get("coverage", []):
        prefix = item["observation"] + " · " if item.get("observation") else ""
        lines.append("- " + escaped(prefix + item["path"]) + ": " + escaped(item["state"]) + " (" + str(item["count"]) + " records)")
    lines += ["", "## Limits", ""] + ["- " + escaped(item) for item in doc["limitations"]]
    return "\n".join(lines) + "\n"


def write_private(path, text):
    destination = Path(path).expanduser()
    destination.parent.mkdir(parents=True, exist_ok=True)
    handle, temporary = tempfile.mkstemp(prefix=".nico-observe-", dir=destination.parent)
    try:
        with os.fdopen(handle, "w", encoding="utf-8") as output:
            output.write(text)
            output.flush()
            os.fsync(output.fileno())
        os.replace(temporary, destination)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    for name in ("snapshot", "diagnose", "preflight", "diff"):
        command = commands.add_parser(name)
        command.add_argument("--output", help="Owner-readable sanitized JSON artifact")
        command.add_argument("--report", help="Owner-readable Markdown report")
        if name == "diff":
            command.add_argument("before")
            command.add_argument("after")
            continue
        source = command.add_mutually_exclusive_group()
        source.add_argument("--connection")
        source.add_argument("--fixture", help="Explicit synthetic rehearsal; no credentials or live reads")
        if name in ("snapshot", "preflight"):
            command.add_argument("--site", required=True)
        if name in ("diagnose", "preflight"):
            command.add_argument("--instance", required=name == "diagnose")
        if name == "preflight":
            command.add_argument("--network-type", choices=NETWORK_TYPES, required=True)
            command.add_argument("--core-evidence", help="Nonsecret scoped Core observation JSON; never a raw configuration")
            command.add_argument("--require-boot", action="store_true")
            command.add_argument("--hardware", choices=("unknown", "physical", "simulated"), default="unknown")
    args = parser.parse_args(argv)
    try:
        if args.command == "diff":
            doc = compare(load_json(args.before), load_json(args.after))
        else:
            for kind, value in (("site", getattr(args, "site", None)), ("instance", getattr(args, "instance", None))):
                if value:
                    route_for(kind + "/" + value)
            if args.fixture:
                fixture = load_json(args.fixture)
                reader = FixtureReader(fixture)
                target = fixture.get("target")
                if not isinstance(target, dict) or not all(isinstance(target.get(key), str) for key in ("restBase", "organization")):
                    raise ReadError("Fixture requires an explicit REST target and organization")
                target = {key: target[key] for key in ("restBase", "organization", "apiName") if key in target}
                source = {"mode": "fixture", "scenario": str(fixture.get("scenario", "unnamed"))}
            else:
                name, profile = load_connection(args.connection)
                reader = Reader(profile)
                target = {"connection": name, "restBase": profile["rest"]["base_url"], "organization": profile["rest"]["org"],
                          "apiName": profile["rest"].get("api_name", "nico")}
                source = {"mode": "live"}
            if args.command == "snapshot":
                doc = snapshot(reader, target, source, args.site)
            elif args.command == "diagnose":
                doc = diagnose(reader, target, source, args.instance)
            else:
                core = load_json(args.core_evidence) if args.core_evidence else None
                doc = preflight(reader, target, source, args.site, args.network_type, args.instance,
                                core, args.require_boot, args.hardware)
        if args.output and args.report and Path(args.output).expanduser().resolve() == Path(args.report).expanduser().resolve():
            raise ReadError("JSON and Markdown output paths must differ")
        if args.output:
            write_private(args.output, json.dumps(doc, indent=2) + "\n")
        if args.report:
            write_private(args.report, markdown(doc))
        print(json.dumps({"summary": doc["summary"], "source": doc["source"], "output": args.output, "report": args.report} if args.output else doc, indent=2))
        # Pending and issues are successful observations, not transport execution failure.
        return 0
    except (ReadError, OSError) as error:
        message = str(error) if isinstance(error, ReadError) else "Could not write the observation artifact"
        print(json.dumps({"error": message}), file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
