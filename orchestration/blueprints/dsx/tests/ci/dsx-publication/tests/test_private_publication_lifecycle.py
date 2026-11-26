# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise bundle and manual publication boundaries without network or Docker."""

import json
import os
from pathlib import Path
import shutil
import subprocess
import unittest

import test_publication as lifecycle


class PrivatePublicationLifecycleTests(unittest.TestCase):
    setUp = lifecycle.PublicationTests.setUp
    make_mocks = lifecycle.PublicationTests.make_mocks
    python_script = staticmethod(lifecycle.PublicationTests.python_script)

    def run_mode(self, mode, import_exit=0):
        env = self.make_mocks()
        scripts = self.root / "tooling/ci/dsx-publication"
        shutil.copytree(lifecycle.SCRIPTS, scripts, ignore=shutil.ignore_patterns("tests", "__pycache__"))
        lifecycle.stage_pxe_tooling(scripts.parents[1])
        for name in ("multiarch-images.py", "private-images.py", "bundle-images.py"):
            (scripts / name).write_text(self.python_script('''
                import json, os, pathlib, sys
                event = {"tool": pathlib.Path(__file__).name, "args": sys.argv[1:]}
                with open(os.environ["DSX_TEST_LOG"], "a") as stream:
                    stream.write(json.dumps(event) + "\\n")
                if event["tool"] == "private-images.py" and sys.argv[1] == "import":
                    sys.exit(int(os.environ["DSX_TEST_IMPORT_EXIT"]))
            '''))
        (scripts / "prepare-builder.sh").write_text(
            'prepare_builder() { builder "$@"; builder_created=true; }\n'
            'prepare_vm_binary() { echo "unexpected VM build" >&2; return 71; }\n')
        publisher = Path(env["DSX_TEST_PUBLISHER"])
        publisher.write_text(publisher.read_text().replace(
            "{'tool': 'publish', 'credentials':", "{'tool': 'publish', 'args': sys.argv[1:], 'credentials':"))
        env.update(DSX_WORKFLOW="images-publish-all", DSX_MULTIARCH="true", DSX_IMAGE_PLATFORM="linux/amd64",
                   DSX_BUNDLE_TAG="bundle-3.0.0", DSX_IMAGE_GROUPS="launch-layer,simulators,rms-tests",
                   DSX_BUILD_NATIVE="false", DSX_BUILD_VM_IMAGES="false", DSX_TEST_IMPORT_EXIT=str(import_exit))
        source = lifecycle.SCRIPTS.parents[1]
        result = subprocess.run(["bash", str(scripts / "run-publication.sh"), mode, str(source)],
                                env=env, text=True, capture_output=True, timeout=30)
        events = [json.loads(line) for line in self.log.read_text().splitlines()]
        root = Path(env["RUNNER_TEMP"]) / f"dante-publication-123-2-{mode}-amd64"
        self.assertFalse((root / "auth").exists())
        self.assertFalse((root / "build").exists())
        for secret in ("test-ngc-key", "test-source-key", "test-launchlayer-key", "test-exchange-key"):
            self.assertNotIn(secret, result.stdout + result.stderr + self.log.read_text())
        return result, events, root

    def test_missing_private_input_stops_before_builder_and_publisher(self):
        result, events, root = self.run_mode("images", import_exit=23)
        self.assertEqual(result.returncode, 23, result.stderr)
        self.assertNotIn("builder", [event["tool"] for event in events])
        self.assertNotIn("publish", [event["tool"] for event in events])
        adapter = json.loads((root / "reports/publisher-adapter.json").read_text())
        self.assertTrue(adapter["require_private_images"])
        self.assertTrue(adapter["fail_fast"])

    def test_bundle_import_precedes_build_and_adapter_flags_do_not_reach_publisher(self):
        result, events, _ = self.run_mode("images")
        self.assertEqual(result.returncode, 0, result.stderr)
        tools = [event["tool"] for event in events]
        self.assertLess(tools.index("private-images.py"), tools.index("builder"))
        self.assertLess(tools.index("private-images.py"), tools.index("publish"))
        publisher = next(event for event in events if event["tool"] == "publish")
        self.assertIn("--fail-fast", publisher["args"])
        self.assertNotIn("--require-private-images", publisher["args"])
        bundles = [event for event in events if event["tool"] == "bundle-images.py"]
        self.assertEqual(len(bundles), 2)
        self.assertEqual(bundles[0]["args"][0], "--prepare")
        self.assertNotEqual(bundles[1]["args"][0], "--prepare")

    def test_manual_native_publisher_builds_seeds_without_importing_or_publishing_bundle(self):
        result, events, root = self.run_mode("private-images")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertNotIn("bundle-images.py", [event["tool"] for event in events])
        private = [event for event in events if event["tool"] == "private-images.py"]
        self.assertEqual(len(private), 1)
        self.assertEqual(private[0]["args"][0], "prepare-manual")
        self.assertEqual(json.loads((root / "reports/source.json").read_text())["bundle_tag"], "private-images")
        adapter = json.loads((root / "reports/publisher-adapter.json").read_text())
        self.assertFalse(adapter["require_private_images"])
        self.assertTrue(adapter["fail_fast"])
        self.assertIn("publish", [event["tool"] for event in events])


if __name__ == "__main__":
    unittest.main()
