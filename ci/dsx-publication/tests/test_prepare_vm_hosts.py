# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Host profiles reuse immutable ARM guest disks and verified native boot inputs."""
import importlib.util
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import yaml

ROOT = Path(__file__).resolve().parents[3]
SPEC = importlib.util.spec_from_file_location("prepare_vm_hosts", ROOT / "ci/dsx-publication/prepare-bundle.py")
M = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(M)
REPO = "nvcr.io/test/team"
DIGEST = "sha256:" + "c" * 64


class PrepareVMHostsTests(unittest.TestCase):
    def test_workflow_native_vm_jobs_pass_matching_host_and_report_inputs(self):
        jobs = yaml.safe_load((ROOT / ".github/workflows/dante-dsx-bundle.yml").read_text())["jobs"]
        for architecture in ("amd64", "arm64"):
            job = jobs["vm-images-" + architecture]
            steps = job["steps"]
            publication = next(step for step in steps if "run-publication.sh vm-images" in step.get("run", ""))
            env = publication["env"]
            self.assertEqual(env["DSX_VM_ARCH"], architecture)
            self.assertEqual(env["DSX_IMAGE_PLATFORM"], "linux/" + architecture)
            downloads = {step["with"]["name"]: step["with"]["path"] for step in steps
                         if step.get("uses") == "actions/download-artifact@v4"}
            self.assertEqual(env["DSX_IMAGES_REPORT"],
                             downloads["dsx-bundle-images-" + architecture + "-${{ github.run_id }}"] + "/bundle-images.json")
            if architecture == "amd64":
                self.assertIn("vm-images-arm64", job["needs"])
                self.assertEqual(env["DSX_ARM_IMAGES_REPORT"],
                                 downloads["dsx-bundle-images-arm64-${{ github.run_id }}"] + "/bundle-images.json")
                self.assertEqual(env["DSX_ARM_VM_REPORT"],
                                 downloads["dsx-bundle-vm-images-arm64-${{ github.run_id }}"] + "/vm-images.json")

    def test_amd_profile_reuses_arm_dpu_disks_and_arm_cni(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary).resolve()
            (root / "reports").mkdir()
            nico = {"repository": "git@example.invalid:nico.git", "revision": "a" * 40}
            (root / "dante.yaml").write_text(yaml.safe_dump({"tasks": {"publish-dsx-images": {"sources": {"nico": nico}}}}))
            (root / "reports/source.json").write_text(json.dumps({"publisher_commit": "b" * 40}))
            keys = ("nico", "nico-dpf-bmc-mock", "nico-dpf-pxe-builder", "boot-artifacts-x86_64", "nico-dpf-ovs-cni")
            profile = {"name": "base", "source_revisions": {"nico": nico["revision"]},
                       "image_registry": {"repository": REPO, "images": {key: {"path": key, "tag": "native"} for key in keys}},
                       "images": [{"key": key, "digest": DIGEST,
                                   "canonical_reference": REPO + "/" + key + ":amd-inputs" + "c" * 64} for key in keys]}
            report = {"complete": True, "publisher_commit": "b" * 40, "repository": REPO,
                      "bundle_tag": "bundle.1", "profiles": [profile]}
            (root / "reports/bundle-images.json").write_text(json.dumps(report))
            profile["images"][-1]["canonical_reference"] = REPO + "/nico-dpf-ovs-cni:arm-inputs" + "d" * 64
            arm_images = root / "arm-images.json"
            arm_images.write_text(json.dumps(report))
            disks = {"complete": True, "publisher_commit": "b" * 40, "repository": REPO,
                     "bundle_tag": "bundle.1", "host_architecture": "arm64", "nico_source_revision": nico["revision"],
                     "vm_images": [{"name": name, "architecture": "arm64", "digest": DIGEST,
                                    "reference": REPO + "/nico-vm-" + name + ":v2-arm64-bundle.1"}
                                   for name in ("dpu-os", "dpu-target")]}
            arm_disks = root / "arm-disks.json"
            arm_disks.write_text(json.dumps(disks))
            with patch.dict(os.environ, DSX_ARM_IMAGES_REPORT=str(arm_images), DSX_ARM_VM_REPORT=str(arm_disks)):
                M.prepare(ROOT, root, REPO, "builder", "bundle.1", architecture="amd64")
                config = yaml.safe_load((root / "bundle.yaml").read_text())
                task = config["tasks"]["build-nico-vm-images"]
                self.assertEqual(task["architecture"], "amd64")
                self.assertEqual(task["shared_dpu_images"], {
                    name: REPO + "/nico-vm-" + name + "@" + DIGEST for name in ("dpu-os", "dpu-target")})
                images = config["tasks"]["publish-nico-vm-images"]["images"]
                self.assertTrue(all(":v2-amd64-bundle.1" in entry["destination"] for entry in images))
                self.assertIn("nico-local/bmc-x86_64", {entry["image"] for entry in images})
                self.assertEqual(config["global"]["image_registry"]["images"]["nico-dpf-ovs-cni"]["tag"], "arm")
                for mutation in ("publisher_commit", "nico_source_revision", "host_architecture"):
                    changed = dict(disks, **{mutation: "different"})
                    arm_disks.write_text(json.dumps(changed))
                    with self.subTest(mutation=mutation), self.assertRaisesRegex(ValueError, "matching completed ARM64"):
                        M.prepare(ROOT, root, REPO, "builder", "bundle.1", architecture="amd64")


if __name__ == "__main__":
    unittest.main()
