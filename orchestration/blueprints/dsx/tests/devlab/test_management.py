# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import copy
import importlib.util
import json
from pathlib import Path
import tempfile
import subprocess
import sys
from unittest.mock import Mock
import unittest
from unittest.mock import patch

SOURCE = Path(__file__).resolve().parents[2] / "lib/devlab/management/lifecycle.py"
spec = importlib.util.spec_from_file_location("management_lifecycle", SOURCE)
mgmt = importlib.util.module_from_spec(spec)
spec.loader.exec_module(mgmt)
fabric_spec = importlib.util.spec_from_file_location("controller_fabric", SOURCE.with_name("ethernet.py"))
fabric = importlib.util.module_from_spec(fabric_spec)
fabric_spec.loader.exec_module(fabric)

CFG = {
    "id": "54dd1abe-2953-4285-a18a-469b712a17af",
    "pool": "default",
    "image": "a" * 64,
}


class LifecycleTest(unittest.TestCase):
    def patched(self, patcher):
        value = patcher.start()
        self.addCleanup(patcher.stop)
        return value

    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.patched(patch.object(mgmt, "ROOT", self.root))
        machine = self.root.parent / (self.root.name + "-machine-id")
        machine.write_text("test-host-id")
        self.addCleanup(machine.unlink)
        self.patched(patch.object(mgmt, "MACHINE_ID", machine))
        self.patched(patch.object(mgmt.os, "fchown"))
        self.node = None
        self.volumes = {}
        self.calls = []
        self.patched(
            patch.object(
                mgmt,
                "inventory",
                side_effect=lambda cfg: (
                    copy.deepcopy(self.node),
                    copy.deepcopy(self.volumes),
                ),
            )
        )
        self.patched(patch.object(mgmt, "snapshot", return_value={"links": "[]", "routes": "[]"}))
        self.net = self.patched(patch.object(mgmt, "cluster_network", return_value={"interfaces": {}, "blocks": [], "firewall": {}}))
        self.patched(patch.object(mgmt, "preflight"))
        self.patched(patch.object(mgmt, "run", return_value=""))
        self.patched(patch.object(mgmt, "validate_runtime"))
        self.patched(patch.object(mgmt, "pin_api_addresses"))
        self.patched(patch.object(mgmt, "node", return_value=""))
        self.cli = self.patched(patch.object(mgmt, "cli", side_effect=self.incus))

    def test_bootstrap_installs_missing_incus_once_and_reuses_default_pool(self):
        installed = self.patched(patch.object(mgmt, "install_incus"))
        binary = self.patched(patch.object(mgmt.shutil, "which", return_value=None))
        self.patched(patch.object(mgmt, "check_host_platform"))
        self.patched(patch.object(mgmt, "check_host_network"))
        self.patched(patch.object(mgmt, "capabilities"))
        self.cli.side_effect = ["", "", "", "", "default"]
        mgmt.bootstrap_incus("default")
        binary.return_value = "/usr/bin/incus"
        mgmt.bootstrap_incus("default")
        installed.assert_called_once_with(None)
        self.assertEqual(self.cli.call_args_list.count(
            unittest.mock.call("storage", "create", "default", "dir")), 1)

    def test_bootstrap_existing_incompatible_incus_and_missing_custom_pool(self):
        installed = self.patched(patch.object(mgmt, "install_incus"))
        self.patched(patch.object(mgmt.shutil, "which", return_value="/usr/bin/incus"))
        caps = self.patched(patch.object(mgmt, "capabilities", side_effect=ValueError("missing restart option")))
        with self.assertRaisesRegex(ValueError, "restart"):
            mgmt.bootstrap_incus("default")
        caps.side_effect = None
        self.cli.side_effect = ["", "default"]
        with self.assertRaisesRegex(ValueError, "custom"):
            mgmt.bootstrap_incus("custom")
        installed.assert_not_called()

    def incus(self, *a, timeout=120):
        self.calls.append(a)
        if a[0] == "query":
            return json.dumps(
                {
                    "architecture": "aarch64",
                    "properties": {"dsx.management.schema": "1"},
                }
            )
        if a[:3] == ("storage", "volume", "create"):
            token = a[5].split("=", 1)[1]
            self.volumes[a[4]] = {"name": a[4], "config": {mgmt.OWNER: token}}
        elif a[0] == "init":
            self.node = {
                "name": mgmt.NAME,
                "status": "Stopped",
                "devices": {},
                "config": {
                    "volatile.uuid": "instance-id",
                    "volatile.base_image": CFG["image"],
                },
            }
            self.node["config"].update(
                dict(a[i + 1].split("=", 1) for i, v in enumerate(a) if v == "-c")
            )
        elif a[:2] == ("config", "set"):
            self.node["config"][a[3]] = a[4]
        elif a[:3] == ("config", "device", "add"):
            self.node["devices"][a[4]] = dict(
                type=a[5], **dict(v.split("=", 1) for v in a[6:])
            )
        elif a[0] == "start":
            self.node["status"] = "Running"
        elif a[0] == "delete":
            self.node = None
        elif a[:3] == ("storage", "volume", "delete"):
            del self.volumes[a[4]]
        return ""

    def act(self, action):
        return mgmt.lifecycle(action, dict(CFG))

    def test_prepare_copies_feature_discovery_metadata_for_the_running_kernel(self):
        host = self.root / "host"
        release = self.patched(patch.object(mgmt.platform, "release", return_value="first"))
        metadata = mgmt.kernel_metadata
        self.patched(patch.object(mgmt, "kernel_metadata", side_effect=lambda r: metadata(r, host)))
        for version in ("first", "second"):
            for name, text in ((f"boot/config-{version}", "CONFIG_TEST=y\n"),
                               (f"lib/modules/{version}/modules.builtin", "kernel/test.ko\n")):
                path = host / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text(text)
        for version in ("first", "first", "second", "missing"):
            release.return_value = version
            mgmt.run.reset_mock()
            self.act("prepare")
            transfers = {
                c.args[-1]: c.kwargs["data"] for c in mgmt.run.call_args_list
                if c.args[-1].startswith(("/boot/", "/lib/modules/")) and "data" in c.kwargs
            }
            self.assertEqual(transfers, {} if version == "missing" else {
                f"/boot/config-{version}": "CONFIG_TEST=y\n",
                f"/lib/modules/{version}/modules.builtin": "kernel/test.ko\n",
            })

    def test_prepare_keeps_required_modules_across_instance_starts(self):
        self.act("prepare")
        key = "linux.kernel_modules"
        self.assertEqual(self.node["config"][key], "br_netfilter,squashfs,overlay")
        self.node["config"][key] = "vxlan,overlay"
        self.act("prepare")
        self.assertEqual(self.node["config"][key], "vxlan,overlay,br_netfilter,squashfs")
        self.cli.reset_mock()
        self.act("prepare")
        self.assertFalse(any(c.args[:4] == ("config", "set", mgmt.NAME, key)
                             for c in self.cli.call_args_list))

    def test_cleanup_only_retired_network_objects(self):
        before = {"links": "[]", "routes": "[]"}
        raw = "*filter\n:FORWARD ACCEPT [0:0]\n:KUBE-FORWARD - [0:0]\n-A FORWARD -j KUBE-FORWARD\n-A FORWARD -j DOCKER\nCOMMIT"
        saved = mgmt.pod_network([{"ifname": "vxlan.calico", "ifindex": 51, "address": "02:00:00:00:00:01"}],
            [{"type": "blackhole", "protocol": "80", "dst": "10.1.0.64/26"},
             {"type": "blackhole", "protocol": "80", "dst": "192.0.2.0/24"}])
        saved["firewall"] = {"iptables-legacy": mgmt.cluster_firewall(raw)}
        self.net.return_value = copy.deepcopy(saved)
        mgmt.clear_cluster_network(saved, before)
        mgmt.run.assert_any_call("ip", "-4", "route", "del", "blackhole", "10.1.0.64/26", "proto", "80")
        self.assertFalse(any("DOCKER" in c.args or "192.0.2.0/24" in c.args for c in mgmt.run.call_args_list))
        self.net.return_value["interfaces"]["vxlan.calico"][0] += 1
        mgmt.run.reset_mock()
        with self.assertRaisesRegex(ValueError, "identity"):
            mgmt.clear_cluster_network(saved, before)
        mgmt.run.assert_not_called()

    def test_reset_created_ipv6_rules_are_captured_after_kube_proxy_stops(self):
        self.act("prepare")
        folder = self.root / CFG["id"]
        state = json.loads((folder / "state.json").read_bytes())
        state["cluster_uid"] = "cluster-id"
        (folder / "state.json").write_text(json.dumps(state))
        current = {"interfaces": {}, "blocks": [], "firewall": {}}
        raw = "*filter\n:KUBE-SERVICES - [0:0]\n-A INPUT -j KUBE-SERVICES\nCOMMIT"
        mgmt.node.reset_mock()

        def snap(*args, **kwargs):
            if args[0] == "timeout":
                current["firewall"]["ip6tables-legacy"] = mgmt.cluster_firewall(raw)
            else:
                self.assertEqual(args, ("/usr/bin/snap", "stop", "microk8s"))
                if mgmt.node.call_count == 2:
                    raise TimeoutError("interrupted stop")

        mgmt.node.side_effect = snap
        self.net.side_effect = lambda: copy.deepcopy(current)
        with self.assertRaises(TimeoutError):
            self.act("delete")
        self.net.assert_not_called()
        self.assertEqual(json.loads((folder / "network-removal.json").read_bytes())["phase"], "reset-complete")
        self.act("delete")
        self.assertEqual([call.args[0] for call in mgmt.node.call_args_list], ["timeout", "/usr/bin/snap", "/usr/bin/snap"])
        self.assertEqual(self.net.call_count, 2)
        mgmt.run.assert_any_call("ip6tables-legacy", "-w", "5", "-t", "filter", "-D", "INPUT", "-j", "KUBE-SERVICES")
        self.assertEqual(self.act("inspect")["phase"], "removed")

    def test_purge_requires_removed_management_and_can_be_retried(self):
        self.act("prepare")
        with self.assertRaisesRegex(ValueError, "removed management"):
            self.act("purge")
        self.act("delete")
        self.cli.side_effect = lambda *args, **kwargs: "default" if args[:2] == ("storage", "list") else self.incus(*args, **kwargs)
        self.assertEqual(self.act("purge")["phase"], "removed")
        self.assertFalse((self.root / CFG["id"]).exists())
        self.assertEqual(self.act("purge")["phase"], "removed")

    def test_repeat_teardown_probes_remaining_pools_without_creating_storage(self):
        self.patched(patch.object(mgmt.shutil, "which", return_value="/usr/bin/incus"))
        for action in ("application-state", "inspect", "delete", "purge"):
            self.cli.side_effect = ["[]", ""]
            self.assertEqual(self.act(action)["phase"], "removed")
            self.assertEqual([], list(self.root.iterdir()))
        volume = {"type": "custom", "name": mgmt.NAME + "-" + CFG["id"] + "-pvc"}
        self.cli.side_effect = ["[]", "other", json.dumps([volume])]
        with self.assertRaisesRegex(ValueError, "unowned management state volume"):
            self.act("inspect")

    def test_saved_firewall_boundary_survives_retry_without_the_instance(self):
        self.act("prepare")
        folder = self.root / CFG["id"]
        state = json.loads((folder / "state.json").read_bytes())
        self.node = None
        removal = folder / "network-removal.json"
        saved = {"instance_id": state["instance_id"], "network": copy.deepcopy(self.net.return_value)}
        raw = "*filter\n:KUBE-OTHER - [0:0]\nCOMMIT"
        self.net.return_value["firewall"] = {"ip6tables-legacy": mgmt.cluster_firewall(raw)}
        for version in ({}, {"phase": "captured"}):
            receipt = json.dumps(dict(saved, **version))
            removal.write_text(receipt)
            with self.assertRaisesRegex(ValueError, "changed Kubernetes firewall state"):
                self.act("delete")
            self.assertEqual(removal.read_text(), receipt)
            self.assertEqual(len(self.volumes), 2)
        removal.write_text(json.dumps({"instance_id": state["instance_id"], "phase": "reset-complete"}))
        with self.assertRaisesRegex(ValueError, "disappeared before network capture"):
            self.act("delete")
        self.assertEqual(len(self.volumes), 2)

    def test_reuse_and_separate_process_teardown(self):
        self.act("prepare")
        self.act("prepare")
        self.assertEqual(1, sum(a[0] == "init" for a in self.calls))
        for k in mgmt.POLICY:
            self.assertEqual("true", self.node["config"][k])
        self.volumes["other"] = {"name": "other", "config": {}}
        self.act("retain")
        self.assertIsNone(self.node)
        self.assertEqual(3, len(self.volumes))
        self.assertEqual("retained", self.act("inspect")["phase"])
        with self.assertRaises(ValueError):
            self.act("prepare")
        self.act("delete")
        self.act("delete")
        self.assertEqual(["other"], list(self.volumes))
        self.assertFalse((self.root / "active").exists())

    def test_refuse_replacement_and_mismatched_image(self):
        self.act("prepare")
        with self.assertRaisesRegex(ValueError, "identity"):
            mgmt.lifecycle("delete", dict(CFG, image="b" * 64))
        self.node["config"]["volatile.uuid"] = "replacement"
        with self.assertRaisesRegex(ValueError, "UUID"):
            self.act("delete")
        self.assertIsNotNone(self.node)
        self.assertEqual(2, len(self.volumes))

    def test_publish_uses_exported_endpoint_after_cluster_identity_check(self):
        self.act("prepare")
        endpoint = "https://192.0.2.10:16443"
        with (
            patch.dict(mgmt.os.environ, {"SUDO_UID": "1000"}),
            patch.object(mgmt, "publish_tools"),
            patch.object(mgmt, "node", side_effect=["cluster-id", "config"] * 2),
            patch.object(mgmt, "run", side_effect=["foreign-cluster", "cluster-id", endpoint]) as run,
        ):
            with self.assertRaisesRegex(ValueError, "different cluster"):
                self.act("publish")
            self.assertEqual("creating", self.act("inspect")["phase"])
            selected = self.act("publish")
        self.assertEqual("ready", selected["phase"])
        self.assertEqual(endpoint, selected["endpoint"])
        self.assertIn(selected["remote_config"], run.call_args.args)

    def test_cleanup_before_cluster_publication(self):
        self.act("prepare")
        self.assertEqual(
            "creating", mgmt.lifecycle("application-state", {"id": CFG["id"]})["phase"]
        )
        self.act("delete")
        self.assertEqual(
            "removed", mgmt.lifecycle("application-state", {"id": CFG["id"]})["phase"]
        )
        (self.root / "active").write_text(CFG["id"])
        self.act("delete")
        self.assertFalse((self.root / "active").exists())

    def test_partial_volume_deletion_is_retryable(self):
        self.act("prepare")

        def interrupt(*args, **kwargs):
            if args[:3] == ("storage", "volume", "delete") and len(self.volumes) == 1:
                raise PermissionError("cannot remove volume")
            return self.incus(*args, **kwargs)

        with patch.object(mgmt, "cli", side_effect=interrupt):
            with self.assertRaises(PermissionError):
                self.act("delete")
        self.assertEqual("removing", self.act("inspect")["phase"])
        self.assertEqual(1, len(self.volumes))
        self.act("delete")
        self.assertFalse(self.volumes)

    def test_incusexit_is_not_absence(self):
        self.act("prepare")
        import subprocess

        with patch.object(
            mgmt,
            "inventory",
            side_effect=subprocess.CalledProcessError(1, ["incus", "list"]),
        ):
            with self.assertRaises(subprocess.CalledProcessError):
                self.act("inspect")

    def test_controller_bluefield_adoption_and_removal_from_legacy_config(self):
        fabric = Mock()
        self.patched(patch.dict(sys.modules, ethernet=fabric))
        self.act("prepare")
        folder = self.root / CFG["id"]
        state = json.loads((folder / "state.json").read_bytes())
        state["phase"] = "ready"
        (folder / "state.json").write_text(json.dumps(state))
        self.node["status"] = "Running"
        mgmt.lifecycle("attach-ethernet", dict(CFG, bluefield_image="b"*64))
        self.assertEqual(fabric.reconcile.call_args.args[-1], "prepare")
        self.act("delete")
        self.assertEqual(fabric.reconcile.call_args.args[-3:], (None, "198.19.65.0/28", "delete"))
        self.assertNotIn("controller_fabric", self.act("inspect"))

    def test_pin_only_current_api_addresses_and_preserve_operator_template(self):
        certs = self.root / "certs"
        certs.mkdir()
        template = b"[alt_names]\nDNS.1 = kubernetes\nIP.1 = 127.0.0.1\n#MOREIPS\n"
        rendered = template.replace(b"#MOREIPS", b"IP.3 = 192.0.2.1\nIP.4 = fd00::2")
        for name, data in (("csr.conf", rendered), ("csr.conf.rendered", rendered), ("csr.conf.template", template)):
            (certs / name).write_bytes(data)
        code = mgmt.PIN_API_ADDRESSES.replace("/var/snap/microk8s/current/certs", str(certs))
        for _ in range(2):
            subprocess.run([sys.executable, "-c", code], check=True)
        self.assertEqual((certs / "csr.conf.template").read_bytes(), rendered)
        self.assertEqual((certs / "csr.conf.template.before-devlab").read_bytes(), template)

    def test_fresh_management_ethernet_only_creates_one_bridge(self):
        args = ("owned", "default", None, "198.19.65.0/28")
        with patch.object(fabric, "_inventory", return_value=({}, {})), \
                patch.object(fabric.subprocess, "check_output", return_value=b"[]"), \
                patch.object(fabric, "cli") as cli:
            fabric.reconcile(*args, "preflight")
            cli.assert_not_called()
            fabric.reconcile(*args, "prepare")
            cli.assert_called_once()
            call = cli.call_args.args
            self.assertEqual(call[:3], ("network", "create", "tenant0"))
            config = dict(item.split("=", 1) for item in call[3:])
            self.assertEqual(config["ipv4.address"], "198.19.65.1/29")
            self.assertEqual(config["ipv4.routing"], "false")
            with patch.object(fabric, "_inventory", return_value=({}, {"tenant0": {"config": config}})):
                fabric.reconcile(*args, "prepare")
                cli.assert_called_once()

    def test_controller_fabric_refuses_cleanup_with_foreign_attachment(self):
        net = {"name": "tenant0", "managed": True, "type": "bridge",
               "config": {fabric.OWNER: "owned", fabric.ROLE: "site-controller-link"},
               "used_by": ["/1.0/instances/dsx-management-bluefield?project=other"]}
        with patch.object(fabric, "cli", side_effect=[json.dumps([net]), "[]"]) as cli:
            with self.assertRaisesRegex(ValueError, "foreign attachment"):
                fabric.reconcile("owned", "default", "b"*64, "198.19.65.0/28", "delete")
            self.assertEqual(cli.call_count, 2)

    def test_controller_fabric_recognizes_renames_in_progress(self):
        image = "b" * 64
        old = fabric.LEGACY_NAMES[fabric.DPU]
        node = {"name": old, "type": "container", "profiles": [], "devices": {"root": {"pool": "default"}},
                "config": {fabric.OWNER: "owned", fabric.ROLE: fabric.LEGACY_ROLES[fabric.DPU],
                           "volatile.base_image": image, "user.dsx.controller": "dsx-management"}}
        net = {"name": "tenant0", "managed": True, "type": "bridge",
               "config": {fabric.OWNER: "owned", fabric.ROLE: "site-controller-link"}}
        for name in (old, fabric.DPU):
            node["name"] = name
            net["used_by"] = ["/1.0/instances/" + name + "?project=default"]
            with patch.object(fabric, "cli", side_effect=[json.dumps([net]), json.dumps([node])]):
                nodes, _ = fabric._inventory("owned", "default", image)
                self.assertEqual(nodes[fabric.DPU]["name"], name)
        with patch.object(fabric, "cli", side_effect=["[]", json.dumps([node, dict(node, name=old)])]):
            with self.assertRaisesRegex(ValueError, "both current and legacy"):
                fabric._inventory("owned", "default", image)

    def test_shared_router_reference_checks_owner_project_and_port(self):
        net = "dsx-bf-p0"
        ref = "/1.0/instances/devlab-workshop-tor?project=dsx-os-sim"
        token = "controller"
        router = {"config": {fabric.ROLE: "devlab-tor", "user.dsx.router-fleet": "fleet",
                             fabric.ATTACHMENT: fabric.hashlib.sha256(token.encode()).hexdigest()},
                  "devices": {"swp-m0": {"type": "nic", "name": "swp-m0", "network": net}}}
        with patch.object(fabric, "cli", return_value=json.dumps(router)) as cli:
            self.assertTrue(fabric.shared_port_reference(ref, net, token))
            cli.assert_called_once_with("query", ref)
            self.assertFalse(fabric.shared_port_reference(ref, net, "different owner"))
            self.assertFalse(fabric.shared_port_reference(ref, "dsx-bf-p1", token))
            self.assertFalse(fabric.shared_port_reference(ref.replace("dsx-os-sim", "foreign"), net, token))

    def test_mandatory_policy(self):
        with patch.object(
            mgmt,
            "cli",
            return_value=json.dumps(
                {"configs": {"instance": {"boot": {"keys": [{"boot.autostart": {}}]}}}}
            ),
        ):
            with self.assertRaisesRegex(ValueError, "boot.autorestart"):
                mgmt.capabilities()

    def test_foreign_and_conflict_preflight_do_not_create_resources(self):
        with patch.object(
            mgmt, "preflight", side_effect=ValueError("host Kubernetes installation")
        ):
            with self.assertRaisesRegex(ValueError, "host Kubernetes"):
                self.act("prepare")
        self.assertEqual([], self.calls)
        self.assertEqual([], list(self.root.iterdir()))
        self.node = {"name": mgmt.NAME, "config": {}}
        self.patched(patch.object(mgmt.shutil, "which", return_value="/usr/bin/incus"))
        self.cli.side_effect = [json.dumps([self.node])]
        with self.assertRaisesRegex(ValueError, "unowned"):
            self.act("delete")


if __name__ == "__main__":
    unittest.main()
