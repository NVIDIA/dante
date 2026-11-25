# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Focused reads preserve scope, identity joins, coverage and diagnostic bounds."""

import copy
import json
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, patch
from urllib.parse import urlsplit

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
from dsx_inspect import Inspector, health_summary
from nico_read import ReadError
from dsx_service_read import ServiceReader


class Fixture:
    def __init__(self, **data):
        self.data = {"site": [{"id": "site-a", "name": "A", "status": "Registered"}], **data}
        self.calls = []
        self.partial = set()

    def observation(self):
        return {"presentation": {"site_hardware": {"site-a": "simulated"}}}

    def rest(self, path, query=None, all_pages=False):
        self.calls.append((path, query or {}, all_pages))
        rows = copy.deepcopy(self.data.get(path, []))
        if query and query.get("siteId"):
            rows = [r for r in rows if r.get("siteId") == query["siteId"]]
        if isinstance(rows, Exception):
            raise rows
        return {"data": rows, "complete": path not in self.partial, "pages": 1}


def machine(i, **extra):
    return {"id": f"machine-{i}", "siteId": "site-a", "status": "Ready", "instanceTypeId": None,
            "health": {"alerts": [], "observedAt": "2026-10-01T00:00:00Z"}, **extra}


class InspectionTests(unittest.TestCase):
    def run_topic(self, fixture, topic, **kwargs):
        return Inspector(fixture, "test", **kwargs).run(topic)

    def test_service_errors_survive_the_real_reader_and_inspection_layers(self):
        profile = {"base_url": "http://127.0.0.1:12345", "scope": "deployment", "auth": {"type": "none"}}
        for topic in ("quotas", "vms"):
            for error in ("Network request failed; response details withheld", "HTTP 403", "HTTP 503"):
                with self.subTest(topic=topic, error=error), patch("dsx_service_read.http_get", side_effect=ReadError(error)):
                    report = self.run_topic(Fixture(), topic, service_factory=lambda product, service:
                                            ServiceReader(product, "test", service, profile))
                self.assertFalse(report["complete"])
                failed = [c for c in report["coverage"] if c["source"] != "nico"]
                self.assertTrue(failed)
                self.assertTrue(all(c["error"] == error and c["collectedRows"] == 0 for c in failed))

    def test_missing_error_data_does_not_overwrite_the_original_failure(self):
        reader = Mock()
        reader.read.return_value = {"complete": False, "scope": "deployment", "error": "HTTP 401"}
        report = self.run_topic(Fixture(), "quotas", service_factory=lambda *_: reader)
        self.assertEqual(report["coverage"][-1]["error"], "HTTP 401")
        self.assertEqual(report["data"]["tenants"]["rows"], [])

    def test_counts_and_alerts_include_rows_beyond_sample_and_reuse_reads(self):
        rows = [machine(i) for i in range(35)]
        rows[-1].update(status="Error", health={"alerts": [{"id": "fault"}]})
        fixture = Fixture(machine=rows, instance=[])
        report = self.run_topic(fixture, "health")
        health = report["data"]["bySite"][0]
        self.assertEqual(health["machineStatus"], {"Ready": 34, "Error": 1})
        self.assertEqual(health["machineHealth"]["machinesWithAlerts"], 1)
        self.assertEqual(health["machineHealth"]["issues"]["rows"][0]["id"], "machine-34")
        self.assertEqual(len(fixture.calls), 3)
        self.assertEqual(report["sites"][0]["hardware"], "simulated")

    def test_no_current_failure_means_no_history_or_health_endpoint_calls(self):
        fixture = Fixture(machine=[machine(1, statusHistory=[{"status": "Error"}])], instance=[])
        report = self.run_topic(fixture, "failures")
        self.assertTrue(report["complete"])
        self.assertEqual(report["data"]["currentErrorCount"], 0)
        self.assertIsNone(report["data"]["selected"])
        self.assertNotIn("machineHealth", report["data"]["bySite"][0])
        self.assertIn("1 machine (1 Ready)", report["guidance"]["liveSummary"])
        self.assertEqual([c[0] for c in fixture.calls], ["site", "machine", "instance"])

    def test_partial_empty_inventory_does_not_establish_no_failures(self):
        fixture = Fixture(machine=[], instance=[])
        fixture.partial.add("machine")
        report = self.run_topic(fixture, "failures")
        self.assertFalse(report["complete"])
        self.assertNotIn("liveSummary", report["guidance"])
        self.assertFalse(next(c for c in report["coverage"] if c["path"] == "machine")["complete"])

    def test_missing_resource_state_does_not_produce_a_no_failure_summary(self):
        report = self.run_topic(Fixture(machine=[machine(1, status=None)], instance=[]), "failures")
        self.assertEqual(report["data"]["machineStatus"], {"unknown": 1})
        self.assertNotIn("liveSummary", report["guidance"])

    def test_failure_selects_one_resource_and_keeps_failed_diagnostic_coverage(self):
        fixture = Fixture(machine=[machine(1, status="Error"), machine(2, status="Error")],
                          **{"machine/machine-1/status-history": ReadError("HTTP 403")})
        report = self.run_topic(fixture, "failures")
        self.assertFalse(report["complete"])
        self.assertEqual(report["data"]["currentErrorCount"], 2)
        self.assertEqual(report["data"]["selected"]["resource"]["id"], "machine-1")
        self.assertIsNone(report["data"]["selected"]["recordedErrorTransitions"])
        self.assertEqual(len(fixture.calls), 4)
        self.assertEqual(report["coverage"][-1]["error"], "HTTP 403")

    def test_bringup_prefers_active_then_recent_creation_not_updated_time(self):
        rows = [machine(1, created="2026-01-01T00:00:00Z", updated="2026-10-09T00:00:00Z"),
                machine(2, created="2026-10-01T00:00:00Z"),
                machine(3, status="Initializing", created="2026-09-01T00:00:00Z")]
        fixture = Fixture(machine=rows, **{"machine/machine-3/status-history": [
            {"status": "Initializing", "created": "2026-10-01T00:00:00Z"},
            {"status": "Pending", "created": "2026-09-01T00:00:00Z"}]})
        report = self.run_topic(fixture, "bringup")
        self.assertEqual(report["data"]["selected"]["resource"]["id"], "machine-3")
        self.assertEqual(report["data"]["selected"]["latestRecordedStage"]["status"], "Initializing")
        rows[-1]["status"] = "Ready"
        self.assertEqual(self.run_topic(fixture, "bringup")["data"]["selected"]["resource"]["id"], "machine-2")

    def test_history_error_transitions_do_not_count_current_health_alerts(self):
        fixture = Fixture(machine=[machine(1)], **{"machine/machine-1/status-history": [
            {"status": "Error", "created": "2026-10-01T00:00:00Z"},
            {"status": "Ready", "created": "2026-10-01T00:01:00Z"},
            {"status": "Error", "created": "2026-10-01T00:02:00Z"}]})
        selected = self.run_topic(fixture, "bringup")["data"]["selected"]
        self.assertEqual(selected["recordedErrorTransitions"], 2)
        self.assertEqual(selected["health"]["machinesWithAlerts"], 0)
        self.assertEqual(selected["health"]["scope"], "selected machine only")
        self.assertEqual(selected["health"]["machineId"], "machine-1")

    def test_selected_health_summary_preserves_missing_evidence_and_unknown_freshness(self):
        for health, expected in ((None, "Selected machine health is unavailable."),
                                 ({"alerts": []}, "Selected machine reports 0 health alerts. No observation timestamp is reported, so health freshness is unknown.")):
            with self.subTest(health=health):
                selected = self.run_topic(Fixture(machine=[machine(1, health=health)]), "bringup")["data"]["selected"]
                self.assertEqual(selected["health"]["summary"], expected)

    def test_tenant_identity_is_not_account_id_and_unallocated_accounts_survive(self):
        fixture = Fixture(**{"tenant/account": [{"id": "account-a", "tenantId": "tenant-a", "tenantOrg": "OrgA"},
                                                {"id": "account-b", "tenantId": None, "tenantOrg": "OrgB", "status": "Invited"}],
                             "allocation": [{"tenantId": "tenant-a", "siteId": "site-a"},
                                            {"tenantId": None, "siteId": "site-a"}]})
        report = self.run_topic(fixture, "tenants")["data"]
        self.assertEqual(report["tenants"]["rows"][0]["allocationsBySite"], [{"site": "A", "count": 1}])
        self.assertEqual(report["tenants"]["rows"][1]["allocationsBySite"], [])
        self.assertEqual(report["unmatchedAllocations"]["total"], 1)

    def test_network_kind_and_ranges_come_from_constraints_and_actual_block(self):
        fixture = Fixture(**{"allocation": [{"name": "compute-looking-name", "siteId": "site-a", "tenantId": "t",
                                             "allocationConstraints": [{"resourceType": "IPBlock", "resourceTypeId": "parent", "derivedResourceId": "child"}]}],
                             "ipblock": [{"id": "parent", "prefix": "10.0.0.0", "prefixLength": 16},
                                         {"id": "child", "prefix": "10.0.1.0/24", "prefixLength": 24, "status": "Ready"}]})
        data = self.run_topic(fixture, "network")["data"]["bySite"][0]
        allocation = data["networkAllocations"]["rows"][0]
        self.assertEqual(allocation["parentRange"], "10.0.0.0/16")
        self.assertEqual(allocation["tenantRange"], "10.0.1.0/24")
        self.assertEqual(len([c for c in fixture.calls if c[0] == "allocation"]), 1)
        self.assertFalse(any(c[0].startswith("ipblock/") for c in fixture.calls))

    def test_capacity_counts_untyped_all_pages_and_excludes_network_grants(self):
        fixture = Fixture(machine=[machine(i) for i in range(40)], **{
            "instance/type": [{"id": "type-a", "name": "A", "siteId": "site-a"}],
            "allocation": [{"siteId": "site-a", "name": "misleading", "allocationConstraints": [
                {"resourceType": "IPBlock", "resourceTypeId": "type-a", "constraintValue": 29}]}]})
        site = self.run_topic(fixture, "capacity")["data"]["bySite"][0]
        types = site["types"]
        self.assertEqual(types[0]["machineCount"], 0)
        self.assertEqual(types[0]["computeGrants"], [])
        self.assertEqual(len(types), 1)
        self.assertEqual(site["untypedMachines"]["count"], 40)
        self.assertEqual(site["untypedMachines"]["status"], {"Ready": 40})

    def test_equal_counts_do_not_prove_ingestion_and_serial_match_is_site_scoped(self):
        fixture = Fixture(machine=[machine(1, serialNumber="S1"), machine(2, serialNumber="S2")], **{
            "expected-machine": [{"siteId": "site-a", "name": "registered-one", "chassisSerialNumber": "S1"},
                                 {"siteId": "site-a", "name": "registered-other", "chassisSerialNumber": "S3"}]})
        data = self.run_topic(fixture, "ingestion")["data"]["bySite"][0]
        self.assertEqual(data["registrationStates"]["ready"], 1)
        self.assertEqual(data["registrationStates"]["unmatched"], 1)
        self.assertEqual(data["registrationStates"]["progressing"], 0)
        self.assertEqual(data["matchedRegistrationCount"], 1)
        self.assertEqual(data["discoveredWithoutMatchedRegistration"], 1)
        self.assertEqual(fixture.calls[-1], ("expected-machine", {"siteId": "site-a"}, True))
        self.assertNotIn("registeredMachines", data)
        self.assertEqual(data["exceptions"]["rows"][0]["serial"], "S3")

    def test_inspection_keeps_observed_scope_without_inventing_hardware_labels(self):
        fixture = Fixture()
        fixture.observation = lambda: {"observedAt": "2026-10-09T00:00:00Z",
                                       "target": {"organization": "test-org"}, "presentation": {},
                                       "hardwareBasis": "saved operator declaration; unknown for unlisted sites"}
        report = self.run_topic(fixture, "health")
        self.assertEqual(report["observation"]["target"]["organization"], "test-org")
        self.assertEqual(report["observation"]["observedAt"], "2026-10-09T00:00:00Z")
        self.assertNotIn("hardware", report["sites"][0])
        self.assertNotIn("hardwareBasis", report["observation"])

    def test_missing_health_and_undated_empty_alerts_are_not_fresh_health(self):
        result = health_summary([machine(1, health=None), machine(2, health={}), machine(3, health={"alerts": []})])
        self.assertEqual(result["missingHealth"], 2)
        self.assertEqual(result["healthWithoutTimestamp"], 1)
        self.assertEqual(result["machinesWithAlerts"], 0)

    def test_maintenance_keeps_occupied_and_unresolved_workload_relationships(self):
        fixture = Fixture(machine=[machine(1, instanceId="i1", status="InUse"),
                                   machine(2, instanceId="i2", status="InUse"), machine(3)],
                          instance=[{"id": "i1", "name": "worker", "machineId": "machine-1",
                                     "tenantId": "tenant-a", "siteId": "site-a", "status": "Ready"}],
                          **{"tenant/account": [{"tenantId": "tenant-a", "tenantOrg": "org-a"}]})
        data = self.run_topic(fixture, "maintenance")["data"]
        self.assertEqual(data["occupiedMachineCount"], 2)
        self.assertEqual(data["hostedInstances"]["rows"][0]["tenant"], "org-a")
        self.assertEqual(data["machinesWithUnresolvedInstance"]["rows"][0]["id"], "machine-2")

    def test_service_projection_retains_quota_pools_and_vm_conditions(self):
        fixtures = {"tenant-mgmt": [{"org_id": "a", "enabled": False, "max_instance_grant": [
            {"instance_types": ["a", "b"], "max_allocated": 4}]}], "compute-provisioning": [
                {"instance_id": "vm-1", "instance_type": "vm-type", "phase": "PENDING",
                 "conditions": [{"type": "Ready", "status": "False", "reason": "ImageMissing"}]}],
                    "vm-images": [], "settings": [{"name": "vm-type", "computeForm": "vm"},
                                                   {"name": "host", "computeForm": "baremetal-host"}]}
        def service(product, name):
            reader = Mock()
            reader.read.return_value = {"data": fixtures[name], "complete": True, "scope": "deployment"}
            return reader
        quotas = self.run_topic(Fixture(), "quotas", service_factory=service)["data"]
        self.assertEqual(quotas["tenants"]["rows"][0]["instanceLimits"][0],
                         {"maximumInstances": 4, "sharedAcrossInstanceTypes": ["a", "b"]})
        data = self.run_topic(Fixture(), "vms", service_factory=service)["data"]
        self.assertEqual(data["vmTypeCount"], 1)
        self.assertEqual(data["otherComputeTypeCount"], 1)
        vms = data["virtualInstances"]["rows"]
        self.assertEqual(vms[0]["conditions"][0]["reason"], "ImageMissing")
        self.assertEqual(vms[0]["instance_id"], "vm-1")
        self.assertEqual(vms[0]["phase"], "PENDING")

    def test_service_reports_do_not_inherit_nico_organization_or_query_sites(self):
        def service(product, name):
            reader = Mock()
            reader.read.return_value = {"data": [], "complete": True, "scope": "deployment"}
            return reader
        for topic in ("vms", "quotas"):
            with self.subTest(topic=topic):
                fixture = Fixture()
                fixture.rest = Mock(side_effect=ReadError("NICo is unavailable"))
                fixture.observation = lambda: {"observedAt": "2026-10-12T00:00:00Z",
                    "target": {"organization": "unrelated-provider"},
                    "presentation": {"site_hardware": {"site-a": "unrelated hardware"}}}
                report = self.run_topic(fixture, topic, site="unrelated-site", service_factory=service)
                self.assertTrue(report["complete"])
                fixture.rest.assert_not_called()
                self.assertNotIn("sites", report)
                self.assertNotIn("presentation", report["observation"])
                self.assertNotIn("organization", report["observation"]["target"])
                self.assertTrue(all(s["scope"] == "deployment" for s in report["observation"]["target"]["services"]))
                self.assertTrue(all(c["source"] != "nico" for c in report["coverage"]))

    def test_named_site_resolves_once_and_ambiguous_name_is_rejected(self):
        fixture = Fixture(machine=[machine(1)])
        report = self.run_topic(fixture, "health", site="A")
        self.assertTrue(report["complete"])
        self.assertIn(("machine", {"siteId": "site-a"}, True), fixture.calls)
        fixture.data["site"].append({"id": "site-b", "name": "A"})
        with self.assertRaises(ReadError):
            self.run_topic(fixture, "health", site="A")

    def test_all_topics_supply_public_documentation_without_local_citations(self):
        guides = json.loads((Path(__file__).parents[1] / "skills/nico/references/inspection-guides.json").read_text())
        for topic, guide in guides.items():
            with self.subTest(topic=topic):
                self.assertTrue(guide["references"])
                for ref in guide["references"]:
                    url = urlsplit(ref)
                    self.assertEqual((url.scheme, url.netloc), ("https", "docs.nvidia.com"))
                    self.assertFalse(url.path.endswith((".md", ".yaml", ".json")), ref)
        report = self.run_topic(Fixture(), "health")
        self.assertEqual(report["guidance"]["references"], guides["health"]["references"])
        self.assertIsInstance(report["guidance"]["workflow"], list)
        self.assertTrue(all(isinstance(step, str) and step for step in report["guidance"]["workflow"]))
        self.assertNotIn("interpretation", report["guidance"])
        self.assertNotIn("credentials", json.dumps(report["observation"]))

    def test_current_totals_keep_machines_instances_and_types_separate(self):
        fixture = Fixture(machine=[machine(1), machine(2)], instance=[{"id": "instance-1", "siteId": "site-a", "status": "Ready"}])
        data = self.run_topic(fixture, "failures")["data"]
        self.assertEqual(data["machineCount"], 2)
        self.assertEqual(data["instanceCount"], 1)
        self.assertEqual(data["machineStatus"], {"Ready": 2})
        self.assertEqual(data["bySite"][0]["machineCount"], 2)
        data = self.run_topic(fixture, "capacity")["data"]
        self.assertEqual((data["typedMachineCount"], data["untypedMachineCount"]), (0, 2))

    def test_same_named_types_and_occupancy_stay_at_their_actual_sites(self):
        fixture = Fixture(site=[{"id": "site-a", "name": "A"}, {"id": "site-b", "name": "B"}],
                          machine=[machine(1, instanceTypeId="type-1", instanceId="i-1", status="InUse"),
                                   machine(2, instanceTypeId="type-2", instanceId="i-2", status="InUse"),
                                   machine(3, siteId="site-b", instanceTypeId="type-3"),
                                   machine(4, siteId="site-b")], **{
            "instance/type": [{"id": "type-1", "name": "baseline", "siteId": "site-a"},
                              {"id": "type-2", "name": "same-name", "siteId": "site-a"},
                              {"id": "type-3", "name": "same-name", "siteId": "site-b"}]})
        data = self.run_topic(fixture, "capacity")["data"]
        self.assertEqual(data["instanceTypeCount"], 3)
        a, b = data["bySite"]
        self.assertEqual((a["instanceTypeCount"], b["instanceTypeCount"]), (2, 1))
        self.assertEqual((a["hostingInstances"], b["hostingInstances"]), (2, 0))
        self.assertEqual(a["machineStatus"], {"InUse": 2})
        self.assertEqual(b["machineStatus"], {"Ready": 2})
        self.assertEqual(b["untypedMachines"]["count"], 1)

    def test_failed_service_keeps_other_service_evidence_and_marks_incomplete(self):
        def service(product, name):
            if name == "vm-images":
                raise ReadError("Requested service is not configured in the selected connection")
            reader = Mock()
            reader.read.return_value = {"data": [], "complete": True}
            return reader
        report = self.run_topic(Fixture(), "vms", service_factory=service)
        self.assertFalse(report["complete"])
        failed = [r for r in report["coverage"] if not r["complete"]]
        self.assertEqual(len(failed), 1)
        self.assertEqual(failed[0]["source"], "vm-images")
        self.assertEqual(report["data"]["virtualInstanceCount"], 0)

    def test_site_mismatch_and_malformed_responses_cannot_be_complete(self):
        fixture = Fixture()
        inspector = Inspector(fixture, "test")
        result = inspector.collect("nico", "machine", {"siteId": "site-a"}, True,
                                   lambda: {"data": [machine(1, siteId="site-b")], "complete": True})
        self.assertFalse(result["complete"])
        self.assertEqual(result["data"], [])
        result = inspector.collect("nico", "instance", {}, True,
                                   lambda: {"data": {"unexpected": "shape"}, "complete": True})
        self.assertFalse(result["complete"])


if __name__ == "__main__":
    unittest.main()
