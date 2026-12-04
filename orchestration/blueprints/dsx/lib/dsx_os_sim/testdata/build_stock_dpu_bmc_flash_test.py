#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Tests for build-stock-dpu-bmc-flash.py: the site layout and its checks, around DANTE's stock_dpu_bmc.py."""

import hashlib
import importlib.util
import struct
import tempfile
import types
import unittest
import zlib
from pathlib import Path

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
        super().__init__(prepared=[])
        self.accepted = accepted

    def payload(self, path):
        if Path(path).read_bytes() != self.accepted:
            raise ValueError("expected the BF-26.04-8 .fwpkg or its verified 64 MiB flash image")
        return b"flash:" + self.accepted

    def prepare(self, directory, firmware, large_writes, mac):
        self.prepared.append((directory.name, firmware.read_bytes(), large_writes, mac))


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
        self.assertEqual((self.work / "out/firmware.mtd").read_bytes(), b"flash:vendor package")
        self.assertEqual(self.fake.prepared, [("dh3", b"flash:vendor package", True, "02:00:00:05:00:01"),
                                              ("dhs", b"flash:vendor package", True, "02:00:00:02:00:01")])
        self.assertEqual(sorted(path.name for path in (self.work / "out").iterdir()), ["firmware.mtd"])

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


if __name__ == "__main__":
    unittest.main()
