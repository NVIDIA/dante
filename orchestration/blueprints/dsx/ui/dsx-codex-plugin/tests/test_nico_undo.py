# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Run real journal operations against a synthetic NICo lifecycle, never a lab."""

import copy
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import sys
import tempfile
import threading
import unittest
import uuid

sys.path.insert(0, str(Path(__file__).parents[1] / "scripts"))
from nico_read import ReadError
from nico_workflow import Workflow, WorkflowError
from nico_undo import Undo, detail

SITE = "11111111-1111-4111-8111-111111111111"
MACHINE = "fixture-machine-1"


class NICo:
    def __init__(self):
        self.profile = {"rest": {"base_url": "https://fixture.invalid", "org": "provider", "api_name": "nico"}}
        self.objects = {
            "site/" + SITE: {"id": SITE, "status": "Registered", "isOnline": True},
            "machine/" + MACHINE: {"id": MACHINE, "siteId": SITE, "status": "Ready", "instanceId": None, "instanceTypeId": None},
        }
        self.writes, self.reads = [], []
        self.delayed = False
        self.disconnect = False
        self.denied = set()
        self.partial = False
        self.before_send = None

    def resolve(self, name):
        profile = copy.deepcopy(self.profile)
        if name == "tenant":
            profile["rest"]["org"] = "tenant"
        return name or "provider", profile

    def reader(self, profile):
        api = self

        class Reader:
            def headers(self):
                return {"Authorization": "Bearer fixture-only-value"}

            def rest(self, path, all_pages=False):
                api.reads.append((profile["rest"]["org"], path, all_pages))
                if path in api.denied:
                    raise ReadError("HTTP 403; response details withheld", 403)
                if all_pages:
                    values = [copy.deepcopy(v) for k, v in api.objects.items() if k.rsplit("/", 1)[0] == path]
                    return {"data": values, "complete": not api.partial}
                if path not in api.objects:
                    raise ReadError("HTTP 404; response details withheld", 404)
                return {"data": copy.deepcopy(api.objects[path]), "complete": True}
        return Reader()

    def send(self, url, method, data, headers):
        path = url.split("/nico/")[1]
        if self.before_send:
            self.before_send()
        self.writes.append((url, method, data))
        if method == "DELETE":
            if not self.delayed:
                if "/machine/" in path:
                    self.objects["machine/" + path.rsplit("/", 1)[1]]["instanceTypeId"] = None
                else:
                    self.objects.pop(path, None)
            if self.disconnect:
                raise ReadError("Network request failed")
            return None, {}  # Actual APIs can return empty 204 responses.
        body = json.loads(data)
        if path.endswith("/machine"):
            self.objects["machine/" + body["machineIds"][0]]["instanceTypeId"] = path.split("/")[2]
            return [{"machineId": body["machineIds"][0], "instanceTypeId": path.split("/")[2]}], {}
        if method == "PATCH":
            self.objects[path]["status"] = "Ready"
            return copy.deepcopy(self.objects[path]), {}
        resource_id = str(uuid.uuid4())
        value = body | {"id": resource_id, "siteId": SITE, "status": "Ready"}
        if path == "instance":
            value.setdefault("machineId", None)
        self.objects[path + "/" + resource_id] = value
        return copy.deepcopy(value), {}


class UndoTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.api = NICo()
        self.new_run("first")

    def new_run(self, name):
        self.flow = Workflow(self.root / (name + ".json"), self.api.resolve, self.api.reader, self.api.send)
        self.flow.init("provider", SITE)
        self.undo = Undo(self.flow)

    def create(self, name, step, path, body=None, connection="provider", depends=()):
        body = body if body is not None else {"name": name, "siteId": SITE}
        request = self.root / (name + "-body.json")
        request.write_text(json.dumps(body))
        request.chmod(0o600)
        spec = {"name": name, "step": step, "connection": connection, "method": "POST", "path": path,
                "requestFile": str(request), "expected": body, "dependsOn": list(depends)}
        if step == 7:
            spec["expected"] = {"siteId": SITE, "instanceTypeId": path.split("/")[2]}
            spec.update(readyStates=[], requireFields=["instanceTypeId"])
        self.flow.plan(spec)
        return self.flow.apply(name, True)

    def reused(self, name, step, path, expected, disposition="reused", depends=()):
        return self.flow.plan({"name": name, "step": step, "detailPath": path, "expected": expected,
                               "disposition": disposition, "dependsOn": list(depends)}, external=True)

    def test_two_back_to_back_runs_restore_baseline_and_preserve_shared_objects(self):
        baseline = copy.deepcopy(self.api.objects)
        for cycle in range(2):
            if cycle:
                self.new_run("second")
            self.reused("discovery", 4, "machine/" + MACHINE, {"siteId": SITE})
            kind = self.create("type", 6, "instance/type")
            association = self.create("associate", 7, kind["detailPath"] + "/machine", {"machineIds": [MACHINE]})
            self.assertEqual(association["before"], {"instanceTypeId": None})
            self.create("compute", 8, "allocation")
            self.create("vpc", 10, "vpc", connection="tenant")
            self.create("instance", 13, "instance", connection="tenant")
            before_journal = self.flow.path.read_bytes()
            before_writes = len(self.api.writes)
            report = self.undo.plan()
            self.assertEqual(self.flow.path.read_bytes(), before_journal)
            self.assertEqual(len(self.api.writes), before_writes)
            self.assertEqual([x["action"] for x in report["operations"]], ["instance", "vpc", "compute", "associate", "type"])
            for name in ["instance", "vpc", "compute", "associate", "type"]:
                self.assertEqual(self.undo.apply(name, True)["state"], "pending")
                self.undo.check()
            self.assertEqual(self.undo.check()["state"], "restored")
            self.assertEqual(self.api.objects, baseline)
            writes = len(self.api.writes)
            for name in ["instance", "vpc", "compute", "associate", "type"]:
                self.assertEqual(self.undo.apply(name, True)["state"], "restored")
            self.assertEqual(len(self.api.writes), writes)
            self.assertEqual(self.flow.path.stat().st_mode & 0o777, 0o600)
            self.assertNotIn("fixture-only-value", self.flow.path.read_text())
        deletes = [url for url, method, _ in self.api.writes if method == "DELETE"]
        self.assertIn("/org/tenant/", deletes[0])
        self.assertIn("/org/provider/", deletes[2])
        self.assertTrue(all(org == "provider" for org, path, _ in self.api.reads if path == "site/" + SITE))

    def test_uncertain_delete_is_journaled_before_io_and_resumes_without_retry(self):
        self.create("vpc", 10, "vpc")
        self.api.before_send = lambda: self.assertEqual(self.flow.load()["actions"]["vpc"]["undo"]["state"], "uncertain")
        self.api.disconnect = True
        with self.assertRaises(WorkflowError):
            self.undo.apply("vpc", True)
        self.assertEqual(self.undo.check()["state"], "restored")
        self.undo.apply("vpc", True)
        self.assertEqual(len(self.api.writes), 2)

    def test_pending_delete_blocks_prerequisites_and_forward_writes(self):
        self.create("type", 6, "instance/type")
        vpc = self.create("vpc", 10, "vpc")
        self.api.delayed = True
        self.undo.apply("vpc", True)
        with self.assertRaises(WorkflowError):
            self.undo.apply("vpc", True)
        with self.assertRaises(WorkflowError):
            self.undo.apply("type", True)
        with self.assertRaisesRegex(WorkflowError, "Rollback has started"):
            self.create("new", 13, "instance")
        self.assertEqual(self.undo.check()["state"], "incomplete")
        self.api.objects.pop(vpc["detailPath"])
        self.api.delayed = False
        self.undo.apply("type", True)
        self.assertEqual(self.undo.check()["state"], "restored")

    def test_403_and_incomplete_inventory_never_prove_deletion(self):
        action = self.create("vpc", 10, "vpc")
        self.undo.apply("vpc", True)
        self.api.denied.add(action["detailPath"])
        self.assertEqual(self.undo.check()["operations"][0]["state"], "blocked")
        self.api.denied.clear()
        self.api.partial = True
        self.assertEqual(self.undo.check()["operations"][0]["state"], "blocked")
        self.api.partial = False
        self.assertEqual(self.undo.check()["state"], "restored")

    def test_already_deleting_object_waits_without_resending(self):
        action = self.create("vpc", 10, "vpc")
        self.api.objects[action["detailPath"]]["status"] = "Deleting"
        self.assertEqual(self.undo.plan()["operations"][0]["state"], "pending")
        with self.assertRaises(WorkflowError):
            self.undo.apply("vpc", True)
        self.assertEqual(len(self.api.writes), 1)

    def test_changed_target_and_resource_settings_prevent_deletes(self):
        action = self.create("vpc", 10, "vpc")
        for mutate in [lambda: self.api.profile["rest"].update(org="changed"),
                       lambda: self.api.objects[action["detailPath"]].update(siteId=str(uuid.uuid4()))]:
            original = copy.deepcopy(self.api.profile)
            mutate()
            with self.assertRaises(WorkflowError):
                self.undo.apply("vpc", True)
            self.api.profile = original
        self.assertEqual(len(self.api.writes), 1)

    def test_unknown_records_and_unacknowledged_writes_block_ownership(self):
        action = self.create("vpc", 10, "vpc")
        run = self.flow.load()
        del run["actions"]["vpc"]["acceptedAt"]
        self.flow.save(run)
        self.assertTrue(self.undo.plan()["blockers"])
        with self.assertRaises(WorkflowError):
            self.undo.apply("vpc", True)
        run["actions"]["vpc"] = {k: v for k, v in action.items() if k not in ("method", "path", "acceptedAt")}
        run["actions"]["vpc"]["disposition"] = "external"
        self.flow.save(run)
        self.assertTrue(self.undo.plan()["blockers"])

    def test_reused_resource_and_unattempted_plan_have_no_inverse(self):
        item = self.create("vpc", 10, "vpc")
        self.new_run("reuse")
        self.reused("vpc", 10, item["detailPath"], {"name": "vpc", "siteId": SITE})
        with self.assertRaises(WorkflowError):
            self.undo.apply("vpc", True)
        self.assertEqual(self.undo.plan()["operations"], [])
        self.api.objects[item["detailPath"]]["status"] = "Error"
        self.assertTrue(self.undo.plan()["blockers"])

    def test_association_requires_prewrite_baseline_and_preserves_other_links(self):
        kind = self.create("type", 6, "instance/type")
        self.api.objects["machine/" + MACHINE]["instanceTypeId"] = kind["resourceId"]
        with self.assertRaisesRegex(WorkflowError, "explicitly unassociated"):
            self.create("link", 7, kind["detailPath"] + "/machine", {"machineIds": [MACHINE]})
        self.assertEqual(len(self.api.writes), 1)

    def test_malformed_association_acknowledgement_keeps_ownership_uncertain(self):
        kind = self.create("type", 6, "instance/type")
        send = self.flow.transport
        def malformed(*args):
            send(*args)
            return [{"machineId": "wrong-machine", "instanceTypeId": kind["resourceId"]}], {}
        self.flow.transport = malformed
        with self.assertRaises(WorkflowError):
            self.create("link", 7, kind["detailPath"] + "/machine", {"machineIds": [MACHINE]})
        action = self.flow.load()["actions"]["link"]
        self.assertEqual(action["state"], "uncertain")
        self.assertNotIn("acceptedAt", action)
        self.flow.reconcile("link", "machine/" + MACHINE)
        self.assertTrue(self.undo.plan()["blockers"])

    def test_reassociated_machine_is_never_detached_from_its_new_type(self):
        kind = self.create("type", 6, "instance/type")
        self.create("link", 7, kind["detailPath"] + "/machine", {"machineIds": [MACHINE]})
        other_type = str(uuid.uuid4())
        self.api.objects["machine/" + MACHINE]["instanceTypeId"] = other_type
        with self.assertRaises(WorkflowError):
            self.undo.apply("link", True)
        self.assertEqual(self.api.objects["machine/" + MACHINE]["instanceTypeId"], other_type)
        self.assertEqual(len(self.api.writes), 2)

    def test_machine_must_be_released_before_undo_completes(self):
        instance = self.create("instance", 13, "instance", connection="tenant")
        self.api.objects[instance["detailPath"]]["machineId"] = MACHINE
        self.api.objects["machine/" + MACHINE].update(status="InUse", instanceId=instance["resourceId"])
        self.undo.apply("instance", True)
        self.assertEqual(self.undo.check()["operations"][0]["state"], "blocked")
        self.api.objects["machine/" + MACHINE].update(status="Ready", instanceId=None)
        self.assertEqual(self.undo.check()["state"], "restored")

    def test_derived_block_waits_for_parent_cleanup_and_is_never_deleted_directly(self):
        root = self.create("root", 2, "ipblock")
        allocation = self.create("network", 9, "allocation")
        block_id = str(uuid.uuid4())
        path = "ipblock/" + block_id
        self.api.objects[path] = {"id": block_id, "siteId": SITE, "status": "Ready"}
        self.reused("child", 9, path, {"siteId": SITE}, "derived", ["network"])
        self.undo.apply("network", True)
        with self.assertRaises(WorkflowError):
            self.undo.apply("child", True)
        with self.assertRaises(WorkflowError):
            self.undo.apply("root", True)
        self.api.objects.pop(path)
        self.undo.apply("root", True)
        self.assertEqual(self.undo.check()["state"], "restored")
        self.assertEqual([url.split("/nico/")[1] for url, method, _ in self.api.writes if method == "DELETE"], [allocation["detailPath"], root["detailPath"]])

    def test_preexisting_account_acceptance_is_blocked_but_new_account_is_removable(self):
        account = self.create("invite", 5, "tenant/account", {"tenantOrg": "tenant"})
        request = self.root / "accept.json"
        request.write_text("{}")
        request.chmod(0o600)
        spec = {"name": "accept", "step": 5, "connection": "tenant", "method": "PATCH",
                "path": account["detailPath"], "requestFile": str(request), "expected": {"tenantOrg": "tenant"}}
        self.flow.plan(spec)
        self.flow.apply("accept", True)
        self.assertEqual(self.undo.plan()["blockers"], [])
        self.undo.apply("invite", True)
        self.assertEqual(self.undo.check()["state"], "restored")
        self.api.objects[account["detailPath"]] = {"id": account["resourceId"], "tenantOrg": "tenant", "status": "Invited"}
        self.new_run("existing-account")
        self.flow.plan(spec)
        self.flow.apply("accept", True)
        self.assertIn("pre-existing account", self.undo.plan()["blockers"][0]["reason"])

    def test_missing_execute_and_hardware_registration_block(self):
        self.create("hardware", 3, "expected-machine")
        with self.assertRaises(WorkflowError):
            self.undo.apply("hardware")
        self.assertIn("Hardware discovery", self.undo.plan()["blockers"][0]["reason"])
        self.assertEqual(len(self.api.writes), 1)

    def test_concurrent_undo_sends_only_one_delete(self):
        self.create("vpc", 10, "vpc")
        self.api.delayed = True
        results = []
        def apply():
            try:
                results.append(self.undo.apply("vpc", True)["state"])
            except WorkflowError:
                results.append("blocked")
        threads = [threading.Thread(target=apply) for _ in range(2)]
        for thread in threads:
            thread.start()
        for thread in threads:
            thread.join(5)
        self.assertCountEqual(results, ["pending", "blocked"])
        self.assertEqual(len(self.api.writes), 2)

    def test_real_http_204_delete_and_structured_404_absence_check(self):
        requests, objects = [], copy.deepcopy(self.api.objects)
        resource = str(uuid.uuid4())

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def respond(self, body=None, code=200):
                self.send_response(code)
                self.send_header("Content-Type", "application/json")
                if isinstance(body, list):
                    self.send_header("X-Pagination", json.dumps({"pageNumber": 1, "pageSize": 100, "total": len(body)}))
                self.end_headers()
                if body is not None:
                    self.wfile.write(json.dumps(body).encode())

            def do_GET(self):
                path = self.path.split("/nico/")[1].split("?")[0]
                requests.append(("GET", path))
                if path in objects:
                    self.respond(objects[path])
                elif path == "vpc":
                    self.respond([v for k, v in objects.items() if k.startswith("vpc/")])
                else:
                    self.respond({}, 404)

            def do_POST(self):
                body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                objects["vpc/" + resource] = body | {"id": resource, "status": "Ready"}
                self.respond(objects["vpc/" + resource], 201)

            def do_DELETE(self):
                path = self.path.split("/nico/")[1]
                requests.append(("DELETE", path))
                objects.pop(path)
                self.respond(code=204)

        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(thread.join, 5)
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        profile = {"rest": {"base_url": "http://127.0.0.1:" + str(server.server_port), "org": "provider", "api_name": "nico"},
                   "auth": {"type": "token_command", "command": [sys.executable, "-c", "print('fixture-value')"]}}
        self.flow = Workflow(self.root / "http.json", lambda name: ("provider", profile))
        self.flow.init("provider", SITE)
        self.undo = Undo(self.flow)
        self.create("vpc", 10, "vpc")
        self.undo.apply("vpc", True)
        self.assertEqual(self.undo.check()["state"], "restored")
        self.assertEqual(sum(method == "DELETE" for method, _ in requests), 1)
        self.assertIn(("GET", "vpc"), requests)


if __name__ == "__main__":
    unittest.main()
