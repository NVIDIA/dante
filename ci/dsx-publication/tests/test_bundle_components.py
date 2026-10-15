# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise the dispatch checkbox boundary before publication can reserve a tag."""

import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

import yaml


ROOT = Path(__file__).resolve().parents[3]
SCRIPT = ROOT / "ci/dsx-publication/select-bundle-components.py"
spec = importlib.util.spec_from_file_location("bundle_components", SCRIPT)
selector = importlib.util.module_from_spec(spec)
spec.loader.exec_module(selector)
NAMES = ("launch_layer", "vmaas", "exchange", "nico", "rms", "vmctl")


class CheckboxTests(unittest.TestCase):
    def invoke(self, inputs):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "outputs"
            result = subprocess.run([sys.executable, str(SCRIPT)], capture_output=True, text=True,
                env=dict(os.environ, DSX_COMPONENT_INPUTS=json.dumps(inputs), GITHUB_OUTPUT=str(output)))
            return result, output.read_text() if output.exists() else None

    def test_workflow_defaults_keep_full_publication_without_a_base(self):
        workflow = yaml.safe_load((ROOT / ".github/workflows/dante-dsx-bundle.yml").read_text())
        inputs = workflow[True]["workflow_dispatch"]["inputs"]
        for name in NAMES:
            self.assertEqual(inputs[name]["type"], "boolean")
        result, output = self.invoke({name: value.get("default") for name, value in inputs.items()})
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(output, "components=all\nfetch_depth=1\n")
        plan = selector.partial.selection("all")
        self.assertTrue(all(plan[key] for key in ("build_images", "build_charts", "build_native", "build_vm_images", "build_vmctl")))

    def test_single_vmctl_checkbox_skips_other_builds_and_fetches_history(self):
        result, output = self.invoke({name: name == "vmctl" for name in NAMES})
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(output, "components=vmctl\nfetch_depth=0\n")
        plan = selector.partial.selection("vmctl")
        self.assertTrue(plan["build_vmctl"])
        self.assertFalse(any(plan[key] for key in ("build_images", "build_charts", "build_native", "build_vm_images")))

    def test_multiple_checkboxes_preserve_selected_scopes_and_shared_dependencies(self):
        result, output = self.invoke({name: name in ("launch_layer", "nico") for name in NAMES})
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(output, "components=launch-layer,nico\nfetch_depth=0\n")
        vmaas = selector.resolve({name: name == "vmaas" for name in NAMES})
        plan = selector.partial.selection(vmaas["components"])
        self.assertEqual(plan["image_groups"], ["launch-layer"])
        self.assertEqual(plan["chart_groups"], ["launch-layer", "vmaas"])

    def test_empty_selection_fails_without_exporting_a_build_plan(self):
        result, output = self.invoke(dict.fromkeys(NAMES, False))
        self.assertEqual(result.returncode, 2)
        self.assertIn("Select at least one component checkbox", result.stderr)
        self.assertIsNone(output)

    def test_malformed_or_missing_boolean_cannot_silently_select_a_component(self):
        for value in ("false", "true", 0, 1, None):
            with self.subTest(value=value):
                result, output = self.invoke(dict(dict.fromkeys(NAMES, True), nico=value))
                self.assertEqual(result.returncode, 2)
                self.assertIn("nico must be a boolean", result.stderr)
                self.assertIsNone(output)
        result, output = self.invoke({})
        self.assertEqual(result.returncode, 2)
        self.assertIsNone(output)


if __name__ == "__main__":
    unittest.main()
