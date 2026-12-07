#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Tests for stock-dpu-bmc-roles.py against the role manifests of the site's own stack, with DANTE's adapter."""

import argparse
import importlib.util
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

import yaml

# The scripts under test are staged site assets; the tests stay out of the staged archive.
HERE = Path(__file__).resolve().parent.parent / "assets" / "site"
SPEC = importlib.util.spec_from_file_location("stock_dpu_bmc_roles", HERE / "stock-dpu-bmc-roles.py")
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)
# DANTE's stock DPU BMC adapter as the site stages it (stock_dpu_bmc.py and bluefield-fru/*.txt).
ADAPTER = Path(os.environ["STOCK_DPU_BMC_ADAPTER"])
VERSIONS = ["uefi=4.15.0-19-g37c6f5adb2", "bsp=4.15.0.13977"]
IMAGE = "registry.example/rshim@sha256:" + "a" * 64


class StockDpuBmcRoles(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        root = Path(self.temporary.name)
        self.roles, self.state, self.source = root / "roles", root / "state", root / "source/dante-vm"
        subprocess.run([sys.executable, HERE / "split-dsx-site-stack.py", HERE / "stack-arm64.yaml", self.roles],
                       check=True)
        library = self.source / "devices/bluefield-fru"
        library.mkdir(parents=True)
        (library / "go.mod").write_text("module x\n")
        (library / "main.go").write_text("// port0_mac port1_mac oob_mac\n")
        self.before = {unit: self.role(unit) for unit in MODULE.UNITS}

    def role(self, unit):
        return yaml.safe_load((self.roles / f"stack-{unit}.yaml").read_text())

    def attach(self, units, large=False, rshim_image="", fru_device="embedded", versions=None):
        MODULE.attach(argparse.Namespace(
            adapter=ADAPTER, state=self.state, role_dir=self.roles, vmctl_source=self.source, unit=units,
            large_writes=large, rshim_image=rshim_image, fru_device=fru_device,
            library_fru_build="../../../dante-vm/devices/bluefield-fru",
            version=VERSIONS if versions is None else versions))

    def refused(self, message, *arguments, **options):
        with self.assertRaises(SystemExit) as raised:
            self.attach(*arguments, **options)
        self.assertIn(message, str(raised.exception))

    def test_one_unit_changes_only_its_bmc_and_devices(self):
        self.attach(["dh3"])
        for unit in ("dhs", "dh", "dh2"):
            self.assertEqual(self.role(unit), self.before[unit], unit)
        after, before = self.role("dh3"), self.before["dh3"]
        for name, machine in before["vms"].items():
            if name != "dh3-dpu-bmc":
                self.assertEqual(after["vms"][name], machine, name)
        for name, device in before["devices"].items():
            if name != "dh3-rshim":
                self.assertEqual(after["devices"][name], device, name)
        self.assertEqual(set(after["devices"]) - set(before["devices"]), {"dh3-bluefield-fru"})
        for section in ("version", "name", "networks", "volumes"):
            self.assertEqual(after.get(section), before.get(section), section)

    def test_bmc_is_the_vendor_board_with_the_same_nic(self):
        self.attach(["dh3"])
        bmc, old = self.role("dh3")["vms"]["dh3-dpu-bmc"], self.before["dh3"]["vms"]["dh3-dpu-bmc"]
        self.assertEqual(bmc["board"], {"type": "bluefield3-bmc", "options": {"fmc-model": "mx66u51235f"}})
        self.assertEqual(bmc["firmware"], str(self.state.resolve() / "stock-dpu-bmc/firmware.mtd"))
        self.assertEqual(bmc["image"], "nico-local/bf3-rw-flash:02-00-00-05-00-01-8")
        self.assertEqual(bmc["nics"], old["nics"])
        self.assertEqual(bmc["nics"], [{"network": "dh-oob", "mac": "02:00:00:05:00:01"}])
        self.assertEqual(bmc["depends_on"], old["depends_on"])
        self.assertIs(bmc["allow_egress"], False)
        self.assertEqual(bmc["devices"], {
            "rshim": {"source": "dh3-rshim", "port": "host", "network": "dh3-tmfifo"},
            "fru": {"source": "dh3-bluefield-fru", "port": "fru"},
            "ipmb": {"source": "dh3-bluefield-fru", "port": "ipmb"}})

    def test_the_stock_bmc_has_nothing_the_board_refuses(self):
        self.attach(["dh3"])
        bmc = self.role("dh3")["vms"]["dh3-dpu-bmc"]
        # No power_target (vmctl has no path from the firmware to the DPU's power), and none of the simulated BMC's
        # guest settings: the board fixes its own machine, memory and devices.
        self.assertEqual(set(bmc), {"board", "firmware", "image", "devices", "nics", "allow_egress", "depends_on"})

    def test_rshim_is_usb_only_and_stays_the_library_build(self):
        self.attach(["dh3"])
        self.assertEqual(self.role("dh3")["devices"]["dh3-rshim"],
                         {"build": "../../../dante-vm/devices/rshim", "parameters": {"usb_only": "true"}})

    def test_rshim_image_replaces_the_library_build_only_on_request(self):
        self.attach(["dh"], rshim_image=IMAGE)
        self.assertEqual(self.role("dh")["devices"]["dh-rshim"], {"image": IMAGE, "parameters": {"usb_only": "true"}})
        self.refused("digest-pinned", ["dh3"], rshim_image="registry.example/rshim:latest")

    def test_large_writes_sets_the_fifo_and_the_image_tag(self):
        self.attach(["dh3"], large=True)
        role = self.role("dh3")
        self.assertEqual(role["devices"]["dh3-rshim"]["parameters"], {"usb_only": "true", "usb_boot_fifo_kib": "128"})
        self.assertEqual(role["vms"]["dh3-dpu-bmc"]["image"], "nico-local/bf3-rw-flash:02-00-00-05-00-01-128")

    def test_fru_carries_the_card_identity_and_the_interfaces_nico_reads(self):
        self.attach(["dh3"], versions=VERSIONS + ["atf=4.15.0-4-g419fbf393", "os=Ubuntu 24.04.4 LTS",
                                                 "nic=32.47.3576"])
        fru = self.role("dh3")["devices"]["dh3-bluefield-fru"]
        self.assertEqual(fru["parameters"], {
            "management_mac": "02:00:00:05:00:01", "pf0_mac": "02:00:00:05:00:02", "serial_number": "MT020000050003",
            # The mlx5 model reserves offsets 255 and 254 from the PF0 MAC for the two uplinks.
            "port0_mac": "02:00:00:05:01:01", "port1_mac": "02:00:00:05:01:00",
            "system_image_guid": "0200:0003:0005:0002",
            "uefi_version": "4.15.0-19-g37c6f5adb2", "bsp_version": "4.15.0.13977",
            "atf_version": "4.15.0-4-g419fbf393", "os_version": "Ubuntu 24.04.4 LTS",
            # The modeled NIC's firmware version, as the simulated BMCs report it.
            "nic_version": "32.47.3576",
            # The DPU VM's NIC on the OOB network.
            "oob_mac": "02:00:00:05:00:03"})
        # NICo: remove the colons, drop digits 7 to 10, and the remaining twelve are the PF0 MAC.
        digits = fru["parameters"]["system_image_guid"].replace(":", "")
        self.assertEqual(digits[:6] + digits[10:], "020000050002")
        self.assertIn({"network": "dh-oob", "mac": "02:00:00:05:00:03"}, self.role("dh3")["vms"]["dh3-dpu"]["nics"])

    def test_embedded_fru_device_builds_against_the_site_source(self):
        self.attach(["dh3", "dhs"])
        build = self.state.resolve() / "stock-dpu-bmc/bluefield-fru"
        for unit in ("dh3", "dhs"):
            self.assertEqual(self.role(unit)["devices"][f"{unit}-bluefield-fru"]["build"], str(build))
        for name in ("main.go", "ipmb.go", "go.mod", "LICENSE"):
            self.assertTrue((build / name).is_file(), name)
        module = (build / "go.mod").read_text()
        self.assertEqual(module.count("replace github.com/NVIDIA/vmctl =>"), 1)
        self.assertIn(f'replace github.com/NVIDIA/vmctl => "{self.source.resolve()}"', module)

    def test_library_fru_device_gets_only_the_parameters_it_takes(self):
        (self.source / "devices/bluefield-fru/main.go").write_text("// port0_mac port1_mac\n")
        self.attach(["dh3"], fru_device="library")
        fru = self.role("dh3")["devices"]["dh3-bluefield-fru"]
        self.assertEqual(fru["build"], "../../../dante-vm/devices/bluefield-fru")
        self.assertIn("port0_mac", fru["parameters"])
        self.assertNotIn("oob_mac", fru["parameters"])

    def test_library_fru_device_must_exist(self):
        (self.source / "devices/bluefield-fru/go.mod").unlink()
        self.refused("has no bluefield-fru device", ["dh3"], fru_device="library")
        self.assertEqual(self.role("dh3"), self.before["dh3"])

    def test_all_units_convert_and_the_csc_bmc_stays_simulated(self):
        self.attach(list(MODULE.UNITS))
        for unit in MODULE.UNITS:
            self.assertEqual(self.role(unit)["vms"][f"{unit}-dpu-bmc"]["board"]["type"], "bluefield3-bmc")
        csc = yaml.safe_load((self.roles / "stack-csc.yaml").read_text())
        self.assertEqual(csc["vms"]["csc-dpu-bmc"]["power_target"], "csc-dpu")

    def test_converting_twice_is_refused(self):
        self.attach(["dh3"])
        self.refused("already on stock firmware", ["dh3"])

    def test_bad_units_are_refused_before_any_manifest_changes(self):
        self.refused("is not a DPF unit", ["dh3", "csc"])
        self.refused("named twice", ["dh3", "dh3"])
        self.refused("no unit named", [])
        self.assertEqual(self.role("dh3"), self.before["dh3"])

    def test_bad_versions_are_refused(self):
        self.refused("unknown firmware version", ["dh3"], versions=VERSIONS + ["cec=1"])
        self.refused("printable ASCII", ["dh3"], versions=["uefi=4\"1", "bsp=1"])
        self.refused("the bsp version is required", ["dh3"], versions=["uefi=1"])

    def test_a_dpu_without_its_oob_nic_is_refused(self):
        manifest = self.roles / "stack-dh3.yaml"
        stack = self.role("dh3")
        stack["vms"]["dh3-dpu"]["env"]["DPU_OOB_MAC"]["value"] = "02:00:00:05:00:99"
        manifest.write_text(yaml.safe_dump(stack, sort_keys=False))
        self.refused("has no NIC with its DPU_OOB_MAC", ["dh3"])

    def test_inventory_updates_an_attached_unit_only(self):
        self.attach(["dh3"])
        # A manifest from before the device reported the DPU's OOB interface.
        stack = self.role("dh3")
        del stack["devices"]["dh3-bluefield-fru"]["parameters"]["oob_mac"]
        (self.roles / "stack-dh3.yaml").write_text(yaml.safe_dump(stack, sort_keys=False))
        arguments = argparse.Namespace(role_dir=self.roles, unit=["dh3"], version=["uefi=new-uefi", "bsp=new-bsp"],
                                       oob_mac=False)
        MODULE.update_inventory(arguments)
        parameters = self.role("dh3")["devices"]["dh3-bluefield-fru"]["parameters"]
        self.assertEqual((parameters["uefi_version"], parameters["bsp_version"]), ("new-uefi", "new-bsp"))
        self.assertNotIn("oob_mac", parameters)
        arguments.oob_mac = True
        MODULE.update_inventory(arguments)
        self.assertEqual(self.role("dh3")["devices"]["dh3-bluefield-fru"]["parameters"]["oob_mac"], "02:00:00:05:00:03")
        arguments.unit = ["dh"]
        with self.assertRaises(SystemExit) as raised:
            MODULE.update_inventory(arguments)
        self.assertIn("is not on stock firmware", str(raised.exception))


if __name__ == "__main__":
    unittest.main()
