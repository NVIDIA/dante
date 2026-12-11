#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""The rack's Redfish identity proxy routes each device address to its InfraSim listener and shortens its serials."""
import importlib.util
from pathlib import Path
import sys
import tempfile
import unittest

sys.dont_write_bytecode = True
PROXY = Path(__file__).resolve().parents[1] / "assets/site/rack-sim/redfish-identity-proxy.py"
spec = importlib.util.spec_from_file_location("redfish_identity_proxy", PROXY)
proxy = importlib.util.module_from_spec(spec)
spec.loader.exec_module(proxy)


class RoutesTest(unittest.TestCase):
    def test_each_leased_address_routes_to_its_redfish_listener(self):
        # Power shelves and switches route alike: InfraSim serves each shelf as its authored type.
        with tempfile.TemporaryDirectory() as d:
            Path(d, "ifaces").write_text(
                "ps1-bmc 02:00:00:04:01:01 lab-vera-rubin-rack-01-ps-1 443:20000\n"
                "sw1-bmc 02:00:00:05:01:01 lab-vera-rubin-rack-01-sw-1 443:20004 22:20005\n"
                "sw2-bmc 02:00:00:05:02:01 lab-vera-rubin-rack-01-sw-2 443:20006\n")
            Path(d, "ps1-bmc.ip").write_text("10.45.1.49\n")
            Path(d, "sw1-bmc.ip").write_text("10.45.1.50\n")
            proxy.ifaces, proxy.ipdir = f"{d}/ifaces", d
            self.assertEqual(proxy.routes(), {"10.45.1.49": 20000, "10.45.1.50": 20004})


class SerialTest(unittest.TestCase):
    def test_generated_serials_are_shortened_under_both_names(self):
        body = (b'{"SerialNumber": "INFRASIM-CHS-LAB-VERA-RUBIN-RACK-01-PS-1-POWERSHELF-0-0123ABCD", '
                b'"Other": "STRATUMSIM-SYS-LAB-SW-1-SYSTEM-0-89EF", "Kept": "SIM-0123456789ABCDEF"}')
        out = proxy.SERIAL.sub(proxy.short, body)
        self.assertNotIn(b"INFRASIM-", out)
        self.assertNotIn(b"STRATUMSIM-", out)
        self.assertIn(b'"Kept": "SIM-0123456789ABCDEF"', out)
        for serial in proxy.SERIAL.findall(body):
            short = proxy.SERIAL.sub(proxy.short, serial)
            self.assertRegex(short, rb"^SIM-[0-9A-F]{16}$")
            self.assertLessEqual(len(short), 32)
            self.assertEqual(short, proxy.SERIAL.sub(proxy.short, serial))  # stable


if __name__ == "__main__":
    unittest.main()
