# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise image-build accelerator selection and immutable bundle restores."""
import copy
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

import yaml

sys.dont_write_bytecode = True
ADAPTER = Path(sys.argv.pop(1)).resolve()


def module(name):
    spec = importlib.util.spec_from_file_location(name, ADAPTER / (name + ".py"))
    result = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


class AcceleratorTests(unittest.TestCase):
    def test_explicit_tcg_never_opens_kvm(self):
        accelerator = module("image-build-accelerator")
        with mock.patch.object(accelerator, "probe_kvm") as probe:
            self.assertEqual(accelerator.resolve("tcg"), "tcg")
            probe.assert_not_called()

    def test_auto_fallback_and_explicit_kvm_failure(self):
        accelerator = module("image-build-accelerator")
        for failure in (FileNotFoundError(), PermissionError(), OSError("nested VM unavailable")):
            with self.subTest(failure=failure), mock.patch.object(accelerator, "probe_kvm", side_effect=failure):
                self.assertEqual(accelerator.resolve("auto"), "tcg")
                with self.assertRaisesRegex(ValueError, "KVM is unavailable"):
                    accelerator.resolve("kvm")
        with mock.patch.object(accelerator, "probe_kvm"):
            self.assertEqual(accelerator.resolve("auto"), "kvm")
            self.assertEqual(accelerator.resolve("kvm"), "kvm")

    def test_probe_requires_valid_api_and_vm_creation_and_closes_descriptors(self):
        accelerator = module("image-build-accelerator")
        for responses, expected_close, succeeds in [([12, 42], [42, 41], True),
                ([11], [41], False), ([12, OSError("denied")], [41], False)]:
            with self.subTest(responses=responses), mock.patch.object(accelerator.os, "open", return_value=41), \
                 mock.patch.object(accelerator.os, "close") as close, \
                 mock.patch.object(accelerator.fcntl, "ioctl", side_effect=responses) as ioctl:
                if succeeds:
                    accelerator.probe_kvm()
                else:
                    with self.assertRaises(OSError):
                        accelerator.probe_kvm()
                self.assertEqual([call.args[0] for call in close.call_args_list], expected_close)
                self.assertEqual(ioctl.call_args_list[0].args, (41, 0xAE00, 0))
                if len(responses) > 1:
                    self.assertEqual(ioctl.call_args_list[1].args, (41, 0xAE01, 0))





class RestoreTests(unittest.TestCase):
    def setUp(self):
        self.restore = module("restore-vm-images")
        self.images = {name:"nvcr.io/org/team/nico-vm-" + name + "@sha256:" + "a" * 64 for name in self.restore.TAGS}

    def test_selection_requires_complete_immutable_native_catalog(self):
        self.assertEqual(self.restore.selection(json.dumps(self.images), "arm64"), self.images)
        amd_images = dict(self.images)
        amd_images["bmc-amd64"] = amd_images.pop("bmc-arm64")
        with self.assertRaises(ValueError):
            self.restore.selection(json.dumps(amd_images), "amd64")
        for changed, architecture in [(self.images, "amd64"), ({}, "arm64"),
                ({**self.images, "fabric":"nvcr.io/org/team/fabric:bundle"}, "arm64"),
                ({**self.images, "unknown":self.images["fabric"]}, "arm64")]:
            with self.subTest(images=changed, architecture=architecture), self.assertRaises(ValueError):
                self.restore.selection(json.dumps(changed), architecture)


    def test_restore_keeps_devices_and_firmware_but_never_builds_disks(self):
        stack = {"version":"0.6", "name":"nico-local-dpf", "devices":{"mlx5":{"build":"/device"}},
                 "vms":{name:{"image":{"tag":tag, "build":{"path":"/disk-recipe"}},
                             "firmware":{"image":"firmware:latest", "build":"/firmware-recipe"}}
                        for name, tag in self.restore.TAGS.items()}}
        before = copy.deepcopy(stack)
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            example = root / "source/examples/nico-local-dpf"
            example.mkdir(parents=True)
            (root / "inputs").mkdir()
            (example / "vm.yaml").write_text(yaml.safe_dump(stack))
            calls = []
            def run(command, **kwargs):
                calls.append(command)
                if command[3:5] == ["stack", "build"]:
                    prepared = yaml.safe_load(Path(command[-1]).read_text())
                    self.assertEqual(prepared["name"], stack["name"])
                    self.assertEqual(prepared["devices"], stack["devices"])
                    for name, machine in prepared["vms"].items():
                        self.assertEqual(machine["image"], self.restore.TAGS[name])
                        self.assertEqual(machine["firmware"], stack["vms"][name]["firmware"])
            catalog = [{"tag":tag, "arch":"aarch64", "managed":True, "current":True} for tag in self.restore.TAGS.values()]
            with mock.patch.dict(os.environ, {"VM_BIN":"vm", "VM_STATE_DIR":"state"}), \
                 mock.patch.object(self.restore, "verify_rshim_bmc"), \
                 mock.patch.object(self.restore.subprocess, "run", side_effect=run), \
                 mock.patch.object(self.restore.subprocess, "check_output", return_value=json.dumps(catalog)) as listing:
                self.restore.restore(root / "source", root, self.images)
                listing.assert_called_once_with(["vm", "--state-dir", "state", "image", "list", "--json"], text=True)
            pulls = [call for call in calls if call[3:5] == ["image", "pull"]]
            self.assertEqual(len(pulls), 5)
            for name, call in zip(self.restore.TAGS, pulls):
                self.assertEqual(call[5:], [self.images[name], "--tag", self.restore.TAGS[name]])
            self.assertEqual(sum(call[3:5] == ["stack", "build"] for call in calls), 1)
            self.assertEqual(sum(call[3:5] == ["image", "export"] for call in calls), 1)
            self.assertFalse(any(call[3:5] == ["image", "build"] for call in calls))
            self.assertEqual(yaml.safe_load((example / "vm.yaml").read_text()), before)
            self.assertEqual(list(example.glob(".bundle-vm-*")), [])

    def test_unknown_stack_image_fails_before_pulls(self):
        with self.assertRaisesRegex(ValueError, "outside the published"):
            self.restore.prepared_stack({"version":"0.6", "name":"test", "vms":{"vm":{"image":"unknown:latest"}}})

    def test_failed_pull_or_wrong_architecture_never_builds_or_exports(self):
        stack = {"version":"0.6", "name":"nico-local-dpf", "vms":{"host":{"image":"nico-local-dpf/host"}}}
        for failure in ("pull", "architecture"):
            with self.subTest(failure=failure), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                example = root / "examples/nico-local-dpf"
                example.mkdir(parents=True)
                (example / "vm.yaml").write_text(yaml.safe_dump(stack))
                catalog = [{"tag":tag, "arch":"x86_64", "managed":True, "current":True}
                           for tag in self.restore.TAGS.values()]
                error = subprocess.CalledProcessError(1, ["vm", "image", "pull"]) if failure == "pull" else None
                with mock.patch.dict(os.environ, {"VM_BIN":"vm", "VM_STATE_DIR":"state"}), \
                     mock.patch.object(self.restore.subprocess, "run", side_effect=error) as run, \
                     mock.patch.object(self.restore.subprocess, "check_output", return_value=json.dumps(catalog)):
                    with self.assertRaises((ValueError, subprocess.CalledProcessError)):
                        self.restore.restore(root, root, self.images)
                    self.assertTrue(all(call.args[0][3:5] == ["image", "pull"] for call in run.call_args_list))
                self.assertEqual(list(example.glob(".bundle-vm-*")), [])


if __name__ == "__main__":
    unittest.main()
