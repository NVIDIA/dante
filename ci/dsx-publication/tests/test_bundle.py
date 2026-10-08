# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import importlib.util
import os
from pathlib import Path
import subprocess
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
            run = Path(tmp).resolve()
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

    def test_tagged_bundle_requires_virtualization_preflight(self):
        script = (ROOT / "ci/dsx-publication/run-publication.sh").read_text()
        preflight = script[script.index("# Full publication always includes"):
                           script.index('run_dir="$RUNNER_TEMP/')]
        # Execute the actual guard on an explicitly unsupported host, without
        # depending on this test machine's architecture or device access.
        command = 'set -euo pipefail\nuname() { echo x86_64; }\n' + preflight + '\necho continued\n'
        for mode, workflow, tag, allowed in (
            ("images", "images-publish-all", "bundle-1.0.3", False),
            ("images", "images-publish-all", "", False),
            ("images", "images-publish", "", True),
            ("native", "images-publish-all", "", True),
        ):
            with self.subTest(mode=mode, workflow=workflow, tag=tag):
                result = subprocess.run(["bash", "-c", command], capture_output=True, text=True,
                                        env=dict(os.environ, mode=mode, DSX_WORKFLOW=workflow,
                                                 DSX_BUNDLE_TAG=tag), timeout=10)
                self.assertEqual(result.returncode, 0 if allowed else 1, result.stderr)
                self.assertEqual("continued" in result.stdout, allowed)
                if not allowed:
                    self.assertIn("KVM runner with vhost-vsock", result.stderr)

    def test_full_publications_run_vm_tasks_with_or_without_tag(self):
        script = (ROOT / "ci/dsx-publication/run-publication.sh").read_text()
        standalone = script[script.index("# Both standalone and tagged full publications") :]
        standalone = standalone[:standalone.index("  python3 - ")] + "fi\n"
        # Exercise the real final dispatch; replace its external build/source
        # operations with recording commands so this test never boots guests.
        commands = r'''set -euo pipefail
python3() {
  printf 'prepare\n' >> "$EVENTS"
  printf '%s\n' https://example.invalid/nico.git aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
}
git() { printf 'git\n' >> "$EVENTS"; }
go() {
  printf 'compile\n' >> "$EVENTS"
  printf '%s\n' '#!/usr/bin/env bash' 'printf "build-bundle\n" >> "$EVENTS"' > "$run_dir/bin/build-bundle"
  chmod +x "$run_dir/bin/build-bundle"
}
'''
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "source/src/dante").mkdir(parents=True)
            (root / "source/src/vm").mkdir(parents=True)
            (root / "run/bin").mkdir(parents=True)
            events = root / "events"
            for mode, workflow, tag, expected in (
                ("images", "images-publish-all", "", True),
                ("images", "images-publish-all", "bundle-1.0.3", True),
                ("images", "images-publish", "", False),
                ("native", "images-publish-all", "", False),
            ):
                with self.subTest(mode=mode, workflow=workflow, tag=tag):
                    events.write_text("")
                    result = subprocess.run(["bash", "-c", commands + standalone], capture_output=True, text=True,
                                            env=dict(os.environ, mode=mode, DSX_WORKFLOW=workflow,
                                                     DSX_BUNDLE_TAG=tag, EVENTS=str(events),
                                                     source_dir=str(root / "source"), run_dir=str(root / "run"),
                                                     script_dir=str(ROOT / "ci/dsx-publication"),
                                                     DSX_REPOSITORY="nvcr.io/test/team", builder="ci-builder"),
                                            timeout=10)
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assertEqual(events.read_text().splitlines(),
                                     ["prepare", "git", "git", "git", "git", "git", "compile", "compile", "build-bundle"]
                                     if expected else [])
