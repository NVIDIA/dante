# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import io
import json
import runpy
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import Mock, call, patch

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "assets/devlab"))
import join_guestless_workers as workers
import guestless_worker_host as worker_host
import guestless_forge_link as forge
import guestless_sf_cni as sf
import native_dpu_bootstrap as bootstrap
from join_guestless_workers import verify_stock_init


class BootstrapTaintTests(unittest.TestCase):
    def node(self, uid, taints):
        return {"metadata": {"uid": uid, "labels": {workers.OWNER: "fleet"},
                             "annotations": {workers.SERIAL: "BF-1"}},
                "spec": {"taints": taints}}

    def test_taint_release_rechecks_index_after_concurrent_edit(self):
        owned = {"key": workers.OWNER, "value": "fleet", "effect": "NoSchedule"}
        other = {"key": "node.kubernetes.io/not-ready", "effect": "NoSchedule"}
        states = [self.node("node-uid", [owned]), self.node("node-uid", [other, owned])]
        with (patch.object(workers, "get", side_effect=states),
              patch.object(workers, "call", side_effect=[RuntimeError("conflict"), ""]) as kubectl):
            workers.release_bootstrap_taint([], "node", "fleet", "BF-1")
        first, second = [json.loads(invocation.args[-1]) for invocation in kubectl.call_args_list]
        self.assertEqual(first[-1], {"op": "remove", "path": "/spec/taints/0"})
        self.assertEqual(second[-2:], [
            {"op": "test", "path": "/spec/taints/1", "value": owned},
            {"op": "remove", "path": "/spec/taints/1"},
        ])

    def test_taint_release_does_not_retry_against_replacement_node(self):
        owned = {"key": workers.OWNER, "value": "fleet", "effect": "NoSchedule"}
        states = [self.node("first", [owned]), self.node("replacement", [owned])]
        with (patch.object(workers, "get", side_effect=states),
              patch.object(workers, "call", side_effect=RuntimeError("conflict")) as kubectl):
            with self.assertRaisesRegex(RuntimeError, "conflict"):
                workers.release_bootstrap_taint([], "node", "fleet", "BF-1")
        kubectl.assert_called_once()


class NativeBootstrapTests(unittest.TestCase):
    def test_runtime_apt_hook_rejects_a_different_archive_at_the_same_version(self):
        path = (Path(__file__).resolve().parents[2] /
                "devlab/container/rack/dpu-os/bootstrap-cloud-init.py")
        runtime = runpy.run_path(str(path))
        verify_apt = runtime["verify_apt"]
        with tempfile.TemporaryDirectory() as directory:
            state = Path(directory)
            archive = state / "dpu-agent_0.1.0_arm64.deb"
            archive.write_bytes(b"unexpected archive")
            (state / "expected.json").write_text(json.dumps({"version": "0.1.0", "digest": "0" * 64}))
            with (patch.dict(verify_apt.__globals__, {"STATE": state}),
                  patch.object(sys, "stdin", io.StringIO(str(archive) + "\n"))):
                with self.assertRaisesRegex(ValueError, "archive digest differs"):
                    verify_apt()
            self.assertFalse((state / "package.json").exists())

    def test_bfb_transfer_requires_the_success_reason_for_the_bound_config(self):
        cfg = "/bfb/bfcfg/site_dpu1_uid"
        condition = {"type": "BFBTransferred", "status": "True", "reason": "BFBTransferred"}
        status = {"phase": "OS Installing", "bfCFGFile": cfg, "conditions": [condition]}
        self.assertTrue(bootstrap.bfb_transferred(status, cfg))
        self.assertFalse(bootstrap.bfb_transferred(status, cfg + "-old"))
        self.assertFalse(bootstrap.bfb_transferred({**status, "phase": "Error"}, cfg))
        condition["reason"] = "FailToInstall"
        self.assertFalse(bootstrap.bfb_transferred(status, cfg))

    def test_install_reboot_waits_for_same_device(self):
        def device(uid, phase, rebooted="False"):
            return {"metadata": {"uid": uid}, "status": {"phase": phase, "conditions": [
                {"type": "Rebooted", "status": rebooted}]}}
        states = [device("a", phase) for phase in ("OS Installing", "Config", "Rebooting")]
        states.append(device("a", "DPU Cluster Config", rebooted="True"))
        with patch.object(bootstrap, "get", side_effect=states), patch.object(bootstrap.time, "sleep") as sleep:
            bootstrap.wait_for_install_reboot([], "dpu", "a")
            self.assertEqual(sleep.call_count, 3)
        with patch.object(bootstrap, "get", return_value=device("b", "Ready")):
            with self.assertRaisesRegex(ValueError, "device changed"):
                bootstrap.wait_for_install_reboot([], "dpu", "a")

    def test_paired_reboot_conflict_requires_worker_agent_and_parent_receipts(self):
        def condition(kind, value, second):
            return {"type": kind, "status": value, "lastTransitionTime": f"1970-01-01T00:00:{second:02}Z"}

        conflict = {"type": "Rebooted", "status": "False", "reason": "FailedToProcessExternalReboot",
                    "message": "the object has been modified"}
        device = {"metadata": {"uid": "a"}, "spec": {"dpuNodeName": "tray", "dpuDeviceName": "card"},
                  "status": {"phase": "DPU Cluster Config", "conditions": [conflict, condition("OSInstalled", "True", 10)],
                             "agentStatus": {"lastStartupTime": "1970-01-01T00:00:32Z",
                                             "conditions": [condition("RebootHandled", "True", 32)]}}}
        node = {"metadata": {"creationTimestamp": "1970-01-01T00:00:01Z"},
                "spec": {"nodeRebootMethod": {"external": {}}, "dpus": [{"name": "card"}]},
                "status": {"conditions": [condition("DPUNodeRebootInProgress", "False", 40)]}}
        inside = Mock(return_value=b"@30\n")
        with patch.object(bootstrap, "get", return_value=node):
            verify = lambda: bootstrap.confirmed_external_reboot([], device, conflict, inside)
            self.assertTrue(verify())
            for boot in (b"@9", b"@36", b"n/a"):
                inside.return_value = boot
                self.assertFalse(verify())
            inside.return_value = b"@30"
            with patch.dict(node["metadata"], annotations={"provisioning.dpu.nvidia.com/dpunode-external-reboot-required": "true"}):
                self.assertFalse(verify())
            with patch.dict(node["spec"], dpus=[{"name": "other"}]):
                self.assertFalse(verify())
            with patch.dict(device["status"]["agentStatus"], conditions=[]):
                self.assertFalse(verify())
            with patch.dict(conflict, message="power reset failed"):
                self.assertFalse(verify())
            with patch.dict(device["status"], phase="Rebooting"):
                self.assertFalse(verify())
        replacement = {**device, "metadata": {"uid": "b"}}
        with patch.object(bootstrap, "get", side_effect=[device, node, replacement]):
            with self.assertRaisesRegex(ValueError, "installation changed"):
                bootstrap.wait_for_install_reboot([], "card", "a", inside)

    def test_waiting_for_bfb_does_not_cross_device_generations(self):
        uid = "e0000000-0000-0000-0000-000000000001"
        first = {"metadata": {"uid": uid}, "spec": {"serialNumber": "BF3-1"}}
        replacement = {**first, "metadata": {"uid": uid[:-1] + "2"}}
        inside = Mock()
        with patch.object(bootstrap, "get", side_effect=[first, replacement]), patch.object(bootstrap.time, "sleep"):
            with self.assertRaisesRegex(ValueError, "device changed"):
                bootstrap.start([], "site", "dpu1", "BF3-1", inside, Mock())
        inside.assert_not_called()

    def test_bound_flavor_file_uses_its_actual_payload_and_mode(self):
        uid = "e0000000-0000-0000-0000-000000000001"
        declaration = {"path": "/etc/mellanox/model.conf", "permissions": "0644",
                       "operation": "override", "raw": "model=bf3"}
        flavor = {"metadata": {"uid": uid}, "spec": {"configFiles": [declaration]}}
        files = [{"path": bootstrap.FLAVOR, "content": json.dumps(flavor)},
                 {"path": bootstrap.BOOTSTRAP, "content": "test bootstrap data"},
                 {"path": declaration["path"], "content": "model=bf3\n"},
                 {"path": bootstrap.AGENT_CONF, "content": "\n".join([
                     "--dpu-name=dpu1", "--dpu-namespace=site", "--dpu-uid=" + uid,
                     "--bootstrap-kubeconfig=" + bootstrap.BOOTSTRAP, "--dpuflavor=" + bootstrap.FLAVOR,
                     "--zero-trust-mode=true"])}]
        def load_files():
            cfg = (r"cat << \EOF > /mnt/var/lib/cloud/seed/nocloud-net/user-data" +
                   "\n#cloud-config\n" + json.dumps({"write_files": files}) + "\nEOF\n")
            cloud = bootstrap.cloud_user_data(cfg)
            self.assertEqual(cloud, "#cloud-config\n" + json.dumps({"write_files": files}) + "\n")
            return bootstrap.agent_files(cloud, "site", "dpu1", uid, flavor)
        # DPF omits an explicitly empty list in the BFB copy.
        image_flavor = json.loads(files[0]["content"])
        image_flavor["spec"]["grub"] = {}
        files[0]["content"] = json.dumps(image_flavor)
        flavor["spec"]["grub"] = {"kernelParameters": []}
        data, modes = load_files()
        self.assertEqual(data["etc/mellanox/model.conf"], "model=bf3\n")
        self.assertEqual(modes[declaration["path"]], "0644")
        files[2]["content"] = "other\n"
        with self.assertRaisesRegex(ValueError, "differs from the bound flavor"):
            load_files()


class BoundHardwareTests(unittest.TestCase):
    def test_dpu_identity_requires_the_paired_boot_interface(self):
        pf = {"id": "pf-1", "kind": "boot", "mac": "02:00:00:00:00:03"}
        device = {"label": "dpu", "type": "bluefield-dpu", "container": "rack",
                  "hardware_identity": [{"kind": "system", "serial_number": "dpu-1"}],
                  "dmi": {"product_name": "BlueField"},
                  "management_interfaces": [pf, {"kind": "bmc", "id": "bmc", "mac": "02:00:00:00:00:01"},
                                            {"kind": "boot", "id": "host", "mac": "02:00:00:00:00:02"}]}
        record = {"role": "dpu-os", "device": device}
        parent = {"role": "host-os", "device": {"label": "tray", "container": "rack",
                  "attachments": [{"kind": "pcie_card", "equipment": "dpu"}]}, "boot_interface": pf}
        identity = workers.bound_dpu_identity(record, parent, "tray", "dpu-1")
        self.assertEqual(identity["host_pf_mac"], pf["mac"])
        with self.assertRaisesRegex(ValueError, "serial"):
            workers.bound_dpu_identity(record, parent, "tray", "other")
        parent["boot_interface"] = {**pf, "mac": "02:00:00:00:00:04"}
        with self.assertRaises(ValueError):
            workers.bound_dpu_identity(record, parent, "tray", "dpu-1")


class WorkerImageTests(unittest.TestCase):
    def test_scoped_fleet_lookup_and_creation(self):
        get_owner = call("network", "get", "scope", "user.dsx.fleet")
        missing = subprocess.CalledProcessError(1, "incus")
        for owner in ("fleet", "foreign", ""):
            with patch.object(worker_host, "incus", return_value=owner) as incus:
                if owner == "fleet":
                    worker_host.ensure_fleet_resource("network", "scope", "fleet", [])
                else:
                    with self.assertRaisesRegex(ValueError, "foreign network/scope"):
                        worker_host.ensure_fleet_resource("network", "scope", "fleet", [])
                self.assertEqual(incus.call_args_list, [get_owner])
        with patch.object(worker_host, "incus", side_effect=[missing, "[]", ""]) as incus:
            worker_host.ensure_fleet_resource("network", "scope", "fleet", ["ipv6.address=none"])
            self.assertEqual(incus.call_args_list, [get_owner, call("network", "list", "--format", "json"),
                call("network", "create", "scope", "ipv6.address=none", "user.dsx.fleet=fleet")])

    def test_alias_fits_incus_and_reuses_existing_digest(self):
        image = "registry.test/devlab@sha256:" + "ff" * 32
        short = "dsx-kubelet-" + "7" * 51 + "q"
        self.assertEqual(len(short), 64)
        for name in (short, "dsx-kubelet-" + "ff" * 32):
            item = {"aliases": [{"name": name}], "properties": {"dsx.source": image}}
            with patch.object(worker_host, "records", return_value=[item]), patch.object(worker_host, "run") as run:
                self.assertEqual(worker_host.worker_image(image), name)
                run.assert_not_called()


class ForgeRuntimeTests(unittest.TestCase):
    def test_management_requires_matching_owner_and_uses_nested_pid_namespace(self):
        deployment = "1a158aa0-a3aa-4383-a254-9eb98f63b720"
        record = {"id": deployment, "phase": "ready", "instance_id": "instance", "token": "owner"}
        instance = {"config": {"user.dsx.management": "owner", "volatile.uuid": "instance"}, "state": {"pid": 42}}
        with patch.object(Path, "read_bytes", return_value=json.dumps(record).encode()), patch.object(forge, "output") as query:
            query.return_value = json.dumps(instance)
            kubectl, ctr, proc = forge.core_runtime(deployment)
            self.assertEqual(proc, Path("/proc/42/root/proc"))
            self.assertEqual(ctr[:5], ["incus", "--project", "default", "exec", "dsx-management"])
            self.assertEqual(kubectl[0], str(Path(kubectl[2]).parent / "bin/kubectl"))
            instance["config"]["volatile.uuid"] = "replacement"
            query.return_value = json.dumps(instance)
            with self.assertRaisesRegex(ValueError, "ownership"):
                forge.core_runtime(deployment)
        self.assertEqual(forge.core_runtime(None)[2], Path("/proc"))


class WorkerPortRecoveryTests(unittest.TestCase):
    def test_patch_ports_leaves_hbn_tunnel_number_available(self):
        rows = [["dsxrep07", 1, 1], ["other", 64, 65], ["foreign-bridge", 66, 66]]
        replies = [b"", b"1", b"dsxrep07\nother\n",
                   json.dumps({"data": rows}).encode(), b"9", b"1", b""]
        with patch.object(sf, "ovs", side_effect=replies) as ovs:
            sf.patch_ports("dsxrep07", "p0_if")
        self.assertEqual(ovs.call_args, call("set", "Interface", "dsxrep07", "ofport_request=66",
                                            "--", "set", "Interface", "pdsxrep07brhbn", "ofport_request=9",
                                            "--", "set", "Interface", "pdsxrep07brsfc", "ofport_request=1"))

    def test_restart_checks_old_sf_allocations_even_with_an_empty_journal(self):
        owned = b"dsxrep00\ndsxrep32\npdsxrep01brsfc\ndsxrep33\n"
        with tempfile.TemporaryDirectory() as directory, patch.object(sf, "STATE", Path(directory)), \
                patch.object(sf, "ovs", return_value=owned) as ovs, \
                patch.object(sf, "reclaim_expired_port") as reclaim:
            sf.restore_patch_ports()
            ovs.assert_called_once_with("--bare", "--columns=name", "find", "Port",
                                        "external_ids:owner=ovs-cni.network.kubevirt.io")
            self.assertEqual(reclaim.call_args_list, [call("dsxsf00", "dsxrep00"), call("dsxsf32", "dsxrep32")])

    def test_recovery_preserves_a_binding_with_a_live_namespace(self):
        with patch.object(Path, "exists", return_value=True), \
                patch.object(Path, "read_text", return_value="dsx-guestless/dsxsf01"), \
                patch.object(sf, "ovs", side_effect=[b"dsxrep01", b'"/run/netns/current"']), \
                patch.object(sf, "detach") as detach:
            sf.reclaim_expired_port("dsxsf01", "dsxrep01")
            detach.assert_not_called()


class GuestlessFNNTests(unittest.TestCase):
    def test_host_pf_forwarding_is_scoped_to_the_tenant_allocation(self):
        # HBN 3.5.0 loads addons with the legacy ifupdown2 import layout.
        with patch.dict(sys.modules, {"ifupdownaddons.modulebase": Mock(moduleBase=object)}):
            namespace = runpy.run_path(str(Path(workers.__file__).with_name("devlab_fnn.py")))
        addon = namespace["devlab_fnn"]()
        host = Mock()
        host.name = "pf0hpf_if"
        host.get_attr_value_first.side_effect = {"vrf": "vpc_42"}.get
        host.get_attr_value.return_value = ["10.0.0.8/31", "169.254.169.253/30"]
        lookup = lambda name: [host] if name == host.name else []
        self.assertEqual(namespace["allocation"]([host]), ("vpc_42", "10.0.0.9"))
        uplink = Mock(name="uplink")
        uplink.name = "p0_if"
        uplink.get_attr_value_first.return_value = None
        addon.run(uplink, "pre-up", lookup)
        uplink.replace_config.assert_not_called()
        addon.run(host, "pre-up", lookup)
        host.replace_config.assert_called_once_with("ip-forward", "off")
        host.get_attr_value.return_value = ["10.0.0.8/24"]
        self.assertIsNone(namespace["allocation"]([host]))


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

    def test_native_workers_wait_for_reboot_outside_enrollment_slots(self):
        from base64 import b64encode
        from contextlib import nullcontext
        from threading import Barrier
        from types import SimpleNamespace

        args = SimpleNamespace(cluster="tenant", kubeconfig="config", core_namespace="core",
                               dpf_namespace="dpf", fleet="east", node=None, parallelism=1, sf_plugin=None,
                               bundled_runtime=True, stock_forge_vip=None, local_incus=True, worker_image="a"*64)
        devices = {name: {"Name": name, "Cluster": "tenant"} for name in ("a", "b", "c")}
        config = {"Devices": devices, "Fleet": "east", "KubeletManaged": True, "Tenant": "url"}
        binding = {"metadata": {"labels": {workers.OWNER: "east"}},
                   "data": {"config.json": b64encode(json.dumps(config).encode())}}
        reboot = Barrier(len(devices))
        enrolled = []

        def join(args, tenant, cluster, name, *rest, preparation, begin_enrollment):
            with preparation:
                pass
            reboot.wait(timeout=5)
            begin_enrollment()
            enrolled.append(name)

        with patch.object(workers, "worker", side_effect=join), \
                patch.object(workers, "bootstrap_network", return_value="{}"), \
                patch.object(workers, "tenant_access", return_value=nullcontext(([], {"server": "url"}))), \
                patch.object(workers, "get", side_effect=[binding, {"data": {"kubelet": "{}"}}]):
            workers.main(args)
        self.assertCountEqual(enrolled, devices)

    def test_batch_handoff_preserves_other_owners_and_converges_on_retry(self):
        import base64
        from types import SimpleNamespace

        args = SimpleNamespace(cluster="tenant", kubeconfig="config", core_namespace="core",
                               core_deployment="core", fleet="east", devlab_image=None)
        selected = [("A", "a"), ("B", "b")]
        devices = {s: {"Name": n, "Cluster": "tenant"} for s, n in selected}
        devices["C"] = {"Name": "c", "Cluster": "tenant", "stock_forge": True}
        config = {"Devices": devices, "Fleet": "east", "KubeletManaged": True, "Tenant": "url"}
        meta = {"resourceVersion": "7", "name": "east-node-access", "labels": {workers.OWNER: "east"}}
        secret = {"metadata": meta, "data": {"config.json": base64.b64encode(json.dumps(config).encode()).decode()}}
        template = {"metadata": {"labels": {"dante.nvidia.com/simulator-fleet": "east"}},
                    "spec": {"containers": [{"name": "devlab"}]}}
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


class BFBReplacementTests(unittest.TestCase):
    def test_management_tools_follow_the_selected_kubeconfig(self):
        sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "lib/devlab/assets"))
        import bootstrap_workers as watcher
        folder = "/var/lib/dsx-devlab-management/f0000000-0000-4000-8000-000000000001"
        with patch.dict(watcher.os.environ, PATH="/usr/bin"):
            watcher.select_management_tools("/etc/kubernetes/admin.conf")
            self.assertEqual(watcher.os.environ["PATH"], "/usr/bin")
            watcher.select_management_tools(folder + "/kubeconfig")
            self.assertEqual(watcher.os.environ["PATH"], folder + "/bin:/usr/bin")
            with self.assertRaises(ValueError):
                watcher.select_management_tools(folder + "/other")


    def test_repeated_transfer_rejoins_only_the_replaced_worker_and_retries_failure(self):
        sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "lib/devlab/assets"))
        import bootstrap_workers as watcher
        uid = "f0000000-0000-4000-8000-000000000001"
        phase = "Rebooting"
        nodes = [{"name": name, "status": "Running", "type": "container",
                  "config": {"volatile.uuid": name, "volatile.base_image": "image"}} for name in ("east", "west")]
        def resource(name):
            return {"metadata": {"uid": uid, "name": name},
                    "status": {"phase": phase, "bfCFGFile": f"/bfb/bfcfg/site_{name}_{uid}",
                               "conditions": [{"type": "BFBTransferred", "status": "True", "reason": "BFBTransferred"}]}}
        def get(kube, kind, name=None):
            return resource(name) if name else [resource(n["name"]) for n in nodes]
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "config.json").write_text(json.dumps({"fleet": "lab", "project": "east",
                "instances": {"east": "east", "west": "west"}, "plan": {"core": "core", "kubeconfig": "kube",
                "image": "image", "tenant": {"namespace": "site", "cluster": "tenant"}, "registry": {"registry": ""}}}))
            receipt = root / "completed.json"
            receipt.write_text(json.dumps({"east": "old", "west": uid}))
            with patch.dict(watcher.os.environ), patch("prepare_simulated_nodes.get", side_effect=get), \
                    patch.object(watcher.subprocess, "check_output", return_value=json.dumps(nodes)), \
                    patch.object(watcher, "bound_uid", return_value=uid), patch.object(watcher.subprocess, "run") as join:
                watcher.reconcile(root)
                join.assert_not_called()
                self.assertEqual(json.loads(receipt.read_bytes())["east"], "old")
                phase = "OS Installing"
                join.side_effect = watcher.subprocess.CalledProcessError(1, "join")
                with self.assertRaisesRegex(RuntimeError, "east"):
                    watcher.reconcile(root)
                self.assertEqual(json.loads(receipt.read_bytes())["east"], "old")
                join.side_effect = None
                watcher.reconcile(root)
                watcher.reconcile(root)
                self.assertEqual(join.call_count, 2)
                for invocation in join.call_args_list:
                    self.assertEqual(invocation.args[0][-2:], ["--node", "east"])
                self.assertEqual(json.loads(receipt.read_bytes()), {"east": uid, "west": uid})
                receipt.write_text(json.dumps({"east": "old", "west": "old"}))
                watcher.reconcile(root)
                self.assertEqual(join.call_args.args[0][-4:], ["--node", "east", "--node", "west"])
                self.assertEqual(json.loads(receipt.read_bytes()), {"east": uid, "west": uid})
