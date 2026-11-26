# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Trace signals distinguish loading, execution, errors and missing evidence."""
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest

spec = importlib.util.spec_from_file_location("benchmark_review", Path(__file__).resolve().parents[1] / "evals/benchmark.py")
benchmark = importlib.util.module_from_spec(spec)
spec.loader.exec_module(benchmark)


class BehaviorTests(unittest.TestCase):
    def test_reader_execution_needs_observed_output_separate_from_process_success(self):
        commands = [
            ("cat /plugin/skills/nico/SKILL.md", "skill body", 0),
            ("cat /plugin/scripts/nico_read.py", "source code", 0),
            ("python3 /plugin/scripts/nico_read.py --help", "usage", 0),
            ("python3 /plugin/scripts/nico_read.py list tenants", '{"data":[],"observation":{},"complete":true}', 0),
            ("python3 /plugin/scripts/nico_read.py list sites", '{"error":"access failed"}', 1),
        ]
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "events.jsonl"
            path.write_text("\n".join(json.dumps({"type": "item.completed", "item": {
                "type": "command_execution", "command": command, "aggregated_output": output,
                "exit_code": code}}) for command, output, code in commands))
            behavior = benchmark.parse_events(path)["behavior"]
        self.assertEqual(behavior["observed_shell_skill_reads"], ["nico"])
        self.assertEqual(len(behavior["reader_calls"]), 3)
        self.assertEqual([c["evidence_observed"] for c in behavior["reader_calls"]], [False, True, False])
        self.assertTrue(behavior["reader_calls"][1]["complete"])
