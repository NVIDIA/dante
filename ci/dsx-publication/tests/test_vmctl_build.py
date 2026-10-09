#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify native build input isolation and the published architecture checks."""
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shutil
import struct
import subprocess
import sys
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


def firmware_fixture(root):
    directory = root / "firmware/mlx5-arm64-option-rom"
    directory.mkdir(parents=True)
    rom = b"option-ROM-fixture"
    (directory / "15b3a2dc.efirom").write_bytes(rom)
    (directory / "COPYING.ipxe").write_text("license fixture")
    provenance = {"rom_sha256": hashlib.sha256(rom).hexdigest(), "target": "bin-arm64-efi/15b3a2dc.efirom"}
    (directory / "SOURCE.json").write_text(json.dumps(provenance))
    (root / "reports/firmware.json").write_text(json.dumps([{
        "name": directory.name, "input_key": "sha256:" + "e" * 64, "platform": "uefi/arm64",
        "sha256": provenance["rom_sha256"], "provenance": provenance}]))


def build_fixture(root, architecture, modern=False):
    (root / "bin/linux-arm64").mkdir(parents=True)
    (root / "reports").mkdir()
    (root / "bin/vm").write_bytes(elf(architecture))
    (root / "bin/vm-library").write_bytes(elf(architecture))
    (root / "bin/linux-arm64/mlx5-backend").write_bytes(elf("arm64"))
    devices = []
    packages = [("mlx5", "a", "devices/mlx5/cmd/mlx5-device"),
                ("power_reset_controller", "b", "devices/power_reset_controller")]
    if modern:
        packages += [("mlx5-direct", "c", "devices/mlx5/cmd/mlx5-direct"),
                     ("mlx5-uefi", "d", "devices/mlx5/cmd/mlx5-device-uefi")]
        firmware_fixture(root)
    for name, char, package in packages:
        source = root / "source" / package
        source.mkdir(parents=True)
        (source / "main.go").write_text("package main\n")
        digest = "sha256:" + char * 64
        library = root / "state/device-packages" / (char * 64) / "device.so"
        library.parent.mkdir(parents=True)
        library.write_bytes(elf(architecture))
        (root / f"reports/{name}.digest").write_text(digest)
        devices.append({"digest": digest, "metadata": {"name": name, "platform": {"architecture": architecture},
            "build_input_hash": "sha256:" + char * 64,
            "library": {"digest": "sha256:" + hashlib.sha256(library.read_bytes()).hexdigest()}}})
    (root / "reports/devices.json").write_text(json.dumps(devices))


class HelperCatalogTests(unittest.TestCase):
    common = {"firmware-media", "hardware-init", "firmware-installer", "host-firmware-installer",
              "tenant-bgp", "bmc-proxy", "dhcp-relay", "registry-proxy", "installer-media"}
    legacy = {"flint", "host-link", "vf-link", "ovsdb-proxy", "platform-detect", "ovs-cni"}
    shared = {"mlx5-control", "nico-hardware-shim", "nico-flint", "vm-bmc-virsh",
              "nico-local-tftpd", "oci-append", "mlx5-backend"}

    def run_catalog(self, root, helpers):
        source = root / "source"
        for name in helpers:
            directory = source / "examples/nico-local-dpf/src" / name
            directory.mkdir(parents=True)
            (directory / "main.go").write_text("package main\n")
        # An adjacent chart or documentation directory is not a Go helper.
        (source / "examples/nico-local-dpf/src/dpu-hardware-chart").mkdir()
        return self.record_catalog(root, source)

    def record_catalog(self, root, source, require_sources=False):
        script = '''source "$1"
dante_vm_build_helper() {
  if [[ $DSX_TEST_REQUIRE_SOURCE == 1 && ! -f $3 && ! -f $3/main.go ]]; then
    printf 'Missing helper source: %s\\n' "$3" >&2
    return 1
  fi
  printf '%s\\t%s\\t%s\\t%s\\t%s\\t%s\\n' "$1" "${2##*/}" "$3" "${DANTE_VM_HELPER_CGO:-0}" "${CC:-}" "${4:-}"
}
build_vmctl_helpers "$2" "$3" aarch64-linux-gnu-gcc x86_64-linux-gnu-gcc
'''
        env = {key: value for key, value in os.environ.items() if key not in ("CC", "DANTE_VM_HELPER_CGO")}
        env["DSX_TEST_REQUIRE_SOURCE"] = "1" if require_sources else "0"
        result = subprocess.run(["bash", "-c", script, "catalog-test", str(ROOT / "build-vmctl.sh"),
                                 str(source), str(root / "bin")], capture_output=True, text=True, env=env, timeout=30)
        records = [line.split("\t") for line in result.stdout.splitlines()]
        return result, records

    def test_verified_repository_snapshot_has_every_selected_helper_for_both_architectures(self):
        repository = ROOT.parents[1]
        manifest_path = repository / "src/dante/pkg/dsx/nico_vm/assets/reference/manifest.json"
        manifest = json.loads(manifest_path.read_text())
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary).resolve()
            source, report = root / "source", root / "source-preparation.json"
            prepared = subprocess.run([
                sys.executable, str(repository / "ci/vmctl-artifacts/prepare-sources.py"),
                "--repository", str(repository), "--output", str(source), "--report", str(report),
            ], capture_output=True, text=True, timeout=30)
            self.assertEqual(prepared.returncode, 0, prepared.stderr)
            verification = json.loads(report.read_text())
            self.assertEqual(verification["verified_files"], len(manifest["files"]))
            self.assertEqual(verification["manifest_sha256"], hashlib.sha256(manifest_path.read_bytes()).hexdigest())
            result, records = self.record_catalog(root, source, require_sources=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            for architecture in ("arm64", "amd64"):
                entries = [entry for entry in records if entry[0] == architecture]
                self.assertEqual({entry[1] for entry in entries}, self.common | self.shared)
                self.assertEqual(len(entries), len(self.common | self.shared))
                self.assertFalse(self.legacy.intersection(entry[1] for entry in entries))
                flint = next(entry for entry in entries if entry[1] == "nico-flint")
                self.assertEqual(flint[2], str(source / "library/dpu/shims/flint/cmd/nico-flint"))
            self.assertFalse((source / "examples/nico-local-dpf/src/flint").exists())

    def test_current_and_pinned_legacy_catalogs_build_each_available_helper_for_both_architectures(self):
        for extra in (set(), self.legacy):
            with self.subTest(legacy=bool(extra)), tempfile.TemporaryDirectory() as directory:
                result, records = self.run_catalog(Path(directory), self.common | extra)
                self.assertEqual(result.returncode, 0, result.stderr)
                expected = self.common | extra | self.shared
                for architecture in ("arm64", "amd64"):
                    entries = [entry for entry in records if entry[0] == architecture]
                    self.assertEqual({entry[1] for entry in entries}, expected)
                    self.assertEqual(len(entries), len(expected))
                    for _, name, package, cgo, compiler, flags in entries:
                        if name == "mlx5-backend":
                            self.assertEqual(cgo, "1")
                            self.assertEqual(compiler, "aarch64-linux-gnu-gcc" if architecture == "arm64" else "x86_64-linux-gnu-gcc")
                        else:
                            self.assertEqual(cgo, "0")
                        self.assertEqual(flags, "-ldflags=-s -w" if name in {"nico-hardware-shim", "nico-flint", "vm-bmc-virsh"} else "")
                        self.assertNotIn("dpu-hardware-chart", package)

    def test_missing_required_helper_fails_before_any_partial_catalog_build(self):
        with tempfile.TemporaryDirectory() as directory:
            result, records = self.run_catalog(Path(directory), self.common - {"firmware-media"})
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("Required vmctl helper source is missing: firmware-media", result.stderr)
            self.assertEqual(records, [])

    def test_additional_source_helper_is_included_without_a_catalog_edit(self):
        with tempfile.TemporaryDirectory() as directory:
            result, records = self.run_catalog(Path(directory), self.common | {"new-runtime-helper"})
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual([entry[0] for entry in records if entry[1] == "new-runtime-helper"], ["arm64", "amd64"])


class DeviceCatalogTests(unittest.TestCase):
    def test_builds_rom_before_all_current_devices_and_preserves_legacy_catalog(self):
        for modern in (False, True):
            with self.subTest(modern=modern), tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary)
                source = root / "source"
                (root / "reports").mkdir()
                packages = ["devices/mlx5/cmd/mlx5-device", "devices/power_reset_controller"]
                if modern:
                    packages += ["devices/mlx5/cmd/mlx5-direct", "devices/mlx5/cmd/mlx5-device-uefi"]
                for package in packages:
                    directory = source / package
                    directory.mkdir(parents=True)
                    (directory / "main.go").write_text("package main\n")
                if modern:
                    rom_script = source / "devices/mlx5/cmd/mlx5-device-uefi/build-rom.sh"
                    rom_script.write_text('''#!/usr/bin/env bash
set -euo pipefail
python3 - "$0" <<'PY'
import hashlib,json,os
from pathlib import Path
import sys
directory=Path(sys.argv[1]).parent.parent.parent/'internal/optionrom/rom'
directory.mkdir(parents=True)
rom=b'firmware fixture'
(directory/'15b3a2dc.efirom').write_bytes(rom)
(directory/'COPYING.ipxe').write_text('license fixture')
(directory/'SOURCE.json').write_text(json.dumps({'rom_sha256':hashlib.sha256(rom).hexdigest(),'target':'bin-arm64-efi/15b3a2dc.efirom'}))
with open(os.environ['EVENTS'],'a') as stream: stream.write(json.dumps(['rom',os.environ['IPXE_BUILD_DIR']])+'\\n')
PY
''')
                vm = root / "vm"
                vm.write_text("#!" + sys.executable + '''
import json,os,sys
args=sys.argv[3:]
with open(os.environ['EVENTS'],'a') as stream: stream.write(json.dumps(args)+'\\n')
if args[:2] == ['artifacts','key']: print('sha256:'+'e'*64)
elif args[:2] == ['devices','build']: print('sha256:'+'a'*64)
elif args[:2] == ['devices','list']: print('[]')
''')
                vm.chmod(0o755)
                events = root / "events"
                env = dict(os.environ, VM_BIN=str(vm), VM_STATE_DIR=str(root / "state"), EVENTS=str(events))
                script = 'source "$1"; build_vmctl_devices "$2" "$3"'
                result = subprocess.run(["bash", "-c", script, "devices-test", str(ROOT / "build-vmctl.sh"),
                                         str(source), str(root)], env=env, capture_output=True, text=True)
                self.assertEqual(result.returncode, 0, result.stderr)
                recorded = [json.loads(line) for line in events.read_text().splitlines()]
                builds = [event[2] for event in recorded if event[:2] == ["devices", "build"]]
                self.assertEqual(builds, [str(source / package) for package in packages])
                firmware = json.loads((root / "reports/firmware.json").read_text())
                if modern:
                    self.assertEqual(recorded[0], ["rom", str(root / "rom-build")])
                    self.assertEqual(recorded[2][:2], ["artifacts", "push"])
                    self.assertEqual(len(firmware), 1)
                    self.assertEqual(set(path.name for path in (root / "firmware/mlx5-arm64-option-rom").iterdir()),
                                     {"15b3a2dc.efirom", "COPYING.ipxe", "SOURCE.json"})
                else:
                    self.assertEqual(recorded[0][:2], ["devices", "build"])
                    self.assertEqual(firmware, [])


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
            self.assertTrue((module / "cmd/ci-publish-native-qemu/lifecycle.go").is_file())
            self.assertFalse((root / "publisher/src/vm/cmd").exists())

    def test_rejects_a_changed_source_package_contract(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "publisher/src/vm/internal/nativeqemu"
            source.mkdir(parents=True)
            (source / "cache.go").write_text("package unexpected\n")
            with self.assertRaises(ValueError):
                native.prepare(root / "publisher", root / "build")

    @unittest.skipUnless(shutil.which("go"), "Go executes the actual native-QEMU cache lifecycle")
    def test_verified_native_qemu_hit_never_rebuilds_or_repacks(self):
        with tempfile.TemporaryDirectory(prefix="dante-qemu-lifecycle-") as directory:
            root = Path(directory)
            (root / "go.mod").write_text("module native-qemu-cache-lifecycle\n\ngo 1.24\n")
            for name in ("lifecycle.go", "lifecycle_test.go"):
                (root / name).write_bytes((ROOT / "native-qemu" / (name + ".txt")).read_bytes())
            result = subprocess.run(["go", "test", "-count=1", "-v", "."], cwd=root,
                                    env={**os.environ, "GOWORK": "off", "GOTOOLCHAIN": "local"},
                                    capture_output=True, text=True, timeout=90)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)


class NativeVerificationTests(unittest.TestCase):
    def test_current_source_requires_all_four_devices_and_the_verified_option_rom(self):
        for architecture in ("amd64", "arm64"):
            with self.subTest(architecture=architecture), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                build_fixture(root, architecture, modern=True)
                artifacts.verify_build(root, "nvcr.io/org/team", architecture)
                report = json.loads((root / "reports/build.json").read_text())
                self.assertEqual({entry["metadata"]["name"] for entry in report["devices"]},
                                 {"mlx5", "mlx5-direct", "mlx5-uefi", "power_reset_controller"})
                devices = json.loads((root / "reports/devices.json").read_text())
                (root / "reports/devices.json").write_text(json.dumps(devices[:-1]))
                with self.assertRaisesRegex(ValueError, "All source-supported"):
                    artifacts.verify_build(root, "nvcr.io/org/team", architecture)

    def test_option_rom_content_and_license_are_required(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            build_fixture(root, "arm64", modern=True)
            rom = root / "firmware/mlx5-arm64-option-rom/15b3a2dc.efirom"
            original = rom.read_bytes()
            rom.write_bytes(b"corrupt")
            with self.assertRaisesRegex(ValueError, "differs"):
                artifacts.verify_build(root, "nvcr.io/org/team", "arm64")
            rom.write_bytes(original)
            rom.with_name("COPYING.ipxe").unlink()
            with self.assertRaisesRegex(ValueError, "license"):
                artifacts.verify_build(root, "nvcr.io/org/team", "arm64")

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
