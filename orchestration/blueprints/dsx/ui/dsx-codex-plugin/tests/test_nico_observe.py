# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Outcome tests use explicit synthetic observations, never saved connections."""

import copy
from contextlib import redirect_stderr, redirect_stdout
import io
import json
from pathlib import Path
import stat
import sys
import tempfile
import unittest
from unittest import mock

sys.path.insert(0, str(Path(__file__).parents[1] / "scripts"))
import nico_observe as observe


FIXTURE = Path(__file__).parent / "fixtures/observe/ready-instance.json"
SITE = "00000000-0000-4000-8000-000000000001"
INSTANCE = "00000000-0000-4000-8000-000000000002"
VPC = "00000000-0000-4000-8000-000000000003"
OTHER = "11111111-1111-4111-8111-111111111111"
NOW = "2026-09-16T12:05:00Z"


class ObservationTests(unittest.TestCase):
    def setUp(self):
        self.fixture = json.loads(FIXTURE.read_text())
        self.target = self.fixture["target"]
        self.source = {"mode": "fixture", "scenario": self.fixture["scenario"]}

    def reader(self):
        return observe.FixtureReader(self.fixture)

    def snapshot(self):
        return observe.snapshot(self.reader(), self.target, self.source, SITE, NOW)

    def diagnosis(self):
        return observe.diagnose(self.reader(), self.target, self.source, INSTANCE, NOW)

    def preflight(self, *, core=None, source=None, hardware="simulated", require_boot=True):
        return observe.preflight(self.reader(), self.target, source or self.source, SITE, "FNN", INSTANCE,
                                 core, require_boot, hardware, NOW)

    def core_evidence(self, source="fixture"):
        return {"schemaVersion": 1, "source": source, "target": self.target | {"siteId": SITE},
                "observedAt": "2026-09-16T12:04:00Z", "fnnConfigured": True,
                "evidenceRef": "/tmp/sanitized-core-observation.json"}

    def checks(self, doc):
        return {item["name"]: item for item in doc["checks"]}

    def test_snapshot_is_bounded_and_scoped_using_one_reader(self):
        reader = self.reader()
        doc = observe.snapshot(reader, self.target, self.source, SITE, NOW)
        self.assertEqual(8, len(reader.calls))
        self.assertEqual(6, sum(call[1] == {"siteId": SITE} and call[2] for call in reader.calls))
        self.assertTrue(all(item["state"] == "complete" for item in doc["coverage"]))
        self.assertEqual({"InUse": 1}, doc["summary"]["counts"]["machine"])
        self.assertEqual("fixture", doc["source"]["mode"])

    def test_partial_inventory_keeps_evidence_without_claiming_absence(self):
        self.fixture["responses"]["machine"]["complete"] = False
        doc = self.snapshot()
        self.assertEqual(1, len(doc["resources"]["machine"]))
        self.assertEqual("partial", next(item for item in doc["coverage"] if item["resourceType"] == "machine")["state"])
        self.assertEqual("pending", doc["summary"]["outcome"])

    def test_failure_of_one_collection_does_not_discard_other_evidence(self):
        self.fixture["responses"]["instance"] = {"httpStatus": 403}
        doc = self.snapshot()
        self.assertEqual(1, len(doc["resources"]["machine"]))
        self.assertIn("read-unavailable", {item["code"] for item in doc["findings"]})
        self.assertEqual("unavailable", next(item for item in doc["coverage"] if item["path"] == "instance")["state"])

    def test_diagnosis_follows_exact_dependencies_and_keeps_boot_distinct(self):
        doc = self.diagnosis()
        self.assertEqual(VPC, doc["resources"]["vpc"][0]["id"])
        self.assertEqual(1, len(doc["resources"]["vpc-prefix"]))
        self.assertTrue(doc["boot"]["instanceReady"])
        self.assertTrue(doc["boot"]["bootCompletedObserved"])
        self.assertFalse(doc["boot"]["workloadVerified"])
        self.fixture["responses"]["instance/" + INSTANCE + "/status-history"]["data"].pop()
        doc = self.diagnosis()
        self.assertIn("boot-confirmation-pending", {item["code"] for item in doc["findings"]})
        self.assertFalse(doc["boot"]["bootCompletedObserved"])

    def test_pending_dependency_is_named_without_mutation_or_recreation(self):
        self.fixture["responses"]["vpc/" + VPC]["data"]["status"] = "Pending"
        doc = self.diagnosis()
        finding = next(item for item in doc["findings"] if item["code"] == "dependency-not-ready")
        self.assertEqual(VPC, finding["resourceId"])
        self.assertEqual("vpc", finding["resourceType"])
        self.assertEqual("pending", doc["summary"]["outcome"])

    def test_mismatched_dependency_identity_is_not_accepted(self):
        self.fixture["responses"]["vpc/" + VPC]["data"]["id"] = OTHER
        doc = self.diagnosis()
        self.assertEqual([], doc["resources"]["vpc"])
        self.assertEqual("partial", next(item for item in doc["coverage"] if item["resourceType"] == "vpc")["state"])

    def test_mismatched_dependency_tenant_is_an_issue(self):
        self.fixture["responses"]["vpc/" + VPC]["data"]["tenantId"] = OTHER
        doc = self.diagnosis()
        self.assertIn("dependency-tenant-mismatch", {item["code"] for item in doc["findings"]})
        self.assertEqual("issues", doc["summary"]["outcome"])

    def test_preflight_requires_vpc_and_assigned_machine_ownership(self):
        original = copy.deepcopy(self.fixture)
        machine_path = next(path for path in self.fixture["responses"] if path.startswith("machine/"))
        for path, owner, outcome in (("vpc/" + VPC, None, "pending"), (machine_path, None, "pending"),
                                     (machine_path, OTHER, "issues")):
            with self.subTest(path=path, owner=owner):
                self.fixture = copy.deepcopy(original)
                self.fixture["responses"][path]["data"]["tenantId"] = owner
                doc = self.preflight(core=self.core_evidence("live"), source={"mode": "live"}, hardware="physical")
                self.assertEqual(outcome, doc["summary"]["outcome"])
                code = "dependency-owner-unverified" if owner is None else "dependency-tenant-mismatch"
                self.assertIn(code, {item["code"] for item in doc["findings"]})

    def test_provider_owned_os_uses_verified_provider_identity(self):
        os_path = next(path for path in self.fixture["responses"] if path.startswith("operating-system/"))
        os = self.fixture["responses"][os_path]["data"]
        os.update(tenantId=None, infrastructureProviderId=OTHER)
        self.fixture["responses"]["instance/" + INSTANCE]["data"]["infrastructureProviderId"] = OTHER
        doc = self.preflight(core=self.core_evidence("live"), source={"mode": "live"}, hardware="physical")
        self.assertEqual("ready-within-checked-scope", doc["summary"]["outcome"])
        os["infrastructureProviderId"] = SITE
        self.assertIn("dependency-provider-mismatch", {item["code"] for item in self.diagnosis()["findings"]})

    def test_conflicting_machine_assignment_or_interface_error_blocks_preflight(self):
        original = copy.deepcopy(self.fixture)
        machine_path = next(path for path in self.fixture["responses"] if path.startswith("machine/"))
        self.fixture["responses"][machine_path]["data"]["instanceId"] = OTHER
        doc = self.preflight(core=self.core_evidence("live"), source={"mode": "live"}, hardware="physical")
        self.assertEqual("issues", doc["summary"]["outcome"])
        self.assertIn("machine-assignment-mismatch", {item["code"] for item in doc["findings"]})
        self.fixture = original
        self.fixture["responses"]["instance/" + INSTANCE]["data"]["interfaces"][0]["status"] = "Error"
        doc = self.preflight(core=self.core_evidence("live"), source={"mode": "live"}, hardware="physical")
        self.assertEqual("issues", doc["summary"]["outcome"])
        self.assertIn("interface-error", {item["code"] for item in doc["findings"]})

    def test_secondary_vpc_address_space_is_not_misdiagnosed(self):
        instance = self.fixture["responses"]["instance/" + INSTANCE]["data"]
        instance["secondaryVpcIds"] = [OTHER]
        prefix = next(value["data"] for path, value in self.fixture["responses"].items() if path.startswith("vpc-prefix/"))
        prefix["vpcId"] = OTHER
        self.assertNotIn("dependency-vpc-mismatch", {item["code"] for item in self.diagnosis()["findings"]})

    def test_used_secondary_vpc_is_read_and_verified_before_preflight_passes(self):
        instance = self.fixture["responses"]["instance/" + INSTANCE]["data"]
        instance["secondaryVpcIds"] = [OTHER]
        prefix = next(value["data"] for path, value in self.fixture["responses"].items() if path.startswith("vpc-prefix/"))
        prefix["vpcId"] = OTHER
        self.fixture["responses"]["vpc/" + OTHER] = {"complete": True, "data": {
            "id": OTHER, "siteId": SITE, "tenantId": instance["tenantId"], "status": "Ready", "networkVirtualizationType": "FNN"}}
        reader = self.reader()
        doc = observe.preflight(reader, self.target, {"mode": "live"}, SITE, "FNN", INSTANCE,
                                self.core_evidence("live"), True, "physical", NOW)
        self.assertIn("vpc/" + OTHER, [item[0] for item in reader.calls])
        self.assertEqual("ready-within-checked-scope", doc["summary"]["outcome"])
        for override, outcome in (({"status": "Error"}, "issues"), ({"tenantId": None}, "pending"),
                                  ({"siteId": OTHER}, "pending")):
            with self.subTest(override=override):
                original = self.fixture["responses"]["vpc/" + OTHER]["data"]
                self.fixture["responses"]["vpc/" + OTHER]["data"] = original | override
                doc = self.preflight(core=self.core_evidence("live"), source={"mode": "live"}, hardware="physical")
                self.assertEqual(outcome, doc["summary"]["outcome"])
                self.fixture["responses"]["vpc/" + OTHER]["data"] = original

    def test_direct_vpc_interface_retains_supported_upstream_selector(self):
        instance = self.fixture["responses"]["instance/" + INSTANCE]["data"]
        instance["interfaces"] = [{"id": OTHER, "vpcId": VPC, "status": "Ready"}]
        doc = self.preflight(core=self.core_evidence("live"), source={"mode": "live"}, hardware="physical")
        self.assertEqual("ready-within-checked-scope", doc["summary"]["outcome"])
        self.assertEqual(VPC, doc["resources"]["instance"][0]["interfaces"][0]["vpcId"])

    def test_deleting_address_space_prevents_ready_preflight(self):
        prefix = next(value["data"] for path, value in self.fixture["responses"].items() if path.startswith("vpc-prefix/"))
        prefix["status"] = "Deleting"
        doc = self.preflight(core=self.core_evidence("live"), source={"mode": "live"}, hardware="physical")
        self.assertEqual("issues", doc["summary"]["outcome"])
        self.assertIn("network-dependency-not-ready", {item["code"] for item in doc["findings"]})

    def test_sensitive_fields_and_arbitrary_status_messages_never_leave_reader(self):
        payload = json.dumps(self.diagnosis())
        for secret in ("fixture-boot-data-never-export", "fixture-userdata-never-export", "fixture-message-secret-never-export"):
            self.assertNotIn(secret, payload)
        self.assertNotIn("ipxeScript", payload)
        self.assertNotIn("userData", payload)

    def test_fnn_advertisement_without_core_observation_stays_pending(self):
        checks = self.checks(self.preflight())
        self.assertEqual("pass", checks["FNN advertised support"]["state"])
        self.assertEqual("pending", checks["Core FNN configuration"]["state"])

    def test_missing_core_config_is_a_concrete_issue(self):
        core = self.core_evidence()
        core["fnnConfigured"] = False
        doc = self.preflight(core=core)
        self.assertEqual("issue", self.checks(doc)["Core FNN configuration"]["state"])
        self.assertEqual("issues", doc["summary"]["outcome"])

    def test_stale_mismatched_or_future_core_observations_do_not_pass(self):
        variants = [dict(observedAt="2026-09-15T12:00:00Z"), dict(observedAt="2026-09-16T12:06:00Z"),
                    dict(source="live"), dict(target=self.target | {"siteId": OTHER}),
                    dict(fnnConfigured="true"), dict(evidenceRef="https://invalid/?token=secret")]
        for override in variants:
            with self.subTest(override=override):
                core = self.core_evidence() | override
                self.assertEqual("pending", self.checks(self.preflight(core=core))["Core FNN configuration"]["state"])

    def test_synthetic_rehearsal_cannot_be_a_live_or_physical_boot_pass(self):
        doc = self.preflight(core=self.core_evidence(), hardware="physical")
        checks = self.checks(doc)
        self.assertEqual("pending", checks["live NICo observations"]["state"])
        self.assertEqual("pending", checks["physical boot confirmation"]["state"])
        self.assertEqual("pending", doc["summary"]["outcome"])
        self.assertIn("Synthetic rehearsal", observe.markdown(doc))

    def test_live_preflight_ready_requires_exact_dependencies_and_boot_intent(self):
        source = {"mode": "live"}
        doc = self.preflight(core=self.core_evidence("live"), source=source, hardware="physical")
        self.assertEqual("ready-within-checked-scope", doc["summary"]["outcome"])
        self.fixture["responses"]["instance/" + INSTANCE]["data"]["phoneHomeEnabled"] = False
        doc = self.preflight(core=self.core_evidence("live"), source=source, hardware="physical")
        self.assertEqual("pending", self.checks(doc)["physical boot confirmation"]["state"])
        self.assertEqual("pending", doc["summary"]["outcome"])

    def test_old_boot_does_not_confirm_a_later_reboot_but_new_boot_does(self):
        history = [{"status": "BootCompleted", "created": "2026-09-16T12:01:00Z", "updated": "2026-09-16T12:04:30Z"},
                   {"status": "Rebooting", "created": "2026-09-16T12:03:00Z"},
                   {"status": "Ready", "created": "2026-09-16T12:04:00Z"}]
        response = self.fixture["responses"]["instance/" + INSTANCE + "/status-history"]
        response["data"] = history
        doc = self.preflight(core=self.core_evidence("live"), source={"mode": "live"}, hardware="physical")
        self.assertTrue(doc["boot"]["bootCompletedObserved"])
        self.assertFalse(doc["boot"]["currentBootCompletedObserved"])
        self.assertEqual("pending", self.checks(doc)["physical boot confirmation"]["state"])
        self.assertEqual("2026-09-16T12:03:00Z", doc["boot"]["latestBootStartedAt"])
        history.append({"status": "BootCompleted", "created": "2026-09-16T12:04:30Z"})
        for records in (history, list(reversed(history))):
            with self.subTest(reversed=records != history):
                response["data"] = records
                doc = self.preflight(core=self.core_evidence("live"), source={"mode": "live"}, hardware="physical")
                self.assertTrue(doc["boot"]["currentBootCompletedObserved"])
                self.assertEqual("ready-within-checked-scope", doc["summary"]["outcome"])

    def test_boot_confirmation_requires_complete_unambiguous_lifecycle_timestamps(self):
        original = copy.deepcopy(self.fixture)
        cases = ("partial-history", "missing-boot-time", "missing-reboot-time", "tied-transitions", "missing-instance-time")
        for case in cases:
            with self.subTest(case=case):
                self.fixture = copy.deepcopy(original)
                response = self.fixture["responses"]["instance/" + INSTANCE + "/status-history"]
                if case == "partial-history":
                    response["complete"] = False
                elif case == "missing-boot-time":
                    response["data"][-1].pop("created")
                elif case == "missing-reboot-time":
                    response["data"].append({"status": "Rebooting"})
                elif case == "tied-transitions":
                    response["data"].append({"status": "Rebooting", "created": response["data"][-1]["created"]})
                else:
                    self.fixture["responses"]["instance/" + INSTANCE]["data"].pop("created")
                doc = self.preflight(core=self.core_evidence("live"), source={"mode": "live"}, hardware="physical")
                self.assertFalse(doc["boot"]["currentBootCompletedObserved"])
                self.assertEqual("pending", self.checks(doc)["physical boot confirmation"]["state"])

    def test_wrong_site_or_network_never_passes_exact_outcome(self):
        self.fixture["responses"]["vpc/" + VPC]["data"]["networkVirtualizationType"] = "FLAT"
        doc = self.preflight(core=self.core_evidence())
        self.assertEqual("issue", self.checks(doc)["selected VPC networking"]["state"])
        doc = observe.preflight(self.reader(), self.target, self.source, OTHER, "FNN", INSTANCE, observed_at=NOW)
        self.assertEqual("issue", self.checks(doc)["exact site"]["state"])

    def test_unselected_instance_is_pending_despite_ready_environment(self):
        doc = observe.preflight(self.reader(), self.target, self.source, SITE, "FNN", observed_at=NOW)
        self.assertEqual("pending", self.checks(doc)["exact instance outcome"]["state"])

    def test_missing_tenant_machine_or_redacted_boot_source_never_passes(self):
        original = copy.deepcopy(self.fixture)
        for missing in ("tenantId", "machineId", "operatingSystemId"):
            with self.subTest(missing=missing):
                self.fixture = copy.deepcopy(original)
                instance = self.fixture["responses"]["instance/" + INSTANCE]["data"]
                instance.pop(missing)
                instance["ipxeScript"] = None
                doc = self.preflight(core=self.core_evidence("live"), source={"mode": "live"}, hardware="physical")
                self.assertEqual("pending", doc["summary"]["outcome"])
                self.assertIsNone(doc["resources"]["instance"][0]["customBootSourcePresent"])

    def test_diff_new_dependency_is_newly_observed_not_newly_created(self):
        before = self.diagnosis()
        after = copy.deepcopy(before)
        after["resources"]["vpc"][0]["id"] = OTHER
        diff = observe.compare(before, after)
        dispositions = {item["resourceId"]: item["disposition"] for item in diff["comparison"]["changes"]}
        self.assertEqual("newly-observed", dispositions[OTHER])
        self.assertEqual("not-observed", dispositions[VPC])

    def test_diff_validates_imported_shape_and_drops_unrecognized_payloads(self):
        before = self.snapshot()
        after = copy.deepcopy(before)
        after["resources"]["instance"][0]["arbitraryBlob"] = "hidden"
        after["resources"]["instance"][0]["userData"] = "hidden"
        self.assertNotIn("hidden", json.dumps(observe.compare(before, after)))
        for malformed in ({"resources": {"machine": None}}, {"coverage": [None]}, {"source": []}, {"target": {}}):
            with self.subTest(malformed=malformed), self.assertRaises(observe.ReadError):
                observe.compare(before, before | malformed)

    def test_diff_reports_changes_and_cannot_claim_deletion_from_partial_inventory(self):
        before = self.snapshot()
        self.fixture["responses"]["instance"]["data"][0]["status"] = "Error"
        after = self.snapshot()
        diff = observe.compare(before, after)
        change = next(item for item in diff["comparison"]["changes"] if item["resourceId"] == INSTANCE)
        self.assertEqual({"before": "Ready", "after": "Error"}, change["fields"]["status"])
        self.fixture["responses"]["instance"]["data"] = []
        self.fixture["responses"]["instance"]["complete"] = False
        diff = observe.compare(before, self.snapshot())
        change = next(item for item in diff["comparison"]["changes"] if item["resourceId"] == INSTANCE)
        self.assertEqual("not-observed", change["disposition"])

    def test_diff_preserves_degraded_coverage_even_without_resource_changes(self):
        before = self.snapshot()
        self.fixture["responses"]["machine"]["complete"] = False
        after = self.snapshot()
        # Imported raw failure text is deliberately excluded from portable comparisons.
        next(item for item in after["coverage"] if item["resourceType"] == "machine")["reason"] = "private-error-content"
        diff = observe.compare(before, after)
        self.assertEqual(0, diff["summary"]["changes"])
        self.assertEqual("pending", diff["summary"]["outcome"])
        self.assertEqual("partial", diff["summary"]["coverage"])
        self.assertEqual([{"resourceType": "machine", "path": "machine", "query": {"siteId": SITE},
                           "before": "complete", "after": "partial"}],
                         diff["comparison"]["coverageChanges"])
        coverage = [item for item in diff["coverage"] if item["resourceType"] == "machine"]
        self.assertEqual([("before", "complete"), ("after", "partial")], [(item["observation"], item["state"]) for item in coverage])
        report = observe.markdown(diff)
        self.assertIn("before · machine: complete", report)
        self.assertIn("after · machine: partial", report)
        self.assertNotIn("private-error-content", json.dumps(diff))
        self.assertIn("comparison-coverage-incomplete", {item["code"] for item in diff["findings"]})

    def test_diff_preserves_unavailable_baseline_and_complete_ordinary_comparison(self):
        before = self.snapshot()
        complete = observe.compare(before, self.snapshot())
        self.assertEqual("compared", complete["summary"]["outcome"])
        self.assertEqual("complete", complete["summary"]["coverage"])
        before["coverage"] = []
        unknown = observe.compare(before, self.snapshot())
        self.assertEqual("pending", unknown["summary"]["outcome"])
        self.assertIn("comparison-coverage-unverified", {item["code"] for item in unknown["findings"]})

    def test_diff_reports_removed_and_new_query_coverage_without_resource_changes(self):
        before = self.snapshot()
        for change_query in (False, True):
            with self.subTest(change_query=change_query):
                after = copy.deepcopy(before)
                machine_coverage = next(item for item in after["coverage"] if item["resourceType"] == "machine")
                if change_query:
                    machine_coverage["query"] = {"siteId": SITE, "status": "Ready"}
                else:
                    after["coverage"].remove(machine_coverage)
                diff = observe.compare(before, after)
                self.assertEqual("pending", diff["summary"]["outcome"])
                self.assertEqual("partial", diff["summary"]["coverage"])
                self.assertEqual(0, diff["summary"]["changes"])
                changes = diff["comparison"]["coverageChanges"]
                self.assertIn({"resourceType": "machine", "path": "machine", "query": {"siteId": SITE},
                               "before": "complete", "after": "not-recorded"}, changes)
                self.assertEqual(2 if change_query else 1, len(changes))
                self.assertIn("comparison-coverage-unverified", {item["code"] for item in diff["findings"]})
                self.assertIn("comparison-resource-coverage-unverified", {item["code"] for item in diff["findings"]})

    def test_diff_requires_coverage_for_each_resource_even_when_both_inputs_match(self):
        original = self.diagnosis()
        self.assertEqual("complete", observe.compare(original, original)["summary"]["coverage"])
        for broken in ("missing", "wrong-detail", "unobserved-empty-kind"):
            with self.subTest(broken=broken):
                doc = copy.deepcopy(original)
                coverage = next(item for item in doc["coverage"] if item["resourceType"] == "vpc")
                if broken == "missing":
                    doc["coverage"].remove(coverage)
                elif broken == "wrong-detail":
                    coverage["path"] = "vpc/" + OTHER
                else:
                    doc["resources"]["subnet"] = []
                diff = observe.compare(doc, doc)
                self.assertEqual(0, diff["summary"]["changes"])
                self.assertEqual("pending", diff["summary"]["outcome"])
                self.assertIn("comparison-resource-coverage-unverified", {item["code"] for item in diff["findings"]})

    def test_diff_changed_collection_filter_cannot_prove_addition_or_removal(self):
        before = self.snapshot()
        after = copy.deepcopy(before)
        machine_coverage = next(item for item in after["coverage"] if item["resourceType"] == "machine")
        machine_coverage["query"]["status"] = "Ready"
        machine_coverage["count"] = 0
        after["resources"]["machine"] = []  # The observed InUse machine is excluded by this new filter.
        for left, right, expected in ((before, after, "not-observed"), (after, before, "newly-observed")):
            with self.subTest(expected=expected):
                diff = observe.compare(left, right)
                machine = next(item for item in diff["comparison"]["changes"] if item["resourceType"] == "machine")
                self.assertEqual(expected, machine["disposition"])
                self.assertEqual("pending", diff["summary"]["outcome"])

    def test_diff_markdown_shows_added_and_removed_names_and_states_without_sensitive_fields(self):
        before = self.snapshot()
        old = before["resources"]["machine"][0]
        old["name"] = "retired booth machine"
        old["userData"] = "private-retired-boot-content"
        after = copy.deepcopy(before)
        after["resources"]["machine"] = [{"id": OTHER, "siteId": SITE, "name": "replacement <machine> | [label]",
                                             "status": "Ready", "ipxeScript": "private-new-boot-content"}]
        diff = observe.compare(before, after)
        report = observe.markdown(diff)
        removed = next(line for line in report.splitlines() if "removed-from-scope" in line)
        added = next(line for line in report.splitlines() if "added-to-scope" in line)
        self.assertIn(old["id"], removed)
        self.assertIn("retired booth machine", removed)
        self.assertIn("InUse", removed)
        self.assertIn(OTHER, added)
        self.assertIn("replacement &lt;machine&gt; \\| \\[label\\]", added)
        self.assertIn("Ready", added)
        self.assertNotIn("private-retired-boot-content", report)
        self.assertNotIn("private-new-boot-content", report)
        # The renderer also selects safe fields if a caller supplies a diff object directly.
        next(item for item in diff["comparison"]["changes"] if item["resourceId"] == OTHER)["after"]["userData"] = "direct-secret"
        self.assertNotIn("direct-secret", observe.markdown(diff))

    def test_diff_rejects_cross_target_or_live_fixture_comparisons(self):
        before = self.snapshot()
        for patch in ({"target": before["target"] | {"siteId": OTHER}}, {"source": {"mode": "live"}},
                      {"target": before["target"] | {"apiName": "different-namespace"}}):
            with self.subTest(patch=patch), self.assertRaises(observe.ReadError):
                observe.compare(before, before | patch)

    def test_detail_read_budget_is_enforced_without_unbounded_api_calls(self):
        reader = mock.Mock()
        reader.rest.return_value = {"data": {}, "complete": True}
        doc = observe.new_document("snapshot", self.target, self.source, NOW)
        collector = observe.Collector(reader, doc)
        for number in range(observe.MAX_READS + 4):
            collector.read("metadata", "metadata", query={"fixture": number})
        self.assertEqual(observe.MAX_READS, reader.rest.call_count)
        self.assertEqual("unavailable", doc["coverage"][-1]["state"])

    def test_malformed_status_or_null_constraints_do_not_crash_diagnosis(self):
        self.fixture["responses"]["allocation"]["data"][0]["allocationConstraints"] = None
        self.fixture["responses"]["vpc/" + VPC]["data"]["status"] = None
        doc = self.diagnosis()
        self.assertEqual("pending", doc["summary"]["outcome"])
        self.assertIn("status-unknown", {item["code"] for item in doc["findings"]})


class CommandTests(unittest.TestCase):
    def test_fixture_cli_never_loads_credentials_and_writes_private_artifacts(self):
        with tempfile.TemporaryDirectory() as directory:
            output, report = Path(directory) / "result.json", Path(directory) / "result.md"
            stdout = io.StringIO()
            with mock.patch.object(observe, "load_connection", side_effect=AssertionError("No credentials")), redirect_stdout(stdout):
                code = observe.main(["snapshot", "--fixture", str(FIXTURE), "--site", SITE,
                                     "--output", str(output), "--report", str(report)])
            self.assertEqual(0, code)
            self.assertEqual("fixture", json.loads(output.read_text())["source"]["mode"])
            self.assertIn("Synthetic rehearsal", report.read_text())
            self.assertEqual(0o600, stat.S_IMODE(output.stat().st_mode))
            self.assertEqual(0o600, stat.S_IMODE(report.stat().st_mode))

    def test_live_command_instantiates_one_reader_for_all_snapshot_reads(self):
        fixture = json.loads(FIXTURE.read_text())
        reader = observe.FixtureReader(fixture)
        profile = {"rest": {"base_url": "https://fixture.invalid", "org": "fixture-org"}}
        with mock.patch.object(observe, "load_connection", return_value=("test", profile)), \
                mock.patch.object(observe, "Reader", return_value=reader) as factory, redirect_stdout(io.StringIO()):
            self.assertEqual(0, observe.main(["snapshot", "--connection", "test", "--site", SITE]))
        factory.assert_called_once_with(profile)
        self.assertEqual(8, len(reader.calls))

    def test_invalid_ids_are_rejected_before_reading_connections(self):
        with mock.patch.object(observe, "load_connection", side_effect=AssertionError("No credentials")), redirect_stderr(io.StringIO()):
            self.assertEqual(1, observe.main(["snapshot", "--site", "../tenant/current"]))

    def test_output_files_cannot_overwrite_one_another(self):
        with tempfile.TemporaryDirectory() as directory, redirect_stderr(io.StringIO()):
            path = str(Path(directory) / "report")
            self.assertEqual(1, observe.main(["snapshot", "--fixture", str(FIXTURE), "--site", SITE,
                                            "--output", path, "--report", path]))
            self.assertFalse(Path(path).exists())

    def test_markdown_escapes_untrusted_resource_names(self):
        doc = observe.new_document("snapshot", {"organization": "<script>bad</script>"}, {"mode": "fixture"}, NOW)
        doc["summary"] = {"outcome": "pending"}
        observe.finding(doc, "fixture", "pending", "machine", "[click](https://invalid)", "a | b", "<img src=x>")
        report = observe.markdown(doc)
        self.assertNotIn("<script>", report)
        self.assertNotIn("<img", report)
        self.assertNotIn("[click]", report)


if __name__ == "__main__":
    unittest.main()
