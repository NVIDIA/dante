#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Tests for stock-dpu-bmc-stack.py against the site's own stack manifest."""

import importlib.util
import unittest
from pathlib import Path

# The scripts under test are staged site assets; the tests stay out of the staged archive.
HERE = Path(__file__).resolve().parent.parent / "assets" / "site"
SPEC = importlib.util.spec_from_file_location("stock_dpu_bmc_stack", HERE / "stock-dpu-bmc-stack.py")
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)
STACK = (HERE / "stack-arm64.yaml").read_text()
DIRECTORY = "/var/lib/site/stock-dpu-bmc"
FRU = "../../../dante-vm/devices/bluefield-fru"


def convert(units, large=False, source=STACK, versions=None, uplinks=False, rshim_image="", oob=False):
    return MODULE.convert(source, units, DIRECTORY, FRU, large, versions, uplinks, rshim_image, oob)


def block(text, section, name):
    lines = text.splitlines(keepends=True)
    start, end = MODULE.sections(lines)[section]
    first, last = MODULE.entries(lines, start, end)[name]
    return "".join(lines[first:last])


class StockDpuBmcStack(unittest.TestCase):
    def test_no_unit_leaves_the_manifest_alone(self):
        self.assertEqual(convert([]), STACK)

    def test_one_unit_changes_only_its_bmc_and_devices(self):
        text = convert(["dh3"])
        before = STACK.splitlines(keepends=True)
        vms = MODULE.entries(before, *MODULE.sections(before)["vms"])
        for name in vms:
            if name != "dh3-dpu-bmc":
                self.assertEqual(block(text, "vms", name), block(STACK, "vms", name), name)
        devices = MODULE.entries(before, *MODULE.sections(before)["devices"])
        for name in devices:
            if name != "dh3-rshim":
                self.assertEqual(block(text, "devices", name), block(STACK, "devices", name), name)
        self.assertIn("networks:\n", text)
        self.assertEqual(text.split("networks:\n", 1)[1].split("vms:\n", 1)[0],
                         STACK.split("networks:\n", 1)[1].split("vms:\n", 1)[0])

    def test_system_image_guid_carries_the_pf0_mac_the_way_nico_reads_it(self):
        fru = block(convert(["dh3"]), "devices", "dh3-bluefield-fru")
        self.assertIn('pf0_mac: "02:00:00:05:00:02"', fru)
        self.assertIn('system_image_guid: "0200:0003:0005:0002"', fru)
        # NICo: remove the colons, drop digits 7 to 10, and the remaining twelve are the MAC.
        digits = "0200:0003:0005:0002".replace(":", "")
        self.assertEqual(digits[:6] + digits[10:], "020000050002")

    def test_rshim_image_replaces_the_library_build_only_on_request(self):
        image = "registry.example/rshim@sha256:" + "a" * 64
        rshim = block(convert(["dh"], rshim_image=image), "devices", "dh-rshim")
        self.assertIn(f'    image: "{image}"\n', rshim)
        self.assertNotIn("build:", rshim)
        self.assertIn('usb_only: "true"', rshim)
        self.assertIn("build: ../../../dante-vm/devices/rshim", block(convert(["dh"]), "devices", "dh-rshim"))
        # A unit that stays simulated keeps its build.
        self.assertIn("build:", block(convert(["dh"], rshim_image=image), "devices", "dh2-rshim"))

    def test_uplink_macs_are_offsets_of_pf0_and_only_on_request(self):
        fru = block(convert(["dh3"], uplinks=True), "devices", "dh3-bluefield-fru")
        self.assertIn('pf0_mac: "02:00:00:05:00:02"', fru)
        self.assertIn('port0_mac: "02:00:00:05:01:01"', fru)
        self.assertIn('port1_mac: "02:00:00:05:01:00"', fru)
        self.assertNotIn("oob_mac", fru)
        self.assertNotIn("port0_mac", convert(["dh3"]))

    def test_oob_mac_is_the_dpus_oob_nic_and_only_on_request(self):
        fru = block(convert(["dh3"], oob=True), "devices", "dh3-bluefield-fru")
        self.assertIn('oob_mac: "02:00:00:05:00:03"', fru)
        self.assertIn('- {network: dh-oob, mac: "02:00:00:05:00:03"}', block(STACK, "vms", "dh3-dpu"))
        # The site-area unit's DPU is on the site OOB network.
        self.assertIn('oob_mac: "02:00:00:02:00:03"', block(convert(["dhs"], oob=True), "devices", "dhs-bluefield-fru"))
        self.assertNotIn("oob_mac", convert(["dh3"]))
        self.assertNotIn("oob_mac", convert(["dh3"], uplinks=True))

    def test_bmc_is_the_vendor_board_with_the_same_nic(self):
        bmc = block(convert(["dh"]), "vms", "dh-dpu-bmc")
        self.assertIn("board: {type: bluefield3-bmc, options: {fmc-model: mx66u51235f}}", bmc)
        self.assertIn(f"firmware: {DIRECTORY}/firmware.mtd", bmc)
        self.assertIn('image: "nico-local/bf3-rw-flash:02-00-00-03-00-01-8"', bmc)
        self.assertIn('- {network: dh-oob, mac: "02:00:00:03:00:01"}', bmc)
        self.assertIn("rshim: {source: dh-rshim, port: host, network: dh-tmfifo}", bmc)
        self.assertIn("fru: {source: dh-bluefield-fru, port: fru}", bmc)
        self.assertIn("ipmb: {source: dh-bluefield-fru, port: ipmb}", bmc)
        self.assertIn("depends_on: [dh-host-bmc]", bmc)
        for gone in ("power_target:", "nico-local/bmc\n", "pci_address", "machine_type", "BMC_", "wait_ready"):
            self.assertNotIn(gone, bmc)

    def test_rshim_is_usb_only_and_fru_carries_the_card_identity(self):
        text = convert(["dhs"])
        self.assertEqual(block(text, "devices", "dhs-rshim"),
                         '  dhs-rshim:\n    parameters:\n      usb_only: "true"\n'
                         "    build: ../../../dante-vm/devices/rshim\n")
        self.assertEqual(block(text, "devices", "dhs-bluefield-fru"),
                         '  dhs-bluefield-fru:\n    parameters:\n      management_mac: "02:00:00:02:00:01"\n'
                         '      pf0_mac: "02:00:00:02:00:02"\n      serial_number: "MT020000020003"\n'
                         '      system_image_guid: "0200:0003:0002:0002"\n'
                         f"    build: {FRU}\n")

    def test_large_writes_sets_the_fifo_and_the_image_tag(self):
        text = convert(["dh2"], large=True)
        self.assertIn('      usb_boot_fifo_kib: "128"\n', block(text, "devices", "dh2-rshim"))
        self.assertIn("nico-local/bf3-rw-flash:02-00-00-04-00-01-128", block(text, "vms", "dh2-dpu-bmc"))
        self.assertNotIn("usb_boot_fifo_kib", convert(["dh2"]))

    def test_all_units_convert_and_the_csc_bmc_stays_simulated(self):
        text = convert(list(MODULE.UNITS))
        for unit in MODULE.UNITS:
            self.assertIn("bluefield3-bmc", block(text, "vms", f"{unit}-dpu-bmc"))
        self.assertEqual(block(text, "vms", "csc-dpu-bmc"), block(STACK, "vms", "csc-dpu-bmc"))
        self.assertEqual(text.count("usb_only"), 4)

    def test_converting_twice_is_refused(self):
        with self.assertRaises(SystemExit):
            convert(["dh"], source=convert(["dh"]))

    def test_unknown_units_are_refused(self):
        for units in (["csc"], ["dh4"], ["dh", "dh"]):
            with self.assertRaises(SystemExit):
                convert(units)

    def test_versions_reach_the_fru_inventory_in_a_fixed_order(self):
        versions = {"ofed": "MLNX_OFED_LINUX-26.4", "uefi": "4.15.0-19-g37c6f5adb2", "bsp": "4.15.0.13977"}
        fru = block(convert(["dh3"], versions=versions), "devices", "dh3-bluefield-fru")
        self.assertIn('      serial_number: "MT020000050003"\n      system_image_guid: "0200:0003:0005:0002"\n'
                      '      uefi_version: "4.15.0-19-g37c6f5adb2"\n'
                      '      bsp_version: "4.15.0.13977"\n      ofed_version: "MLNX_OFED_LINUX-26.4"\n'
                      "    build: ", fru)
        for absent in ("atf_version", "os_version", "nic_version"):
            self.assertNotIn(absent, fru)
        self.assertNotIn("_version", block(convert(["dh3"]), "devices", "dh3-bluefield-fru"))

    def test_bad_versions_are_refused(self):
        for versions in ({"cec": "1"}, {"uefi": ""}, {"uefi": 'a"b'}, {"uefi": "a\nb"}, {"os": "a\\b"}):
            with self.assertRaises(SystemExit):
                convert(["dh3"], versions=versions)

    def test_the_stock_bmc_has_nothing_the_board_refuses(self):
        # vmctl's bluefield3-bmc board supplies the machine and rejects these keys (wait_ready included: the
        # firmware has no guest agent, so the BMC is started and not waited for).
        bmc = block(convert(list(MODULE.UNITS), large=True), "vms", "dhs-dpu-bmc")
        for refused in ("wait_ready", "machine_type", "cpu_model", "smbios", "tpm", "netboot", "memory_mib",
                        "cpus", "allow_egress: true"):
            self.assertNotIn(refused, bmc)
        self.assertEqual(bmc.count("      - {network:"), 1)


if __name__ == "__main__":
    unittest.main()
