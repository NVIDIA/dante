# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Exercise journaled NICo requests, exact read-back and interrupted-run recovery."""

import copy
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import stat
import sys
import tempfile
import threading
import unittest
from unittest import mock

sys.path.insert(0, str(Path(__file__).parents[1] / "scripts"))
import nico_workflow as workflow

SITE = "11111111-1111-4111-8111-111111111111"
RESOURCE = "22222222-2222-4222-8222-222222222222"
VPC = "33333333-3333-4333-8333-333333333333"
TENANT = "44444444-4444-4444-8444-444444444444"


class FakeNICo:
    def __init__(self):
        self.profile = {"rest": {"base_url": "https://fixture.invalid", "org": "demo", "api_name": "nico"}}
        self.objects = {}
        self.writes = []
        self.reads = []
        self.disconnect = False
        self.unavailable = False
        self.result_id = RESOURCE
        self.before_write = None

    def resolve(self, name):
        return name or "lab", copy.deepcopy(self.profile)

    def reader(self, profile):
        api = self
        class Reader:
            def headers(self):
                return {"Authorization": "Bearer fixture-private-token"}

            def rest(self, path):
                api.reads.append(path)
                if api.unavailable:
                    raise workflow.ReadError("HTTP 403; response details withheld")
                return {"data": copy.deepcopy(api.objects[path]), "complete": True}
        return Reader()

    def send(self, url, method, data, headers):
        if self.before_write:
            self.before_write()
        self.writes.append((url, method))
        body = json.loads(data)
        resource = body | {"id": RESOURCE, "status": "Pending"}
        self.objects["instance/" + RESOURCE] = resource
        if self.disconnect:
            raise workflow.ReadError("Request failed (network/TLS or invalid JSON response)")
        return resource | {"id": self.result_id, "password": "fixture-secret-echo"}, {}


class WorkflowTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.api = FakeNICo()
        self.run = self.root / "run.json"
        self.flow = workflow.Workflow(self.run, self.api.resolve, self.api.reader, self.api.send)
        self.flow.init("lab", SITE)
        self.request = self.root / "request.json"
        self.body = {"name": "demo", "siteId": SITE, "vpcId": VPC}
        self.write_body(self.body)
        self.spec = {"name": "launch", "step": 13, "connection": "lab", "method": "POST",
                     "path": "instance", "requestFile": str(self.request), "expected": self.body,
                     "readyStates": ["Ready"]}

    def write_body(self, value):
        self.request.write_text(json.dumps(value))
        self.request.chmod(0o600)

    def test_plan_is_local_apply_journals_before_network_and_before_polling(self):
        self.flow.plan(self.spec)
        self.assertEqual(self.api.writes, [])
        self.assertEqual(self.api.reads, [])
        self.api.before_write = lambda: self.assertEqual(self.flow.load()["actions"]["launch"]["state"], "uncertain")
        result = self.flow.apply("launch", execute=True)
        self.assertEqual(result["state"], "pending")
        self.assertEqual(self.flow.load()["actions"]["launch"]["resourceId"], RESOURCE)
        self.assertEqual(self.api.reads, [])
        self.assertEqual(self.run.stat().st_mode & 0o777, 0o600)
        self.assertNotIn("fixture-secret", self.run.read_text())
        self.assertNotIn("fixture-private-token", self.run.read_text())

    def test_pending_then_ready_resume_performs_only_reads(self):
        self.flow.plan(self.spec)
        self.flow.apply("launch", True)
        self.assertEqual(self.flow.check("launch")["state"], "pending")
        self.api.objects["instance/" + RESOURCE]["status"] = "Ready"
        self.assertEqual(self.flow.resume()["actions"]["launch"]["state"], "verified")
        self.assertEqual(len(self.api.writes), 1)
        with self.assertRaisesRegex(workflow.WorkflowError, "instead of resending"):
            self.flow.apply("launch", True)

    def test_accepted_but_disconnected_reconciles_without_duplicate_write(self):
        self.flow.plan(self.spec)
        self.api.disconnect = True
        with self.assertRaises(workflow.WorkflowError):
            self.flow.apply("launch", True)
        with self.assertRaisesRegex(workflow.WorkflowError, "already has an action"):
            self.flow.plan(self.spec | {"name": "launch-retry"})
        self.assertEqual(self.flow.load()["actions"]["launch"]["state"], "uncertain")
        with self.assertRaises(workflow.WorkflowError):
            self.flow.apply("launch", True)
        self.api.objects["instance/" + RESOURCE]["status"] = "Ready"
        result = self.flow.reconcile("launch", "instance/" + RESOURCE)
        self.assertEqual(result["state"], "verified")
        self.assertEqual(len(self.api.writes), 1)

    def test_wrong_site_and_wrong_resource_are_never_verified(self):
        self.flow.plan(self.spec)
        self.flow.apply("launch", True)
        value = self.api.objects["instance/" + RESOURCE]
        value.update(status="Ready", siteId=VPC)
        self.assertEqual(self.flow.check("launch")["state"], "mismatch")
        value.update(siteId=SITE, id=VPC)
        self.assertEqual(self.flow.check("launch")["state"], "mismatch")

    def test_read_failure_is_unavailable_and_does_not_erase_resource_id(self):
        self.flow.plan(self.spec)
        self.flow.apply("launch", True)
        self.api.unavailable = True
        result = self.flow.check("launch")
        self.assertEqual(result["state"], "unavailable")
        self.assertEqual(result["resourceId"], RESOURCE)

    def test_changed_body_or_connection_prevents_mutation(self):
        self.flow.plan(self.spec)
        self.write_body(self.body | {"name": "different"})
        with self.assertRaisesRegex(workflow.WorkflowError, "changed after planning"):
            self.flow.apply("launch", True)
        self.write_body(self.body)
        self.api.profile["rest"]["org"] = "another-tenant"
        with self.assertRaisesRegex(workflow.WorkflowError, "changed target"):
            self.flow.apply("launch", True)
        self.assertEqual(self.api.writes, [])

    def test_external_cli_resource_can_be_recorded_and_revalidated(self):
        self.api.objects["vpc/" + VPC] = {"id": VPC, "siteId": SITE, "name": "network", "status": "Ready"}
        self.flow.plan({"name": "network", "step": 10, "detailPath": "vpc/" + VPC,
                        "expected": {"siteId": SITE, "name": "network"}}, external=True)
        self.assertEqual(self.flow.check("network")["state"], "verified")
        self.api.objects["vpc/" + VPC]["status"] = "Error"
        self.spec["dependsOn"] = ["network"]
        self.flow.plan(self.spec)
        with self.assertRaisesRegex(workflow.WorkflowError, "no longer passes"):
            self.flow.apply("launch", True)
        self.assertEqual(self.api.writes, [])

    def test_external_record_cannot_omit_site_binding_or_use_wrong_step(self):
        self.api.objects["vpc/" + VPC] = {"id": VPC, "siteId": VPC, "name": "network", "status": "Ready"}
        spec = {"name": "network", "step": 10, "detailPath": "vpc/" + VPC, "expected": {"name": "network"}}
        self.flow.plan(spec, external=True)
        self.assertEqual(self.flow.check("network")["state"], "mismatch")
        with self.assertRaisesRegex(workflow.WorkflowError, "does not belong"):
            self.flow.plan(spec | {"name": "wrong-step", "step": 13}, external=True)

    def test_network_allocation_needs_separate_ready_derived_block_gate(self):
        self.api.objects["allocation/" + VPC] = {
            "id": VPC, "siteId": SITE, "tenantId": TENANT, "status": "Registered"}
        self.flow.plan({"name": "network-allocation", "step": 9,
                        "detailPath": "allocation/" + VPC,
                        "expected": {"siteId": SITE, "tenantId": TENANT},
                        "readyStates": ["Registered"]}, external=True)
        expected = {"siteId": SITE, "tenantId": TENANT,
                    "prefix": "10.60.0.0", "prefixLength": 24}
        self.api.objects["ipblock/" + RESOURCE] = expected | {
            "id": RESOURCE, "status": "Pending"}
        self.flow.plan({"name": "tenant-ipblock", "step": 9,
                        "detailPath": "ipblock/" + RESOURCE, "expected": expected,
                        "dependsOn": ["network-allocation"]}, external=True)
        before = self.flow.resume()["actions"]
        self.assertEqual(before["network-allocation"]["state"], "verified")
        self.assertEqual(before["tenant-ipblock"]["state"], "pending")
        self.api.objects["ipblock/" + RESOURCE]["status"] = "Ready"
        self.assertEqual(self.flow.resume()["actions"]["tenant-ipblock"]["state"], "verified")

        # Ready status cannot hide a provider block or another tenant's block.
        self.flow.plan(self.spec | {"dependsOn": ["tenant-ipblock"]})
        for fields in ({"tenantId": None}, {"tenantId": VPC},
                       {"siteId": VPC}, {"prefixLength": 16}):
            with self.subTest(fields=fields):
                self.api.objects["ipblock/" + RESOURCE] = expected | {
                    "id": RESOURCE, "status": "Ready"} | fields
                self.assertEqual(self.flow.check("tenant-ipblock")["state"], "mismatch")
                with self.assertRaisesRegex(workflow.WorkflowError, "no longer passes"):
                    self.flow.apply("launch", True)
        self.assertEqual(self.api.writes, [])

    def test_ipblock_record_step_does_not_expand_creation_or_other_steps(self):
        record = {"name": "block", "step": 2, "detailPath": "ipblock/" + RESOURCE,
                  "expected": {"siteId": SITE}}
        self.flow.plan(record, external=True)
        with self.assertRaisesRegex(workflow.WorkflowError, "does not belong"):
            self.flow.plan(record | {"name": "wrong-step", "step": 11}, external=True)
        with self.assertRaisesRegex(workflow.WorkflowError, "Unsupported guided mutation"):
            self.flow.plan(self.spec | {"name": "create-derived", "step": 9, "path": "ipblock"})
        self.assertEqual(self.api.writes, [])

    def test_transitive_dependencies_revalidated_before_write(self):
        self.api.objects["site/" + SITE] = {"id": SITE, "name": "demo-site", "status": "Registered", "isOnline": True}
        self.flow.plan({"name": "site", "step": 1, "detailPath": "site/" + SITE,
                        "expected": {"name": "demo-site"}, "readyStates": ["Registered"]}, external=True)
        self.api.objects["vpc/" + VPC] = {"id": VPC, "siteId": SITE, "name": "network", "status": "Ready"}
        self.flow.plan({"name": "network", "step": 10, "detailPath": "vpc/" + VPC,
                        "expected": {"name": "network"}, "dependsOn": ["site"]}, external=True)
        self.flow.plan(self.spec | {"dependsOn": ["network"]})
        self.api.objects["site/" + SITE]["isOnline"] = False
        with self.assertRaisesRegex(workflow.WorkflowError, "no longer passes"):
            self.flow.apply("launch", True)
        self.assertEqual(self.api.writes, [])

    def test_edited_journal_cannot_expand_mutation_allowlist(self):
        self.flow.plan(self.spec)
        run = self.flow.load()
        run["actions"]["launch"].update(method="DELETE", path="vpc/" + VPC)
        self.flow.save(run)
        with self.assertRaisesRegex(workflow.WorkflowError, "Unsupported guided mutation"):
            self.flow.apply("launch", True)
        self.assertEqual(self.api.writes, [])

    def test_nonfinite_numbers_rejected_before_state_is_saved(self):
        self.spec["expected"] = self.body | {"extra": float("nan")}
        with self.assertRaises(workflow.WorkflowError):
            self.flow.plan(self.spec)
        self.assertEqual(self.flow.load()["actions"], {})

    def test_scope_and_inapplicable_steps_survive_resume(self):
        flow = workflow.Workflow(self.root / "scoped.json", self.api.resolve, self.api.reader, self.api.send)
        flow.init("lab", SITE, "tenant-capacity")
        flow.skip("9-ib", "Site does not advertise InfiniBand")
        result = flow.resume()
        self.assertEqual(result["scope"], "tenant-capacity")
        self.assertEqual(result["skippedSteps"][0]["step"], "9-ib")
        self.assertEqual(self.api.writes, [])

    def test_association_gate_remains_verified_when_its_machine_is_in_use(self):
        machine = "machine-fixture-1"
        self.api.objects["machine/" + machine] = {"id": machine, "siteId": SITE,
                                                 "instanceTypeId": VPC, "status": "InUse"}
        self.flow.plan({"name": "association", "step": 7, "detailPath": "machine/" + machine,
                        "expected": {"instanceTypeId": VPC}, "readyStates": [],
                        "requireFields": ["instanceTypeId"]}, external=True)
        result = self.flow.check("association")
        self.assertEqual(result["state"], "verified")
        self.assertEqual(result["observedStatus"], "InUse")

    def test_resume_preserves_discovery_and_invitation_after_later_progress(self):
        machine = "machine-fixture-1"
        self.api.objects["machine/" + machine] = {"id": machine, "siteId": SITE, "status": "Ready"}
        self.api.objects["tenant/account/" + VPC] = {"id": VPC, "tenantOrg": "demo-tenant", "status": "Invited"}
        self.flow.plan({"name": "discovery", "step": 4, "detailPath": "machine/" + machine,
                        "expected": {"id": machine}, "readyStates": ["Ready", "Reset", "InUse"]}, external=True)
        self.flow.plan({"name": "invitation", "step": 5, "detailPath": "tenant/account/" + VPC,
                        "expected": {"tenantOrg": "demo-tenant"}, "readyStates": ["Invited", "Ready"]}, external=True)
        before = self.flow.resume()
        self.assertEqual({"verified"}, {action["state"] for action in before["actions"].values()})

        # An accepted launch and tenant acceptance advance the same resources;
        # completion of those earlier gates must survive a read-only resume.
        self.api.objects["machine/" + machine]["status"] = "InUse"
        self.api.objects["tenant/account/" + VPC]["status"] = "Ready"
        self.api.reads.clear()
        after = self.flow.resume()
        self.assertEqual({"verified"}, {action["state"] for action in after["actions"].values()})
        self.assertEqual("InUse", after["actions"]["discovery"]["observedStatus"])
        self.assertEqual("Ready", after["actions"]["invitation"]["observedStatus"])
        self.assertEqual(["machine/" + machine, "tenant/account/" + VPC], self.api.reads)
        self.assertEqual([], self.api.writes)

    def test_bad_response_preserves_uncertainty_and_never_retries(self):
        self.flow.plan(self.spec)
        self.api.result_id = "not-an-id"
        with self.assertRaises(workflow.WorkflowError):
            self.flow.apply("launch", True)
        self.assertEqual(self.flow.load()["actions"]["launch"]["state"], "uncertain")
        self.flow.resume()
        self.assertEqual(len(self.api.writes), 1)

    def test_request_permissions_and_secret_intent_rejected(self):
        self.request.chmod(0o644)
        with self.assertRaises(workflow.WorkflowError):
            self.flow.plan(self.spec)
        self.request.chmod(0o600)
        self.spec["expected"] = self.body | {"userData": "private"}
        with self.assertRaises(workflow.WorkflowError):
            self.flow.plan(self.spec)
        self.assertEqual(self.flow.load()["actions"], {})

    def test_explicit_execute_and_audited_step_required(self):
        self.flow.plan(self.spec)
        with self.assertRaises(workflow.WorkflowError):
            self.flow.apply("launch")
        for method, path, step in (("DELETE", "instance", 13), ("POST", "site", 1), ("POST", "instance", 2)):
            with self.assertRaises(workflow.WorkflowError):
                self.flow.plan(self.spec | {"name": "invalid", "method": method, "path": path, "step": step})
        self.assertEqual(self.api.writes, [])

    def test_wait_is_bounded_and_does_not_write(self):
        self.flow.plan(self.spec)
        self.flow.apply("launch", True)
        with mock.patch.object(workflow.time, "monotonic", side_effect=[0, 0, 0, 1]), mock.patch.object(workflow.time, "sleep") as sleep:
            result = self.flow.check("launch", wait_seconds=1)
        self.assertEqual(result["state"], "pending")
        self.assertEqual(sleep.call_count, 1)
        self.assertEqual(len(self.api.writes), 1)

    def test_ready_resource_is_not_boot_confirmation(self):
        self.flow.plan(self.spec)
        self.flow.apply("launch", True)
        self.api.objects["instance/" + RESOURCE]["status"] = "Ready"
        result = self.flow.check("launch")
        self.assertEqual(result["state"], "verified")
        self.assertNotIn("bootConfirmed", result)

    def test_two_concurrent_apply_calls_send_only_one_request(self):
        self.flow.plan(self.spec)
        outcomes = []
        barrier = threading.Barrier(2)
        def apply():
            barrier.wait()
            try:
                outcomes.append(self.flow.apply("launch", True)["state"])
            except workflow.WorkflowError:
                outcomes.append("blocked")
        threads = [threading.Thread(target=apply) for _ in range(2)]
        for thread in threads:
            thread.start()
        for thread in threads:
            thread.join(timeout=5)
        self.assertTrue(all(not thread.is_alive() for thread in threads))
        self.assertCountEqual(outcomes, ["pending", "blocked"])
        self.assertEqual(len(self.api.writes), 1)

    def test_full_local_http_plan_apply_and_resume_uses_same_rest_contract(self):
        objects, requests = {}, []
        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def respond(self, body, status=200):
                self.send_response(status)
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(json.dumps(body).encode())

            def do_POST(self):
                requests.append(("POST", self.path))
                body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                objects[RESOURCE] = body | {"id": RESOURCE, "status": "Ready"}
                self.respond(objects[RESOURCE], 201)

            def do_GET(self):
                requests.append(("GET", self.path))
                self.respond(objects[RESOURCE])

        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(thread.join, 5)
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        profile = {"rest": {"base_url": "http://127.0.0.1:" + str(server.server_port), "org": "demo", "api_name": "nico"},
                   "auth": {"type": "token_command", "command": [sys.executable, "-c", "print('fixture-token')"]}}
        flow = workflow.Workflow(self.root / "http.json", lambda name: ("lab", copy.deepcopy(profile)))
        flow.init("lab", SITE)
        flow.plan(self.spec)
        flow.apply("launch", True)
        result = flow.resume()
        self.assertEqual(result["actions"]["launch"]["state"], "verified")
        self.assertEqual(requests, [("POST", "/v2/org/demo/nico/instance"), ("GET", "/v2/org/demo/nico/instance/" + RESOURCE)])


if __name__ == "__main__":
    unittest.main()
