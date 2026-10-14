# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Catalog integrity and safe rendering, independent of a Codex host."""

import importlib.util
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "scripts"))
spec = importlib.util.spec_from_file_location("demo_under_test", ROOT / "scripts/dsx_demo.py")
demo = importlib.util.module_from_spec(spec)
spec.loader.exec_module(demo)


class DemoTests(unittest.TestCase):
    def setUp(self):
        self.suite = demo.read_questions(ROOT / demo.CATALOG)

    def test_access_check_runs_every_question_and_retains_independent_failures(self):
        from nico_read import ReadError
        calls = []
        def inspect(topic):
            calls.append(topic)
            if topic == "quotas":
                raise ReadError("HTTP 403")
            return {"complete": topic != "vms", "coverage": [{"source": topic, "complete": topic != "vms"}]}
        with patch("nico_read.load_connection", return_value=("lab", {})), patch("dsx_inspect.Inspector") as inspector:
            inspector.return_value.run.side_effect = inspect
            report = demo.check_access(self.suite, "lab")
        self.assertEqual(calls, [q["inspection"] for q in self.suite["questions"]])
        self.assertFalse(report["complete"])
        self.assertEqual([c["topic"] for c in report["checks"] if not c["complete"]], ["vms", "quotas"])
        self.assertEqual(report["checks"][4]["error"], "HTTP 403")
        self.assertTrue(report["checks"][-1]["complete"])

    def test_access_check_rejects_missing_connection_without_claiming_empty_inventory(self):
        from nico_read import ReadError
        with patch("nico_read.load_connection", side_effect=ReadError("Selected connection does not exist")):
            report = demo.check_access(self.suite, "missing")
        self.assertFalse(report["complete"])
        self.assertEqual(len(report["checks"]), 10)
        self.assertTrue(all(c["error"] == "Selected connection does not exist" for c in report["checks"]))

    def test_picker_preserves_all_ten_benchmark_questions(self):
        self.assertEqual(10, len(self.suite["questions"]))
        data = demo.picker_data(self.suite, "fixture-lab", "fixture-site")
        for original, item in zip(self.suite["questions"], data["questions"]):
            self.assertNotIn("followups", item)
            self.assertEqual(original["question"], item["question"])
            self.assertTrue(item["prompt"].endswith("\n\n" + original["question"]))
            self.assertIn("Use saved connection fixture-lab.", item["prompt"])
            self.assertIn("NICo site scope: fixture-site.", item["prompt"])
            expected_skills = ["$" + name for name in demo.question_skills(original)]
            for skill in expected_skills:
                self.assertIn(skill, item["prompt"])
            self.assertEqual(demo.question_prompt(original, "fixture-lab", "fixture-site"),
                             item["prompt"])

    def test_product_skill_routing_is_minimal_and_specific(self):
        cases = [
            ({"products": ["NICo"]}, "Use $nico to answer this question."),
            ({"products": ["NICo", "RMS"]}, "Use $nico and $rms to answer this question."),
            ({"products": ["LaunchLayer", "VMaaS"]},
             "Use $launchlayer and $vmaas to answer this question."),
            ({"products": []}, "Use $nico to answer this question."),
            ({"products": [], "skills": ["nico-health"]}, "Use $nico-health to answer this question."),
        ]
        for question, expected in cases:
            with self.subTest(products=question["products"]):
                routing = demo.skill_routing(question)
                self.assertTrue(routing.startswith(expected + "\n"))
                for skill in demo.question_skills(question):
                    self.assertIn(str(ROOT / "skills" / skill / "SKILL.md"), routing)

    def test_invocation_modes_isolate_discovery_from_picker_handoff(self):
        question = {"products": ["NICo"], "question": "List tenant accounts."}
        implicit = demo.question_prompt(question, "lab", invocation="implicit")
        explicit = demo.question_prompt(question, "lab", invocation="explicit")
        picker = demo.question_prompt(question, "lab", plugin_root=Path('/installed/plugin'))
        self.assertNotIn('$nico', implicit)
        self.assertNotIn('SKILL.md', implicit)
        self.assertIn('$nico', explicit)
        self.assertNotIn('SKILL.md', explicit)
        self.assertIn('/installed/plugin/skills/nico/SKILL.md', picker)
        self.assertNotIn(str(ROOT), picker)
        for prompt in (implicit, explicit, picker):
            self.assertTrue(prompt.endswith('\n\n' + question['question']))
            self.assertIn('Use saved connection lab.', prompt)
            self.assertIn(demo.QUESTION_PRESENTATION, prompt)

    def test_prepared_questions_route_to_supported_scoped_reports(self):
        from dsx_inspect import TOPICS
        self.assertEqual(set(demo.QUESTION_INSPECTIONS), set(TOPICS))
        for question in self.suite["questions"]:
            routing = demo.inspection_routing(question, "lab", "site-a", Path('/installed/plugin with spaces'))
            command = shlex.split(routing.splitlines()[0].split(': ', 1)[1])
            self.assertEqual(command, ['python3', '/installed/plugin with spaces/scripts/nico_read.py',
                                      '--connection', 'lab', 'inspect', question['inspection'], '--site', 'site-a'])
            self.assertIn(routing, demo.question_prompt(question, "lab", "site-a", plugin_root=Path('/installed/plugin with spaces')))
        question = next(q for q in self.suite['questions'] if q['id'] == 'infra-imaging-bringup')
        self.assertEqual(question['inspection'], 'bringup')
        self.assertEqual(demo.inspection_routing(question), '')
        self.assertEqual(demo.inspection_routing({'question': 'custom'}, 'lab'), '')
        with self.assertRaises(ValueError):
            demo.inspection_routing({'inspection': 'bringup; echo wrong'}, 'lab')

    @staticmethod
    def payload(html):
        return json.loads(re.search(r'<script type="application/json" data-catalog>(.*?)</script>', html, re.S).group(1))

    def test_selection_precedence_and_ambiguity(self):
        for explicit, default, names, expected in [
            ("b", "a", ["a", "b"], "b"),
            (None, "a", ["a", "b"], "a"),
            (None, None, ["b"], "b"),
            (None, None, ["a", "b"], None),
            (None, None, [], None),
        ]:
            with self.subTest(explicit=explicit, default=default, names=names):
                data = self.payload(demo.render_picker(self.suite, explicit, connections=names, default=default))
                self.assertEqual(expected, data["connection"])
                self.assertEqual(names, [target["name"] for target in data["connections"]])
        with self.assertRaises(ValueError):
            demo.render_picker(self.suite, "missing", connections=["a"])

    def test_switching_scopes_all_requests_and_does_not_carry_site(self):
        data = self.payload(demo.render_picker(self.suite, "a", "site-a", connections=["a", "b"]))
        for target in data["connections"]:
            self.assertNotIn("onboarding", target)
            for request in target["questions"]:
                self.assertIn(f"Use saved connection {target['name']}.", request["prompt"])
                if target["name"] == "a":
                    self.assertIn("NICo site scope: site-a.", request["prompt"])
                else:
                    self.assertNotIn("site-a", request["prompt"])
                    self.assertIn("NICo scope is connection-wide.", request["prompt"])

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
            path = Path(directory) / "output with spaces" / "picker.html"
            registry = Path(directory) / "connections.json"
            registry.write_text(json.dumps({"version": 1, "default": "fixture-lab", "connections": {
                "fixture-lab": {"auth": {"command": ["must-not-run"], "private": "NEVER_EMBED_THIS"}},
                "other-lab": {"description": "PRIVATE_PROFILE_CONTEXT"},
            }}))
            original_registry = registry.read_bytes()
            env = {**os.environ, "NICO_CONNECTIONS_FILE": str(registry)}
            result = subprocess.run([sys.executable, str(ROOT / "scripts/dsx_demo.py"),
                                     "--output", str(path)], env=env, text=True, capture_output=True)
            self.assertEqual(0, result.returncode, result.stderr)
            self.assertIn(str(path), result.stdout)
            self.assertEqual(
                result.stdout.strip(),
                f'::codex-inline-vis{{path="{path.resolve()}"}}',
            )
            self.assertIn("fixture-lab", path.read_text())
            self.assertEqual("fixture-lab", self.payload(path.read_text())["connection"])
            self.assertNotIn("NEVER_EMBED_THIS", path.read_text())
            self.assertNotIn("PRIVATE_PROFILE_CONTEXT", path.read_text())
            self.assertNotIn("must-not-run", path.read_text())
            self.assertEqual(original_registry, registry.read_bytes())
            result = subprocess.run([sys.executable, str(ROOT / "scripts/dsx_demo.py"),
                                     "--output", str(path), "--connection", "unknown"],
                                    env=env, text=True, capture_output=True)
            self.assertEqual(2, result.returncode)
            for name in ('bad"name.html', 'bad\nname.html', 'bad\rname.html'):
                invalid = Path(directory) / name
                result = subprocess.run([sys.executable, str(ROOT / "scripts/dsx_demo.py"),
                                         "--output", str(invalid)],
                                        env=env, text=True, capture_output=True)
                self.assertEqual(2, result.returncode, result.stdout)
                self.assertFalse(invalid.exists())
        result = subprocess.run([sys.executable, str(ROOT / "scripts/dsx_demo.py"),
                                 "--output", str(ROOT / "forbidden.html")], text=True, capture_output=True)
        self.assertEqual(2, result.returncode)
        self.assertFalse((ROOT / "forbidden.html").exists())

    def test_workspace_is_ready_before_inference_and_refresh_preserves_instructions(self):
        with tempfile.TemporaryDirectory() as directory:
            workspace = Path(directory) / 'demo workspace'
            workspace.mkdir()
            instructions = workspace / 'AGENTS.md'
            instructions.write_text('Keep existing user instructions.\n')
            registry = Path(directory) / 'connections.json'
            registry.write_text(json.dumps({'version': 1, 'default': 'a', 'connections': {
                'a': {'auth': {'command': ['must-not-run'], 'private': 'never-embed'}}, 'b': {}}}))
            before = registry.read_bytes()
            demo.prepare_workspace(workspace, registry)
            html = workspace / 'dsx-demo-picker.html'
            self.assertEqual('a', self.payload(html.read_text())['connection'])
            self.assertNotIn('never-embed', html.read_text())
            self.assertNotIn('must-not-run', html.read_text())
            self.assertIn(f'::codex-inline-vis{{path="{html}"}}', instructions.read_text())
            self.assertTrue(instructions.read_text().startswith('Keep existing user instructions.\n'))
            self.assertEqual(before, registry.read_bytes())
            registry.write_text(json.dumps({'version': 1, 'default': 'b', 'connections': {'b': {}}}))
            demo.prepare_workspace(workspace, registry)
            self.assertEqual(['b'], [x['name'] for x in self.payload(html.read_text())['connections']])
            self.assertEqual(1, instructions.read_text().count('<!-- dsx-demo:begin -->'))
            self.assertEqual(html.stat().st_mode & 0o777, 0o600)


if __name__ == "__main__":
    unittest.main()
