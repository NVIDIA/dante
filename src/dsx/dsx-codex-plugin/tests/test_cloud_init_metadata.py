#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Preserve typed public OS metadata while keeping boot content private.

All responses and credentials are synthetic; HTTP and workflow state are local.
"""
import copy
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest import mock

PLUGIN = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(PLUGIN / "scripts"))
import nico_read as read
import nico_workflow as workflow

SITE = "11111111-1111-4111-8111-111111111111"
OS = "22222222-2222-4222-8222-222222222222"
CANARY = "synthetic-boot-content-must-remain-private"


class CloudInitMetadataTests(unittest.TestCase):
    def test_exact_booleans_survive_redaction_without_coercion(self):
        for value in (True, False):
            with self.subTest(value=value):
                result = read.redact({"isCloudInit": value})
                self.assertIs(result["isCloudInit"], value)

    def test_real_reader_preserves_flag_and_redacts_boot_content(self):
        reader = read.Reader({"rest": {"base_url": "https://fixture.invalid",
                                      "org": "demo", "api_name": "nico"}})
        reader.token = "synthetic-fixture-token"
        body = {"id": OS, "status": "Ready", "isCloudInit": True,
                "userData": CANARY, "ipxeScript": CANARY}
        with mock.patch.object(read, "http_json", return_value=(body, {})) as send:
            result = reader.rest("operating-system/" + OS)
        self.assertIs(result["data"]["isCloudInit"], True)
        self.assertNotIn(CANARY, json.dumps(result))
        self.assertEqual(send.call_args.kwargs["headers"]["Authorization"],
                         "Bearer synthetic-fixture-token")

    def test_nested_mcp_json_preserves_only_boolean_metadata(self):
        payload = {"content": [{"type": "text", "text": json.dumps([
            {"isCloudInit": False, "userData": CANARY}])}]}
        result = read.redact(payload)
        nested = json.loads(result["content"][0]["text"])
        self.assertIs(nested[0]["isCloudInit"], False)
        self.assertEqual(nested[0]["userData"], "[REDACTED]")

    def test_expected_booleans_are_accepted(self):
        for value in (True, False):
            with self.subTest(value=value):
                self.assertTrue(workflow.safe_expected({"isCloudInit": value}))

    def test_nonboolean_values_remain_redacted_and_rejected(self):
        for value in (CANARY, "true", "false", 0, 1, None,
                      {"userData": CANARY}, [True], [CANARY]):
            with self.subTest(value=value):
                result = read.redact({"isCloudInit": value})
                self.assertEqual(result["isCloudInit"], "[REDACTED]")
                self.assertFalse(workflow.safe_expected({"isCloudInit": value}))

    def test_case_variants_and_similar_sensitive_keys_stay_protected(self):
        for key in ("iscloudinit", "IsCloudInit", "isCloudInitToken",
                    "isCloudInitDebug", "cloudInit", "cloud-init", "cloud_init",
                    "userData", "ipxeScript", "password", "authorization"):
            with self.subTest(key=key):
                self.assertEqual(read.redact({key: True})[key], "[REDACTED]")
                self.assertFalse(workflow.safe_expected({key: True}))

    def test_boolean_does_not_exempt_sensitive_parent_or_sibling(self):
        payload = {"cloudInit": {"isCloudInit": True, "config": CANARY},
                   "nested": {"isCloudInit": True, "password": CANARY}}
        result = read.redact(payload)
        self.assertEqual(result["cloudInit"], "[REDACTED]")
        self.assertIs(result["nested"]["isCloudInit"], True)
        self.assertEqual(result["nested"]["password"], "[REDACTED]")
        self.assertFalse(workflow.safe_expected(payload))

    def test_url_parameter_and_read_argument_guards_are_unchanged(self):
        result = read.redact("https://fixture.invalid/?isCloudInit=" + CANARY)
        self.assertNotIn(CANARY, result)
        with self.assertRaises(read.ReadError):
            read.validate_arguments({"isCloudInit": True})

    def recorded_os(self, expected_value, actual_value):
        temp = tempfile.TemporaryDirectory(prefix="nico-os-metadata-")
        self.addCleanup(temp.cleanup)
        profile = {"rest": {"base_url": "https://fixture.invalid",
                            "org": "demo", "api_name": "nico"}}
        def factory(profile):
            reader = read.Reader(profile)
            reader.token = "synthetic-fixture-token"
            return reader
        flow = workflow.Workflow(Path(temp.name) / "run.json",
                                 resolver=lambda name: (name, copy.deepcopy(profile)),
                                 reader_factory=factory)
        flow.init("lab", SITE)
        flow.plan({"name": "selected-os", "step": 12,
                   "detailPath": "operating-system/" + OS,
                   "expected": {"id": OS, "isCloudInit": expected_value},
                   "readyStates": ["Ready"]}, external=True)
        body = {"id": OS, "isCloudInit": actual_value,
                "status": "Ready", "userData": CANARY}
        with mock.patch.object(read, "http_json", return_value=(body, {})):
            result = flow.check("selected-os")
        self.assertNotIn(CANARY, flow.path.read_text())
        return result

    def test_workflow_records_and_verifies_true_metadata(self):
        self.assertEqual(self.recorded_os(True, True)["state"], "verified")

    def test_workflow_can_distinguish_false_metadata(self):
        self.assertEqual(self.recorded_os(False, False)["state"], "verified")

    def test_wrong_boolean_cannot_satisfy_expected_os_gate(self):
        self.assertEqual(self.recorded_os(True, False)["state"], "mismatch")

    def test_malformed_sensitive_value_cannot_satisfy_os_gate(self):
        self.assertEqual(self.recorded_os(True, CANARY)["state"], "mismatch")


if __name__ == "__main__":
    unittest.main(verbosity=2)
