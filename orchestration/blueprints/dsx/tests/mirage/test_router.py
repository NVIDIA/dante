# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import importlib.util
import os
from pathlib import Path
import unittest
from unittest.mock import patch

path = Path(__file__).resolve().parents[2] / "lib/mirage/assets/router.py"
spec = importlib.util.spec_from_file_location("mirage_router", path)
router = importlib.util.module_from_spec(spec)
spec.loader.exec_module(router)


class RouterTests(unittest.TestCase):
    def test_reconcile_uplink_when_incus_cannot_fork(self):
        result = router.subprocess.CompletedProcess([], 2, "", "bind: 9: Cannot fork\n")
        with patch.object(router.subprocess, "run", return_value=result), patch("sys.stderr"):
            self.assertIsNone(router.inside("worker", "sh", "-ec", "ip link set p0 up", reconcile=True))
            with self.assertRaises(router.subprocess.CalledProcessError):
                router.inside("worker", "sh", "-ec", "ip link set p0 up")
            result.stderr = "bind: 9: bad argument\n"
            with self.assertRaises(router.subprocess.CalledProcessError):
                router.inside("worker", "sh", "-ec", "ip link set p0 up", reconcile=True)

    def test_worker_exec_unavailable_before_veth_changes(self):
        for message, pending in [
            ("Error: Failed to retrieve PID of executing child process", True),
            ("Error: permission denied", False),
        ]:
            probe = router.subprocess.CompletedProcess(["incus", "exec"], 255, "", message + "\n")
            with self.subTest(message=message), patch.object(router, "incus", return_value="veth-old"), \
                    patch.object(router.subprocess, "run", side_effect=[
                        router.subprocess.CompletedProcess(["ip"], 0, '[{"ifindex": 12}]', ""), probe]), patch("sys.stderr"):
                if pending:
                    self.assertIsNone(router.configure_link("worker", "dsx-p0", "p0", "segment"))
                else:
                    with self.assertRaises(router.subprocess.CalledProcessError):
                        router.configure_link("worker", "dsx-p0", "p0", "segment")

    def test_worker_reboot_releases_volatile_veth(self):
        with patch.object(router, "incus", return_value=""), patch.object(router, "run") as run:
            self.assertIsNone(router.configure_link("worker", "dsx-p0", "p0", "segment"))
            run.assert_not_called()

        error = router.subprocess.CalledProcessError(1, ["ip", "link", "show"])
        for current in ("veth-new", "veth-old"):
            with self.subTest(current=current), patch.object(router, "incus", side_effect=["veth-old", current]), \
                    patch.object(router, "run", side_effect=error):
                if current == "veth-old":
                    with self.assertRaises(router.subprocess.CalledProcessError):
                        router.configure_link("worker", "dsx-p0", "p0", "segment")
                else:
                    self.assertIsNone(router.configure_link("worker", "dsx-p0", "p0", "segment"))

    def test_links_are_deterministic_and_fleet_scoped(self):
        links = list(router.links("east", ["b", "a"]))
        self.assertEqual(links, list(router.links("east", ["a", "b"])))
        self.assertEqual(len({segment for _, _, segment, _ in links}), 4)
        self.assertTrue(all(len(segment) <= 15 for _, _, segment, _ in links))
        self.assertNotEqual(links[0][2], next(router.links("west", ["a"]))[2])

    def test_chassis_mtu_covers_both_host_veths_and_skips_a_powered_off_os(self):
        chassis = ("tray", "segment", {"host-os": "tray-host-os", "host-bmc": "bmc", "dpu-bmc": "dpu-bmc"})
        for status in ("RUNNING", "STOPPED"):
            labels = {"user.dsx.chassis": "tray", router.ROLE: "dpu-os", "user.dsx.workshop": "east"}
            with self.subTest(status=status), patch.object(router, "incus", return_value=status) as incus, \
                    patch.object(router, "device"), patch.object(router, "configure_link") as link, \
                    patch.object(router, "inside", return_value="connected"):
                self.assertTrue(router.connect_host("worker", chassis, "east", labels))
                incus.assert_called_once_with("list", "tray-host-os", "-c", "s", "--format=csv")
                expected = [("worker", "dsx-host", "hostpf0", "segment")]
                if status == "RUNNING":
                    expected.append(("tray-host-os", "tenant", "tenant0", "segment"))
                self.assertEqual([c.args for c in link.call_args_list], expected)

    def test_instance_config_conflict_requests_a_fresh_reconciliation(self):
        cmd = ["incus", "config", "set", "worker", "user.dsx.chassis=tray"]
        error = router.subprocess.CalledProcessError(1, cmd, stderr="Error: ETag doesn't match: old vs new\n")
        cfg = {"name": "tor", "workers": []}
        with patch.object(router, "objects", return_value={}), patch.object(router, "parallel", side_effect=error), \
                patch.object(router, "inside", return_value="{}"), patch("builtins.print") as output:
            router.reconcile(cfg, "east")
            self.assertIn('"ready": false', str(output.call_args))
            error.stderr = "Error: permission denied"
            with self.assertRaises(router.subprocess.CalledProcessError):
                router.reconcile(cfg, "east")

    def test_shared_bridge_checks_project_even_for_identical_instance_names(self):
        ref = "/1.0/instances/tray"
        with patch.dict(os.environ, {"INCUS_PROJECT": "dsx-os-sim"}):
            self.assertTrue(router.instance_reference(ref + "?project=dsx-os-sim", ["tray"]))
            self.assertFalse(router.instance_reference(ref + "?project=default", ["tray"]))
            self.assertFalse(router.instance_reference(ref, ["tray"]))

    def test_foreign_attachment_blocks_all_deletions(self):
        fleet, worker = "east", "worker"
        cfg = {"name": "tor", "workers": [worker]}
        nets = {}
        for _, _, segment, _ in router.links(fleet, [worker]):
            nets[segment] = {"name": segment, "config": {router.OWNER: fleet, router.ROLE: "mirage-link"},
                             "used_by": ["/1.0/instances/tor?project=default"]}
        nets[segment]["used_by"].append("/1.0/instances/worker?project=other")
        with patch.object(router, "objects", side_effect=[{}, nets]), patch.object(router, "incus") as incus:
            with self.assertRaisesRegex(ValueError, "foreign attachment"):
                router.destroy(cfg, fleet)
            incus.assert_not_called()

    def test_destroy_checks_tenant_binding_before_deletion(self):
        instance = "dabb58f8-ca0c-4012-8593-a231b95ef378"
        name = "tray-tenant-" + instance
        node = {"name": name, "type": "container", "config": {
            router.OWNER: "east", router.ROLE: "tenant-os", "user.dsx.chassis": "tray",
            "volatile.base_image": "abc", "user.dsx.boot-selection": router.json.dumps({
                "instance": instance, "fingerprint": "abc"})}}
        cfg = {"name": "tor", "workers": []}
        for fingerprint in ("different", "abc"):
            node["config"]["volatile.base_image"] = fingerprint
            with patch.object(router, "objects", side_effect=[{name: node}, {}]), \
                    patch.object(router, "chassis_inventory", return_value={"worker": ("tray", "segment", {})}), \
                    patch.object(router, "remove_power"), patch.object(router, "incus"), \
                    patch.object(router, "delete_instance") as delete:
                if fingerprint == "different":
                    with self.assertRaisesRegex(ValueError, "unexpected tenant"):
                        router.destroy(cfg, "east")
                    delete.assert_not_called()
                else:
                    router.destroy(cfg, "east")
                    delete.assert_called_once_with(name, node)

    def test_absent_segment_does_not_authorize_worker_device_removal(self):
        fleet, worker = "east", "worker"
        _, nic, segment, _ = next(router.links(fleet, [worker]))
        node = {"name": worker, "devices": {"dsx-" + nic: {"type": "nic", "network": segment, "name": nic}}}
        with patch.object(router, "objects", side_effect=[{worker: node}, {}]), patch.object(router, "incus") as incus:
            router.destroy({"name": "tor", "workers": [worker]}, fleet)
            incus.assert_not_called()

    def test_workers_attach_concurrently_with_ordered_per_worker_updates(self):
        from threading import Barrier

        cfg = {"name": "tor", "workers": ["w1", "w2"]}
        attachments = list(router.links("east", cfg["workers"]))
        nets = {segment: {"name": segment, "config": {router.OWNER: "east", router.ROLE: "mirage-link"},
                          "used_by": []} for _, _, segment, _ in attachments}
        nodes = {w: {"name": w, "status": "Running", "config": {router.OWNER: "east"}} for w in cfg["workers"]}
        barrier = Barrier(2)
        observed = {w: [] for w in cfg["workers"]}

        def attach(worker, key, nic, segment):
            if nic == "p0":
                barrier.wait(timeout=2)
            observed[worker].append(nic)

        with patch.object(router, "objects", side_effect=[nodes, nets]), \
                patch.object(router, "device", side_effect=attach), patch.object(router, "configure_link"), \
                patch.object(router, "inside", return_value="{}"), patch("builtins.print"):
            router.reconcile(cfg, "east")
        self.assertEqual(observed, {"w1": ["p0", "p1"], "w2": ["p0", "p1"]})
