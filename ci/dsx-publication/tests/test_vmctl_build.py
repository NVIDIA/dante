#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify native build input isolation and the published architecture checks."""
import hashlib
import importlib.util
import json
from pathlib import Path
import struct
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]


def load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


native = load("native_qemu_builder", ROOT / "build-native-qemu.py")
artifacts = load("vmctl_artifacts_verifier", ROOT / "vmctl-artifacts.py")


def elf(architecture):
    header = bytearray(20)
    header[:6] = b"\x7fELF\x02\x01"
    struct.pack_into("<H", header, 18, {"arm64": 183, "amd64": 62}[architecture])
    return header


def build_fixture(root, architecture):
    (root / "bin/linux-arm64").mkdir(parents=True)
    (root / "reports").mkdir()
    (root / "bin/vm").write_bytes(elf(architecture))
    (root / "bin/vm-library").write_bytes(elf(architecture))
    (root / "bin/linux-arm64/mlx5-backend").write_bytes(elf("arm64"))
    devices = []
    for name, char in (("mlx5", "a"), ("power_reset_controller", "b")):
        digest = "sha256:" + char * 64
        library = root / "state/device-packages" / (char * 64) / "device.so"
        library.parent.mkdir(parents=True)
        library.write_bytes(elf(architecture))
        (root / f"reports/{name}.digest").write_text(digest)
        devices.append({"digest": digest, "metadata": {"name": name, "platform": {"architecture": architecture},
            "build_input_hash": "sha256:" + char * 64,
            "library": {"digest": "sha256:" + hashlib.sha256(library.read_bytes()).hexdigest()}}})
    (root / "reports/devices.json").write_text(json.dumps(devices))


class NativeSourceTests(unittest.TestCase):
    def test_uses_selected_cache_code_without_changing_publisher_checkout(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "publisher/src/vm/internal/nativeqemu"
            source.mkdir(parents=True)
            code = 'package nativeqemu\n\nconst schema = "selected-revision-schema"\n'
            (source / "cache.go").write_text(code)
            module = native.prepare(root / "publisher", root / "build")
            self.assertEqual((source / "cache.go").read_text(), code)
            self.assertEqual((module / "cmd/ci-publish-native-qemu/cache.go").read_text(),
                             code.replace("package nativeqemu\n", "package main\n"))
            self.assertTrue((module / "cmd/ci-publish-native-qemu/main.go").is_file())
            self.assertFalse((root / "publisher/src/vm/cmd").exists())

    def test_rejects_a_changed_source_package_contract(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "publisher/src/vm/internal/nativeqemu"
            source.mkdir(parents=True)
            (source / "cache.go").write_text("package unexpected\n")
            with self.assertRaises(ValueError):
                native.prepare(root / "publisher", root / "build")


class NativeVerificationTests(unittest.TestCase):
    def test_accepts_each_native_device_architecture_and_arm64_guest_backend(self):
        for architecture in ("amd64", "arm64"):
            with self.subTest(architecture=architecture), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                build_fixture(root, architecture)
                artifacts.verify_build(root, "nvcr.io/org/team", architecture)
                report = json.loads((root / "reports/build.json").read_text())
                self.assertEqual(report["host_architecture"], architecture)
                self.assertEqual(report["executables"][0]["architecture"], "arm64")
                self.assertEqual(len(report["devices"]), 2)

    def test_rejects_wrong_native_executable_architecture(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            build_fixture(root, "amd64")
            (root / "bin/vm").write_bytes(elf("arm64"))
            with self.assertRaises(ValueError):
                artifacts.verify_build(root, "nvcr.io/org/team", "amd64")
            self.assertFalse((root / "reports/build.json").exists())

    def test_rejects_corrupt_device_libraries(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            build_fixture(root, "arm64")
            library = root / "state/device-packages" / ("a" * 64) / "device.so"
            library.write_bytes(library.read_bytes() + b"tampered")
            with self.assertRaises(ValueError):
                artifacts.verify_build(root, "nvcr.io/org/team", "arm64")
            self.assertFalse((root / "reports/build.json").exists())


if __name__ == "__main__":
    unittest.main()
