#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""The rack's Redfish identity proxy presents each Vera Rubin power shelf BMC as a Lite-On shelf BMC."""
import importlib.util
import json
from pathlib import Path
import sys
import tempfile
import unittest

sys.dont_write_bytecode = True
PROXY = Path(__file__).resolve().parents[1] / "assets/site/rack-sim/redfish-identity-proxy.py"
spec = importlib.util.spec_from_file_location("redfish_identity_proxy", PROXY)
proxy = importlib.util.module_from_spec(spec)
spec.loader.exec_module(proxy)


def shelf(doc):
    return json.loads(proxy.lite_on_shelf(json.dumps(doc).encode()))


class RoutesTest(unittest.TestCase):
    def test_power_shelf_interfaces_are_marked(self):
        with tempfile.TemporaryDirectory() as d:
            Path(d, "ifaces").write_text(
                "ps1-bmc 02:00:00:04:01:01 lab-vera-rubin-rack-01-ps-1 443:20000\n"
                "sw1-bmc 02:00:00:05:01:01 lab-vera-rubin-rack-01-sw-1 443:20004 22:20005\n"
                "sw2-bmc 02:00:00:05:02:01 lab-vera-rubin-rack-01-sw-2 443:20006\n")
            Path(d, "ps1-bmc.ip").write_text("10.45.1.49\n")
            Path(d, "sw1-bmc.ip").write_text("10.45.1.50\n")
            proxy.ifaces, proxy.ipdir = f"{d}/ifaces", d
            self.assertEqual(proxy.routes(), {"10.45.1.49": (20000, True), "10.45.1.50": (20004, False)})


class LiteOnShelfTest(unittest.TestCase):
    def test_service_root_lists_no_systems_and_names_no_compute_tray(self):
        doc = shelf({"@odata.type": "#ServiceRoot.v1_15_0.ServiceRoot", "Vendor": "NVIDIA", "Product": "VR200 NVL",
                     "Systems": {"@odata.id": "/redfish/v1/Systems"}, "Chassis": {"@odata.id": "/redfish/v1/Chassis"},
                     "Managers": {"@odata.id": "/redfish/v1/Managers"}})
        self.assertEqual(sorted(doc), ["@odata.type", "Chassis", "Managers"])

    def test_systems_paths_are_hidden(self):
        for path in ("/redfish/v1/Systems", "/redfish/v1/Systems/", "/redfish/v1/Systems/System_0",
                     "/redfish/v1/Systems?$expand=."):
            self.assertTrue(proxy.SYSTEMS.match(path), path)
        for path in ("/redfish/v1", "/redfish/v1/SystemsX", "/redfish/v1/Chassis/PowerShelf_0"):
            self.assertFalse(proxy.SYSTEMS.match(path), path)

    def test_power_shelf_is_the_only_chassis(self):
        ids = ["BlueField_0", "CX_0", "HGX_Baseboard_0", "PowerShelf_0/"]
        doc = shelf({"@odata.type": "#ChassisCollection.ChassisCollection", "Members@odata.count": len(ids),
                     "Members": [{"@odata.id": f"/redfish/v1/Chassis/{i}"} for i in ids]})
        self.assertEqual(doc["Members"], [{"@odata.id": "/redfish/v1/Chassis/PowerShelf_0/"}])
        self.assertEqual(doc["Members@odata.count"], 1)
        empty = shelf({"@odata.type": "#ChassisCollection.ChassisCollection", "Members": None})
        self.assertEqual((empty["Members"], empty["Members@odata.count"]), ([], 0))

    def test_expanded_chassis_members_are_rewritten(self):
        # $expand=. inlines each member, and nv-redfish then reads the inline copy without fetching it.
        doc = shelf({"@odata.type": "#ChassisCollection.ChassisCollection", "Members": [
            {"@odata.id": "/redfish/v1/Chassis/BlueField_0", "@odata.type": "#Chassis.v1_23_0.Chassis",
             "Id": "BlueField_0", "Manufacturer": "NVIDIA"},
            {"@odata.id": "/redfish/v1/Chassis/PowerShelf_0", "@odata.type": "#Chassis.v1_23_0.Chassis",
             "Id": "PowerShelf_0", "Manufacturer": "NVIDIA"}]})
        self.assertEqual([(m["Id"], m["Manufacturer"]) for m in doc["Members"]],
                         [("PowerShelf_0", "LITE-ON TECHNOLOGY CORP.")])
        psus = shelf({"@odata.type": "#PowerSupplyCollection.PowerSupplyCollection", "Members": [
            {"@odata.type": "#PowerSupply.v1_5_0.PowerSupply", "Id": "PSU_0", "PowerState": "On"}]})
        self.assertIs(psus["Members"][0]["PowerState"], True)

    def test_power_shelf_chassis_is_from_lite_on(self):
        doc = shelf({"@odata.type": "#Chassis.v1_23_0.Chassis", "Id": "PowerShelf_0", "Manufacturer": "NVIDIA",
                     "Model": "Vera Rubin PowerShelf", "SerialNumber": "SIM-0123456789ABCDEF"})
        self.assertEqual(doc["Manufacturer"], "LITE-ON TECHNOLOGY CORP.")
        self.assertEqual(doc["SerialNumber"], "SIM-0123456789ABCDEF")
        other = {"@odata.type": "#Chassis.v1_23_0.Chassis", "Id": "BlueField_0", "Manufacturer": "NVIDIA"}
        self.assertEqual(shelf(other), other)

    def test_power_supply_power_state_is_a_boolean(self):
        psu = {"@odata.type": "#PowerSupply.v1_5_0.PowerSupply", "Id": "PSU_0"}
        self.assertIs(shelf({**psu, "PowerState": "On"})["PowerState"], True)
        self.assertIs(shelf({**psu, "PowerState": "PoweringOn"})["PowerState"], True)
        self.assertIs(shelf({**psu, "PowerState": "Off"})["PowerState"], False)
        self.assertIs(shelf({**psu, "PowerState": False})["PowerState"], False)
        self.assertIs(shelf({**psu, "Status": {"State": "Enabled"}})["PowerState"], True)
        self.assertIs(shelf({**psu, "Status": {"State": "Disabled"}})["PowerState"], False)

    def test_other_bodies_pass_unchanged(self):
        for body in (b"not json", b"[1, 2]", b'{"@odata.type": "#Manager.v1_10_0.Manager", "Id": "bmc"}',
                     b'{"@odata.type": "#Chassis.v1_23_0.Chassis", "Id": "PowerShelf_0", '
                     b'"Manufacturer": "LITE-ON TECHNOLOGY CORP."}'):
            self.assertEqual(proxy.lite_on_shelf(body), body)


if __name__ == "__main__":
    unittest.main()
