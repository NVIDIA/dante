#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Execute the driver installer with isolated paths and package-command doubles."""

import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).resolve().parents[2] / "nico_dpf/assets/base/build/install-mlx5-driver.sh"
KERNEL = "6.8.0-146-generic"
VERSION = "6.8.0-146.146"
VENDOR = '#!/bin/sh\necho "Unexpected automatic MFT compilation" >&2\nexit 92\n'
STUB = r'''
import json, os, pathlib, signal, subprocess, sys
root = pathlib.Path(os.environ["DRIVER_TEST_ROOT"])
name, args = pathlib.Path(sys.argv[0]).name, sys.argv[1:]
with (root / "commands.jsonl").open("a") as stream:
    stream.write(json.dumps([name, *args]) + "\n")
sentinel = root / "etc/dkms/no-autoinstall"
helper = root / "usr/src/kernel-mft-dkms-4.34.1.25/common.postinst"
vendor = os.environ["DRIVER_TEST_VENDOR"]
failure = os.environ.get("DRIVER_TEST_FAILURE", "")
if name == "dpkg":
    if args == ["--print-architecture"]:
        print("arm64")
    elif args[0] == "--unpack":
        assert sentinel.exists(), "MFT unpack must suppress automatic DKMS"
        helper.parent.mkdir(parents=True)
        helper.write_text(vendor)
        helper.chmod(0o751)
    elif args == ["--configure", "kernel-mft-dkms"]:
        assert sentinel.exists()
        result = subprocess.run(["/bin/sh", str(helper), "kernel-mft-dkms", "4.34.1.25", "/usr/share/kernel-mft-dkms", "arm64", ""])
        assert result.returncode == 0, "MFT postinst must defer automatic compilation"
        assert helper.read_text() != vendor, "real vendor helper was not guarded"
        if failure == "configure":
            sys.exit(41)
        if failure == "signal":
            os.kill(os.getppid(), signal.SIGTERM)
    else:
        raise AssertionError(args)
elif name == "apt-get":
    assert sentinel.exists(), "all apt hooks must suppress automatic DKMS"
    if failure == "apt" and args[0] == "update":
        sys.exit(42)
    if args[0] == "install" and any("linux-image-" in item for item in args):
        for path in ("lib/modules/6.8.0-146-generic", "lib/modules/6.8.0-142-generic", "usr/src/linux-headers-6.8.0-146-generic"):
            (root / path).mkdir(parents=True)
    elif args[0] == "install":
        assert not any("kernel-mft-dkms_" in item for item in args), "apt would overwrite MFT guard"
        assert helper.read_text() == vendor, "vendor helper not restored before unrelated packages"
elif name == "curl":
    pathlib.Path(args[args.index("-o") + 1]).write_bytes(b"verified package fixture")
elif name == "sha256sum":
    assert args == ["--check", "--status"]
    assert len(sys.stdin.read().split()[0]) == 64
    if failure == "checksum":
        sys.exit(43)
elif name == "dkms":
    assert args[0] == "install" and args[-2:] == ["-k", "6.8.0-146-generic"]
    assert helper.read_text() == vendor, "DKMS must execute with unmodified vendor helper"
    assert (helper.stat().st_mode & 0o777) == 0o751
    assert sentinel.exists() == (os.environ.get("DRIVER_TEST_PRIOR_SENTINEL") == "1")
    if failure == "dkms":
        sys.exit(44)
elif name == "modinfo":
    assert args[args.index("-k") + 1] == "6.8.0-146-generic"
    if "filename" in args:
        print("/lib/modules/6.8.0-146-generic/updates/dkms/mlx5_core.ko")
elif name == "sed":
    path = pathlib.Path(args[-1])
    path.write_text("\n".join(line for line in path.read_text().splitlines() if not line.startswith("MLX5_LOAD=")) + "\n")
elif name not in ("depmod", "mlxdevm", "update-initramfs", "update-grub"):
    raise AssertionError(name)
'''


class DriverInstallerTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="dante-driver-test-")
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        for name in ("etc/dkms", "etc/infiniband", "usr/sbin", "usr/src", "var/tmp", "bin"):
            (self.root / name).mkdir(parents=True, exist_ok=True)
        (self.root / "etc/os-release").write_text("ID=ubuntu\nVERSION_ID=24.04\n")
        (self.root / "etc/infiniband/openib.conf").write_text("MLX5_LOAD=yes\nOTHER=value\n")
        for name in ("dpkg", "apt-get", "curl", "sha256sum", "dkms", "modinfo", "depmod", "mlxdevm", "update-initramfs", "update-grub", "sed"):
            path = self.root / "bin" / name
            path.write_text(f"#!{sys.executable}\n" + STUB)
            path.chmod(0o755)
        # Only filesystem roots are relocated. All ordering, traps, package
        # arguments, generated postinst guard, and selected-kernel checks run.
        script = re.sub(r"/(?:etc|usr|var/tmp|lib/modules|opt)(?=[/\s\";]|$)", lambda match: str(self.root) + match.group(), SCRIPT.read_text())
        self.script = self.root / "install.sh"
        self.script.write_text(script)
        self.sentinel = self.root / "etc/dkms/no-autoinstall"
        self.helper = self.root / "usr/src/kernel-mft-dkms-4.34.1.25/common.postinst"

    def run_installer(self, failure="", prior=False):
        if prior:
            self.sentinel.write_text("Existing administrator policy\n")
            self.sentinel.chmod(0o640)
        env = dict(os.environ, PATH=str(self.root / "bin") + os.pathsep + os.environ["PATH"], DRIVER_TEST_ROOT=str(self.root), DRIVER_TEST_VENDOR=VENDOR, DRIVER_TEST_FAILURE=failure, DRIVER_TEST_PRIOR_SENTINEL="1" if prior else "0")
        return subprocess.run(["bash", str(self.script)], env=env, text=True, capture_output=True)

    def commands(self, name):
        return [line[1:] for line in map(json.loads, (self.root / "commands.jsonl").read_text().splitlines()) if line[0] == name]

    def assert_restored(self, prior=False):
        self.assertEqual(self.sentinel.exists(), prior)
        if prior:
            self.assertEqual(self.sentinel.read_text(), "Existing administrator policy\n")
            self.assertEqual(self.sentinel.stat().st_mode & 0o777, 0o640)
        if self.helper.exists():
            self.assertEqual(self.helper.read_text(), VENDOR)
            self.assertEqual(self.helper.stat().st_mode & 0o777, 0o751)
        self.assertEqual(list((self.root / "var/tmp").iterdir()), [])

    def test_builds_both_vendor_modules_for_only_pinned_kernel(self):
        result = self.run_installer()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(self.commands("dkms"), [
            ["install", "-m", "kernel-mft-dkms", "-v", "4.34.1.25", "-k", KERNEL],
            ["install", "-m", "mlnx-ofed-kernel", "-v", "25.10.OFED.25.10.3.1.8.1-1", "-k", KERNEL],
        ])
        kernel_install = self.commands("apt-get")[1]
        for package in (f"linux-image-{KERNEL}", f"linux-modules-{KERNEL}", f"linux-modules-extra-{KERNEL}", f"linux-headers-{KERNEL}", "linux-headers-6.8.0-146"):
            self.assertIn(f"{package}={VERSION}", kernel_install)
        self.assertNotIn("linux-image-generic", kernel_install)
        self.assertNotIn("linux-headers-generic", kernel_install)
        self.assertIn("initramfs-tools", kernel_install)
        self.assertEqual(len(self.commands("sha256sum")), 6)
        self.assertIn("kernel=" + KERNEL, (self.root / "usr/share/vm/dpu-driver").read_text())
        self.assertIn(KERNEL, (self.root / "etc/default/grub.d/60-vm-dpu-kernel.cfg").read_text())
        self.assertEqual(self.commands("update-initramfs"), [["-u", "-k", KERNEL]])
        self.assert_restored()

    def test_existing_dkms_policy_is_preserved_on_success(self):
        result = self.run_installer(prior=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assert_restored(prior=True)

    def test_package_failure_and_signal_restore_exact_vendor_helper_and_policy(self):
        for failure, status in (("configure", 41), ("signal", 143)):
            with self.subTest(failure=failure):
                result = self.run_installer(failure)
                self.assertEqual(result.returncode, status, result.stdout + result.stderr)
                self.assert_restored()
                self.assertEqual(self.commands("dkms"), [])
                self.helper.unlink()
                self.helper.parent.rmdir()
                (self.root / "commands.jsonl").unlink()
                for path in ("lib/modules/6.8.0-146-generic", "lib/modules/6.8.0-142-generic", "usr/src/linux-headers-6.8.0-146-generic"):
                    (self.root / path).rmdir()

    def test_failed_build_preserves_existing_policy_and_has_no_success_receipt(self):
        result = self.run_installer("dkms", prior=True)
        self.assertEqual(result.returncode, 44, result.stdout + result.stderr)
        self.assert_restored(prior=True)
        self.assertFalse((self.root / "usr/share/vm/dpu-driver").exists())

    def test_checksum_failure_never_configures_vendor_package(self):
        result = self.run_installer("checksum")
        self.assertEqual(result.returncode, 43, result.stdout + result.stderr)
        self.assert_restored()
        self.assertEqual(self.commands("dpkg"), [["--print-architecture"]])
        self.assertEqual(self.commands("dkms"), [])

    def test_apt_failure_removes_only_temporary_policy(self):
        result = self.run_installer("apt")
        self.assertEqual(result.returncode, 42, result.stdout + result.stderr)
        self.assert_restored()
        self.assertEqual(self.commands("dkms"), [])


if __name__ == "__main__":
    unittest.main()
