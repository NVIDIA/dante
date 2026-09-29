# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import base64
import contextlib
import copy
import hashlib
import io
import json
from pathlib import Path
import sqlite3
import tempfile
import unittest
from unittest.mock import patch

import managed_cli as policy


class ManagedCLIApprovalTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.addCleanup(patch.stopall)
        patch.object(policy, "STATE_ROOT", self.root).start()
        self.raw_key = bytes(range(32))
        self.device_id = hashlib.sha256(self.raw_key).hexdigest()
        self.key = base64.urlsafe_b64encode(self.raw_key).decode().rstrip("=")
        self.pem = "-----BEGIN PUBLIC KEY-----\n" + base64.b64encode(
            bytes.fromhex("302a300506032b6570032100") + self.raw_key
        ).decode() + "\n-----END PUBLIC KEY-----\n"
        self.request_id = "64760aa0-6cfb-4e89-a9fc-44facfa969ac"
        self.entry = {"deviceId": self.device_id, "publicKey": self.key,
                      "clientId": "cli", "clientMode": "cli", "role": "operator"}
        self.request = dict(self.entry, requestId=self.request_id, scopes=["operator.admin"])
        self.before = {"pending": [self.request], "paired": [dict(
            self.entry, scopes=["operator.pairing", "operator.write"])]}
        self.after = {"pending": [], "paired": [dict(
            self.entry, scopes=["operator.pairing", "operator.write", "operator.admin"])]}
        directory = self.root / "state"
        directory.mkdir()
        self.database = directory / "openclaw.sqlite"
        with sqlite3.connect(self.database) as conn:
            conn.execute("CREATE TABLE device_identities (identity_key TEXT, device_id TEXT, public_key_pem TEXT)")
            conn.execute("INSERT INTO device_identities VALUES ('primary', ?, ?)", (self.device_id, self.pem))

    def execute(self, before=None, recheck=None, after=None):
        before = self.before if before is None else before
        recheck = before if recheck is None else recheck
        after = self.after if after is None else after
        mock = patch.object(policy, "native", side_effect=[before, recheck, None, after]).start()
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            policy.approve(self.request_id)
        self.assertEqual(mock.call_args_list[2].args, ("approve", self.request_id))
        audit = json.loads(out.getvalue())
        self.assertEqual(audit, {"event": "managed-local-cli-admin-approved", "deviceId": self.device_id,
                                "requestId": self.request_id, "scopes": ["operator.admin"]})
        self.assertNotIn(self.key, out.getvalue())
        return mock

    def test_approves_only_exact_primary_and_leaves_browser_pending(self):
        browser = dict(self.request, deviceId="f" * 64, clientId="openclaw-control-ui", clientMode="webchat",
                       requestId="12345678-1234-1234-1234-123456789012")
        self.before["pending"].append(browser)
        self.after["pending"].append(browser)
        original = self.database.read_bytes()
        self.execute()
        self.assertEqual(self.database.read_bytes(), original, "identity database was modified")

    def test_openclaw_cli_alias(self):
        for data in (self.before, self.after):
            for entry in data["pending"] + data["paired"]:
                entry["clientId"] = "openclaw-cli"
        self.execute()

    def test_request_rejections_never_approve(self):
        changes = [
            {"deviceId": "f" * 64}, {"publicKey": "spoofed"}, {"clientId": "browser"},
            {"clientMode": "webchat"}, {"role": "node"}, {"roles": ["operator", "node"]},
            {"browserOrigin": "https://example.test"}, {"scopes": ["operator.write"]},
            {"scopes": ["operator.admin", "operator.approvals"]}, {"scopes": ["operator.admin", "operator.write"]},
            {"scopes": ["operator.admin", "operator.admin"]}, {"scopes": "operator.admin"},
            {"requestedScopes": ["operator.admin"]}, {"publicKeyPem": self.pem},
            {"approvedScopes": ["operator.admin"]}, {"requestId": "--latest"},
            {"requestId": "11111111-1111-1111-1111-111111111111"},
        ]
        for change in changes:
            with self.subTest(change=change):
                data = copy.deepcopy(self.before)
                data["pending"][0].update(change)
                with patch.object(policy, "native", return_value=data) as native:
                    with self.assertRaises(ValueError):
                        policy.approve(self.request_id)
                    self.assertTrue(all(call.args == ("list",) for call in native.call_args_list))

    def test_duplicate_or_unpaired_requests_rejected(self):
        for kind in ("duplicate-primary", "duplicate-request-id", "unpaired", "paired-key", "paired-scopes"):
            with self.subTest(kind=kind):
                data = copy.deepcopy(self.before)
                if kind.startswith("duplicate"):
                    duplicate = copy.deepcopy(data["pending"][0])
                    if kind == "duplicate-request-id":
                        duplicate["deviceId"] = "f" * 64
                    data["pending"].append(duplicate)
                elif kind == "unpaired":
                    data["paired"] = []
                elif kind == "paired-key":
                    data["paired"][0]["publicKey"] = "wrong"
                else:
                    data["paired"][0]["scopes"] = ["operator.superuser"]
                with patch.object(policy, "native", return_value=data) as native:
                    with self.assertRaises(ValueError):
                        policy.approve(self.request_id)
                    self.assertTrue(all(call.args == ("list",) for call in native.call_args_list))

    def test_request_change_before_approval_is_rejected(self):
        changed = copy.deepcopy(self.before)
        changed["pending"][0]["requestId"] = "11111111-1111-1111-1111-111111111111"
        with patch.object(policy, "native", side_effect=[self.before, changed]) as native:
            with self.assertRaises(ValueError):
                policy.approve(self.request_id)
            self.assertEqual(len(native.call_args_list), 2)

    def test_identity_change_before_approval_is_rejected(self):
        with patch.object(policy, "identity", side_effect=[(self.device_id, self.key), ("f" * 64, self.key)]):
            with patch.object(policy, "native", return_value=self.before) as native:
                with self.assertRaises(ValueError):
                    policy.approve(self.request_id)
                native.assert_called_once_with("list")

    def test_approval_must_be_confirmed(self):
        with patch.object(policy, "native", side_effect=[self.before, self.before, None, self.before]):
            with self.assertRaises(ValueError):
                policy.approve(self.request_id)

    def test_sqlite_identity_in_wal_is_read(self):
        conn = sqlite3.connect(self.database)
        self.addCleanup(conn.close)
        conn.execute("PRAGMA journal_mode=WAL")
        conn.execute("UPDATE device_identities SET device_id = ?", (self.device_id,))
        conn.commit()
        self.assertEqual(policy.identity(), (self.device_id, self.key))

    def test_json_fallback_only_when_sqlite_absent(self):
        directory = self.root / "identity"
        directory.mkdir()
        (directory / "device.json").write_text(json.dumps({"version": 1, "deviceId": self.device_id,
                                                          "publicKeyPem": self.pem}))
        with sqlite3.connect(self.database) as conn:
            conn.execute("DELETE FROM device_identities")
        with self.assertRaises(ValueError):
            policy.identity()
        self.database.unlink()
        self.assertEqual(policy.identity(), (self.device_id, self.key))

    def test_identity_binding_must_be_valid(self):
        with sqlite3.connect(self.database) as conn:
            conn.execute("UPDATE device_identities SET device_id = ?", ("f" * 64,))
        with self.assertRaises(ValueError):
            policy.identity()

    def test_native_approval_does_not_emit_tokens(self):
        secret = "sensitive-token-must-not-appear"
        result = type("Result", (), {"returncode": 0, "stdout": secret, "stderr": secret})()
        with patch.object(policy.subprocess, "run", return_value=result) as run:
            out = io.StringIO()
            with contextlib.redirect_stdout(out), contextlib.redirect_stderr(out):
                self.assertIsNone(policy.native("approve", self.request_id))
            self.assertEqual(out.getvalue(), "")
            self.assertEqual(run.call_args.args[0], ["openclaw", "devices", "approve", self.request_id, "--json"])

    def test_failure_does_not_emit_tokens(self):
        secret = "sensitive-token-must-not-appear"
        with patch.object(policy, "native", side_effect=ValueError(secret)):
            out = io.StringIO()
            with contextlib.redirect_stdout(out), contextlib.redirect_stderr(out):
                self.assertEqual(policy.main(self.request_id), 1)
            self.assertNotIn(secret, out.getvalue())
            self.assertNotIn(self.key, out.getvalue())
            self.assertIn("failed closed", out.getvalue())


if __name__ == "__main__":
    unittest.main()
