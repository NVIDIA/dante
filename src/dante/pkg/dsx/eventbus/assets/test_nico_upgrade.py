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

import yaml

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("upgrade", Path(__file__).with_name("nico-upgrade.py"))
upgrade = importlib.util.module_from_spec(spec)
spec.loader.exec_module(upgrade)


def deployment(name, release="nico", strategy=None):
    return {
        "apiVersion": "apps/v1", "kind": "Deployment",
        "metadata": {"name": name, "namespace": "nico-system", "uid": name + "-uid",
                     "labels": {"app.kubernetes.io/managed-by": "Helm"},
                     "annotations": {"meta.helm.sh/release-name": release, "meta.helm.sh/release-namespace": "nico-system"}},
        "spec": {"strategy": strategy or {"type": "Recreate"},
                 "template": {"spec": {"initContainers": [{"name": "artifacts", "image": "example/artifacts:v1"}],
                                       "containers": [{"name": name, "image": "example/runtime:v1"}]}}},
    }


class UpgradeTests(unittest.TestCase):
    def test_preserves_only_owned_existing_strategies(self):
        live = deployment("nico-pxe")
        foreign = deployment("another-release", "another")
        state = upgrade.snapshot([live], [live, foreign], "nico", "nico-system", 4)
        rendered = copy.deepcopy(live)
        rendered["spec"]["strategy"] = {"type": "RollingUpdate", "rollingUpdate": {"maxSurge": "25%"}}
        rendered["spec"]["template"]["spec"]["containers"][0]["image"] = "example/runtime:v2"
        new = deployment("new-deployment", strategy={"type": "RollingUpdate"})
        other_namespace = copy.deepcopy(live)
        other_namespace["metadata"]["namespace"] = "another-namespace"
        configmap = {"apiVersion": "v1", "kind": "ConfigMap", "data": {"keep": "value"}}
        docs = [rendered, new, foreign, other_namespace, configmap]
        result = upgrade.render(docs, state, lambda name: live)
        expected = copy.deepcopy(docs)
        expected[0]["spec"]["strategy"] = {"type": "Recreate"}
        self.assertEqual(result, expected)
        self.assertEqual(docs[0]["spec"]["strategy"]["type"], "RollingUpdate")

    def test_guards_changed_ownership_uid_and_strategy(self):
        live = deployment("nico-pxe")
        state = upgrade.snapshot([live], [live], "nico", "nico-system", 4)
        changes = [lambda x: x["metadata"].update(uid="replacement"),
                   lambda x: x["metadata"]["annotations"].update({"meta.helm.sh/release-name": "other"}),
                   lambda x: x["spec"].update(strategy={"type": "RollingUpdate"})]
        for change in changes:
            with self.subTest(change=change):
                changed = copy.deepcopy(live)
                change(changed)
                with self.assertRaises(upgrade.GuardError):
                    upgrade.render([live], state, lambda name: changed)

    def test_snapshot_rejects_foreign_ownership_for_release_member(self):
        live = deployment("nico-pxe", "other")
        with self.assertRaises(upgrade.GuardError):
            upgrade.snapshot([live], [live], "nico", "nico-system", 4)

    def test_merges_effective_environment_without_dropping_credentials(self):
        keep = [{"name": "LOG_LEVEL", "value": "info"},
                {"name": "CARBIDE_REDFISH_CREDENTIALS", "valueFrom": {"secretKeyRef": {"name": "redfish", "key": "credentials"}}}]
        values = {"nico-api": {"unrelated": "preserved-by-helm", "extraEnv": keep + [{"name": "CARBIDE_CREDENTIALS_ENV_ENABLED", "value": "false"}]}}
        before = copy.deepcopy(values)
        merged = upgrade.merge_values(values, "eventbus-config", "eventbus-secret")
        env = merged["nico-api"]["extraEnv"]
        self.assertEqual(env[:2], keep)
        self.assertEqual(env[2], {"name": "CARBIDE_CREDENTIALS_ENV_ENABLED", "value": "true"})
        self.assertEqual(env[3]["valueFrom"]["secretKeyRef"]["name"], "eventbus-secret")
        self.assertEqual(values, before)
        self.assertEqual(upgrade.merge_values(merged, "eventbus-config", "eventbus-secret"), merged)

    def test_carries_live_site_toml_only_when_present(self):
        toml = '[dpf.deployments.bf3]\nbfb_url = "http://nico-pxe/disk.bfb"\nsite_fabric_prefixes = ["10.124.0.0/24"]\n'
        merged = upgrade.merge_values({}, "config", "secret", toml)
        self.assertEqual(merged["nico-api"]["siteConfig"], {"nicoApiSiteConfig": toml})
        self.assertNotIn("siteConfig", upgrade.merge_values({}, "config", "secret", "  \n")["nico-api"])
        self.assertNotIn("siteConfig", upgrade.merge_values({}, "config", "secret")["nico-api"])

    def test_rejects_ambiguous_environment(self):
        for env in ({}, {"name": "bad"}, [{"value": "bad"}], [{"name": "X"}, {"name": "X"}]):
            with self.subTest(env=env), self.assertRaises(upgrade.GuardError):
                upgrade.merge_values({"nico-api": {"extraEnv": env}}, "config", "secret")

    def test_actual_upgrade_shell_uses_renderer_and_preserves_values(self):
        self.run_shell()

    def test_actual_upgrade_shell_fails_before_apply_when_guard_changes(self):
        self.run_shell("uid")
        self.run_shell("revision")

    def run_shell(self, conflict=""):
        script = Path(os.environ["DANTE_TEST_WIRE_SCRIPT"])
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            live = deployment("nico-pxe")
            values = {"nico-api": {"extraEnv": [{"name": "CREDENTIAL_PROVIDER_CONFIG", "valueFrom": {"secretKeyRef": {"name": "provider", "key": "config"}}}]}}
            (root / "live.json").write_text(json.dumps(live))
            (root / "values.json").write_text(json.dumps(values))
            rendered = copy.deepcopy(live)
            rendered["spec"]["strategy"] = {"type": "RollingUpdate", "rollingUpdate": {"maxSurge": "25%"}}
            (root / "rendered.yaml").write_text(yaml.safe_dump_all([rendered, deployment("new")]))
            cli = root / "cli.py"
            cli.write_text("#!" + sys.executable + "\n" + FAKE_CLI)
            cli.chmod(0o700)
            for name in ("helm", "microk8s"):
                (root / name).symlink_to(cli)
            env = dict(os.environ, PATH=str(root) + os.pathsep + os.environ["PATH"], DANTE_TEST_DIR=str(root),
                       DANTE_TEST_CONFLICT=conflict, DANTE_NICO_RELEASE="nico", DANTE_NICO_NAMESPACE="nico-system",
                       DANTE_NICO_EVENT_BUS_SECRET_NAME="eventbus-secret")
            result = subprocess.run(["bash", "-euo", "pipefail", "-c", 'release=nico; ns=nico-system; chart=chart; timeout=60; config=eventbus; source "$1"', "test", str(script)],
                                    env=env, capture_output=True, text=True)
            if conflict:
                self.assertNotEqual(result.returncode, 0)
                self.assertFalse((root / "applied.yaml").exists())
                return
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            docs = list(yaml.safe_load_all((root / "applied.yaml").read_text()))
            self.assertEqual(docs[0]["spec"]["strategy"], live["spec"]["strategy"])
            self.assertEqual(docs[0]["spec"]["template"], rendered["spec"]["template"])
            self.assertEqual(docs[1], deployment("new"))
            overlay = json.loads((root / "overlay.json").read_text())
            self.assertEqual(overlay["nico-api"]["extraEnv"][0], values["nico-api"]["extraEnv"][0])
            self.assertEqual(len(overlay["nico-api"]["extraEnv"]), 3)
            self.assertFalse(Path((root / "work-path").read_text()).exists(), "private temporary values must be removed")


FAKE_CLI = r'''
import json,os,pathlib,subprocess,sys
root=pathlib.Path(os.environ['DANTE_TEST_DIR']); args=sys.argv[1:]; tool=pathlib.Path(sys.argv[0]).name
live=json.loads((root/'live.json').read_text())
if tool=='helm':
 if args[0]=='status':
  conflict=os.environ['DANTE_TEST_CONFLICT']=='revision' and (root/'render-started').exists()
  print(json.dumps({'version':5 if conflict else 4}))
 elif args[:2]==['get','values']:
  assert '--all' in args
  print((root/'values.json').read_text())
 elif args[:2]==['get','manifest']:
  print(json.dumps(live))
 elif args[0]=='upgrade':
  assert '--reuse-values' in args and '--post-renderer' in args
  overlay=pathlib.Path(args[args.index('-f')+1]); assert overlay.stat().st_mode & 0o777==0o600
  (root/'overlay.json').write_text(overlay.read_text()); (root/'work-path').write_text(str(overlay.parent))
  (root/'render-started').touch()
  renderer=args[args.index('--post-renderer')+1]
  result=subprocess.run([renderer],input=(root/'rendered.yaml').read_text(),text=True,capture_output=True)
  if result.returncode: sys.stderr.write(result.stderr); sys.exit(result.returncode)
  (root/'applied.yaml').write_text(result.stdout)
 else: raise AssertionError(args)
elif tool=='microk8s':
 if 'deployments' in args: print(json.dumps({'items':[live]}))
 elif 'deployment' in args:
  if os.environ['DANTE_TEST_CONFLICT']=='uid': live['metadata']['uid']='changed'
  print(json.dumps(live))
 else: raise AssertionError(args)
else: raise AssertionError(tool)
'''


if __name__ == "__main__":
    unittest.main()
