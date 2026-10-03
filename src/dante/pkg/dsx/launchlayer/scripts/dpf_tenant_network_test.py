#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import copy
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("gateway", Path(__file__).with_name("dpf_tenant_network.py"))
g = importlib.util.module_from_spec(spec)
spec.loader.exec_module(g)
CONFIG = {"controller_ip": "192.168.49.233", "gateway_ip": "192.168.49.254", "route_image": "example.invalid/router@sha256:" + "a" * 64}


def pxe():
    return {"metadata": {"uid": "pxe-id", "resourceVersion": "42"}, "spec": {"template": {
        "metadata": {"annotations": {"k8s.v1.cni.cncf.io/networks": json.dumps([
            {"name": "vm-admin", "interface": "admin", "ips": ["192.168.49.231/24", "192.168.49.201/32"]},
            {"name": "vm-oob", "interface": "oob", "ips": ["192.168.50.231/24", "192.168.50.201/32"]}])}},
        "spec": {"initContainers": [{"name": "nico-local-pxe-artifacts", "image": "artifact:original", "command": ["cp", "assets", "/shared"], "volumeMounts": [{"name": "pxe", "mountPath": "/shared"}]}, {"name": "unrelated-init", "image": "unchanged"}]}}}}


class GatewayTests(unittest.TestCase):
    def test_installer_makes_networkd_config_readable_without_opening_private_files(self):
        with tempfile.TemporaryDirectory() as tmp:
            etc = Path(tmp).resolve() / "etc"
            (etc / "systemd/network").mkdir(parents=True)
            (etc / "systemd/system").mkdir()
            paths = {"dante-dpf-services/setup.sh": "#!/bin/sh\n",
                     "dante-dpf-services/frr.conf": "router bgp 65000\n",
                     "systemd/network/04-dante-dpf-services.network": "[Match]\nMACAddress=52:54:00:30:00:fe\n"}
            payload = {"owner": "test-owner", "files": {str(etc / k): v for k, v in paths.items()}}
            script = "os.umask(0o077)\n" + g.INSTALL.replace('"/etc/', '"' + str(etc) + '/')
            result = subprocess.run([sys.executable, "-c", "import os\n" + script, json.dumps(payload)], capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            for relative, expected in (("dante-dpf-services/setup.sh", 0o700),
                                       ("dante-dpf-services/frr.conf", 0o600),
                                       ("systemd/network/04-dante-dpf-services.network", 0o644)):
                self.assertEqual((etc / relative).stat().st_mode & 0o777, expected)

    def test_gateway_script_raises_bridge_before_vlan_and_preserves_native_ports(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            tools = root / "bin"
            tools.mkdir()
            sysfs = root / "sys"
            (sysfs / "svcadmin").mkdir(parents=True)
            (sysfs / "svcadmin/address").write_text(g.MAC)
            config = root / "config"
            config.mkdir()
            (config / "owner").write_text("test-owner")
            (root / "ready").touch()
            fake = tools / "fake"
            fake.write_text("#!" + sys.executable + r'''
import json, os, pathlib, sys
root = pathlib.Path(os.environ['TEST_ROOT']); statefile = root/'state.json'
state = json.loads(statefile.read_text()) if statefile.exists() else {}
name = pathlib.Path(sys.argv[0]).name; a = sys.argv[1:]
with (root/'commands.jsonl').open('a') as f: f.write(json.dumps([name]+a)+'\n')
if name == 'ip':
 if a[:2] == ['link','show']:
  sys.exit(0 if a[2].startswith('dpu') or a[2] in state else 1)
 if a[:2] == ['link','add']: state[a[2]] = False
 if a[:2] == ['link','set']:
  if a[2].startswith('dpu'): raise SystemExit('native port mutated')
  if a[2] == 'dsx-svi50100' and 'up' in a and not state.get('dsx-evpn'):
   raise SystemExit('RTNETLINK answers: Network is down')
  if 'up' in a: state[a[2]] = True
 if a[:2] == ['link','del']: state.pop(a[2],None)
 if a == ['-j','-4','route','show','table','main','default']:
  print(json.dumps([{'dev':'egress0','gateway':'10.0.2.2'}]))
if name == 'vtysh' and a == ['-c','show running-config']: print('router bgp 65000')
if name == 'nft' and a[:2] == ['list','table']: sys.exit(1)
if name == 'nft' and a == ['-f','-']: sys.stdin.read()
statefile.write_text(json.dumps(state))
''')
            fake.chmod(0o755)
            for name in ("ip", "bridge", "vtysh", "nft", "networkctl", "sysctl"):
                (tools / name).symlink_to(fake)
            script = Path(__file__).with_name("dpf_services_gateway.sh").read_text()
            script = script.replace("__CONTROLLER__", CONFIG["controller_ip"]).replace("__GATEWAY__", CONFIG["gateway_ip"]).replace("__OWNER__", "test-owner")
            script = script.replace("/sys/class/net", str(sysfs)).replace("/etc/dante-dpf-services", str(config)).replace("/run/nico-fabric-ready", str(root / "ready"))
            result = subprocess.run(["bash", "-c", script], capture_output=True, text=True,
                                    env={**os.environ, "PATH": str(tools) + os.pathsep + os.environ["PATH"], "TEST_ROOT": str(root)})
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertTrue(json.loads((root / "state.json").read_text())["dsx-svi50100"])
            self.assertTrue((config / "links-ready").exists())
            self.assertTrue((config / "nft-ready").exists())

    def test_identical_site_config_aliases_share_one_routing_profile(self):
        text = '\n'.join(f'''[fnn.routing_profiles.{name}]
route_target_imports = [{{asn=4266030000, vni=50100}}]
route_targets_on_exports = [{{asn=4266030000, vni={vni}}}]''' for name, vni in [("INTERNAL", 50200), ("EXTERNAL", 50500)])
        # Formatting, TOML key order, and unrelated site settings are irrelevant
        # to the routing contract shared by current/legacy compatibility keys.
        alias = '# legacy alias\nsite_name = "other-unrelated-setting"\n' + text.replace(
            'asn=4266030000, vni=', 'asn = 4266030000, vni = ')
        configmap = {"data": {"carbide-api-site-config.toml": text,
                              "nico-api-site-config.toml": alias,
                              "other.txt": "not a TOML config"}}
        before = copy.deepcopy(configmap)
        g.validate_profiles(configmap)
        self.assertEqual(configmap, before)
        # Required targets remain enforced even when both aliases are identical.
        bad = text.replace("vni=50100", "vni=90000")
        with self.assertRaisesRegex(ValueError, "route-target contract"):
            g.validate_profiles({"data": {"carbide-api-site-config.toml": bad,
                                           "nico-api-site-config.toml": bad}})

    def test_conflicting_or_missing_alias_profiles_fail_closed(self):
        text = '\n'.join(f'''[fnn.routing_profiles.{name}]
route_target_imports = [{{asn=4266030000, vni=50100}}]
route_targets_on_exports = [{{asn=4266030000, vni={vni}}}]''' for name, vni in [("INTERNAL", 50200), ("EXTERNAL", 50500)])
        # Each profile independently passes the required target checks. The
        # alias disagreement must still be rejected, including optional fields.
        other = text + '\ninternal = false\n'
        g.validate_profiles({"data": {"only.toml": other}})
        for data in ({"carbide-api-site-config.toml": text, "nico-api-site-config.toml": other},
                     {"carbide-api-site-config.toml": other, "nico-api-site-config.toml": text},
                     {"unrelated.toml": 'site_name="lab"'}):
            with self.subTest(keys=list(data)), self.assertRaisesRegex(ValueError, "expected one live"):
                g.validate_profiles({"data": data})

    def test_pxe_patch_preserves_artifacts_and_other_init_containers(self):
        current = pxe()
        before = copy.deepcopy(current)
        patch = g.pxe_patch(current, CONFIG)
        self.assertEqual(current, before)
        self.assertEqual(patch[0], {"op": "test", "path": "/metadata/resourceVersion", "value": "42"})
        inits = patch[1]["value"]
        self.assertEqual(inits[:-1], before["spec"]["template"]["spec"]["initContainers"])
        self.assertIn("via 192.168.49.254 dev admin src 192.168.49.201", inits[-1]["command"][2])
        current["spec"]["template"]["spec"]["initContainers"] = inits
        self.assertEqual(g.pxe_patch(current, CONFIG), [])
        inits[-1]["image"] = "unowned:changed"
        with self.assertRaisesRegex(ValueError, "refusing to overwrite"):
            g.pxe_patch(current, CONFIG)

    def test_pxe_rejects_wrong_admin_attachment_or_missing_artifacts(self):
        current = pxe()
        current["spec"]["template"]["metadata"]["annotations"]["k8s.v1.cni.cncf.io/networks"] = json.dumps([{"name": "vm-oob", "interface": "oob", "ips": ["192.168.50.201/32"]}])
        with self.assertRaisesRegex(ValueError, "admin VIP/interface"):
            g.pxe_patch(current, CONFIG)
        current = pxe()
        current["spec"]["template"]["spec"]["initContainers"] = []
        with self.assertRaisesRegex(ValueError, "artifact init"):
            g.pxe_patch(current, CONFIG)

    def test_restore_snapshot_rejects_recreated_or_modified_resources(self):
        current = pxe()
        g.validate_pxe_snapshot(current, copy.deepcopy(current))
        changed = copy.deepcopy(current)
        changed["metadata"]["uid"] = "another-deployment"
        with self.assertRaisesRegex(ValueError, "changed outside"):
            g.validate_pxe_snapshot(changed, current)
        changed = copy.deepcopy(current)
        changed["spec"]["template"]["spec"]["nodeSelector"] = {"owner": "someone-else"}
        with self.assertRaisesRegex(ValueError, "changed outside"):
            g.validate_pxe_snapshot(changed, current)
        # Kubernetes resource versions can change without an owned-field change.
        changed = copy.deepcopy(current)
        changed["metadata"]["resourceVersion"] = "99"
        g.validate_pxe_snapshot(changed, current)

    def test_interrupted_pxe_patch_recovers_only_its_exact_change(self):
        before = pxe()
        expected = copy.deepcopy(before)
        expected["spec"]["template"]["spec"]["initContainers"] = g.pxe_patch(before, CONFIG)[1]["value"]
        pending = {"before": before, "expected": expected}
        applied = {g.PXE_KEY: before, "other": {"keep": "unchanged"}}
        self.assertEqual(g.recover_pxe_update(before, applied, pending), applied)
        recovered = g.recover_pxe_update(expected, applied, pending)
        self.assertEqual(recovered[g.PXE_KEY], expected)
        self.assertEqual(recovered["other"], applied["other"])
        self.assertEqual(applied[g.PXE_KEY], before)
        changed = copy.deepcopy(expected)
        changed["spec"]["replicas"] = 17
        with self.assertRaisesRegex(ValueError, "changed outside"):
            g.recover_pxe_update(changed, applied, pending)

    def test_tor_requires_owned_identity_all_native_links_and_admin_mac(self):
        machine = {"name": g.TOR, "stack": "nico-local-dpf", "state": "running", "nics": [
            {"network_name": f"nico-local-dpf-uplink-{n}{suffix}"} for suffix in ("", "b") for n in range(1, 4)
        ] + [{"network_name": g.ADMIN, "network_id": "admin-id", "mac": g.MAC}]}
        g.validate_machine(machine, "admin-id")
        for edit in (lambda m: m.update(stack="unowned"), lambda m: m["nics"].pop(0),
                     lambda m: m["nics"][-1].update(mac="00:00:00:00:00:00"), lambda m: m.update(state="stopped")):
            candidate = copy.deepcopy(machine)
            edit(candidate)
            with self.assertRaises(ValueError):
                g.validate_machine(candidate, "admin-id")
        with self.assertRaises(ValueError):
            g.validate_machine(machine, "recreated-network")

    def test_host_occupancy_and_admin_subnet_are_checked(self):
        links = [{"ifname": "nico-vm-admin", "addr_info": [{"local": "192.168.49.250", "prefixlen": 24}]}]
        g.validate_host_addresses(links, CONFIG)
        changed = copy.deepcopy(links)
        changed[0]["addr_info"].append({"local": CONFIG["controller_ip"], "prefixlen": 24})
        with self.assertRaisesRegex(ValueError, "already assigned on the host"):
            g.validate_host_addresses(changed, CONFIG)
        changed = copy.deepcopy(links)
        changed[0]["addr_info"][0]["prefixlen"] = 16
        with self.assertRaisesRegex(ValueError, "reference admin subnet"):
            g.validate_host_addresses(changed, CONFIG)

    def test_reserved_address_occupancy_allows_only_current_controller(self):
        deployment = {"spec": {"selector": {"matchLabels": {"app": "controller"}}}}
        pod = {"metadata": {"name": "controller-1", "namespace": "launchlayer-dh", "labels": {"app": "controller"}, "annotations": {
            "k8s.v1.cni.cncf.io/network-status": json.dumps([{"ips": [CONFIG["controller_ip"]], "mac": "02:00:00:00:00:01"}])}}}
        allowed = g.occupancy([pod], [], deployment, CONFIG["controller_ip"], CONFIG["gateway_ip"])
        self.assertEqual(allowed[CONFIG["controller_ip"]], ["02:00:00:00:00:01"])
        for candidate in [None, {"spec": {"selector": {"matchLabels": {"app": "other"}}}}]:
            with self.assertRaisesRegex(ValueError, "already assigned"):
                g.occupancy([pod], [], candidate, CONFIG["controller_ip"], CONFIG["gateway_ip"])
        with self.assertRaisesRegex(ValueError, "Service"):
            g.occupancy([], [{"spec": {"loadBalancerIP": CONFIG["controller_ip"]}}], None, CONFIG["controller_ip"], CONFIG["gateway_ip"])

    def test_route_targets_come_from_validated_live_profile(self):
        text = '\n'.join(f'''[fnn.routing_profiles.{name}]
route_target_imports = [{{asn=4266030000, vni=50100}}]
route_targets_on_exports = [{{asn=4266030000, vni={vni}}}]''' for name, vni in [("INTERNAL", 50200), ("EXTERNAL", 50500)])
        g.validate_profiles({"data": {"carbide.toml": text}})
        with self.assertRaisesRegex(ValueError, "route-target contract"):
            g.validate_profiles({"data": {"carbide.toml": text.replace("vni=50100", "vni=90000")}})
        config = g.frr_config(CONFIG)
        self.assertIn("router bgp 65000\n", config)
        self.assertNotIn("router bgp 4266030000", config)
        self.assertNotIn("neighbor ", config)
        self.assertIn("route-target export 4266030000:50100", config)

    def test_controller_values_and_pxe_use_same_gateway(self):
        value = g.values(CONFIG)["baremetalInstanceController"]
        network = json.loads(value["podAnnotations"]["k8s.v1.cni.cncf.io/networks"])[0]
        self.assertEqual(network["interface"], "admin")
        self.assertEqual(network["ips"], [CONFIG["controller_ip"] + "/24"])
        self.assertIn(CONFIG["gateway_ip"], value["initContainers"][0]["command"][2])
        self.assertEqual(value["initContainers"][0]["image"], CONFIG["route_image"])

    def test_atomic_state_rejects_symlinks_and_preserves_target(self):
        with tempfile.TemporaryDirectory() as tmp:
            target = Path(tmp)/"original"
            target.write_text("keep")
            link = Path(tmp)/"state"
            link.symlink_to(target)
            with self.assertRaisesRegex(ValueError, "symlink"):
                g.atomic(link, "wrong")
            self.assertEqual(target.read_text(), "keep")
            output = Path(tmp)/"new"
            g.atomic(output, "state")
            self.assertEqual(output.read_text(), "state")
            self.assertEqual(output.stat().st_mode & 0o777, 0o600)


if __name__ == "__main__":
    unittest.main()
