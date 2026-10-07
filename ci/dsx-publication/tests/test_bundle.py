# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import importlib.util
from pathlib import Path
import tempfile
import unittest
import yaml

ROOT = Path(__file__).resolve().parents[3]
spec = importlib.util.spec_from_file_location("bundle", ROOT / "ci/dsx-publication/prepare-bundle.py")
bundle = importlib.util.module_from_spec(spec)
spec.loader.exec_module(bundle)


class BundleTest(unittest.TestCase):
    def test_bundle_pin_paths_and_both_builds(self):
        with tempfile.TemporaryDirectory() as tmp:
            run = Path(tmp)
            nico = {"repository": "https://example.invalid/nico.git", "revision": "a" * 40}
            (run / "dante.yaml").write_text(yaml.safe_dump({"tasks": {"publish-dsx-images": {"sources": {"nico": nico}}}}))
            self.assertEqual(bundle.prepare(ROOT, run, "nvcr.io/test/team", "ci-builder"), nico)
            config = yaml.safe_load((run / "bundle.yaml").read_text())
            self.assertEqual(config["workflows"]["build-bundle"], ["build-dpf", "build-nico-vm-images", "build-nico-vm-runtime", "publish-nico-vm-images"])
            tasks = config["tasks"]
            self.assertEqual(tasks["build-dpf"]["source_revision"], nico["revision"])
            self.assertEqual(tasks["build-nico-vm-images"]["image_tag"], nico["revision"])
            self.assertEqual(tasks["build-nico-vm-images"]["vm_binary_path"], str(run / "bin/vm"))
            self.assertEqual(tasks["build-dpf"]["source_path"], tasks["build-nico-vm-images"]["source_path"])
            self.assertEqual(tasks["build-dpf"]["tag"], "v1")
            self.assertTrue(all(i["destination"].startswith("nvcr.io/test/team/") for i in tasks["publish-nico-vm-images"]["images"]))
            self.assertEqual(config["global"]["block_on_exit"], "always")
            self.assertTrue(config["global"]["visualizer"]["enabled"])

    def test_action_selects_bundle_capable_source(self):
        workflow = yaml.safe_load((ROOT / ".github/workflows/dante-dsx-images.yml").read_text())
        dispatch = workflow.get("on", workflow.get(True))["workflow_dispatch"]
        self.assertEqual(dispatch["inputs"]["source_ref"]["default"], "dev")
        script = (ROOT / "ci/dsx-publication/run-publication.sh").read_text()
        self.assertIn('if [[ $mode == images && $DSX_WORKFLOW == images-publish-all ]]; then', script)
        self.assertIn('"$run_dir/bin/build-bundle" --config "$run_dir/bundle.yaml"', script)
