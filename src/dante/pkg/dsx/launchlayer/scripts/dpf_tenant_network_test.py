#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import copy
import configparser
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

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
    def test_live_route_defaults_are_preserved_and_nondefault_edits_rejected(self):
        current = pxe()
        current["spec"]["template"]["spec"]["initContainers"] = g.pxe_patch(current, CONFIG)[1]["value"]
        route = current["spec"]["template"]["spec"]["initContainers"][-1]
        route.update(resources={}, terminationMessagePath="/dev/termination-log", terminationMessagePolicy="File")
        before = copy.deepcopy(current)
        self.assertEqual(g.pxe_patch(current, CONFIG), [])
        self.assertEqual(current, before)
        patch = g.pxe_patch(current, {**CONFIG, "route_pull_secret_name": "route-dsx"})
        self.assertEqual(len(patch), 2)
        self.assertEqual(patch[1]["path"], "/spec/template/spec/imagePullSecrets")
        self.assertEqual(current, before)
        for key, value in (("resources", {"requests": {"cpu": "1"}}),
                           ("terminationMessagePath", "/another-path"),
                           ("terminationMessagePolicy", "FallbackToLogsOnError"),
                           ("workingDir", "/unexpected")):
            changed = copy.deepcopy(before)
            changed["spec"]["template"]["spec"]["initContainers"][-1][key] = value
            with self.subTest(key=key), self.assertRaisesRegex(ValueError, "refusing to overwrite"):
                g.pxe_patch(changed, CONFIG)

    def test_route_secret_checks_both_namespaces_before_any_mutation(self):
        config = {**CONFIG, "route_pull_secret_name": "caller-pulls"}
        for results in (["kubernetes.io/dockerconfigjson"] * 2,
                        ["Opaque"], ["kubernetes.io/dockerconfigjson", "Opaque"]):
            with mock.patch.object(g, "kube", side_effect=results) as kube:
                if "Opaque" in results:
                    with self.assertRaisesRegex(ValueError, "dockerconfigjson"):
                        g.validate_pull_secret(config)
                else:
                    g.validate_pull_secret(config)
                for index, call in enumerate(kube.call_args_list):
                    self.assertEqual(call.args, ("-n", ("nico-system", "launchlayer-dh")[index], "get", "secret", "caller-pulls", "-o", "jsonpath={.type}"))
        with mock.patch.object(g, "kube", side_effect=RuntimeError("missing secret")):
            with self.assertRaisesRegex(RuntimeError, "missing secret"):
                g.validate_pull_secret(config)
        with mock.patch.object(g, "kube") as kube:
            g.validate_pull_secret(CONFIG)
            kube.assert_not_called()

    def test_pxe_pull_secret_patch_retains_private_secret_and_restore_projection(self):
        current = pxe()
        current["spec"]["template"]["spec"]["imagePullSecrets"] = [{"name": "private-existing"}]
        config = {**CONFIG, "route_pull_secret_name": "route-dsx"}
        patch = g.pxe_patch(current, config)
        self.assertEqual(patch[-1]["value"], [{"name": "private-existing"}, {"name": "route-dsx"}])
        after = copy.deepcopy(current)
        for update in patch[1:]:
            after["spec"]["template"]["spec"][update["path"].rsplit("/", 1)[1]] = update["value"]
        self.assertEqual(g.pxe_patch(after, config), [])
        recovered = g.recover_pxe_update(after, {g.PXE_KEY: current}, {"before": current, "expected": after})
        self.assertEqual(recovered[g.PXE_KEY], after)
        self.assertEqual(current["spec"]["template"]["spec"]["imagePullSecrets"], [{"name": "private-existing"}])
        # A prior route-only attachment must still gain credentials on upgrade.
        after["spec"]["template"]["spec"]["imagePullSecrets"] = [{"name": "private-existing"}]
        self.assertEqual(len(g.pxe_patch(after, config)), 2)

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

    def run_gateway_fixture(self, selected, previous, rules, marker=None, error=None,
                            reconfigure_rules=None, error_phase="preflight",
                            rule_delete_error=None, drop_rule_on_frr=False):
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
            if marker is not None: (config / "site-prefix").write_text(marker)
            (root / "rules.json").write_text(json.dumps(rules))
            if reconfigure_rules is not None:
                (root / "reconfigure-rules.json").write_text(json.dumps(reconfigure_rules))
            (root / "ready").touch()
            fake = tools / "fake"
            fake.write_text("#!" + sys.executable + r'''
import json, os, pathlib, sys
root = pathlib.Path(os.environ['TEST_ROOT']); statefile = root/'state.json'
state = json.loads(statefile.read_text()) if statefile.exists() else {}
name = pathlib.Path(sys.argv[0]).name; a = sys.argv[1:]
with (root/'commands.jsonl').open('a') as f: f.write(json.dumps([name]+a)+'\n')
if name == 'ip':
 if a == ['-j','-4','rule','show']: print((root/'rules.json').read_text())
 if a[:2] == ['rule','add']:
  rules=json.loads((root/'rules.json').read_text());rules.append({'priority':900,'src':'all','dst':a[3],'table':10050100});(root/'rules.json').write_text(json.dumps(rules))
 if a[:2] == ['rule','del']:
  if os.environ.get('RULE_DELETE_ERROR'): raise SystemExit(os.environ['RULE_DELETE_ERROR'])
  rules=json.loads((root/'rules.json').read_text());remaining=[v for v in rules if not(v.get('priority')==900 and (v.get('dst','')+('/'+str(v['dstlen']) if 'dstlen' in v else ''))==a[3] and str(v.get('table'))=='10050100')]
  if remaining == rules: raise SystemExit('RTNETLINK answers: No such file or directory')
  (root/'rules.json').write_text(json.dumps(remaining))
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
if name == 'networkctl' and a == ['reconfigure','svcadmin'] and (root/'reconfigure-rules.json').exists():
 (root/'rules.json').write_text((root/'reconfigure-rules.json').read_text())
if name == 'vtysh' and a[:1] == ['-f'] and os.environ.get('DROP_RULE_ON_FRR'):
 rules=json.loads((root/'rules.json').read_text());(root/'rules.json').write_text(json.dumps([v for v in rules if v.get('priority')!=900]))
if name == 'nft' and a[:2] == ['list','table']: sys.exit(1)
if name == 'nft' and a == ['-f','-']: (root/'nft.txt').write_text(sys.stdin.read())
statefile.write_text(json.dumps(state))
''')
            fake.chmod(0o755)
            for name in ("ip", "bridge", "vtysh", "nft", "networkctl", "sysctl"):
                (tools / name).symlink_to(fake)
            script = Path(__file__).with_name("dpf_services_gateway.sh").read_text()
            script = script.replace("__CONTROLLER__", CONFIG["controller_ip"]).replace("__GATEWAY__", CONFIG["gateway_ip"]).replace("__OWNER__", "test-owner").replace("__SITE_PREFIX__", selected).replace("__PREVIOUS_PREFIX__", previous)
            script = script.replace("/sys/class/net", str(sysfs)).replace("/etc/dante-dpf-services", str(config)).replace("/run/nico-fabric-ready", str(root / "ready"))
            result = subprocess.run(["bash", "-c", script], capture_output=True, text=True,
                                    env={**os.environ, "PATH": str(tools) + os.pathsep + os.environ["PATH"], "TEST_ROOT": str(root),
                                         "RULE_DELETE_ERROR": rule_delete_error or "", "DROP_RULE_ON_FRR": "1" if drop_rule_on_frr else ""})
            commands = [json.loads(line) for line in ((root / "commands.jsonl").read_text() if (root / "commands.jsonl").exists() else "").splitlines()]
            if error:
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(error, result.stderr)
                if error_phase == "preflight":
                    self.assertFalse(any(command[0] == "ip" and command[1] in ("link", "route", "address") for command in commands))
                if error_phase in ("preflight", "reconcile"):
                    self.assertFalse(any(command[:2] == ["ip", "rule"] for command in commands))
                    self.assertEqual(json.loads((root / "rules.json").read_text()), rules if reconfigure_rules is None else reconfigure_rules)
                    self.assertFalse((root / "nft.txt").exists())
                self.assertEqual((config / "site-prefix").read_text() if (config / "site-prefix").exists() else None, marker)
                return
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual((config / "site-prefix").read_text().strip(), selected)
            final_rules = json.loads((root / "rules.json").read_text())
            self.assertEqual([v for v in final_rules if v.get("priority") == 900], [{"priority": 900, "src": "all", "dst": selected, "table": 10050100}])
            self.assertEqual([v for v in final_rules if v.get("priority") != 900], [v for v in rules if v.get("priority") != 900])
            nft = (root / "nft.txt").read_text()
            self.assertEqual(nft.count('ip saddr ' + selected), 4)
            if previous != selected: self.assertNotIn(previous, nft)
            self.assertTrue(json.loads((root / "state.json").read_text())["dsx-svi50100"])
            self.assertTrue((config / "links-ready").exists())
            self.assertTrue((config / "nft-ready").exists())
            return commands

    def test_networkd_rule_is_scoped_to_owned_admin_link_and_selected_prefix(self):
        config = {**CONFIG, "site_prefix": "10.123.0.0/24", "gateway_script": "test-script"}
        with mock.patch.object(g, "run") as run:
            g.install_gateway(["vm"], config, "test-owner")
        files = json.loads(run.call_args_list[0].args[-1])["files"]
        self.assertEqual([p for p in files if p.startswith("/etc/systemd/network")],
                         ["/etc/systemd/network/04-dante-dpf-services.network"])
        network = configparser.ConfigParser()
        network.read_string(files["/etc/systemd/network/04-dante-dpf-services.network"])
        self.assertEqual(dict(network["Match"]), {"macaddress": g.MAC})
        self.assertEqual(dict(network["RoutingPolicyRule"]),
                         {"to": "10.123.0.0/24", "table": "10050100", "priority": "900"})
        self.assertEqual(dict(network["Network"]),
                         {"dhcp": "no", "linklocaladdressing": "no", "ipv6acceptra": "no"})

    def test_gateway_reconciles_rule_after_networkd_reconfiguration(self):
        unrelated = {"priority": 800, "src": "all", "dst": "192.0.2.0/24", "table": 42}
        old = {"priority": 900, "src": "all", "dst": g.DEFAULT_PREFIX, "table": 10050100}
        selected = {**old, "dst": "10.123.0.0/24"}
        for after in ([unrelated], [unrelated, selected]):
            with self.subTest(after=after):
                commands = self.run_gateway_fixture(selected["dst"], g.DEFAULT_PREFIX, [unrelated, old],
                                                    reconfigure_rules=after)
                self.assertFalse(any(command[:3] == ["ip", "rule", "del"] for command in commands))
                self.assertEqual(sum(command[:3] == ["ip", "rule", "add"] for command in commands),
                                 1 if len(after) == 1 else 0)

    def test_gateway_rejects_rule_conflict_appearing_during_reconfiguration(self):
        old = {"priority": 900, "src": "all", "dst": g.DEFAULT_PREFIX, "table": 10050100}
        for conflicting in ({**old, "dst": "10.99.0.0/24"}, {**old, "table": 42}):
            with self.subTest(conflicting=conflicting):
                self.run_gateway_fixture("10.123.0.0/24", g.DEFAULT_PREFIX, [old],
                                         reconfigure_rules=[conflicting], error_phase="reconcile",
                                         error="routing rule priority900")

    def test_gateway_does_not_mask_delete_failure_or_missing_final_rule(self):
        old = {"priority": 900, "src": "all", "dst": g.DEFAULT_PREFIX, "table": 10050100}
        self.run_gateway_fixture("10.123.0.0/24", g.DEFAULT_PREFIX, [old],
                                 rule_delete_error="permission denied", error_phase="apply",
                                 error="permission denied")
        self.run_gateway_fixture("10.123.0.0/24", g.DEFAULT_PREFIX, [old],
                                 drop_rule_on_frr=True, error_phase="verify",
                                 error="selected services routing rule is missing after setup")

    def test_gateway_selected_prefix_preserves_native_ports_and_unrelated_rules(self):
        unrelated = {"priority": 800, "src": "all", "dst": "192.0.2.0/24", "table": 42}
        for previous, rules, marker in (
            ("10.123.0.0/24", [unrelated], None),
            (g.DEFAULT_PREFIX, [unrelated, {"priority": 900, "src": "all", "dst": "7.243.100.0", "dstlen": 25, "table": "10050100"}], None),
            (g.DEFAULT_PREFIX, [unrelated, {"priority": 900, "src": "all", "dst": "10.123.0.0/24", "table": 10050100}], "10.123.0.0/24"),
        ):
            with self.subTest(previous=previous, marker=marker):
                self.run_gateway_fixture("10.123.0.0/24", previous, rules, marker)

    def test_gateway_conflicting_prefix_fails_before_network_mutation(self):
        for rule in (
            {"priority": 900, "src": "all", "dst": "10.99.0.0/24", "table": 10050100},
            {"priority": 900, "src": "all", "dst": g.DEFAULT_PREFIX, "table": 42},
            {"priority": 900, "src": "10.0.0.0/24", "dst": g.DEFAULT_PREFIX, "table": 10050100},
            {"priority": 900, "src": "all", "dst": g.DEFAULT_PREFIX, "table": 10050100, "fwmark": "0x1"},
        ):
            with self.subTest(rule=rule):
                self.run_gateway_fixture("10.123.0.0/24", g.DEFAULT_PREFIX, [rule], error="routing rule priority900")
        self.run_gateway_fixture("10.123.0.0/24", g.DEFAULT_PREFIX, [], "10.99.0.0/24", error="gateway site prefix differs")

    def test_site_prefix_validates_and_renders_actual_pxe_controller_commands(self):
        self.assertEqual(g.site_prefix(CONFIG), g.DEFAULT_PREFIX)
        for invalid in ("10.123.0.1/24", "fd00::/64", "10.123.0.0/99", "0.0.0.0/0", "10.123.0.0/024"):
            with self.subTest(invalid=invalid), self.assertRaises(ValueError): g.site_prefix({"site_prefix": invalid})
        c = {**CONFIG, "site_prefix": "10.123.0.0/24"}
        route = g.pxe_patch(pxe(), c)[1]["value"][-1]
        self.assertEqual(route["command"][2], "ip route replace 10.123.0.0/24 via 192.168.49.254 dev admin src 192.168.49.201 mtu 1450")
        controller = g.values(c)["baremetalInstanceController"]["initContainers"][0]
        self.assertEqual(controller["command"][2], "ip route replace 10.123.0.0/24 via 192.168.49.254 dev admin src 192.168.49.233 mtu 1450")
        self.assertEqual(set(g.values(c)), {"baremetalInstanceController"})

    def test_verification_reads_exact_selected_prefix_and_checks_six_peers(self):
        c = {**CONFIG, "site_prefix": "10.123.0.0/24"}
        routes = {"routes": {c["controller_ip"] + "/32": [{}], "192.168.49.201/32": [{}], "0.0.0.0/0": [{}]}}
        peers = {"peers": {str(i): {"state": "Established"} for i in range(6)}}
        def run(*args):
            return json.dumps(peers if "summary" in args[-1] else routes)
        with mock.patch.object(g, "run", side_effect=run), mock.patch.object(g, "kube", return_value="7.243.100.0/25 via 192.168.49.254 dev admin") as kube:
            with self.assertRaisesRegex(ValueError, "PXE return route"): g.verify(["vm"], c)
            self.assertEqual(kube.call_args.args[-1], "10.123.0.0/24")
        peers["peers"].pop("5")
        with mock.patch.object(g, "run", side_effect=run), mock.patch.object(g, "kube") as kube:
            with self.assertRaisesRegex(ValueError, "six native"): g.verify(["vm"], c)
            kube.assert_not_called()

    def test_prefix_migration_requires_complete_identity_and_exact_owned_pxe(self):
        identity = {"site_prefix": "10.123.0.0/24", "tor_id": "owned-tor", "network_id": "owned-admin", "route_image": CONFIG["route_image"]}
        old = {k: v for k, v in identity.items() if k != "site_prefix"}
        self.assertEqual(g.previous_prefix(old, identity), g.DEFAULT_PREFIX)
        self.assertEqual(g.previous_prefix(identity, identity), "10.123.0.0/24")
        for key in ("tor_id", "network_id", "route_image"):
            with self.subTest(key=key), self.assertRaisesRegex(ValueError, "identity/configuration"):
                g.previous_prefix({**old, key: "foreign"}, identity)
        current = pxe()
        current["spec"]["template"]["spec"]["initContainers"] = g.pxe_patch(current, CONFIG)[1]["value"]
        before = copy.deepcopy(current)
        c = {**CONFIG, "site_prefix": "10.123.0.0/24"}
        with self.assertRaisesRegex(ValueError, "refusing to overwrite"): g.pxe_patch(current, c)
        c["_previous_site_prefix"] = g.previous_prefix(old, identity)
        patch = g.pxe_patch(current, c)
        self.assertEqual(current, before)
        self.assertEqual(patch[1]["value"][:-1], before["spec"]["template"]["spec"]["initContainers"][:-1])
        current["spec"]["template"]["spec"]["initContainers"] = patch[1]["value"]
        self.assertEqual(g.pxe_patch(current, c), [])
        current["spec"]["template"]["spec"]["initContainers"][-1]["image"] = "foreign"
        with self.assertRaisesRegex(ValueError, "refusing to overwrite"): g.pxe_patch(current, c)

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

    def test_interrupted_first_route_patch_accepts_only_server_defaults(self):
        before = pxe()
        expected = copy.deepcopy(before)
        expected["spec"]["template"]["spec"]["initContainers"] = g.pxe_patch(before, CONFIG)[1]["value"]
        current = copy.deepcopy(expected)
        current["metadata"]["resourceVersion"] = "43"
        route = current["spec"]["template"]["spec"]["initContainers"][-1]
        route.update(resources={}, terminationMessagePath="/dev/termination-log", terminationMessagePolicy="File")
        original = copy.deepcopy(current)
        applied = {g.PXE_KEY: before}
        recovered = g.recover_pxe_update(current, applied, {"before": before, "expected": expected})
        self.assertEqual(recovered[g.PXE_KEY], original)
        self.assertEqual(current, original)
        self.assertEqual(applied[g.PXE_KEY], before)
        for key, value in (("terminationMessagePolicy", "FallbackToLogsOnError"),
                           ("resources", {"limits": {"memory": "1Gi"}})):
            changed = copy.deepcopy(current)
            changed["spec"]["template"]["spec"]["initContainers"][-1][key] = value
            with self.assertRaisesRegex(ValueError, "changed outside"):
                g.recover_pxe_update(changed, applied, {"before": before, "expected": expected})
        changed = copy.deepcopy(current)
        changed["spec"]["template"]["spec"]["initContainers"][0]["resources"] = {}
        with self.assertRaisesRegex(ValueError, "changed outside"):
            g.recover_pxe_update(changed, applied, {"before": before, "expected": expected})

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
