# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""The chassis acknowledges a power event even when the tenant owns the NIC."""
import importlib.util
import json
import tempfile
import time
from pathlib import Path
import unittest
from unittest.mock import patch

power_path = Path(__file__).resolve().parents[4] / "lib/devlab/assets/chassis_power.py"
spec = importlib.util.spec_from_file_location("chassis_power", power_path)
power = importlib.util.module_from_spec(spec)
spec.loader.exec_module(power)


class TenantPowerTest(unittest.TestCase):
    iid = "21f944db-335b-40b2-8ed7-27b41c9c9a67"
    owner = dict.fromkeys(("user.dsx.fleet", "user.dsx.chassis"), "canary")

    def setUp(self):
        self.scout = dict(type="container", status="Stopped", config={
            **self.owner, "user.dsx.role": "host-os", "user.dsx.tenant-instance": self.iid})
        self.tenant = dict(type="container", status="Stopped", config={
            **self.owner, "user.dsx.role": "tenant-os", "volatile.base_image": "a" * 64,
            "user.dsx.boot-selection": json.dumps(dict(instance=self.iid, fingerprint="a" * 64))})
        self.target = ("canary-host-os", "serial", "host-os", "canary")
        self.event = dict(serial="serial", at=20, action="On", last_down=0)

    def test_start_selected_tenant_and_acknowledge_on_chassis(self):
        with patch.object(power, "command", side_effect=[json.dumps(self.scout),
                          json.dumps(self.tenant), "", ""]) as run:
            power.apply("canary", self.target, self.event)
            self.assertEqual([call.args for call in run.call_args_list[2:]], [
                ("incus", "start", "canary-tenant-" + self.iid),
                ("incus", "config", "set", "canary-host-os", "user.dsx.power-receipt=20")])
        self.scout["config"]["user.dsx.power-receipt"] = "20"
        with patch.object(power, "command", return_value=json.dumps(self.scout)) as run:
            power.apply("canary", self.target, self.event)
            self.assertEqual(run.call_count, 1)

    def test_changed_tenant_image_blocks_start(self):
        self.tenant["config"]["volatile.base_image"] = "b" * 64
        with patch.object(power, "command", side_effect=[
                json.dumps(self.scout), json.dumps(self.tenant)]) as run:
            with self.assertRaisesRegex(ValueError, "binding changed"):
                power.apply("canary", self.target, self.event)
            self.assertEqual(run.call_count, 2)

    def test_rust_rail_ignores_scout_and_events_before_handoff(self):
        self.scout["config"]["user.dsx.power-receipt"] = "21"
        for active in (True, False):
            if not active:
                del self.scout["config"]["user.dsx.tenant-instance"]
            event = dict(at=20 if active else 22, action="ForceOff", last_down=20)
            with self.subTest(active=active), patch.object(power, "command", return_value=json.dumps(self.scout)) as run:
                power.apply_power("canary", "canary-host-os", "host-os", "canary", event, tenant_only=True)
                self.assertEqual(run.call_count, 1)



class TenantHandoffTest(unittest.TestCase):
    def test_compose_host_link_preserves_incus_project(self):
        import handoff
        chassis = "nvl72-r01-host-02"
        iid = "21f944db-335b-40b2-8ed7-27b41c9c9a67"
        mac = "02:00:00:00:00:02"
        compose = "training-tray02-a-hbn"
        network = {"Name": compose + "_host_pf", "Id": "a" * 64, "Internal": True, "Driver": "bridge",
                   "Labels": {"com.docker.compose.project": compose, "com.docker.compose.network": "host_pf"}}
        scout = {"name": chassis + "-host-os", "type": "container", "devices": {"tenant": {"hwaddr": mac}},
                 "config": {"user.dsx.chassis": chassis, "user.dsx.role": "host-os", "user.dsx.fleet": "rack"}}
        scout["config"]["user.dsx.worker"] = "primary-dpu"
        worker = {"name": "primary-dpu", "config": {"user.dsx.chassis": chassis, "user.dsx.role": "dpu-os", "user.dsx.fleet": "rack"},
                  "devices": {"devlab-hbn-p0": {"parent": "br-" + "c" * 12}}}
        selection = dict(instance=iid, machine="machine", os="debian", mac=mac, artifacts={},
                         bridge="br-" + network["Id"][:12], accessNetwork=network["Name"],
                         fingerprint="f" * 64, rootfsSHA256="b" * 64)
        observed = dict(machine=dict(id="machine", status="InUse", instanceId=iid),
                        instance=dict(id=iid, machineId="machine", operatingSystemId="debian", status="Ready",
                                      interfaces=[dict(status="Ready", macAddress=mac)]),
                        os=dict(id="debian", isActive=True, ipxeTemplateArtifacts=[]), observedAt=time.time())
        receipt = dict(role="tenant-os", architecture="aarch64", **{k: selection[k] for k in ("rootfsSHA256", "fingerprint")})
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            (base / "bridge").mkdir()
            def local_path(root, *parts):
                return base / ("bridge" if root == "/sys/class/net" else parts[-1])

            def command(*args):
                if args[0] == "docker":
                    return json.dumps([network if args[-1] == network["Name"] else {"Id": "c" * 64}])
                self.assertEqual(args[:4], ("incus", "--project", "dsx-os-sim", "list"))
                return json.dumps([scout] if args[4] == scout["name"] else [worker] if args[4] == worker["name"] else [])

            with patch.object(handoff, "Path", side_effect=local_path), patch.object(handoff, "run", side_effect=command):
                with self.assertRaisesRegex(ValueError, "stage the selected tenant image first"):
                    handoff.apply("dsx-os-sim", chassis, "tenant", selection, receipt, observed)
                worker["devices"]["devlab-hbn-p0"]["parent"] = "br-foreign"
                with self.assertRaisesRegex(ValueError, "uplink is bound to a different DPU"):
                    handoff.apply("dsx-os-sim", chassis, "tenant", selection, receipt, observed)


if __name__ == "__main__":
    unittest.main()
