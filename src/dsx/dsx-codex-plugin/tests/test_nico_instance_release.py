# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Selected-instance release against a synthetic lifecycle, without live writes."""

import copy
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).parents[1] / "scripts"))
from nico_instance_release import Release, list_instances, main
from nico_read import ReadError
from nico_workflow import WorkflowError
from test_nico_undo import NICo, SITE, MACHINE

INSTANCE = "22222222-2222-4222-8222-222222222222"
TENANT = "33333333-3333-4333-8333-333333333333"
TYPE = "44444444-4444-4444-8444-444444444444"
OTHER = "55555555-5555-4555-8555-555555555555"


class ReleaseTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.api = NICo()
        self.api.objects["instance/" + INSTANCE] = {
            "id": INSTANCE, "name": "demo", "siteId": SITE, "tenantId": TENANT,
            "machineId": MACHINE, "instanceTypeId": TYPE, "status": "Ready"}
        self.machine = self.api.objects["machine/" + MACHINE]
        self.machine.update(instanceId=INSTANCE, tenantId=TENANT, instanceTypeId=TYPE,
                            allocationStatus="Allocated", status="InUse")
        self.path = Path(self.temp.name) / "release.json"
        self.release = Release(self.path, self.api.resolve, self.api.reader, self.api.send)

    def plan(self):
        return self.release.plan("tenant", INSTANCE, "provider", SITE)

    def free_machine(self):
        self.machine.update(status="Reset", allocationStatus="Unallocated", instanceId=None, tenantId=None)

    def test_rest_assignment_fields_without_ui_allocation_status(self):
        del self.machine["allocationStatus"]
        self.assertEqual(self.plan()["state"], "ready")
        self.assertEqual(self.release.apply(True)["state"], "pending")
        self.machine.update(status="Ready", instanceId=None)
        self.assertEqual(self.release.check()["state"], "pending")  # Tenant still assigned.
        self.machine["tenantId"] = None
        self.assertEqual(self.release.check()["state"], "released")
        self.assertEqual(len(self.api.writes), 1)
        self.assertEqual(self.machine["instanceTypeId"], TYPE)

    def test_missing_or_contradictory_assignment_cannot_prove_release(self):
        self.plan()
        self.release.apply(True)
        self.free_machine()
        for field in ("instanceId", "tenantId"):
            with self.subTest(missing=field):
                value = self.machine.pop(field)
                self.assertEqual(self.release.check()["state"], "pending")
                self.machine[field] = value
        for field, value in (("tenantId", OTHER), ("isAssigned", True),
                             ("allocationStatus", "Allocated"), ("allocationStatus", None),
                             ("status", "Initializing")):
            with self.subTest(field=field, value=value):
                previous = copy.deepcopy(self.machine)
                self.machine[field] = value
                self.assertEqual(self.release.check()["state"], "pending")
                self.machine.clear()
                self.machine.update(previous)
        self.assertEqual(self.release.check()["state"], "released")

    def test_wrong_or_missing_instance_attachment_blocks_without_ui_field(self):
        del self.machine["allocationStatus"]
        for value in (None, OTHER):
            with self.subTest(instanceId=value):
                self.machine["instanceId"] = value
                with self.assertRaises(WorkflowError):
                    self.plan()
        del self.machine["instanceId"]
        with self.assertRaises(WorkflowError):
            self.plan()
        self.machine["instanceId"] = INSTANCE
        self.machine["allocationStatus"] = "Unallocated"
        with self.assertRaises(WorkflowError):
            self.plan()
        self.assertEqual(self.api.writes, [])

    def test_inventory_no_run_filters_and_pending_rows(self):
        self.api.objects["instance/" + OTHER] = {
            "id": OTHER, "name": "demo", "siteId": OTHER, "tenantId": OTHER,
            "status": "Pending", "machineId": None}
        result = list_instances("provider", resolver=self.api.resolve, reader_factory=self.api.reader)
        self.assertEqual(len(result["instances"]), 2)
        self.assertTrue(result["instances"][0]["selectable"])
        self.assertFalse(result["instances"][1]["selectable"])
        filtered = list_instances("provider", SITE, TENANT, self.api.resolve, self.api.reader)
        self.assertEqual([x["id"] for x in filtered["instances"]], [INSTANCE])
        self.assertFalse(self.path.exists())
        self.assertEqual(self.api.writes, [])

    def test_incomplete_inventory_is_not_empty_success(self):
        self.api.partial = True
        with self.assertRaises(WorkflowError):
            list_instances("provider", resolver=self.api.resolve, reader_factory=self.api.reader)

    def test_release_only_selected_instance_keeps_foundation_and_waits(self):
        self.api.objects["vpc/" + OTHER] = {"id": OTHER, "siteId": SITE, "status": "Ready"}
        self.api.objects["allocation/" + OTHER] = {"id": OTHER, "siteId": SITE, "status": "Registered"}
        self.api.objects["instance/" + OTHER] = {"id": OTHER, "siteId": SITE, "status": "Ready"}
        preserved = copy.deepcopy({k: v for k, v in self.api.objects.items()
                                   if k not in {"instance/" + INSTANCE, "machine/" + MACHINE}})
        self.assertEqual(self.plan()["state"], "ready")
        self.assertEqual(self.api.writes, [])
        self.assertEqual(self.path.stat().st_mode & 0o777, 0o600)
        with self.assertRaises(WorkflowError):
            self.release.apply()
        self.assertEqual(self.release.apply(True)["state"], "pending")
        self.assertEqual(self.api.writes, [(f"https://fixture.invalid/v2/org/tenant/nico/instance/{INSTANCE}", "DELETE", None)])
        with self.assertRaises(WorkflowError):
            self.release.check()  # Missing instance does not prove machine release.
        self.machine["instanceId"] = None
        self.assertEqual(self.release.check()["state"], "pending")
        self.free_machine()
        self.assertEqual(self.release.check()["state"], "released")
        self.assertEqual(self.release.apply(True)["state"], "released")
        self.assertEqual(len(self.api.writes), 1)
        self.assertEqual(self.machine["instanceTypeId"], TYPE)
        self.assertEqual({k: self.api.objects[k] for k in preserved}, preserved)

    def test_two_demo_cycles_with_fresh_ids_and_records(self):
        self.plan()
        self.release.apply(True)
        self.free_machine()
        self.assertEqual(self.release.check()["state"], "released")
        # Reuse the same tenant, Site and Machine/type association on the next launch.
        self.api.objects["instance/" + OTHER] = {
            "id": OTHER, "name": "demo", "siteId": SITE, "tenantId": TENANT,
            "machineId": MACHINE, "instanceTypeId": TYPE, "status": "Ready"}
        self.machine.update(instanceId=OTHER, status="InUse", allocationStatus="Allocated")
        second = Release(Path(self.temp.name) / "second.json", self.api.resolve, self.api.reader, self.api.send)
        second.plan("tenant", OTHER, "provider", SITE)
        second.apply(True)
        self.free_machine()
        self.assertEqual(second.check()["state"], "released")
        self.assertEqual(len(self.api.writes), 2)
        self.assertEqual(json.loads(self.path.read_text())["instance"]["id"], INSTANCE)

    def test_uncertain_delete_is_journaled_before_io_and_never_retried(self):
        self.plan()
        self.api.delayed = True
        self.api.disconnect = True
        self.api.before_send = lambda: self.assertIn("attemptedAt", json.loads(self.path.read_text()))
        with self.assertRaisesRegex(WorkflowError, "uncertain"):
            self.release.apply(True)
        self.assertEqual(self.release.check()["state"], "pending")
        with self.assertRaises(WorkflowError):
            self.release.apply(True)
        self.assertEqual(len(self.api.writes), 1)
        del self.api.objects["instance/" + INSTANCE]
        self.free_machine()
        self.assertEqual(self.release.check()["state"], "released")

    def test_changed_identity_placement_and_connection_block(self):
        self.plan()
        actual = self.api.objects["instance/" + INSTANCE]
        for field in ("tenantId", "siteId", "machineId", "instanceTypeId"):
            with self.subTest(field=field):
                original = actual[field]
                actual[field] = OTHER
                with self.assertRaises(WorkflowError):
                    self.release.apply(True)
                actual[field] = original
        self.api.profile["rest"]["base_url"] = "https://other.invalid"
        with self.assertRaises(WorkflowError):
            self.release.apply(True)
        self.assertEqual(self.api.writes, [])

    def test_wrong_site_or_unplaced_or_different_deployment_rejected(self):
        with self.assertRaises(WorkflowError):
            self.release.plan("tenant", INSTANCE, "provider", OTHER)
        actual = self.api.objects["instance/" + INSTANCE]
        actual["machineId"] = None
        with self.assertRaises(WorkflowError):
            self.plan()
        actual["machineId"] = MACHINE
        resolver = self.api.resolve
        def mismatch(name):
            name, profile = resolver(name)
            if name == "provider":
                profile["rest"]["base_url"] = "https://other.invalid"
            return name, profile
        self.release.resolve = mismatch
        with self.assertRaises(WorkflowError):
            self.plan()
        self.assertFalse(self.path.exists())

    def test_terminating_does_not_send_another_delete(self):
        self.api.objects["instance/" + INSTANCE]["status"] = "Terminating"
        self.assertEqual(self.plan()["state"], "pending")
        with self.assertRaises(WorkflowError):
            self.release.apply(True)
        self.assertEqual(self.api.writes, [])

    def test_release_requires_complete_absence_and_provider_visibility(self):
        self.plan()
        self.release.apply(True)
        self.free_machine()
        self.api.partial = True
        with self.assertRaises(WorkflowError):
            self.release.check()
        self.api.partial = False
        self.api.denied.add("machine/" + MACHINE)
        with self.assertRaises(ReadError):
            self.release.check()
        self.api.denied.clear()
        del self.machine["allocationStatus"]
        self.assertEqual(self.release.check()["state"], "released")
        self.machine["allocationStatus"] = "Unallocated"
        self.machine["instanceTypeId"] = None
        with self.assertRaises(WorkflowError):
            self.release.check()

    def test_cannot_overwrite_record_or_use_other_journal_kind(self):
        self.plan()
        with self.assertRaises(WorkflowError):
            self.plan()
        record = json.loads(self.path.read_text())
        record["kind"] = "nico-workflow"
        self.path.write_text(json.dumps(record))
        with self.assertRaises(WorkflowError):
            self.release.apply(True)

    def test_cli_list_dispatch_is_read_only(self):
        with patch("nico_instance_release.list_instances", return_value={"instances": []}) as listing, patch("builtins.print"):
            self.assertEqual(main(["list", "--connection", "fixture", "--site", SITE]), 0)
        listing.assert_called_once_with("fixture", SITE, None)


if __name__ == "__main__":
    unittest.main()
