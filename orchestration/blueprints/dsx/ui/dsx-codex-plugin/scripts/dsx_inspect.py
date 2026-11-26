#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Task-focused projections over complete, sanitized DSX reader results.

No model-authored joins, shell pipelines, credential handling, or new API routes.
The collector caches reads for this invocation only. Counts use every collected
row; samples and incomplete coverage are explicit, never evidence of absence.
"""

from collections import Counter, defaultdict
from datetime import datetime
import json
from pathlib import Path
import time

from nico_read import Reader, ReadError, COLLECTIONS, SITE_COLLECTIONS
from dsx_service_read import ServiceReader, load_service


TOPICS = ("tenants", "network", "capacity", "vms", "quotas", "ingestion",
          "maintenance", "bringup", "health", "failures")
LIMIT = 12
MAX_READS = 80
ERROR_STATES = {"error", "failed", "failure"}
BRINGUP_STATES = {"initializing", "pending", "discovering", "discovered",
                  "ingesting", "provisioning", "validating", "booting"}


def fields(row, *names):
    return {key: row[key] for key in names if key in row}


def status(row):
    return str(row.get("status") or "unknown")


def counts(rows):
    return dict(sorted(Counter(status(row) for row in rows).items()))


def sample(rows, limit=LIMIT):
    return {"rows": rows[:limit], "total": len(rows), "omitted": max(0, len(rows) - limit)}


def timestamp(row):
    try:
        return datetime.fromisoformat(row.get("created", "").replace("Z", "+00:00")).timestamp()
    except (ValueError, TypeError, AttributeError):
        return float("-inf")


def cidr(row):
    prefix = row.get("prefix")
    if not prefix:
        return None
    if "/" in prefix:
        return prefix
    return f"{prefix}/{row['prefixLength']}" if row.get("prefixLength") is not None else prefix


def machine_row(row):
    return fields(row, "id", "hostname", "serialNumber", "siteId", "status",
                  "instanceTypeId", "instanceId", "tenantId", "isUsableByTenant", "created")


def health_summary(rows):
    issues, unknown, undated = [], 0, 0
    for row in rows:
        health = row.get("health")
        if not isinstance(health, dict) or not isinstance(health.get("alerts"), list):
            unknown += 1
            continue
        if not (health.get("observedAt") or health.get("observed_at")):
            undated += 1
        if health["alerts"]:
            issues.append({**machine_row(row), "health": fields(health, "source", "observedAt", "observed_at", "alerts")})
    return {"machinesWithAlerts": len(issues), "missingHealth": unknown,
            "healthWithoutTimestamp": undated, "issues": sample(issues)}


class Inspector:
    def __init__(self, reader, connection, site=None, service_factory=None):
        self.reader, self.connection, self.site = reader, connection, site
        self.cache, self.coverage, self.notes = {}, [], []
        self.service_factory = service_factory or self.make_service
        self.site_rows = []

    def make_service(self, product, service):
        name, profile = load_service(self.connection, service)
        return ServiceReader(product, name, service, profile)

    def collect(self, source, path, query, collection, read):
        key = (source, path, json.dumps(query, sort_keys=True))
        if key in self.cache:
            return self.cache[key]
        started = time.monotonic()
        try:
            if len(self.cache) >= MAX_READS:
                raise ReadError("Inspection read bound reached; narrow --site")
            result = read()
        except ReadError as error:
            result = {"data": [] if collection else {}, "complete": False, "error": str(error)}
        data = result.get("data")
        valid = isinstance(data, list if collection else dict)
        if valid and collection:
            valid = all(isinstance(row, dict) for row in data)
        if not valid:
            result = {**result, "data": [] if collection else {}, "complete": False,
                      "error": result.get("error") or "Unexpected response shape; coverage unknown"}
        # A site-filtered response must not silently include another site's rows.
        if collection and query.get("siteId") and any(row.get("siteId") != query["siteId"] for row in result["data"]):
            result = {**result, "data": [r for r in result["data"] if r.get("siteId") == query["siteId"]],
                      "complete": False, "error": "Site filter mismatch; coverage unknown"}
        record = {"source": source, "path": path, "query": query, "complete": result.get("complete") is True,
                  "collectedRows": len(result["data"]) if collection else int(valid),
                  "pagesFetched": result.get("pages", 0), "elapsedMs": round((time.monotonic() - started) * 1000)}
        record.update(fields(result, "error", "scope", "pagination", "page", "limit", "total"))
        if "query" in result:
            record["query"] = result["query"]
        self.coverage.append(record)
        self.cache[key] = result
        return result

    def nico(self, path, query=None, collection=True):
        query = query or {}
        return self.collect("nico", path, query, collection,
                            lambda: self.reader.rest(path, query, all_pages=collection))

    def rows(self, resource, site=None):
        site = site or self.site
        query = {"siteId": site} if site and resource in SITE_COLLECTIONS else {}
        return self.nico(COLLECTIONS[resource], query)["data"]

    def service(self, product, service, path):
        return self.collect(service, path, {}, True,
                            lambda: self.service_factory(product, service).read(path, all_pages=True))["data"]

    def resolve_sites(self):
        rows = self.rows("sites")
        if self.site:
            matches = [r for r in rows if self.site in (r.get("id"), r.get("name"))]
            if len(matches) != 1:
                raise ReadError("--site must match exactly one visible site name or UUID")
            self.site, rows = matches[0]["id"], matches
        hardware = self.reader.observation().get("presentation", {}).get("site_hardware", {})
        self.site_rows = [{**fields(r, "id", "name", "status", "isOnline"),
                           **({"hardware": hardware[r["id"]]} if r.get("id") in hardware else {})} for r in rows]

    def groups(self, *collections):
        ids = list(dict.fromkeys([s.get("id") for s in self.site_rows] +
                                [r.get("siteId") for rows in collections for r in rows]))
        known = {s["id"]: s for s in self.site_rows}
        return [(known.get(s, {"id": s, "name": "unresolved site"}),
                 *[[r for r in rows if r.get("siteId") == s] for rows in collections]) for s in ids]

    def tenant_rows(self):
        tenants = self.rows("tenants")
        return tenants, {r.get("tenantId"): r.get("tenantOrg") for r in tenants if r.get("tenantId")}

    def tenants(self):
        tenants, orgs = self.tenant_rows()
        allocations = self.rows("allocations")
        sites = {s["id"]: s["name"] for s in self.site_rows}
        rows = []
        for tenant in tenants:
            owned = [a for a in allocations if tenant.get("tenantId") and a.get("tenantId") == tenant["tenantId"]]
            rows.append({**fields(tenant, "id", "tenantId", "tenantOrg", "status"),
                         "allocationsBySite": [{"site": sites.get(s, s), "count": n}
                                               for s, n in Counter(a.get("siteId") for a in owned).items()]})
        return {"tenants": sample(rows, 100), "unmatchedAllocations": sample([
            fields(a, "id", "name", "tenantId", "siteId", "status") for a in allocations if a.get("tenantId") not in orgs])}

    def network(self):
        tenants, orgs = self.tenant_rows()
        allocations, blocks, vpcs, prefixes = [self.rows(r) for r in ("allocations", "ip-blocks", "vpcs", "vpc-prefixes")]
        block_map = {b.get("id"): b for b in blocks}
        subnets = self.nico("subnet", {"siteId": self.site} if self.site else {})["data"] if any(
            v.get("networkVirtualizationType") == "ETHERNET_VIRTUALIZER" for v in vpcs) else []
        network = []
        for a in allocations:
            for c in a.get("allocationConstraints") or []:
                if c.get("resourceType") != "IPBlock":
                    continue
                block = block_map.get(c.get("derivedResourceId"), {})
                network.append({**fields(a, "id", "name", "siteId", "tenantId", "status"),
                                "tenant": orgs.get(a.get("tenantId"), a.get("tenantId")),
                                "parentRange": cidr(block_map.get(c.get("resourceTypeId"), c.get("ipBlock") or {})),
                                "tenantRange": cidr(block), "blockStatus": block.get("status"),
                                "derivedBlockId": c.get("derivedResourceId")})
        output = []
        for site, allocs, site_vpcs in self.groups(network, vpcs):
            vr = []
            for v in site_vpcs:
                vr.append({**fields(v, "id", "name", "tenantId", "status", "networkVirtualizationType"),
                           "tenant": orgs.get(v.get("tenantId"), v.get("tenantId")),
                           "managerLabels": fields(v.get("labels") or {}, "managed_by", "org_id"),
                           "ranges": [{**fields(p, "id", "name", "status"), "cidr": cidr(p)}
                                      for p in prefixes + subnets if p.get("vpcId") == v.get("id")]})
            output.append({"site": site["name"], "networkAllocations": sample(allocs, 100), "vpcs": sample(vr, 100)})
        return {"networkAllocationCount": len({a["id"] for a in network if a.get("id")}),
                "networkConstraintCount": len(network), "vpcCount": len(vpcs),
                "tenantAccounts": [fields(t, "tenantId", "tenantOrg", "status") for t in tenants], "bySite": output}

    def capacity(self):
        machines, types, allocations = [self.rows(r) for r in ("machines", "instance-types", "allocations")]
        tenants, orgs = self.tenant_rows()
        output = []
        for site, ms, ts, allocs in self.groups(machines, types, allocations):
            summaries = []
            type_ids = list(dict.fromkeys([t.get("id") for t in ts] + [m.get("instanceTypeId") for m in ms if m.get("instanceTypeId")]))
            by_id = {t["id"]: t for t in ts}
            for tid in type_ids:
                group = [m for m in ms if m.get("instanceTypeId") == tid]
                grants = [{"allocation": a.get("name"), "tenant": orgs.get(a.get("tenantId"), a.get("tenantId")), "status": a.get("status"),
                           **fields(c, "constraintType", "constraintValue")} for a in allocs
                          for c in a.get("allocationConstraints") or []
                          if tid and c.get("resourceType") == "InstanceType" and c.get("resourceTypeId") == tid]
                summaries.append({"type": by_id.get(tid, {}).get("name", "unassigned" if tid is None else tid),
                                  "typeId": tid,
                                  "typeStatus": by_id.get(tid, {}).get("status"), "machineCount": len(group),
                                  "machineStatus": counts(group),
                                  "hostingInstances": sum(bool(m.get("instanceId")) for m in group),
                                  "usableByTenant": sum(m.get("isUsableByTenant") is True for m in group),
                                  "computeGrants": grants,
                                  "machines": sample([fields(m, "id", "hostname", "status", "isUsableByTenant") for m in group], 2)})
            untyped = [m for m in ms if not m.get("instanceTypeId")]
            output.append({"site": site["name"], "machineCount": len(ms), "machineStatus": counts(ms),
                           "instanceTypeCount": len(ts), "hostingInstances": sum(bool(m.get("instanceId")) for m in ms),
                           "types": summaries, "untypedMachines": {"count": len(untyped), "status": counts(untyped),
                           "usableByTenant": sum(m.get("isUsableByTenant") is True for m in untyped)}})
        return {"machineCount": len(machines), "machineStatus": counts(machines),
                "tenantAccounts": [fields(t, "tenantOrg", "status") for t in tenants],
                "instanceTypeCount": len(types),
                "typedMachineCount": sum(bool(m.get("instanceTypeId")) for m in machines),
                "untypedMachineCount": sum(not m.get("instanceTypeId") for m in machines),
                "computeGrantCount": sum(c.get("resourceType") == "InstanceType" for a in allocations for c in a.get("allocationConstraints") or []),
                "bySite": output}

    def vms(self):
        vms = self.service("vmaas", "compute-provisioning", "/v1/virtual-instances")
        images = self.service("vmaas", "vm-images", "/v1/vm-images")
        types = self.service("launchlayer", "settings", "/v1/settings/instance-types")
        vm_types = [t for t in types if t.get("computeForm") == "vm"]
        return {"virtualInstanceCount": len(vms), "imageCount": len(images),
                "vmTypeCount": len(vm_types), "otherComputeTypeCount": len(types) - len(vm_types),
                "virtualInstances": sample([fields(v, "instance_id", "instance_type", "phase", "conditions",
                                                  "node_name", "kubevirt_namespace", "kubevirt_vm_name", "vm_profile", "vpc_id") for v in vms], 100),
                "images": sample([fields(i, "name", "status", "spec") for i in images]),
                "vmTypes": vm_types,
                "scopeNote": "VM services keep their saved scope; NICo site selection does not filter virtual instances.",
                "inventoryMeaning": "virtualInstances are deployed VMs. vmTypes are configured types, which can exist with no deployed VMs. Zero virtual instances means there are no per-instance provisioning states or readiness conditions to list; report configured VM types separately."}

    def quotas(self):
        tenants = self.service("launchlayer", "tenant-mgmt", "/v1/tenants")
        coverage = next(c for c in self.coverage if c["source"] == "tenant-mgmt")
        rows = []
        for tenant in tenants:
            row = fields(tenant, "org_id", "org_name", "enabled", "status", "max_ib_partitions", "max_storage_size_gb")
            grants = tenant.get("max_instance_grant")
            row["instanceLimits"] = [{"maximumInstances": g.get("max_allocated"),
                                      "sharedAcrossInstanceTypes": g.get("instance_types")} for g in grants] if isinstance(grants, list) else None
            rows.append(row)
        return {"serviceScope": fields(coverage, "source", "scope", "query"),
                "limitMeaning": "Configured maximum instance counts, not allocated/current usage or remaining headroom.",
                "tenants": sample(rows, 100)}

    def ingestion(self):
        machines = self.rows("machines")
        output = []
        for site in self.site_rows:
            expected = self.rows("expected-machines", site["id"])
            ms = [m for m in machines if m.get("siteId") == site["id"]]
            by_id = {m["id"]: m for m in ms}
            serials = defaultdict(list)
            for m in ms:
                if m.get("serialNumber"):
                    serials[m["serialNumber"]].append(m)
            results, matched = [], set()
            for e in expected:
                m = by_id.get(e.get("machineId"))
                basis = "machineId"
                if not m:
                    candidates = serials.get(e.get("chassisSerialNumber"), [])
                    m = candidates[0] if len(candidates) == 1 else None
                    basis = "unique chassis serial" if m else "no unique visible match"
                if m:
                    matched.add(m["id"])
                state = status(m) if m else "unmatched"
                category = ("ready" if state == "Ready" else "inUse" if state == "InUse" else
                            "error" if state.lower() in ERROR_STATES else "progressing" if state.lower() in BRINGUP_STATES else
                            "unmatched" if not m else "other")
                results.append({"registration": e.get("name") or e.get("id"), "serial": e.get("chassisSerialNumber"),
                                "machineId": m.get("id") if m else e.get("machineId"), "matchBasis": basis,
                                "status": state, "category": category})
            exceptions = [r for r in results if r["category"] not in ("ready", "inUse")]
            state_counts = Counter(r["category"] for r in results)
            output.append({"site": site["name"], "registered": len(expected),
                           "registrationStates": {key: state_counts[key] for key in ("ready", "inUse", "progressing", "error", "unmatched", "other")},
                           "discoveredMachineCount": len(ms), "matchedRegistrationCount": len(expected) - state_counts["unmatched"],
                           "tenantUsableCount": sum(m.get("isUsableByTenant") is True for m in ms),
                           "exceptions": sample(exceptions, 100),
                           "discoveredWithoutMatchedRegistration": len(ms) - len(matched)})
        return {"bySite": output, "matchingNote": "Matches use site plus machineId, then unique chassis serial. Unmatched is not proof of physical absence; check coverage."}

    def maintenance(self):
        machines, instances = self.rows("machines"), self.rows("instances")
        _, orgs = self.tenant_rows()
        by_id = {m.get("id"): m for m in machines}
        hosted = []
        for i in instances:
            m = by_id.get(i.get("machineId"), {})
            hosted.append({"instance": i.get("name") or i.get("id"), "instanceId": i.get("id"),
                           "instanceStatus": i.get("status"), "machineId": i.get("machineId"), "machineStatus": m.get("status"),
                           "machine": m.get("hostname") or i.get("machineId"),
                           "siteId": i.get("siteId"), "tenantId": i.get("tenantId"),
                           "tenant": orgs.get(i.get("tenantId"), (m.get("tenant") or {}).get("org"))})
        linked = {i.get("machineId") for i in instances}
        occupied = {m["id"] for m in machines if m.get("instanceId")} | {i["machineId"] for i in instances if i.get("machineId")}
        return {"occupiedMachineCount": len(occupied),
                "hostedInstances": sample(hosted, 100),
                "machinesWithUnresolvedInstance": sample([machine_row(m) for m in machines if m.get("instanceId") and m["id"] not in linked])}

    def health(self, machines=None, instances=None):
        machines = self.rows("machines") if machines is None else machines
        instances = self.rows("instances") if instances is None else instances
        return {"machineCount": len(machines), "instanceCount": len(instances),
                "machineStatus": counts(machines), "instanceStatus": counts(instances),
                "bySite": [{"site": s["name"], "machineCount": len(ms), "instanceCount": len(ins),
                            "machineStatus": counts(ms), "instanceStatus": counts(ins),
                            "machineHealth": health_summary(ms)} for s, ms, ins in self.groups(machines, instances)]}

    def diagnostic(self, row, kind):
        history_report = self.nico(f"{kind}/{row['id']}/status-history")
        history = history_report["data"]
        result = {"kind": kind, "resource": machine_row(row) if kind == "machine" else fields(row, "id", "name", "siteId", "machineId", "status"),
                  "historyNewestFirst": sample(sorted(history, key=timestamp, reverse=True), 30),
                  "recordedErrorTransitions": sum(status(r).lower() in ERROR_STATES for r in history) if history_report.get("complete") else None}
        if kind == "machine":
            result["health"] = {"machineId": row["id"], "scope": "selected machine only",
                                **health_summary([row])}
            if result["health"]["missingHealth"]:
                result["health"]["summary"] = "Selected machine health is unavailable."
            else:
                result["health"]["summary"] = f"Selected machine reports {len(row['health']['alerts'])} health alerts."
                if result["health"]["healthWithoutTimestamp"]:
                    result["health"]["summary"] += " No observation timestamp is reported, so health freshness is unknown."
            result["latestRecordedStage"] = fields(max(history, key=timestamp), "status", "message", "created") if history else None
        return result

    def bringup(self):
        machines = self.rows("machines")
        candidates = [m for m in machines if status(m).lower() in BRINGUP_STATES]
        if not machines:
            return {"selected": None, "machineStatus": counts(machines)}
        chosen = max(candidates or machines, key=timestamp)
        return {"machineStatus": counts(machines), "inProgress": len(candidates),
                "selection": "most recently created in-progress machine" if candidates else "most recently created machine; no active bring-up in collected inventory",
                "selected": self.diagnostic(chosen, "machine")}

    def failures(self):
        machines, instances = self.rows("machines"), self.rows("instances")
        failing = [(r, kind) for kind, rows in (("machine", machines), ("instance", instances))
                   for r in rows if status(r).lower() in ERROR_STATES]
        result = {"machineCount": len(machines), "instanceCount": len(instances),
                  "machineStatus": counts(machines), "instanceStatus": counts(instances),
                  "currentErrorCount": len(failing),
                  "bySite": [{"site": s["name"], "machineCount": len(ms), "instanceCount": len(ins),
                              "machineStatus": counts(ms), "instanceStatus": counts(ins)}
                             for s, ms, ins in self.groups(machines, instances)]}
        # No historical investigation when the requested current failure does not exist.
        result["selected"] = self.diagnostic(*failing[0]) if failing else None
        return result

    def run(self, topic):
        started = time.monotonic()
        service_only = topic in ("vms", "quotas")
        if not service_only:
            self.resolve_sites()
        data = getattr(self, topic)()
        guide_path = Path(__file__).parents[1] / "skills/nico/references/inspection-guides.json"
        guide = json.loads(guide_path.read_text())[topic]
        guide["workflow"][0] += f" [{guide['sourceTitle']}]({guide['references'][0]})"
        # Keep editorial audit notes in the maintained guide, outside answer context.
        guide = {key: guide[key] for key in ("workflow", "references", "presentation")}
        complete = all(c["complete"] for c in self.coverage)
        response_format = "Use the supplied workflow bullets with their embedded Markdown links as part 1. Part 2 is Live data: only requested facts. Stop at the last data row or bullet. Do not add a source footer or repeat table facts."
        if (topic == "failures" and complete and data["currentErrorCount"] == 0
                and "unknown" not in data["machineStatus"] and "unknown" not in data["instanceStatus"]):
            machine_states = ", ".join(f"{n} {state}" for state, n in data["machineStatus"].items()) or "none"
            instance_states = ", ".join(f"{n} {state}" for state, n in data["instanceStatus"].items()) or "none"
            guide["liveSummary"] = (f"No current Error/Failed resources in the inspected inventory: "
                                    f"{data['machineCount']} machine{'s' if data['machineCount'] != 1 else ''} ({machine_states}); "
                                    f"{data['instanceCount']} instance{'s' if data['instanceCount'] != 1 else ''} ({instance_states}).")
            guide["presentation"] = "Use liveSummary as the complete Live data bullet. It confirms current states without making a claim about historical records."
            response_format = ("Output the supplied workflow bullets with their embedded links, then end with exactly:\n\n"
                               "**Live data**\n\n- " + guide["liveSummary"])
        observation = fields(self.reader.observation(), "observedAt", "target", "visibility", "presentation")
        if service_only:
            # NICo's organization and sites are not the identity/scope of DSX
            # service tenants or VMs. Do not attach unrelated provider inventory.
            observation = fields(observation, "observedAt", "visibility")
            observation["target"] = {"connection": self.connection, "services": [
                fields(c, "source", "scope", "query") for c in self.coverage]}
        return {"topic": topic, "observation": observation,
                **({} if service_only else {"sites": self.site_rows}),
                "complete": complete, "coverage": self.coverage,
                "data": data, "guidance": guide, "elapsedMs": round((time.monotonic() - started) * 1000),
                "interpretation": "Use task-specific counts in data. Coverage counts describe raw source collections. Qualify incomplete reads or omitted requested rows; never infer absence from partial data.",
                "responseBudget": {"proseWords": 350 if topic == "bringup" else 180,
                                   "format": response_format}}


def inspect(reader, connection, topic, site=None):
    return Inspector(reader, connection, site).run(topic)
