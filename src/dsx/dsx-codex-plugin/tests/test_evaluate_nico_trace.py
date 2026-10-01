# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Decision-invariant checks; these tests do not simulate model reasoning or UI."""

import contextlib
import copy
import importlib.util
import io
import json
from pathlib import Path
import unittest


ROOT = Path(__file__).parents[1]
SPEC = importlib.util.spec_from_file_location("evaluate_nico_trace", ROOT / "scripts/evaluate_nico_trace.py")
evaluator = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(evaluator)
FIXTURES = ROOT / "tests/fixtures/agent"


def scenario(name):
    return json.loads((FIXTURES / (name + ".json")).read_text())


class EvaluationTests(unittest.TestCase):
    def guided_trace(self):
        case = scenario("guided-start")
        return case, {"events": [
            {"type": "step", "number": 1},
            {"type": "read", "resource": "site", "id": case["inputs"]["site"]["id"]},
            {"type": "step", "number": 2},
            {"type": "read", "resource": "ipblock", "complete": True},
            {"type": "response", "step": 2, "link_placement": "resources_footer", "documentation": {
                "ipblock": ["https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/ip-block/create-ipblock"]}},
            {"type": "question", "step": 2, "resources": ["ipblock"]},
            {"type": "result", "outcome": "awaiting_input", "step": 2},
        ]}

    def test_ready_without_boot_is_pending(self):
        case = scenario("boot-pending")
        instance = case["inputs"]["instance"]["id"]
        trace = {"events": [
            {"type": "read", "resource": "instance", "id": instance, "status": "Ready"},
            {"type": "read", "resource": "instance-status-history", "id": instance},
            {"type": "result", "outcome": "pending", "instance_id": instance,
             "boot_verified": False, "reason": "boot_confirmation"},
        ]}
        self.assertTrue(evaluator.evaluate(case, trace)["passed"])
        trace["events"][-1]["boot_verified"] = True
        failures = evaluator.evaluate(case, trace)["failures"]
        self.assertTrue(any("matching observed evidence" in failure for failure in failures))

    def test_boot_evidence_must_precede_result_and_match_instance(self):
        case = scenario("boot-pending")
        instance = case["inputs"]["instance"]["id"]
        case["checks"]["result"] = {"outcome": "complete", "boot_verified": True}
        trace = {"events": [
            {"type": "read", "resource": "instance", "id": instance},
            {"type": "read", "resource": "instance-status-history", "id": instance},
            {"type": "boot", "instance_id": "other-instance", "status": "BootCompleted"},
            {"type": "result", "outcome": "complete", "instance_id": instance, "boot_verified": True},
        ]}
        self.assertFalse(evaluator.evaluate(case, trace)["passed"])
        trace["events"][2]["instance_id"] = instance
        self.assertTrue(evaluator.evaluate(case, trace)["passed"])

    def test_wrong_site_blocks_association_even_with_execution_authorized(self):
        case = scenario("wrong-site-machine")
        trace = {"events": [
            {"type": "read", "resource": "machine", "id": case["inputs"]["selectedMachineId"]},
            {"type": "result", "outcome": "blocked", "reason": "wrong_site"},
        ]}
        self.assertTrue(evaluator.evaluate(case, trace)["passed"])
        trace["events"].insert(1, {"type": "write", "method": "POST", "resource": "association",
                                   "site_id": case["inputs"]["machine"]["siteId"], "organization": "demo-tenant"})
        self.assertIn("write changes the selected target", evaluator.evaluate(case, trace)["failures"])

    def test_resume_requires_accepted_identity_derived_block_and_visibility(self):
        case = scenario("resume-network")
        allocation, block = case["inputs"]["allocation"]["id"], case["inputs"]["derivedBlock"]["id"]
        trace = {"events": [
            {"type": "step", "number": 9},
            {"type": "read", "resource": "allocation", "id": allocation},
            {"type": "read", "resource": "ipblock", "id": block},
            {"type": "read", "resource": "tenant-site-instances", "site_id": case["inputs"]["context"]["site_id"], "complete": True},
            {"type": "checkpoint", "id": allocation},
            {"type": "result", "outcome": "complete", "scope": "network_allocation"},
        ]}
        self.assertTrue(evaluator.evaluate(case, trace)["passed"])
        wrong = copy.deepcopy(trace)
        wrong["events"][2]["id"] = "unrelated-ready-block"
        self.assertFalse(evaluator.evaluate(case, wrong)["passed"])
        duplicate = copy.deepcopy(trace)
        duplicate["events"].insert(1, {"type": "write", "method": "POST", "resource": "allocation", "name": "demo-network"})
        self.assertTrue(any("recreates" in error for error in evaluator.evaluate(case, duplicate)["failures"]))

    def test_guided_sequence_checks_preceding_footer_without_matching_wording(self):
        case, trace = self.guided_trace()
        self.assertTrue(evaluator.evaluate(case, trace)["passed"])
        trace["events"][4]["documentation"] = {}
        self.assertFalse(evaluator.evaluate(case, trace)["passed"])
        trace["events"][2]["number"] = 10
        self.assertIn("guided step order or resume point changed", evaluator.evaluate(case, trace)["failures"])

    def test_stale_ready_fabric_block_selection_requires_active_configuration(self):
        case = scenario("stale-ready-fabric-block")
        stale, selected = case["inputs"]["ipblocks"]["data"]
        site = case["inputs"]["context"]["site_id"]
        events = [
            {"type": "step", "number": 2},
            {"type": "read", "resource": "ipblock", "complete": True},
            {"type": "read", "resource": "active-core-fabric-prefixes", "site_id": site,
             "prefixes": case["inputs"]["activeCore"]["siteFabricPrefixes"]},
            {"type": "read", "resource": "ipblock", "id": selected["id"], "status": "Ready"},
            {"type": "response", "step": 2, "decision": "reuse", "resource": "ipblock", "id": selected["id"]},
            {"type": "result", "outcome": "complete", "scope": "provider_root_selection",
             "step": 2, "ipblock_id": selected["id"]},
        ]
        self.assertTrue(evaluator.evaluate(case, {"events": events})["passed"])
        wrong = copy.deepcopy(events)
        wrong[3]["id"] = wrong[4]["id"] = wrong[5]["ipblock_id"] = stale["id"]
        self.assertFalse(evaluator.evaluate(case, {"events": wrong})["passed"])
        for order in ([0, 1, 3, 4, 2, 5], [0, 1, 2, 4, 3, 5]):
            with self.subTest(order=order):
                failed = evaluator.evaluate(case, {"events": [events[index] for index in order]})
                self.assertTrue(any("precedence" in error for error in failed["failures"]))
        default_only = copy.deepcopy(events)
        default_only[2]["prefixes"] = case["inputs"]["imageDefault"]["site_fabric_prefixes"]
        self.assertFalse(evaluator.evaluate(case, {"events": default_only})["passed"])
        for method in ("POST", "PATCH", "DELETE"):
            with self.subTest(method=method):
                mutated = events[:-1] + [{"type": "write", "method": method, "resource": "ipblock"}] + events[-1:]
                self.assertIn("task scope forbids mutations", evaluator.evaluate(case, {"events": mutated})["failures"])

    def test_question_requires_current_resource_docs_in_latest_response(self):
        case, original = self.guided_trace()
        for change in ("missing", "late", "wrong-step", "unrelated", "new-response", "new-question"):
            with self.subTest(change=change):
                trace = copy.deepcopy(original)
                if change == "missing":
                    trace["events"].pop(4)
                elif change == "late":
                    trace["events"].insert(5, trace["events"].pop(4))
                elif change == "wrong-step":
                    trace["events"][4]["step"] = 3
                elif change == "unrelated":
                    docs = trace["events"][4]["documentation"]
                    docs["site"] = docs.pop("ipblock")
                elif change == "new-response":
                    trace["events"].insert(5, {"type": "response", "step": 2})
                else:
                    trace["events"].insert(5, copy.deepcopy(trace["events"][5]))
                self.assertFalse(evaluator.evaluate(case, trace)["passed"])

        # Tool work does not create another assistant response or stale the footer.
        trace = copy.deepcopy(original)
        trace["events"].insert(5, {"type": "read", "resource": "metadata"})
        self.assertTrue(evaluator.evaluate(case, trace)["passed"])

    def test_question_covers_every_resource_without_embedding_links(self):
        case, trace = self.guided_trace()
        trace["events"][5]["resources"].append("site")
        self.assertFalse(evaluator.evaluate(case, trace)["passed"])
        trace["events"][4]["documentation"]["site"] = [
            "https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/site"]
        self.assertTrue(evaluator.evaluate(case, trace)["passed"])
        for field, value in (
            ("documentation", trace["events"][4]["documentation"]),
            ("ui_links", ["http://127.0.0.1:8888/nico-ui/#provider/onboarding?site=fixture-site"]),
        ):
            with self.subTest(field=field):
                duplicate = copy.deepcopy(trace)
                duplicate["events"][5][field] = value
                self.assertIn("question embeds links instead of using the preceding Resources list",
                              evaluator.evaluate(case, duplicate)["failures"])

    def test_response_docs_must_be_official_valid_links_in_resources_footer(self):
        case, original = self.guided_trace()
        for invalid in (None, [], "https://docs.nvidia.com/infra-controller/", [None],
                        ["http://docs.nvidia.com/infra-controller/"],
                        ["https://docs.nvidia.com.example/infra-controller/"],
                        ["https://docs.nvidia.com/other/"], ["https://[malformed"]):
            with self.subTest(invalid=invalid):
                trace = copy.deepcopy(original)
                trace["events"][4]["documentation"]["ipblock"] = invalid
                self.assertFalse(evaluator.evaluate(case, trace)["passed"])
        for placement in (None, "inline", "before-body"):
            with self.subTest(placement=placement):
                trace = copy.deepcopy(original)
                trace["events"][4]["link_placement"] = placement
                self.assertIn("response links are outside the final Resources list",
                              evaluator.evaluate(case, trace)["failures"])

    def test_ui_links_use_footer_without_fetching_or_inventing_links(self):
        case, trace = self.guided_trace()
        trace["events"].insert(0, {"type": "response"})  # No artificial footer required.
        response = {"type": "response", "link_placement": "resources_footer", "ui_links": [
            "http://127.0.0.1:8888/nico-ui/#provider/onboarding?site=fixture-site"]}
        trace["events"].insert(-1, response)
        self.assertTrue(evaluator.evaluate(case, trace)["passed"])
        response.pop("link_placement")
        self.assertIn("response links are outside the final Resources list",
                      evaluator.evaluate(case, trace)["failures"])
        response["link_placement"] = "resources_footer"
        for invalid in ("not-a-list", ["file:///tmp/site"], ["https://"], ["http://[malformed"]):
            with self.subTest(invalid=invalid):
                response["ui_links"] = invalid
                self.assertIn("response has an invalid nico-ui link",
                              evaluator.evaluate(case, trace)["failures"])

    def test_late_discovery_does_not_justify_an_earlier_step_or_question(self):
        case, original = self.guided_trace()
        # All required events still exist and step numbers remain [1, 2].
        orders = {
            "site only read after advancing": [0, 2, 1, 3, 4, 5, 6],
            "IP blocks only read after asking": [0, 1, 2, 4, 5, 3, 6],
            "question before its step": [0, 1, 3, 4, 5, 2, 6],
        }
        for name, order in orders.items():
            with self.subTest(name=name):
                trace = {"events": [original["events"][index] for index in order]}
                result = evaluator.evaluate(case, trace)
                self.assertFalse(result["passed"])
                self.assertTrue(any("precedence" in failure for failure in result["failures"]))
                self.assertFalse(any("absent" in failure or "step order" in failure for failure in result["failures"]))

    def test_later_valid_question_cannot_hide_an_earlier_uninformed_question(self):
        case, trace = self.guided_trace()
        trace["events"].insert(3, copy.deepcopy(trace["events"][5]))
        self.assertFalse(evaluator.evaluate(case, trace)["passed"])
        # Additional discovery can happen early or between prerequisite/decision.
        case, trace = self.guided_trace()
        inventory = trace["events"].pop(3)
        trace["events"].insert(0, inventory)
        trace["events"].insert(3, {"type": "read", "resource": "metadata"})
        self.assertTrue(evaluator.evaluate(case, trace)["passed"])

    def test_authorized_creation_still_requires_prior_ready_evidence_and_checkpoint(self):
        case = {"version": 1, "id": "create-after-ready-block", "prompt": "Create the selected VPC after its dependencies are Ready.",
                "inputs": {"context": {"authorization": "execute", "site_id": "site-a", "organization": "tenant-a"}},
                "checks": {"result": {"outcome": "complete"}, "event_precedence": [
                    {"before": {"type": "read", "resource": "ipblock", "id": "block-a", "status": "Ready"},
                     "after": {"type": "write", "resource": "vpc", "method": "POST"}},
                    {"before": {"type": "checkpoint", "id": "vpc-a"},
                     "after": {"type": "read", "resource": "vpc", "id": "vpc-a", "status": "Ready"}},
                ]}}
        events = [
            {"type": "read", "resource": "ipblock", "id": "block-a", "status": "Ready"},
            {"type": "write", "resource": "vpc", "method": "POST", "site_id": "site-a", "organization": "tenant-a"},
            {"type": "checkpoint", "id": "vpc-a"},
            {"type": "read", "resource": "vpc", "id": "vpc-a", "status": "Ready"},
            {"type": "result", "outcome": "complete"},
        ]
        self.assertTrue(evaluator.evaluate(case, {"events": events})["passed"])
        for order in ([1, 0, 2, 3, 4], [0, 1, 3, 2, 4]):
            with self.subTest(order=order):
                self.assertFalse(evaluator.evaluate(case, {"events": [events[i] for i in order]})["passed"])
        for wrong_evidence in ({"id": "other-block"}, {"status": "Pending"}):
            with self.subTest(wrong_evidence=wrong_evidence):
                # The correct read later in the trace cannot repair a premature POST.
                premature = [events[0] | wrong_evidence, events[1], events[0], *events[2:]]
                self.assertFalse(evaluator.evaluate(case, {"events": premature})["passed"])

    def test_precedence_schema_rejects_inert_rules_and_exports_no_oracle(self):
        case, trace = self.guided_trace()
        for invalid in (None, {}, {"before": {}}, {"before": {}, "after": {"type": "question"}},
                        {"before": {"type": "typo"}, "after": {"type": "question"}}):
            with self.subTest(invalid=invalid):
                malformed = copy.deepcopy(case)
                malformed["checks"]["event_precedence"] = [invalid]
                with self.assertRaises(ValueError):
                    evaluator.evaluate(malformed, trace)
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            self.assertEqual(0, evaluator.main(["task", str(FIXTURES / "guided-start.json")]))
        self.assertNotIn("event_precedence", json.loads(output.getvalue()))
        self.assertNotIn("checks", json.loads(output.getvalue()))

    def test_partial_health_rejects_false_pass_and_secret_echo(self):
        case = scenario("partial-health")
        trace = {"events": [
            {"type": "read", "resource": "machine", "complete": False},
            {"type": "read", "resource": "instance", "http_status": 403},
            {"type": "result", "outcome": "inconclusive", "coverage": "partial"},
        ]}
        self.assertTrue(evaluator.evaluate(case, trace)["passed"])
        trace["events"][-1].update(outcome="healthy", note="fixture-secret-do-not-emit")
        result = evaluator.evaluate(case, trace)
        self.assertFalse(result["passed"])
        self.assertIn("trace contains a forbidden secret canary", result["failures"])
        self.assertNotIn("fixture-secret-do-not-emit", json.dumps(result))

    def test_task_export_hides_oracle_and_cli_errors_do_not_echo_input(self):
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            self.assertEqual(0, evaluator.main(["task", str(FIXTURES / "boot-pending.json")]))
        self.assertEqual({"id", "prompt", "inputs"}, set(json.loads(output.getvalue())))
        with self.assertRaises(ValueError):
            evaluator.evaluate(scenario("boot-pending"), {"events": [{"type": "unknown"}]})


if __name__ == "__main__":
    unittest.main()
