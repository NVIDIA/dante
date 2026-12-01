# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import importlib.util
from pathlib import Path
import unittest
from unittest.mock import patch

path = Path(__file__).resolve().parents[2] / "lib/mirage/assets/router.py"
spec = importlib.util.spec_from_file_location("mirage_router", path)
router = importlib.util.module_from_spec(spec)
spec.loader.exec_module(router)


class RouterTests(unittest.TestCase):
    def test_links_are_deterministic_and_fleet_scoped(self):
        links = list(router.links("east", ["b", "a"]))
        self.assertEqual(links, list(router.links("east", ["a", "b"])))
        self.assertEqual(len({segment for _, _, segment, _ in links}), 4)
        self.assertTrue(all(len(segment) <= 15 for _, _, segment, _ in links))
        self.assertNotEqual(links[0][2], next(router.links("west", ["a"]))[2])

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
