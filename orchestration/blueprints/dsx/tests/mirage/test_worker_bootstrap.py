# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import json
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "assets/mirage"))
import join_guestless_workers as workers
from join_guestless_workers import verify_stock_init


class StockInitTests(unittest.TestCase):
    def setUp(self):
        self.repository = "lab:5000/stock/agent"
        self.digest = self.repository + "@sha256:" + "a" * 64
        self.image = self.repository + ":release"
        self.init = {"name": "nico-dpu-agent-init", "image": self.image}
        self.pod = {"metadata": {"ownerReferences": [{"kind": "DaemonSet", "controller": True}],
                                 "labels": {"svc.dpu.nvidia.com/dpudeployment-service": "carbide-dpu-agent"}},
                    "spec": {"nodeName": "node1", "initContainers": [self.init]}}
        self.inside = Mock(side_effect=[b"", json.dumps({"status": {"repoDigests": [self.digest]}})])

    def verify(self):
        verify_stock_init([self.pod], "node1", self.digest, self.inside)

    def test_cold_worker_checks_resolved_tag_before_networking(self):
        self.verify()
        self.assertEqual([call.args for call in self.inside.call_args_list],
                         [("timeout", "120", "crictl", "pull", self.image), ("crictl", "inspecti", self.image)])

    def test_running_agent_uses_kubelet_image_identity(self):
        self.pod["status"] = {"initContainerStatuses": [{"name": self.init["name"], "imageID": self.digest}]}
        self.verify()
        self.inside.assert_not_called()
        self.pod["status"]["initContainerStatuses"][0]["imageID"] = self.digest[:-1] + "b"
        with self.assertRaisesRegex(ValueError, "running stock init"):
            self.verify()

    def test_changed_tag_and_wrong_pinned_digest(self):
        self.inside.side_effect = [b"", json.dumps({"status": {"repoDigests": [self.digest[:-1] + "b"]}})]
        with self.assertRaisesRegex(ValueError, "resolved stock init"):
            self.verify()
        self.inside.reset_mock()
        self.init["image"] = self.digest[:-1] + "b"
        with self.assertRaisesRegex(ValueError, "specification"):
            self.verify()
        self.inside.assert_not_called()

    def test_replacement_and_wrong_owner(self):
        with self.assertRaisesRegex(ValueError, "found 2"):
            verify_stock_init([self.pod, self.pod], "node1", self.digest, self.inside)
        self.pod["metadata"]["deletionTimestamp"] = "now"
        with self.assertRaisesRegex(ValueError, "found 0"):
            self.verify()
        del self.pod["metadata"]["deletionTimestamp"]
        self.pod["metadata"]["ownerReferences"] = []
        with self.assertRaisesRegex(ValueError, "controlling DaemonSet"):
            self.verify()
        self.inside.assert_not_called()

class WorkerProxyTests(unittest.TestCase):
    def setUp(self):
        self.pod = {"metadata": {"name": "proxy", "uid": "old", "labels": {"k8s-app": "kube-proxy"},
                                 "ownerReferences": [{"kind": "DaemonSet", "name": "kube-proxy",
                                                      "controller": True, "uid": "controller"}]},
                    "spec": {"nodeName": "worker"},
                    "status": {"containerStatuses": [{"name": "kube-proxy",
                                "state": {"waiting": {"reason": "CrashLoopBackOff"}}}]}}
        self.error = "open /sys/module/nf_conntrack/parameters/hashsize: permission denied"

    def test_startup_plugin_keeps_configuration_local_and_honors_explicit_policy(self):
        for requested, plugin, patches in [(None, b"yes", 0), (None, b"", 1), (0, b"", 0), (1024, b"yes", 0)]:
            with self.subTest(requested=requested, plugin=plugin):
                config = {"metadata": {"resourceVersion": "7"},
                          "data": {"config.conf": json.dumps({"conntrack": {"maxPerCore": requested}})}}
                inside = Mock(return_value=plugin)
                with patch.object(workers, "get", return_value=config), patch.object(workers, "call") as call:
                    if requested == 1024:
                        with self.assertRaisesRegex(ValueError, "explicit conntrack"):
                            workers.configure_conntrack([], inside)
                        inside.assert_not_called()
                    else:
                        workers.configure_conntrack([], inside)
                    self.assertEqual(call.call_count, patches)

    def test_restart_only_known_local_failure(self):
        with patch.object(workers, "get", return_value=[self.pod]), patch.object(workers, "call") as call, \
                patch.object(workers, "replace_daemon_pod") as replace:
            call.return_value = self.error
            workers.refresh_worker_kube_proxy([], "other")
            call.assert_not_called()
            call.return_value = "unrelated failure"
            workers.refresh_worker_kube_proxy([], "worker")
            replace.assert_not_called()
            call.return_value = self.error
            workers.refresh_worker_kube_proxy([], "worker")
            replace.assert_called_once_with(["-n", "kube-system"], "kube-system", self.pod)

    def test_replacement_on_ambiguous_delete_uses_original_uid(self):
        for uid in ["old", "new"]:
            with self.subTest(uid=uid), patch.object(workers, "get", side_effect=[
                    {"metadata": {"uid": "controller"}}, {"metadata": {"uid": uid}}]), \
                    patch.object(workers, "call", side_effect=RuntimeError("timeout")) as delete:
                if uid == "old":
                    with self.assertRaisesRegex(RuntimeError, "timeout"):
                        workers.replace_daemon_pod([], "kube-system", self.pod)
                else:
                    workers.replace_daemon_pod([], "kube-system", self.pod)
                self.assertEqual(delete.call_args.kwargs["body"]["preconditions"], {"uid": "old"})


class FleetBootstrapTests(unittest.TestCase):
    def test_bootstrap_uses_same_ipam_network_as_multus(self):
        primary = {"name": "tenant-primary", "plugins": [{"type": "flannel"}, {"type": "portmap"}]}
        multus = {"type": "multus", "delegates": [primary]}
        with patch.object(workers, "get", return_value={"data": {"daemon-config.json": json.dumps(multus)}}):
            self.assertEqual(json.loads(workers.bootstrap_network([], True)), primary)
        with patch.object(workers, "get", return_value=None):
            with self.assertRaisesRegex(ValueError, "Multus configuration"):
                workers.bootstrap_network([], True)
        with patch.object(workers, "get", side_effect=[None, {"data": {"cni-conf.json": json.dumps(primary)}}]):
            self.assertEqual(json.loads(workers.bootstrap_network([], False)), primary)

    def test_joins_overlap_and_publish_only_after_all_succeed(self):
        from base64 import b64encode
        from contextlib import nullcontext
        from threading import Barrier
        from types import SimpleNamespace

        args = SimpleNamespace(cluster="tenant", kubeconfig="config", core_namespace="core",
                               dpf_namespace="dpf", fleet="east", node=None, parallelism=2, sf_plugin=None, bundled_runtime=True,
                               stock_forge_vip="192.0.2.1")
        selected = [("A", "a"), ("B", "b")]
        devices = {serial: {"Name": name, "Cluster": "tenant"} for serial, name in selected}
        config = {"Devices": devices, "Fleet": "east", "KubeletManaged": True, "Tenant": "url"}
        binding = {"metadata": {"labels": {workers.OWNER: "east"}},
                   "data": {"config.json": b64encode(json.dumps(config).encode())}}
        for fail in (True, False):
            barrier = Barrier(2)
            finished = set()

            def join(args, tenant, cluster, name, *rest):
                barrier.wait(timeout=2)
                if fail and name == "b":
                    raise ValueError("worker failure")
                finished.add(name)

            with self.subTest(fail=fail), patch.object(workers, "worker", side_effect=join), \
                    patch.object(workers, "publish_stock_forge") as publish, \
                    patch.object(workers, "tenant_access", return_value=nullcontext(([], {"server": "url"}))), \
                    patch.object(workers, "get", side_effect=[binding, {"data": {"kubelet": "{}"}},
                                 {"data": {"daemon-config.json": '{"type":"multus","delegates":[{"name":"default-cni-network","plugins":[{"type":"flannel"}]}]}'}}]):
                if fail:
                    with self.assertRaisesRegex(RuntimeError, "worker bootstrap failed for b"):
                        workers.main(args)
                    publish.assert_not_called()
                else:
                    workers.main(args)
                    self.assertEqual(finished, {"a", "b"})
                    publish.assert_called_once_with(args, selected, "url")

    def test_batch_handoff_preserves_other_owners_and_converges_on_retry(self):
        import base64
        from types import SimpleNamespace

        args = SimpleNamespace(cluster="tenant", kubeconfig="config", core_namespace="core",
                               core_deployment="core", fleet="east", mirage_image=None)
        selected = [("A", "a"), ("B", "b")]
        devices = {s: {"Name": n, "Cluster": "tenant"} for s, n in selected}
        devices["C"] = {"Name": "c", "Cluster": "tenant", "stock_forge": True}
        config = {"Devices": devices, "Fleet": "east", "KubeletManaged": True, "Tenant": "url"}
        meta = {"resourceVersion": "7", "name": "east-node-access", "labels": {workers.OWNER: "east"}}
        secret = {"metadata": meta, "data": {"config.json": base64.b64encode(json.dumps(config).encode()).decode()}}
        template = {"metadata": {"labels": {"dante.nvidia.com/simulator-fleet": "east"}},
                    "spec": {"containers": [{"name": "mirage"}]}}
        dep = {"metadata": {"resourceVersion": "4"}, "spec": {"template": template}}

        with patch.object(workers, "get", side_effect=[dep, secret]*3), \
                patch.object(workers.subprocess, "run", return_value=Mock(returncode=0)) as write, \
                patch.object(workers, "call") as rollout:
            workers.publish_stock_forge(args, selected, "url")
            update = json.loads(write.call_args.kwargs["input"])
            self.assertEqual(update["metadata"], {"resourceVersion": "7"})
            secret["data"] = update["data"]
            saved = json.loads(base64.b64decode(secret["data"]["config.json"]))
            self.assertEqual({s for s, d in saved["Devices"].items() if d.get("stock_forge")}, {"A", "B", "C"})
            # Retry after Secret publication but before the Core rollout.
            workers.publish_stock_forge(args, selected, "url")
            self.assertEqual(write.call_count, 1)
            self.assertEqual(rollout.call_count, 2)
            template["metadata"].update(json.loads(rollout.call_args.args[-1])["spec"]["template"]["metadata"])
            workers.publish_stock_forge(args, selected, "url")
            self.assertEqual((write.call_count, rollout.call_count), (1, 2))
