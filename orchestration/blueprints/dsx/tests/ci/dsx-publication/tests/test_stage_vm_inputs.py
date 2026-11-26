# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify prebuilt Scout selection and extraction before VM provisioning."""
import importlib.util
import json
from pathlib import Path
import struct
import subprocess
import tempfile
import unittest
import yaml

ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("stage_vm_inputs", ROOT / "stage-vm-inputs.py")
STAGE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(STAGE)
REPOSITORY = "nvcr.io/test/team"
DIGEST = "sha256:" + "a" * 64


class StageVMInputsTests(unittest.TestCase):
    def setup_inputs(self, root):
        (root / "reports").mkdir()
        scout = root / "build/bundle/source/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout"
        (root / "bundle.yaml").write_text(yaml.safe_dump({"tasks": {"build-nico-vm-images": {
            "image_tag": "b" * 40, "registry": "127.0.0.1:5000/dsx-build", "scout_binary_path": str(scout)}}}))
        (root / "reports/source.json").write_text(json.dumps({"publisher_commit": "c" * 40}))
        (root / "reports/bundle-images.json").write_text(json.dumps({
            "complete": True, "repository": REPOSITORY, "bundle_tag": "bundle.1", "publisher_commit": "c" * 40,
            "profiles": [{"name": "base", "source_revisions": {"nico": "b" * 40},
                          "image_registry": {"repository": REPOSITORY, "images": {
                              key: {"path": key, "tag": "source-bundle.1"}
                              for key in ("nico", "nico-dpf-build-artifacts")}}, "images": [
                {"key": key, "reference": REPOSITORY + "/" + key + ":source-bundle.1", "digest": DIGEST}
                for key in ("nico", "nico-dpf-build-artifacts")]}]}))
        return scout

    def test_scout_is_pulled_by_digest_and_container_removed_even_if_binary_is_invalid(self):
        for machine in (183, 62):
            with self.subTest(machine=machine), tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary).resolve()
                scout = self.setup_inputs(root)
                calls = []

                class Registry:
                    def resolve(self, reference):
                        return DIGEST

                def run(args, **kwargs):
                    calls.append(args)
                    if args[:3] == ["docker", "container", "inspect"]:
                        return subprocess.CompletedProcess(args, 1)
                    output = ""
                    if args[:3] == ["docker", "image", "inspect"]:
                        output = "linux/arm64\n"
                    if args[:2] == ["docker", "create"]:
                        output = "test-container\n"
                    if args[:2] == ["docker", "cp"]:
                        scout.write_bytes(b"\x7fELF\x02\x01" + b"\0" * 12 + struct.pack("<H", machine))
                    return subprocess.CompletedProcess(args, 0, stdout=output)

                if machine == 183:
                    STAGE.stage(root, REPOSITORY, "bundle.1", root / "auth.json", run, Registry())
                    self.assertTrue(scout.stat().st_mode & 0o111)
                else:
                    with self.assertRaisesRegex(ValueError, "ARM64 ELF"):
                        STAGE.stage(root, REPOSITORY, "bundle.1", root / "auth.json", run, Registry())
                self.assertEqual(calls[-1], ["docker", "rm", "test-container"])
                pulls = [call for call in calls if call[:2] == ["docker", "pull"]]
                self.assertEqual(pulls[0][-1], REPOSITORY + "/nico-dpf-build-artifacts@" + DIGEST)
                self.assertFalse(any(call[:2] == ["docker", "build"] for call in calls))

    def test_moved_input_tag_fails_before_starting_registry_or_pulling(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary).resolve()
            self.setup_inputs(root)

            class Registry:
                def resolve(self, reference):
                    return "sha256:" + "d" * 64

            def unexpected_run(*args, **kwargs):
                self.fail("Docker called before digest verification")

            with self.assertRaisesRegex(ValueError, "digest differs"):
                STAGE.stage(root, REPOSITORY, "bundle.1", root / "auth.json", unexpected_run, Registry())


if __name__ == "__main__":
    unittest.main()
