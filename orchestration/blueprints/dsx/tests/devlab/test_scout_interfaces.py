# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
from pathlib import Path
import runpy
import tempfile
import unittest


host_interfaces = runpy.run_path(str(Path(__file__).resolve().parents[2] /
                                     "devlab/container/rack/host-os/scout-hardware.py"))["host_interfaces"]


class ScoutInterfaceTests(unittest.TestCase):
    def test_dual_dpu_chassis_with_oob_and_topology_only_rails(self):
        primary, secondary, fabric = ("02:00:00:00:00:01", "02:00:00:00:00:02", "02:00:00:00:00:03")
        ports = [{"name": "oob", "source": {"type": "management_interface", "interface": "bmc"}},
                 {"name": "connectx0", "source": {"type": "standalone", "mac": fabric}},
                 {"name": "connectx1", "source": {"type": "standalone", "mac": "02:00:00:00:00:04"}}]
        record = {"boot_interface": {"mac": primary}, "device": {"physical_network": {"ports": ports},
                  "metadata": {"devlab": {"connectx_ipv4": "198.19.64.18/24"}}}}
        with tempfile.TemporaryDirectory() as directory:
            net = Path(directory)
            (net / "tenant1").mkdir()
            (net / "tenant1/address").write_text(secondary + "\n")
            self.assertEqual(list(host_interfaces(record, net)), [
                ("tenant0", primary, True), ("tenant1", secondary, True), ("connectx0", fabric, False)])

    def test_single_dpu_host(self):
        record = {"boot_interface": {"mac": "02:00:00:00:00:01"}, "device": {}}
        with tempfile.TemporaryDirectory() as directory:
            self.assertEqual(list(host_interfaces(record, Path(directory))), [
                ("tenant0", "02:00:00:00:00:01", True)])
