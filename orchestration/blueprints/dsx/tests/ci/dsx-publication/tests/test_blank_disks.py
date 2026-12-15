#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Test the standalone, non-booting VM disk publication path."""
import importlib.util
import io
import json
from pathlib import Path
import shutil
import subprocess
import tarfile
import tempfile
import unittest
from unittest import mock

ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("blank_disks", ROOT / "build-blank-disks.py")
blank = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(blank)


def archive(path, metadata):
    with tarfile.open(path, "w") as stream:
        payload = json.dumps(metadata).encode()
        entry = tarfile.TarInfo("manifest.json")
        entry.size = len(payload)
        stream.addfile(entry, io.BytesIO(payload))


class BlankDiskTests(unittest.TestCase):
    @unittest.skipUnless(shutil.which("zstd"), "zstd is required for OSS exports")
    def test_reads_zstd_export(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "disk.tar"
            metadata = {"schema": "vm.image/v2", "layers": [{}],
                        "source": {"buildInput": {"hash": "a" * 64}}}
            archive(path, metadata)
            subprocess.run(["zstd", "-q", str(path)], check=True)
            self.assertEqual(blank.read_manifest(path.with_suffix(".tar.zst")), metadata)

    def test_recipe_catalog_contains_dpf_host_disk(self):
        entries = blank.catalog(Path("/source"), Path("/prepared"))
        self.assertEqual(len(entries), 1)
        self.assertEqual({entry[2]["nico_host_arch"] for entry in entries if entry[2]}, {"aarch64"})

    def test_rejects_disk_export_without_build_identity(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "image.tar"
            archive(path, {"schema": "vm.image/v2", "layers": [{}], "source": {}})
            with self.assertRaises(ValueError):
                blank.read_manifest(path)

    def test_publication_uses_instance_identity_adapter_and_no_guest_boot(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source, work = root / "source", root / "build"
            adapter = source / "src/dante/pkg/dsx/nico_vm/assets/adapter/configure-vm-cache.py"
            adapter.parent.mkdir(parents=True)
            adapter.write_text('def configure_recipe(path):\n    path.write_text(path.read_text() + "\\nlocals { vm_ssh_identity = \\"instance\\" }\\n")\n')
            (work / "reports").mkdir(parents=True)
            for _, path, _ in blank.catalog(source, work / "source"):
                path.mkdir(parents=True, exist_ok=True)
                (path / "Image.pkr.hcl").write_text('source "file" "blank" {}\n')

            def run(command, **kwargs):
                if "export" in command:
                    name = command[-1].removeprefix("bundle/")
                    architecture = "x86_64" if name == "dpf-host-amd64" else "aarch64"
                    archive(Path(command[command.index("--output") + 1]), {
                        "schema": "vm.image/v2", "source": {"buildInput": {"hash": "a" * 64}}, "topHash": "b" * 64,
                        "layers": [{"hardware": {"arch": architecture}, "virtualSizeBytes": 20 << 30}]})
                else:
                    self.assertIn("build", command)
                    self.assertIn('vm_ssh_identity = "instance"', (Path(command[-1]) / "Image.pkr.hcl").read_text())

            with mock.patch.object(blank.subprocess, "run", side_effect=run) as runner:
                blank.build(source, work)
            report = json.loads((work / "reports/blank-disks.json").read_text())
            self.assertEqual(len(report), 1)
            self.assertTrue(all(image["guest_boot_required"] is False for image in report))
            self.assertEqual(runner.call_count, 2)
            self.assertFalse(list((work / "blank-disks").glob("*.tar")))

    def test_refuses_recipe_that_has_changed_into_vm_provisioning(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source, work = root / "source", root / "build"
            adapter = source / "src/dante/pkg/dsx/nico_vm/assets/adapter/configure-vm-cache.py"
            adapter.parent.mkdir(parents=True)
            adapter.write_text('def configure_recipe(path): pass\n')
            _, recipe, _ = blank.catalog(source, work / "source")[0]
            recipe.mkdir(parents=True)
            (recipe / "Image.pkr.hcl").write_text('source "file" "blank" {}\nprovisioner "shell" {}\n')
            with mock.patch.object(blank.subprocess, "run") as runner, self.assertRaises(ValueError):
                blank.build(source, work)
            runner.assert_not_called()


if __name__ == "__main__":
    unittest.main()
