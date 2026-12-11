#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Tests for stock-dpu-bmc-roles.py against the role manifests of the site's own stack, with DANTE's adapter."""

import argparse
import contextlib
import importlib.util
import io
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
# The generator of the virtual-board bf.cfg suffix, which is the stock units' default bf.cfg.
SUFFIX_SPEC = importlib.util.spec_from_file_location("make_bfcfg_suffix", HERE / "dpf-bfcfg/make-bfcfg-suffix.py")
SUFFIX_MODULE = importlib.util.module_from_spec(SUFFIX_SPEC)
SUFFIX_SPEC.loader.exec_module(SUFFIX_MODULE)
STACK_KEYS = "".join(f"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI{letter * 43} vm-managed\n" for letter in "ABCD")
# DANTE's stock DPU BMC adapter as the site stages it.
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
        self.mctp = self.source / "devices/bluefield-mctp"
        self.mctp.mkdir()
        (self.mctp / "go.mod").write_text("module mctp\n")
        self.before = {unit: self.role(unit) for unit in MODULE.UNITS}

    def role(self, unit):
        return yaml.safe_load((self.roles / f"stack-{unit}.yaml").read_text())

    def attach(self, units, large=False, rshim_image="", versions=None, dpu_nvme_disk=False, board_power=False):
        MODULE.attach(argparse.Namespace(
            adapter=ADAPTER, state=self.state, role_dir=self.roles, vmctl_source=self.source, unit=units,
            large_writes=large, rshim_image=rshim_image, dpu_nvme_disk=dpu_nvme_disk, board_power=board_power,
            library_fru_build="../../../dante-vm/devices/bluefield-fru",
            library_board_power_build="../../../dante-vm/devices/board_power_controller",
            version=VERSIONS if versions is None else versions))

    def library_rshim(self, source):
        """The vmctl-library RShim device of the VM source, with the given main.go."""
        device = self.source / "devices/rshim"
        device.mkdir(parents=True, exist_ok=True)
        (device / "main.go").write_text(source)

    def suffix(self):
        """The suffix the site generates for its own stack, with four stack keys."""
        return SUFFIX_MODULE.suffix(yaml.safe_load((HERE / "stack-arm64.yaml").read_text()), STACK_KEYS)

    def default_bfcfg(self, units, text):
        """Run default-bfcfg with the suffix file holding text (str or bytes); returns the manifests it printed."""
        suffix = Path(self.temporary.name) / "suffix.sh"
        suffix.write_bytes(text if isinstance(text, bytes) else text.encode())
        printed = io.StringIO()
        with contextlib.redirect_stdout(printed), contextlib.redirect_stderr(io.StringIO()):
            MODULE.default_bfcfg(argparse.Namespace(role_dir=self.roles, vmctl_source=self.source, unit=units,
                                                    suffix=suffix))
        return printed.getvalue().splitlines()

    def default_refused(self, message, units, text):
        with self.assertRaises(SystemExit) as raised:
            self.default_bfcfg(units, text)
        self.assertIn(message, str(raised.exception))

    def manifests(self):
        return {path.name: path.read_bytes() for path in sorted(self.roles.glob("*.yaml"))}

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
            if name == "dh3-host-bmc":
                # Its one change: it no longer serves the tray's AC power cycle.
                machine = {**machine, "env": {key: value for key, value in machine["env"].items()
                                              if key != MODULE.TRAY_POWER_SETTLE}}
            if name == "dh3-dpu":
                machine = {**machine, "devices": {**machine["devices"],
                            "mctp-boot": {"source": "bluefield-mctp-dh3", "port": "boot"}}}
            if name != "dh3-dpu-bmc":
                self.assertEqual(after["vms"][name], machine, name)
        for name, device in before["devices"].items():
            if name != "dh3-rshim":
                self.assertEqual(after["devices"][name], device, name)
        self.assertEqual(set(after["devices"]) - set(before["devices"]), {"dh3-bluefield-fru", "bluefield-mctp-dh3"})
        for section in ("version", "name", "networks", "volumes"):
            self.assertEqual(after.get(section), before.get(section), section)

    def test_only_a_stock_units_host_bmc_stops_serving_the_ac_power_cycle(self):
        # Every unit's host BMC serves the cycle on the default site: the DPU BMC proxy's power follower cuts its DPU.
        for unit in MODULE.UNITS:
            self.assertEqual(self.before[unit]["vms"][f"{unit}-host-bmc"]["env"][MODULE.TRAY_POWER_SETTLE],
                             {"value": "30"}, unit)
        self.attach(["dh3", "dhs"])
        for unit in MODULE.UNITS:
            environment = self.role(unit)["vms"][f"{unit}-host-bmc"]["env"]
            if unit in ("dh3", "dhs"):
                self.assertNotIn(MODULE.TRAY_POWER_SETTLE, environment, unit)
                self.assertEqual(environment["BMC_MACHINE_ROLE"], {"value": "host"}, unit)
            else:
                self.assertEqual(environment[MODULE.TRAY_POWER_SETTLE], {"value": "30"}, unit)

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
            "ipmb": {"source": "dh3-bluefield-fru", "port": "ipmb"},
            "mctp": {"source": "bluefield-mctp-dh3", "port": "ncsi"}})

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

    def test_stock_bmc_without_mctp_is_rejected_before_writing_manifests(self):
        (self.mctp / "go.mod").unlink()
        before = self.manifests()
        self.refused("require the bluefield-mctp device", ["dh3"])
        self.assertEqual(self.manifests(), before)

    def test_library_mctp_pairs_stock_bmc_and_dpu(self):
        self.attach(["dh3"])
        role = self.role("dh3")
        name = "bluefield-mctp-dh3"
        self.assertEqual(role["devices"][name]["build"], "../../../dante-vm/devices/bluefield-mctp")
        self.assertEqual(role["devices"][name]["parameters"]["uefi_version"], "4.15.0-19-g37c6f5adb2")
        self.assertEqual(role["vms"]["dh3-dpu-bmc"]["devices"]["mctp"], {"source": name, "port": "ncsi"})
        self.assertEqual(role["vms"]["dh3-dpu"]["devices"]["mctp-boot"], {"source": name, "port": "boot"})

    def test_rshim_image_replaces_the_library_build_only_on_request(self):
        self.attach(["dh"], rshim_image=IMAGE)
        self.assertEqual(self.role("dh")["devices"]["dh-rshim"], {"image": IMAGE, "parameters": {"usb_only": "true"}})
        self.refused("digest-pinned", ["dh3"], rshim_image="registry.example/rshim:latest")

    def test_large_writes_sets_the_fifo_and_the_image_tag(self):
        self.attach(["dh3"], large=True)
        role = self.role("dh3")
        self.assertEqual(role["devices"]["dh3-rshim"]["parameters"], {"usb_only": "true", "usb_boot_fifo_kib": "128"})
        self.assertEqual(role["vms"]["dh3-dpu-bmc"]["image"], "nico-local/bf3-rw-flash:02-00-00-05-00-01-128")

    def test_dpu_nvme_disk_changes_only_the_named_units_dpu_disk_controller(self):
        self.attach(["dh3"], dpu_nvme_disk=True)
        dpu, before = self.role("dh3")["vms"]["dh3-dpu"], self.before["dh3"]["vms"]["dh3-dpu"]
        self.assertNotIn("volumes", before)
        self.assertEqual(dpu.pop("volumes"), {"default": {"controller": "nvme"}})
        self.assertEqual(dpu["devices"].pop("mctp-boot"), {"source": "bluefield-mctp-dh3", "port": "boot"})
        self.assertEqual(dpu, before)
        for unit in ("dhs", "dh", "dh2"):
            self.assertEqual(self.role(unit), self.before[unit], unit)

    def test_a_dpu_that_already_configures_its_disk_is_refused(self):
        stack = self.role("dh3")
        stack["vms"]["dh3-dpu"]["volumes"] = {"default": {"controller": "virtio-blk-pci"}}
        (self.roles / "stack-dh3.yaml").write_text(yaml.safe_dump(stack, sort_keys=False))
        self.refused("dh3-dpu already configures its disk", ["dh3"], dpu_nvme_disk=True)
        self.attach(["dh3"])
        self.assertEqual(self.role("dh3")["vms"]["dh3-dpu"]["volumes"], {"default": {"controller": "virtio-blk-pci"}})

    def board_power_device(self):
        device = self.source / "devices/board_power_controller"
        device.mkdir(parents=True)
        (device / "go.mod").write_text("module x\n")

    def test_board_power_gives_the_named_unit_one_controller_managed_by_its_host_bmc(self):
        self.board_power_device()
        self.attach(["dh3"], board_power=True)
        role, plain = self.role("dh3"), None
        self.assertEqual(role["devices"]["dh3-board-power-cycle"],
                         {"build": "../../../dante-vm/devices/board_power_controller"})
        ports = {name: machine["devices"]["board_power_cycle"] for name, machine in role["vms"].items()
                 if "board_power_cycle" in (machine.get("devices") or {})}
        self.assertEqual(ports, {
            "dh3-host-bmc": {"source": "dh3-board-power-cycle", "port": "management"},
            "dh3-host": {"source": "dh3-board-power-cycle", "port": "compute"},
            "dh3-dpu": {"source": "dh3-board-power-cycle", "port": "dpu"},
            "dh3-dpu-bmc": {"source": "dh3-board-power-cycle", "port": "dpu_bmc"}})
        # The host BMC serves the cycle with the device, not on the settle time's assumption.
        self.assertNotIn(MODULE.TRAY_POWER_SETTLE, role["vms"]["dh3-host-bmc"]["env"])
        # The host and its DPU keep the power controller they share, and nothing else of the unit changes: without
        # the device and its four attachments the role is the one a stock unit has without the setting.
        self.assertEqual(role["vms"]["dh3-host"]["devices"]["board_power"],
                         self.before["dh3"]["vms"]["dh3-host"]["devices"]["board_power"])
        self.assertEqual(role["vms"]["dh3-dpu"]["devices"]["board_power"],
                         self.before["dh3"]["vms"]["dh3-dpu"]["devices"]["board_power"])
        del role["devices"]["dh3-board-power-cycle"]
        for machine in role["vms"].values():
            (machine.get("devices") or {}).pop("board_power_cycle", None)
            if machine.get("devices") == {}:
                del machine["devices"]
        (self.roles / "stack-dh3.yaml").write_text(yaml.safe_dump(self.before["dh3"], sort_keys=False))
        self.attach(["dh3"])
        plain = self.role("dh3")
        self.assertEqual(role, plain)
        for unit in ("dhs", "dh", "dh2"):
            self.assertEqual(self.role(unit), self.before[unit], unit)

    def test_board_power_needs_the_device_and_a_unit_without_one(self):
        self.refused("has no board_power_controller device", ["dh3"], board_power=True)
        self.assertEqual(self.role("dh3"), self.before["dh3"])
        self.board_power_device()
        stack = self.role("dh3")
        stack["vms"]["dh3-host"]["devices"]["board_power_cycle"] = {"source": "dh3-mlx5", "port": "host"}
        (self.roles / "stack-dh3.yaml").write_text(yaml.safe_dump(stack, sort_keys=False))
        self.refused("dh3-host already has a board_power_cycle device", ["dh3"], board_power=True)
        stack = self.before["dh3"]
        stack["vms"]["dh3-host-bmc"]["env"].pop(MODULE.TRAY_POWER_SETTLE)
        (self.roles / "stack-dh3.yaml").write_text(yaml.safe_dump(stack, sort_keys=False))
        self.refused("dh3-host-bmc does not serve the tray's power cycle", ["dh3"], board_power=True)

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

    def test_fru_device_is_the_library_one_and_no_copy_is_left(self):
        self.attach(["dh3", "dhs"])
        for unit in ("dh3", "dhs"):
            fru = self.role(unit)["devices"][f"{unit}-bluefield-fru"]
            self.assertEqual(fru["build"], "../../../dante-vm/devices/bluefield-fru")
            self.assertIn("oob_mac", fru["parameters"])
        self.assertFalse((self.state / "stock-dpu-bmc/bluefield-fru").exists())

    def test_library_fru_device_gets_only_the_parameters_it_takes(self):
        (self.source / "devices/bluefield-fru/main.go").write_text("// port0_mac port1_mac\n")
        self.attach(["dh3"])
        fru = self.role("dh3")["devices"]["dh3-bluefield-fru"]
        self.assertEqual(fru["build"], "../../../dante-vm/devices/bluefield-fru")
        self.assertIn("port0_mac", fru["parameters"])
        self.assertNotIn("oob_mac", fru["parameters"])

    def test_library_fru_device_must_exist(self):
        (self.source / "devices/bluefield-fru/go.mod").unlink()
        self.refused("has no bluefield-fru device", ["dh3"])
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

    def test_stock_unit_gets_the_suffix_as_its_default_bfcfg_when_the_library_takes_it(self):
        self.library_rshim('defaultConfig, err := rshimDefaultConfig(d.Parameter("default_config"))\n')
        self.attach(["dh3", "dhs"])
        attached, files = {unit: self.role(unit) for unit in MODULE.UNITS}, self.manifests()
        suffix = self.suffix()
        printed = self.default_bfcfg(["dh3", "dhs"], suffix)
        self.assertEqual(printed, [str(self.roles / "stack-dh3.yaml"), str(self.roles / "stack-dhs.yaml")])
        for unit in ("dh3", "dhs"):
            role = self.role(unit)
            # The text the proxy installs with for the units it fronts: the native-install marker, then the suffix.
            self.assertEqual(role["devices"][f"{unit}-rshim"], {
                "build": "../../../dante-vm/devices/rshim",
                "parameters": {"usb_only": "true", "default_config": "DSX_SITE_NATIVE_INSTALL=yes\n" + suffix}})
            # Nothing else in the unit's stack changed.
            role["devices"][f"{unit}-rshim"]["parameters"].pop("default_config")
            self.assertEqual(role, attached[unit], unit)
        # The units the proxy fronts, and every other role manifest, are not rewritten.
        after = self.manifests()
        for name, content in files.items():
            if name not in ("stack-dh3.yaml", "stack-dhs.yaml"):
                self.assertEqual(after[name], content, name)
        # A second run finds the text in place: nothing to write, nothing for the deploy to restart.
        files = self.manifests()
        self.assertEqual(self.default_bfcfg(["dh3", "dhs"], suffix), [])
        self.assertEqual(self.manifests(), files)

    def test_older_library_rshim_gets_no_default_bfcfg(self):
        self.attach(["dh3"])
        files = self.manifests()
        # No RShim device source at all, one that does not name the parameter, and one whose tests alone name it.
        self.assertEqual(self.default_bfcfg(["dh3"], self.suffix()), [])
        self.library_rshim('usbOnly := d.Parameter("usb_only")\n')
        (self.source / "devices/rshim/main_test.go").write_text('"default_config"\n')
        self.assertEqual(self.default_bfcfg(["dh3"], self.suffix()), [])
        self.assertEqual(self.manifests(), files)
        self.assertNotIn("default_config", self.role("dh3")["devices"]["dh3-rshim"]["parameters"])

    def test_library_source_is_searched_below_the_device_directory(self):
        self.library_rshim("package main\n")
        endpoint = self.source / "devices/rshim/endpoint"
        endpoint.mkdir()
        (endpoint / "boot.go").write_text('parameters["default_config"]\n')
        self.attach(["dh3"])
        self.assertEqual(self.default_bfcfg(["dh3"], self.suffix()), [str(self.roles / "stack-dh3.yaml")])

    def test_a_default_bfcfg_is_removed_for_a_library_that_does_not_take_it(self):
        self.library_rshim('"default_config"\n')
        self.attach(["dh3"])
        attached = self.role("dh3")
        self.default_bfcfg(["dh3"], self.suffix())
        self.library_rshim("package main\n")
        self.assertEqual(self.default_bfcfg(["dh3"], self.suffix()), [str(self.roles / "stack-dh3.yaml")])
        self.assertEqual(self.role("dh3"), attached)

    def test_rshim_device_package_gets_no_default_bfcfg(self):
        # Its source is not in the VM source, so nothing says whether it takes the parameter.
        self.library_rshim('"default_config"\n')
        self.attach(["dh3"], rshim_image=IMAGE)
        files = self.manifests()
        self.assertEqual(self.default_bfcfg(["dh3"], self.suffix()), [])
        self.assertEqual(self.manifests(), files)

    def test_default_bfcfg_is_only_for_units_on_stock_firmware(self):
        self.library_rshim('"default_config"\n')
        self.attach(["dh3"])
        files = self.manifests()
        # dh is behind the DPU BMC proxy, which appends the suffix itself. Nothing is written, dh3's manifest included.
        self.default_refused("dh-dpu-bmc is not on stock firmware", ["dh3", "dh"], self.suffix())
        self.default_refused("is not a DPF unit", ["csc"], self.suffix())
        self.default_refused("no unit named", [], self.suffix())
        self.assertEqual(self.manifests(), files)

    def test_generated_suffix_passes_the_rshim_devices_rules(self):
        # The device takes UTF-8 text of at most 1 MiB with no control byte but newline, carriage return and tab, and
        # no DEL; it does not start with anything else. Checked here on the bytes, apart from the script's own check.
        text = (MODULE.NATIVE_INSTALL + self.suffix()).encode()
        self.assertGreater(len(text), 10 << 10)
        self.assertLessEqual(len(text), 1 << 20)
        text.decode("utf-8")
        self.assertEqual(sorted({byte for byte in text if byte < 0x20 or byte == 0x7F} - {0x09, 0x0A, 0x0D}), [])
        MODULE.check_default_config(text.decode())
        self.assertTrue(MODULE.default_config(self.write_suffix(self.suffix())).startswith(
            "DSX_SITE_NATIVE_INSTALL=yes\n\n# dsx-site: the virtual board"))

    def write_suffix(self, text):
        path = Path(self.temporary.name) / "checked-suffix.sh"
        path.write_bytes(text.encode())
        return path

    def test_text_the_rshim_device_refuses_stops_the_rewrite(self):
        self.library_rshim('"default_config"\n')
        self.attach(["dh3"])
        files = self.manifests()
        marker = "\n# dsx-site: the virtual board\n"
        for message, text in (
                ("control character 0x1b in line 5", marker + "a=1\n\x1b[0m\n"),
                ("control character 0x00 in line 4", marker + "a=\x00\n"),
                ("control character 0x7f in line 4", marker + "a=\x7f\n"),
                ("control character 0x0b in line 4", marker + "a=\x0b\n"),
                ("over 1048576", marker + "#" * (1 << 20)),
                ("is not UTF-8", marker.encode() + b"a=\xff\n"),
                ("is not the virtual-board suffix", "device=/dev/vda\n")):
            self.default_refused(message, ["dh3"], text)
        Path(self.temporary.name, "suffix.sh").unlink()
        with self.assertRaises(SystemExit) as raised, contextlib.redirect_stdout(io.StringIO()):
            MODULE.default_bfcfg(argparse.Namespace(role_dir=self.roles, vmctl_source=self.source, unit=["dh3"],
                                                    suffix=Path(self.temporary.name) / "suffix.sh"))
        self.assertIn("cannot read the virtual-board suffix", str(raised.exception))
        self.assertEqual(self.manifests(), files)

    def test_default_bfcfg_round_trips_the_manifest_byte_for_byte(self):
        self.library_rshim('"default_config"\n')
        self.attach(["dh3"])
        # The generated suffix (tens of KiB of shell with long base64 lines), and text YAML could fold or retype:
        # tabs, carriage returns, trailing and leading blanks, blank lines, lines longer than the dump width, YAML's
        # own syntax, quotes, backslashes and characters outside ASCII and the BMP.
        awkward = ("\n# dsx-site: the virtual board\n\tindented with a tab\r\n  two leading blanks and two trailing  \n"
                   "\n\n---\nkey: value # not a comment\n- item\n'single' \"double\" back\\slash \\n $VAR ${X:-y}\n"
                   + "x" * 500 + " " + "y" * 500 + "\n" + "caf\u00e9 \u2028 \U0001F600 \u00a0\n" + "no newline at the end")
        for text in (self.suffix(), awkward):
            self.assertEqual(self.default_bfcfg(["dh3"], text), [str(self.roles / "stack-dh3.yaml")])
            self.assertEqual(self.role("dh3")["devices"]["dh3-rshim"]["parameters"]["default_config"],
                             MODULE.NATIVE_INSTALL + text)


if __name__ == "__main__":
    unittest.main()
