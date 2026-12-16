#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Tests for build-stock-dpu-bmc-flash.py: the site layout and its checks, around DANTE's stock_dpu_bmc.py."""

import hashlib
import importlib.util
import struct
import shutil
import subprocess
import tempfile
import types
import unittest
import zlib
from pathlib import Path
from unittest import mock

# The scripts under test are staged site assets; the tests stay out of the staged archive.
HERE = Path(__file__).resolve().parent.parent / "assets" / "site"
SPEC = importlib.util.spec_from_file_location("build_stock_dpu_bmc_flash", HERE / "build-stock-dpu-bmc-flash.py")
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)
# DANTE's adapter in the source tree; on a host it is staged as dante/stock-dpu-bmc.
ADAPTER = HERE.parents[2] / "nico_vm" / "assets" / "adapter"


class FakeAdapter(types.SimpleNamespace):
    """Stands in for stock_dpu_bmc.py: records what the site asks it to build."""

    def __init__(self, accepted: bytes):
        super().__init__(prepared=[], overlays={})
        self.accepted = accepted

    def payload(self, path):
        if Path(path).read_bytes() != self.accepted:
            raise ValueError("expected the BF-26.04-8 .fwpkg or its verified 64 MiB flash image")
        return b"flash:" + self.accepted

    def boot_flash(self, flash, large_writes, staging):
        self.staged = Path(staging).is_dir()
        return flash + b" with large writes" if large_writes else flash

    def prepare(self, directory, firmware, large_writes, mac, overlay=None):
        self.prepared.append((directory.name, firmware.read_bytes(), large_writes, mac))
        # What the build put into the writable flash for this unit: path -> (mode, content).
        self.overlays[directory.name] = {
            str(path.relative_to(overlay)): (path.stat().st_mode & 0o777, path.read_bytes())
            for path in sorted(overlay.rglob("*")) if path.is_file()}


class BuildStockDpuBmcFlash(unittest.TestCase):
    def setUp(self):
        staging = tempfile.TemporaryDirectory()
        self.addCleanup(staging.cleanup)
        self.work = Path(staging.name)
        self.firmware = self.work / "bf3-bmc-fw.fwpkg"
        self.firmware.write_bytes(b"vendor package")
        self.sha256 = hashlib.sha256(b"vendor package").hexdigest()
        self.fake = FakeAdapter(b"vendor package")

    def build(self, units, sha256=None, large=False):
        MODULE.build(self.fake, self.firmware, sha256 or self.sha256, self.work / "out", units, large)

    def test_writes_the_shared_boot_flash_and_one_writable_flash_per_unit(self):
        self.build({"dh3": "02:00:00:05:00:01", "dhs": "02:00:00:02:00:01"}, large=True)
        # With large writes the shared boot flash is the adapter's, which carries the large-writes files.
        boot = b"flash:vendor package with large writes"
        self.assertEqual((self.work / "out/firmware.mtd").read_bytes(), boot)
        self.assertTrue(self.fake.staged)
        self.assertEqual(self.fake.prepared, [("dh3", boot, True, "02:00:00:05:00:01"),
                                              ("dhs", boot, True, "02:00:00:02:00:01")])
        # Beside the boot flash, one directory per unit (its identity; the fake adapter writes no flash), and no
        # staging left behind.
        self.assertEqual(sorted(path.name for path in (self.work / "out").iterdir()), ["dh3", "dhs", "firmware.mtd"])
        self.assertEqual(sorted(path.name for path in (self.work / "out/dh3").iterdir()),
                         ["certificate.pem", "identity.pem"])

    @unittest.skipUnless(shutil.which("openssl"), "openssl is unavailable")
    def test_each_unit_gets_its_own_https_identity_in_the_flash_and_keeps_it(self):
        directory = self.work / "out"
        self.build({"dh3": "02:00:00:05:00:01", "dh": "02:00:00:03:00:01"}, large=True)
        identities = {}
        for unit in ("dh3", "dh"):
            mode, server = self.fake.overlays[unit]["etc/ssl/certs/https/server.pem"]
            self.assertEqual(mode, 0o600)
            self.assertEqual(list(self.fake.overlays[unit]), ["etc/ssl/certs/https/server.pem"])
            combined = (directory / unit / "identity.pem").read_bytes()
            self.assertEqual(server, combined)
            self.assertEqual((directory / unit / "identity.pem").stat().st_mode & 0o777, 0o600)
            self.assertIn(b"BEGIN CERTIFICATE", combined)
            self.assertIn(b"PRIVATE KEY", combined)
            certificate = (directory / unit / "certificate.pem").read_bytes()
            self.assertIn(b"BEGIN CERTIFICATE", certificate)
            self.assertNotIn(b"PRIVATE KEY", certificate)
            self.assertTrue(combined.startswith(certificate.strip()[:64]))
            identities[unit] = combined
        self.assertNotEqual(identities["dh3"], identities["dh"])
        # A rebuild keeps each unit's identity: the BMC's key does not change under a topology that exists.
        self.build({"dh3": "02:00:00:05:00:01"}, large=True)
        self.assertEqual((directory / "dh3/identity.pem").read_bytes(), identities["dh3"])
        self.assertEqual(self.fake.overlays["dh3"]["etc/ssl/certs/https/server.pem"][1], identities["dh3"])

    def test_installed_start_targets_each_stock_bmcs_own_gateway(self):
        units = {"dhs": "02:00:00:02:00:01", "dh3": "02:00:00:05:00:01"}
        MODULE.build(self.fake, self.firmware, self.sha256, self.work / "out", units, True, start_installed=True)
        for unit, gateway in [("dhs", "10.44.1.1"), ("dh3", "10.45.1.1")]:
            overlay = self.fake.overlays[unit]
            self.assertIn("etc/dpu-start-installed.sh", overlay)
            service = overlay["etc/systemd/system/dpu-start-installed.service"][1].decode()
            self.assertIn("ExecStart=/bin/sh /etc/dpu-start-installed.sh " + gateway, service)
            self.assertIn("ConditionPathExists=!/etc/dpu-bootstrap-started", service)

    def test_installed_start_stays_in_the_writable_flash_with_or_without_large_writes(self):
        # The start-installed service and its receipt go together: both are in the writable flash, so a factory reset
        # removes both and the BMC never installs over a provisioned DPU. Only the large-writes files move to the boot
        # flash, and only with large writes.
        for large, boot in [(True, b"flash:vendor package with large writes"), (False, b"flash:vendor package")]:
            with self.subTest(large_writes=large):
                MODULE.build(self.fake, self.firmware, self.sha256, self.work / "out", {"dh3": "02:00:00:05:00:01"},
                             large, start_installed=True)
                self.assertEqual((self.work / "out/firmware.mtd").read_bytes(), boot)
                self.assertEqual(sorted(self.fake.overlays["dh3"]), [
                    "etc/dpu-start-installed.sh", "etc/ssl/certs/https/server.pem",
                    "etc/systemd/system/dpu-start-installed.service",
                    "etc/systemd/system/rshim.service.d/start-installed.conf"])

    def test_without_large_writes_the_boot_flash_is_the_vendor_firmware(self):
        self.build({"dh3": "02:00:00:05:00:01"})
        self.assertEqual((self.work / "out/firmware.mtd").read_bytes(), b"flash:vendor package")
        self.assertEqual(self.fake.prepared, [("dh3", b"flash:vendor package", False, "02:00:00:05:00:01")])

    def test_a_boot_flash_the_adapter_cannot_build_builds_no_unit(self):
        def refuse(flash, large_writes, staging):
            raise ValueError("the rebuilt BMC root filesystem differs from the vendor's at: usr/bin/su")
        self.fake.boot_flash = refuse
        with self.assertRaises(SystemExit) as raised:
            self.build({"dh3": "02:00:00:05:00:01"}, large=True)
        self.assertIn("differs from the vendor's", str(raised.exception))
        self.assertFalse((self.work / "out/firmware.mtd").exists())
        self.assertEqual(self.fake.prepared, [])

    def test_a_firmware_other_than_the_pinned_one_builds_nothing(self):
        with self.assertRaises(SystemExit) as raised:
            self.build({"dh3": "02:00:00:05:00:01"}, sha256="0" * 64)
        self.assertIn("the site pins", str(raised.exception))
        self.assertFalse((self.work / "out").exists())
        self.assertEqual(self.fake.prepared, [])

    def test_a_firmware_the_adapter_does_not_know_builds_nothing(self):
        self.firmware.write_bytes(b"another release")
        with self.assertRaises(SystemExit) as raised:
            self.build({"dh3": "02:00:00:05:00:01"}, sha256=hashlib.sha256(b"another release").hexdigest())
        self.assertIn("BF-26.04-8", str(raised.exception))
        self.assertEqual(self.fake.prepared, [])

    def test_bad_units_are_refused(self):
        for units in ({}, {"csc": "02:00:00:01:00:01"}, {"dh3": "02:00:00:05:00:0G"}, {"dh3": "02:00:00:05:00:01:02"},
                      {"dh": "02:00:00:05:00:01", "dh3": "02:00:00:05:00:01"}):
            with self.assertRaises(SystemExit):
                self.build(units)
        with self.assertRaises(SystemExit):
            self.build({"dh3": "02:00:00:05:00:01"}, sha256="ABC")
        self.assertEqual(self.fake.prepared, [])

    def test_the_real_adapter_loads_and_keeps_its_contract(self):
        # The site depends on these names and behaviors of DANTE's stock_dpu_bmc.py.
        adapter = MODULE.adapter(ADAPTER)
        self.assertRegex(adapter.FLASH_SHA, "^[0-9a-f]{64}$")
        self.assertRegex(adapter.PACKAGE_SHA, "^[0-9a-f]{64}$")
        with self.assertRaises(ValueError):
            adapter.payload(self.firmware)
        environment = adapter.boot_environment("02:00:00:05:00:01")
        self.assertEqual(len(environment), 0x40000)
        self.assertEqual(struct.unpack("<I", environment[:4])[0], zlib.crc32(environment[4:]))
        self.assertIn(b"\0eth2addr=02:00:00:05:00:01\0\0", environment)
        with self.assertRaises(SystemExit):
            MODULE.adapter(self.work)

    @unittest.skipUnless(all(shutil.which(tool) for tool in ("unsquashfs", "mksquashfs", "go")),
                         "squashfs-tools or Go is unavailable")
    def test_large_writes_go_into_the_boot_flash_and_nothing_else_in_it_changes(self):
        adapter = MODULE.adapter(ADAPTER)
        built, offset, size = 1520598896, 0x10000, 8 * 1024 * 1024
        script = b"#!/bin/sh\n" + adapter.VENDOR_CURL + b"\n"
        tree = self.work / "vendor"
        for directory in ("usr/sbin", "usr/bin", "usr/local/bin", "var/lib/dbus", "etc"):
            (tree / directory).mkdir(parents=True)
        (tree / "usr/sbin/rshim").write_bytes(b"vendor daemon")
        (tree / "usr/bin/http-download").write_bytes(script)
        (tree / "usr/bin/su").write_bytes(b"su")
        (tree / "etc/open").write_bytes(b"open")
        (tree / "sbin").symlink_to("usr/sbin")
        # Owners and modes as the vendor image has them: a set-user-ID program, a directory of another user, a file
        # anyone may write. A build without root must keep each of them.
        owners = self.work / "owners"
        owners.write_text("usr/bin/su m 4755 0 997\nvar/lib/dbus m 755 998 997\netc/open m 777 0 0\n"
                          "usr/sbin/rshim m 755 0 0\nusr/bin/http-download m 755 0 0\n")
        image = self.work / "vendor.squashfs"
        subprocess.run(["mksquashfs", tree, image, "-noappend", "-comp", "xz", "-no-xattrs", "-all-root",
                        "-no-progress", "-mkfs-time", str(built), "-all-time", str(built)],
                       stdout=subprocess.DEVNULL, check=True)
        # -all-root would override the owners above, so they are set in a second image made from the first.
        subprocess.run(["unsquashfs", "-d", self.work / "again", image], stdout=subprocess.DEVNULL, check=True)
        subprocess.run(["mksquashfs", self.work / "again", image, "-noappend", "-comp", "xz", "-no-xattrs",
                        "-no-progress", "-mkfs-time", str(built), "-all-time", str(built), "-root-mode", "755",
                        "-root-uid", "0", "-root-gid", "0", "-pf", owners,
                        "-p", "usr m 755 0 0", "-p", "usr/sbin m 755 0 0", "-p", "usr/bin m 755 0 0",
                        "-p", "usr/local m 755 0 0", "-p", "usr/local/bin m 755 0 0", "-p", "var m 755 0 0",
                        "-p", "var/lib m 755 0 0", "-p", "etc m 755 0 0", "-p", "sbin m 777 0 0"],
                       stdout=subprocess.DEVNULL, check=True)
        flash = b"u-boot".ljust(offset, b"\xff") + image.read_bytes().ljust(size, b"\xff") + b"after the rofs"
        # The vendor daemon patch is pinned to the vendor's bytes; this one stands in for it on the test's daemon.
        tools = self.work / "tools"
        tools.mkdir()
        (tools / "patch-bf3-usb.py").write_text(
            "import sys\nfrom pathlib import Path\n"
            "assert Path(sys.argv[1]).read_bytes() == b'vendor daemon'\n"
            "open(sys.argv[2], 'xb').write(b'patched daemon')\n")
        shutil.copyfile(ADAPTER / "bf3-bfb-writer.go", tools / "bf3-bfb-writer.go")
        with mock.patch.multiple(adapter, HERE=tools, ROOTFS=offset, ROOTFS_SIZE=size,
                                 VENDOR_DOWNLOAD_SHA=hashlib.sha256(script).hexdigest()):
            results = []
            for name in ("first", "second"):
                staging = self.work / name
                staging.mkdir()
                results.append(adapter.boot_flash(flash, True, staging))
            self.assertIs(adapter.boot_flash(flash, False, self.work), flash)
            with mock.patch.object(adapter, "ROOTFS_SIZE", 4096), self.assertRaisesRegex(ValueError, "exceeds"):
                staging = self.work / "small"
                staging.mkdir()
                adapter.boot_flash(flash, True, staging)
            rebuilt = self.work / "rebuilt.mtd"
            rebuilt.write_bytes(results[0])
            (self.work / "flash.mtd").write_bytes(flash)
            before = adapter.listing(self.work / "flash.mtd", offset)
            after = adapter.listing(rebuilt, offset)

            def content(path):
                return subprocess.check_output(["unsquashfs", "-o", str(offset), "-cat", rebuilt, path])
        # The same input builds the same flash, and only the rofs partition differs from the vendor's.
        self.assertEqual(results[0], results[1])
        self.assertEqual(len(results[0]), len(flash))
        self.assertEqual(results[0][:offset], flash[:offset])
        self.assertEqual(results[0][offset + size:], flash[offset + size:])
        self.assertEqual(content("usr/sbin/rshim"), b"patched daemon")
        self.assertEqual(content("usr/bin/http-download"), script.replace(adapter.VENDOR_CURL, adapter.BATCHED_CURL))
        self.assertTrue(content("usr/local/libexec/bf3-bfb-writer").startswith(b"\x7fELF"))
        self.assertEqual(sorted(after.keys() - before.keys()),
                         ["usr/local/libexec", "usr/local/libexec/bf3-bfb-writer"])
        self.assertEqual(after["usr/local/libexec/bf3-bfb-writer"][:2], ("-rwxr-xr-x", "0/0"))
        self.assertEqual(after["usr/local/libexec"][:2], ("drwxr-xr-x", "0/0"))
        changed = {path for path in before if path and before[path] != after[path]}
        self.assertEqual(changed, {"usr/bin/http-download", "usr/sbin/rshim"})
        self.assertEqual(before[""][:2], after[""][:2])
        self.assertEqual(after["usr/bin/su"][:2], ("-rwsr-xr-x", "0/997"))
        self.assertEqual(after["var/lib/dbus"][:2], ("drwxr-xr-x", "998/997"))
        self.assertEqual(after["etc/open"][:2], ("-rwxrwxrwx", "0/0"))
        self.assertEqual(after["sbin"][4], "usr/sbin")

    def test_modes_of_a_listing_are_read_with_their_special_bits(self):
        adapter = MODULE.adapter(ADAPTER)
        for mode, bits in (("-rwxr-xr-x", 0o755), ("-rwsr-xr-x", 0o4755), ("drwxrwxrwt", 0o1777),
                           ("-rwSr-sr-T", 0o7654), ("lrwxrwxrwx", 0o777), ("-r--------", 0o400)):
            self.assertEqual(adapter.permissions(mode), bits, mode)


if __name__ == "__main__":
    unittest.main()
