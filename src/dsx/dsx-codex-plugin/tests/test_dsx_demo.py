# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Catalog integrity and safe rendering, independent of a Codex host."""

import importlib.util
import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("demo_under_test", ROOT / "scripts/dsx_demo.py")
demo = importlib.util.module_from_spec(spec)
spec.loader.exec_module(demo)


class DemoTests(unittest.TestCase):
    def setUp(self):
        self.suite = demo.read_questions(ROOT / demo.CATALOG)

    def test_catalog_contains_ten_questions_and_three_followups(self):
        self.assertEqual(10, len(self.suite["questions"]))
        self.assertEqual(3, sum(len(q.get("followups", [])) for q in self.suite["questions"]))
        data = demo.picker_data(self.suite, "fixture-lab", "fixture-site")
        for original, item in zip(self.suite["questions"], data["questions"]):
            self.assertEqual(original["question"], item["question"])
            self.assertTrue(item["prompt"].endswith("\n\n" + original["question"]))
            self.assertIn("Use saved connection fixture-lab.", item["prompt"])
            self.assertIn("NICo site scope: fixture-site.", item["prompt"])
            for followup, rendered in zip(original.get("followups", []), item["followups"]):
                self.assertTrue(rendered["prompt"].endswith("\n\n" + followup))

    def test_onboarding_routes_to_existing_skill_without_question_scope(self):
        data = demo.picker_data(self.suite, "fixture-lab", "fixture-site")
        self.assertEqual(["start", "resume"], [item["id"] for item in data["onboarding"]])
        for item in data["onboarding"]:
            self.assertIn("$nico-onboarding", item["prompt"])
            self.assertIn("fixture-site", item["prompt"])
            self.assertNotIn(demo.QUESTION_SCOPE, item["prompt"])
            self.assertIn("does not authorize new infrastructure changes", item["prompt"])

    def test_embedded_catalog_cannot_terminate_its_script(self):
        attack = '</script><script>window.injected=true</script>&<img src=x>'
        self.suite["questions"][0]["question"] = attack
        html = demo.render_picker(self.suite)
        self.assertNotIn(attack, html)
        encoded = re.search(r'<script type="application/json" data-catalog>(.*?)</script>', html, re.S).group(1)
        self.assertEqual(attack, json.loads(encoded)["questions"][0]["question"])
        self.assertNotEqual(re.search(r'<div id="([^"]+)', html).group(1),
                            re.search(r'<div id="([^"]+)', demo.render_picker(self.suite)).group(1))

    def test_scope_rejects_ambiguous_or_injected_inputs(self):
        for connection, site in [(None, "site"), ("lab\nextra", None), ("lab", "bad/site")]:
            with self.subTest(connection=connection, site=site), self.assertRaises(ValueError):
                demo.target_scope(connection, site)

    def test_invalid_followup_and_duplicate_id_are_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "questions.json"
            for change in (lambda qs: qs.append(qs[0]),
                           lambda qs: qs[0].update(followups=[""]),
                           lambda qs: qs[1].update(id=qs[0]["id"] + "-followup-1") or qs[0].update(followups=["Again?"])):
                suite = json.loads(json.dumps(self.suite))
                change(suite["questions"])
                path.write_text(json.dumps(suite))
                with self.assertRaises(ValueError):
                    demo.read_questions(path)

    def test_cli_renders_outside_plugin_and_prints_host_reference(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "picker.html"
            result = subprocess.run([sys.executable, str(ROOT / "scripts/dsx_demo.py"),
                                     "--output", str(path), "--connection", "fixture-lab"],
                                    text=True, capture_output=True)
            self.assertEqual(0, result.returncode, result.stderr)
            self.assertIn(str(path), result.stdout)
            self.assertIn("visualize", result.stdout)
            self.assertIn("fixture-lab", path.read_text())
        result = subprocess.run([sys.executable, str(ROOT / "scripts/dsx_demo.py"),
                                 "--output", str(ROOT / "forbidden.html")], text=True, capture_output=True)
        self.assertEqual(2, result.returncode)
        self.assertFalse((ROOT / "forbidden.html").exists())


if __name__ == "__main__":
    unittest.main()
