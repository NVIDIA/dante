# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import copy
import json
import unittest
from unittest.mock import patch

import stratumsim_network as network


class NativeNetworkScopeTests(unittest.TestCase):
    def test_dataset_uses_owned_router_image_and_exact_host_macs(self):
        sha = "a" * 64
        self.config.update(dataset_sha256=sha, host_macs=["02:00:00:01:00:01", "02:00:00:01:00:02"], dhcp_proxy_script="trusted-test-source")
        self.deployment["metadata"]["annotations"] = {"dante.nvidia.com/dataset-sha256": sha}
        self.deployment["spec"]["template"]["spec"]["containers"] = self.deployment["spec"]["template"]["spec"]["containers"][:1]
        self.deployment["spec"]["template"]["spec"]["volumes"] = [{"name": "config", "configMap": {"name": "stratumsim-config"}}]
        default_get = self.get
        def get(kind, name=None, namespace=None):
            if kind == "deployment" and name == "stratumsim-dataset-router":
                return {"metadata": {"labels": network.OWNER, "annotations": {"dante.nvidia.com/dataset-sha256": sha}},
                        "spec": {"template": {"spec": {"containers": [{"name": "stratumsim-dataset-router", "image": "owned-runtime"}]}}}}
            if kind == "configmap":
                return {"metadata": {"name": "stratumsim-config", "labels": network.OWNER, "resourceVersion": "1"}}
            return default_get(kind, name, namespace)
        with patch.object(network,"get",get),patch.object(network,"run",self.command),patch.object(network,"kube",self.kube):
            network.prepare(self.config)
        patch_body = next(json.loads(args[-1]) for args,_ in self.writes if args[:2] == ("patch","deployment"))
        proxy = patch_body["spec"]["template"]["spec"]["containers"][1]
        self.assertEqual(proxy["image"],"owned-runtime")
        self.assertEqual(proxy["command"][-4:],["--mac","02:00:00:01:00:01","--mac","02:00:00:01:00:02"])

    def test_destroy_refuses_active_dataset_proxy_before_mutation(self):
        def get(kind, name=None, namespace=None):
            if kind == "configmap":
                return {"data": {"nico-api-config.toml": '[site_explorer]\nbmc_proxy="stratumsim-dataset-router.dataset-a.svc.cluster.local:443"\n'}}
            return {"metadata": {"labels": network.OWNER}}
        with patch.object(network, "get", get), patch.object(network, "kube") as kube:
            with self.assertRaisesRegex(RuntimeError, "detach the active"):
                network.destroy({"namespace": "dataset-a", "timeout": 120})
            kube.assert_not_called()

    def setUp(self):
        self.config = dict(namespace="stratumsim", service="stratumsim", cidr="198.18.0.0/24", gateway="198.18.0.1", transit_cidr="169.254.254.252/30")
        self.deployment = {"metadata": {"labels": network.OWNER, "resourceVersion": "1"},
                           "spec": {"replicas": 1, "template": {"metadata": {}, "spec": {"containers": [
                               {"name": "stratumsim", "securityContext": {"runAsUser": 10001, "allowPrivilegeEscalation": False}},
                               {"name": "redfish-path-proxy", "securityContext": {"runAsUser": 10001}},
                               {"name": "bmc-identity-proxy", "image": "owned-runtime", "securityContext": {"runAsUser": 10001}}]}}}}
        self.routes = []
        self.addresses = []
        self.attachment = None
        self.writes = []
        self.autodetection = "kubernetes-internal-ip"

    def get(self, kind, name=None, namespace=None):
        if kind == "daemonset":
            return {"spec": {"template": {"spec": {"containers": [{"env": [{"name": "IP_AUTODETECTION_METHOD", "value": self.autodetection}]}]}}}}
        if kind == "namespace":
            return {"metadata": {"labels": network.OWNER}}
        if kind == "deployment":
            return copy.deepcopy(self.deployment)
        if kind == "nodes":
            return {"items": [{"metadata": {"name": "spark"}}]}
        if kind == "endpoints":
            return {"subsets": [{"addresses": [{"ip": "10.1.0.1" if name == "nico-dhcp" else "10.1.0.2", "nodeName": "spark"}]}]}
        return self.attachment

    def command(self, args, data=None):
        if args[:6] == ["ip", "-N", "-j", "-4", "route", "show"]:
            return json.dumps(self.routes)
        if args[:5] == ["ip", "-j", "-4", "addr", "show"]:
            return json.dumps(self.addresses)
        if args[:3] == ["ip", "-j", "link"]:
            return "[]"
        self.writes.append((args, data))
        return ""

    def kube(self, *args, data=None):
        self.writes.append((args, data))
        return ""

    def prepare(self):
        with patch.object(network, "get", self.get), patch.object(network, "run", self.command), patch.object(network, "kube", self.kube):
            return network.prepare(self.config)

    def test_only_simulator_resources_are_modified(self):
        self.assertEqual(self.prepare(), {"dhcp": "10.1.0.1", "pxe": "10.1.0.2"})
        attachment = json.loads(self.writes[0][1])
        self.assertEqual(attachment["metadata"]["namespace"], "stratumsim")
        self.assertEqual(attachment["metadata"]["name"], "dante-host-inband")
        cni = json.loads(attachment["spec"]["config"])
        self.assertNotIn(cni["bridge"], ["nico-vm-admin", "nico-vm-fabric"])
        self.assertFalse(cni["ipMasq"])
        self.assertEqual(cni["ipam"]["addresses"], [{"address": "169.254.254.254/30"}])
        deployment_patch = json.loads(self.writes[1][0][-1])
        containers = deployment_patch["spec"]["template"]["spec"]["containers"]
        self.assertEqual([c["name"] for c in containers], ["stratumsim", "dhcp-compatibility-proxy"])
        self.assertEqual(containers[1]["command"][-2:], ["--relay", "198.18.0.2"])
        self.assertEqual(containers[1]["securityContext"]["capabilities"]["add"], ["NET_BIND_SERVICE"])
        self.assertEqual(containers[0]["securityContext"]["capabilities"]["add"], ["NET_ADMIN", "NET_BIND_SERVICE"])
        self.assertEqual(containers[0]["securityContext"]["runAsUser"], 0)
        self.assertFalse(containers[0]["securityContext"]["runAsNonRoot"])
        self.assertFalse(containers[0]["securityContext"]["allowPrivilegeEscalation"])
        self.assertEqual(self.writes[-1][0][:6], ["sudo", "-n", "ip", "route", "add", "198.18.0.0/24"])
        rendered = json.dumps(self.writes)
        for forbidden in ("vmctl", "nico-vm-", "calico", "sysctl", "iptables", "privileged"):
            self.assertNotIn(forbidden, rendered)

    def test_refuses_overlap_without_writes(self):
        self.routes = [{"dst": "198.18.0.0/24", "dev": "nico-vm-admin"}]
        with self.assertRaisesRegex(RuntimeError, "overlaps"):
            self.prepare()
        self.assertEqual(self.writes, [])

    def test_refuses_global_transit_before_any_mutation(self):
        self.config["transit_cidr"] = "198.19.255.252/30"
        with self.assertRaisesRegex(RuntimeError, "certificate reissue"):
            self.prepare()
        self.assertEqual(self.writes, [])

    def test_allows_connected_link_local_aggregate_but_not_allocations(self):
        self.routes = [{"dst": "169.254.0.0/16", "scope": "253", "protocol": "2", "dev": "physical"}]
        self.prepare()
        self.writes = []
        self.routes.append({"dst": "169.254.254.252/30", "dev": "foreign"})
        with self.assertRaisesRegex(RuntimeError, "overlaps"):
            self.prepare()
        self.assertEqual(self.writes, [])

    def test_refuses_assigned_link_local_address(self):
        self.addresses = [{"ifname": "physical", "addr_info": [{"local": "169.254.254.253"}]}]
        with self.assertRaisesRegex(RuntimeError, "interface address"):
            self.prepare()
        self.assertEqual(self.writes, [])

    def test_owned_numeric_route_is_reused(self):
        self.prepare()
        self.attachment = json.loads(self.writes[0][1])
        receipt = json.loads(self.attachment["metadata"]["annotations"][network.RECEIPT])
        self.routes = [{"dst": receipt["cidr"], "gateway": receipt["via"], "dev": receipt["bridge"], "protocol": "186"},
                       {"dst": receipt["transit_cidr"], "dev": receipt["bridge"], "protocol": "2", "scope": "253"}]
        self.addresses = [{"ifname": receipt["bridge"], "addr_info": [{"local": "169.254.254.253"}]}]
        self.writes = []
        self.prepare()
        self.assertFalse(any(args[:2] == ["sudo", "-n"] for args, _ in self.writes))

    def test_refuses_first_found_before_any_mutation(self):
        self.autodetection = "first-found"
        with self.assertRaisesRegex(RuntimeError, "refusing to change shared networking"):
            self.prepare()
        self.assertEqual(self.writes, [])

    def test_refuses_foreign_attachment_without_writes(self):
        self.attachment = {"metadata": {"labels": {}}}
        with self.assertRaisesRegex(RuntimeError, "foreign"):
            self.prepare()
        self.assertEqual(self.writes, [])

    def test_refuses_foreign_pod_networks_without_writes(self):
        self.deployment["spec"]["template"]["metadata"]["annotations"] = {"k8s.v1.cni.cncf.io/networks": "nico-vm-admin"}
        with self.assertRaisesRegex(RuntimeError, "other secondary"):
            self.prepare()
        self.assertEqual(self.writes, [])

    def test_relay_recovery_only_restarts_owned_deployment(self):
        self.prepare()
        self.attachment = json.loads(self.writes[0][1])
        self.deployment["spec"]["template"]["metadata"]["annotations"] = {
            "k8s.v1.cni.cncf.io/networks": json.dumps([{"name": network.NAD, "interface": "nico-sim"}])}
        self.writes = []
        with patch.object(network, "get", self.get), patch.object(network, "kube", self.kube):
            self.assertEqual(network.restart_relay(self.config), {"restarted": True})
        self.assertEqual(len(self.writes), 2)
        args = self.writes[0][0]
        self.assertEqual(args[:5], ("patch", "deployment", "stratumsim", "-n", "stratumsim"))
        change = json.loads(args[-1])
        self.assertEqual(change["metadata"], {"resourceVersion": "1"})
        self.assertEqual(list(change["spec"]["template"]), ["metadata"])
        self.assertEqual(self.writes[1][0][:3], ("rollout", "status", "deployment/stratumsim"))

    def test_relay_recovery_refuses_foreign_resources_before_mutation(self):
        with patch.object(network, "get", self.get), patch.object(network, "kube", self.kube):
            with self.assertRaisesRegex(RuntimeError, "unowned"):
                network.restart_relay(self.config)
        self.assertEqual(self.writes, [])

    def test_relay_recovery_refuses_modified_attachment(self):
        self.prepare()
        self.attachment = json.loads(self.writes[0][1])
        self.deployment["spec"]["template"]["metadata"]["annotations"] = {
            "k8s.v1.cni.cncf.io/networks": "[]"}
        self.writes = []
        with patch.object(network, "get", self.get), patch.object(network, "kube", self.kube):
            with self.assertRaisesRegex(RuntimeError, "foreign attachment"):
                network.restart_relay(self.config)
        self.assertEqual(self.writes, [])


if __name__ == "__main__":
    unittest.main()
