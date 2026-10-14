# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Collection coverage and scoped reader behavior survive compact presentation."""

import contextlib
import io
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
import nico_read
from read_output import emit, summarize


class CompactReadTests(unittest.TestCase):
    def test_projection_preserves_partial_coverage_and_counts_every_collected_row(self):
        result = {"data": [{"id": str(i), "status": "Ready" if i < 22 else "Error",
                            "devices": ["large"] * 1000} for i in range(25)],
                  "complete": False, "error": "page failed", "pages": 1,
                  "observation": {"requests": [{"method": "GET", "outcome": "success"}]}}
        compact = summarize(result)
        self.assertFalse(compact["complete"])
        self.assertEqual(compact["error"], result["error"])
        self.assertEqual(compact["observation"], result["observation"])
        self.assertEqual(len(compact["data"]), 20)
        self.assertEqual(compact["projection"]["omitted_rows"], 5)
        self.assertEqual(compact["projection"]["status_counts_in_collected_rows"], {"Ready": 22, "Error": 3})
        self.assertIn("devices", compact["projection"]["omitted_fields_in_displayed_rows"])
        self.assertEqual(len(result["data"]), 25)

    def test_full_evidence_is_private_and_never_overwritten(self):
        result = {"data": [{"id": "1", "devices": ["full evidence"]}], "complete": True}
        with tempfile.TemporaryDirectory() as tmp, contextlib.redirect_stdout(io.StringIO()) as out:
            path = Path(tmp) / "evidence.json"
            emit(result, True, path)
            self.assertEqual(json.loads(path.read_text()), result)
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
            self.assertEqual(json.loads(out.getvalue())["full_evidence_file"], str(path))
            with self.assertRaises(FileExistsError):
                emit({"data": []}, True, path)
            self.assertEqual(json.loads(path.read_text()), result)

    def test_named_list_maps_to_verified_path_scope_and_pagination(self):
        site = "00000000-0000-4000-8000-000000000001"
        evidence = {"data": [], "complete": True}
        with patch.object(nico_read, "load_connection", return_value=("lab", {})), \
                patch.object(nico_read.Reader, "rest", return_value=evidence) as read, \
                contextlib.redirect_stdout(io.StringIO()) as out:
            self.assertEqual(nico_read.main(["--connection", "lab", "list", "machines", "--site", site]), 0)
        read.assert_called_once_with("machine", {"siteId": site}, True)
        self.assertEqual(json.loads(out.getvalue())["projection"]["collected_rows"], 0)

    def test_invalid_scope_does_not_load_credentials(self):
        with patch.object(nico_read, "load_connection") as load, contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(nico_read.main(["list", "tenants", "--site", "lab"]), 1)
        load.assert_not_called()

    def test_partial_collection_returns_failure_with_evidence(self):
        with patch.object(nico_read, "load_connection", return_value=("lab", {})), \
                patch.object(nico_read.Reader, "rest", return_value={"data": [{"id": "1"}], "complete": False, "error": "page failed"}), \
                contextlib.redirect_stdout(io.StringIO()) as out:
            self.assertEqual(nico_read.main(["list", "tenants"]), 1)
        self.assertFalse(json.loads(out.getvalue())["complete"])

    def test_full_list_keeps_nested_fields_without_changing_coverage(self):
        result = {"data": [{"id": "one", "health": {"alerts": [{"id": "fault"}]}}], "complete": True}
        with patch.object(nico_read, "load_connection", return_value=("lab", {})), \
                patch.object(nico_read.Reader, "rest", return_value=result), \
                contextlib.redirect_stdout(io.StringIO()) as out:
            self.assertEqual(nico_read.main(["list", "machines", "--full"]), 0)
        self.assertEqual(json.loads(out.getvalue()), result)
