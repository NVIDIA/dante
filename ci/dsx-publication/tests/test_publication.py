#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise workspace preparation and job lifecycle without Docker or network."""

import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import textwrap
import unittest

import yaml

from test_prepare_publisher import CACHE_SOURCE, CATALOG_SOURCE, SUPPORTED_SOURCE


SCRIPTS = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("prepare_workspace", SCRIPTS / "prepare-workspace.py")
prepare_workspace = importlib.util.module_from_spec(spec)
spec.loader.exec_module(prepare_workspace)


def stage_pxe_tooling(repository):
    # The adapter reads its current renderer/helper from the workflow checkout,
    # independently of the historical publisher selected by source_ref.
    for relative in ("src/dante/pkg/dsx/nico_lab/pxe_build.go",
                     "src/dante/pkg/dsx/nico_lab/assets/pxe/prepare-builder.py",
                     "src/dante/pkg/dsx/buildhost/assets/cargo-cache.py",
                     "src/dante/pkg/dsx/buildhost/assets/docker-cargo-cache.py"):
        output = repository / relative
        output.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(SCRIPTS.parents[1] / relative, output)


def template(mode):
    registry = "image_registry" if mode == "images" else "chart_registry"
    return textwrap.dedent(f"""\
        global:
          environment: noop
          exec_mode: standard
          block_on_exit: always
          visualizer: {{enabled: true, host: 127.0.0.1, port: 8888}}
          {registry}: {{repository: original.example/team}}
        tasks:
          publish-dsx-{mode}:
            work_dir: /var/tmp/dante-dsx-{mode}
            sources:
              nico: {{repository: https://example.test/nico.git, revision: pinned-source}}
        workflows:
          {mode}-inventory-all:
            - name: publish-dsx-{mode}
              config: {{inventory_only: true, work_dir: /var/tmp/dante-dsx-{mode}/base}}
            - name: publish-dsx-{mode}
              config: &ci
                inventory_only: true
                work_dir: /var/tmp/dante-dsx-{mode}/ci-nico
                sources:
                  nico: {{repository: https://example.test/ci.git, revision: pinned-ci}}
            - name: publish-dsx-{mode}
              config: {{inventory_only: true, work_dir: /var/tmp/dante-dsx-{mode}/rms-release}}
          {mode}-inventory:
            - name: publish-dsx-{mode}
              config: *ci
          {mode}-publish:
            - name: publish-dsx-{mode}
              config:
                <<: *ci
                inventory_only: false
    """)


class PublicationTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="dante-publication-test-")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name).resolve()
        self.source = self.root / "publisher"
        for mode in ("images", "charts"):
            path = self.source / "docs/examples/dsx" / mode / "dante.yaml"
            path.parent.mkdir(parents=True)
            path.write_text(template(mode))
            command = self.source / "src/dante/scripts" / f"publish_dsx_{mode}" / "main.go"
            command.parent.mkdir(parents=True)
            command.write_text("package main\n")
        # Exercise the real publisher overlay rather than bypassing the
        # source-version checks in the job lifecycle tests.
        for relative, content in (("nico_lab/client.go", SUPPORTED_SOURCE),
                                  ("nico_lab/pxe_build.go", (SCRIPTS / "tests/fixtures/pxe-build-3eb.go").read_text()),
                                  ("imagecatalog/client.go", CATALOG_SOURCE),
                                  ("imagecache/local.go", CACHE_SOURCE),
                                  ("nico_vm/bmc_image_identity.go", "package nico_vm\nconst BMCImageCacheIdentityVersion = 1\n")):
            client = self.source / "src/dante/pkg/dsx" / relative
            client.parent.mkdir(parents=True, exist_ok=True)
            client.write_text(content)

    def test_all_image_profile_directories_and_pins_survive_relocation(self):
        before = yaml.safe_load(template("images"))
        run_dir = self.root / "run with spaces"
        path = prepare_workspace.prepare("images", self.source, run_dir, "images-inventory-all",
                                         "nvcr.io/test/images", builder="job-builder")
        config = yaml.safe_load(path.read_text())
        task = config["tasks"]["publish-dsx-images"]
        self.assertEqual(task["work_dir"], str(run_dir / "build"))
        self.assertEqual(task["dante_source_path"], str(self.source))
        self.assertEqual(task["builder_name"], "job-builder")
        self.assertTrue(task["reuse_builder"])
        self.assertEqual(task["packaging_builder_name"], "default")
        self.assertEqual(task["platform"], "linux/arm64")
        for suffix, invocation in zip(("base", "ci-nico", "rms-release"),
                                      config["workflows"]["images-inventory-all"]):
            self.assertEqual(invocation["config"]["work_dir"], str(run_dir / "build" / suffix))
        self.assertFalse(config["workflows"]["images-publish"][0]["config"]["inventory_only"])
        self.assertEqual(config["workflows"]["images-publish"][0]["config"]["sources"],
                         before["workflows"]["images-publish"][0]["config"]["sources"])
        self.assertEqual(task["sources"], before["tasks"]["publish-dsx-images"]["sources"])
        before["global"]["image_registry"]["repository"] = "nvcr.io/test/images"
        self.assertEqual(config["global"], before["global"])
        self.assertEqual((self.source / "docs/examples/dsx/images/dante.yaml").read_text(), template("images"))

    def test_chart_relocation_preserves_runtime_policy_and_source_selection(self):
        run_dir = self.root / "charts"
        path = prepare_workspace.prepare("charts", self.source, run_dir, "charts-publish",
                                         "oci://nvcr.io/test/charts")
        config = yaml.safe_load(path.read_text())
        before = yaml.safe_load(template("charts"))
        before["global"]["chart_registry"]["repository"] = "oci://nvcr.io/test/charts"
        self.assertEqual(config["global"], before["global"])
        task = config["tasks"]["publish-dsx-charts"]
        self.assertEqual(task["work_dir"], str(run_dir / "build"))
        self.assertEqual(task["sources"], before["tasks"]["publish-dsx-charts"]["sources"])
        for workflow in config["workflows"].values():
            for invocation in workflow:
                self.assertTrue(invocation["config"]["work_dir"].startswith(str(run_dir / "build") + "/"))
        self.assertNotIn("builder_name", task)

    def test_unavailable_workflow_fails_before_writing_workspace(self):
        destination = self.root / "invalid"
        with self.assertRaisesRegex(ValueError, "does not define workflow"):
            prepare_workspace.prepare("images", self.source, destination, "images-unknown", "nvcr.io/test/images")
        self.assertFalse(destination.exists())

    def test_partial_image_selection_intersects_and_keeps_source_profiles(self):
        template_path = self.source / "docs/examples/dsx/images/dante.yaml"
        template_path.write_text((SCRIPTS.parents[1] / "docs/examples/dsx/images/dante.yaml").read_text())
        original = yaml.safe_load(template_path.read_text())
        for groups, expected in (
            ("launch-layer", [("base", ["launch-layer"])]),
            ("nico,vm-support", [("base", ["nico", "vm-support"]), ("ci-nico", ["nico", "vm-support"])]),
            ("simulators,rms-tests", [("base", ["simulators", "rms-tests"]), ("rms-release", ["simulators"])]),
            ("launch-layer,simulators", [("base", ["launch-layer", "simulators"]), ("rms-release", ["simulators"])]),
        ):
            with self.subTest(groups=groups):
                destination = self.root / groups
                path = prepare_workspace.prepare("images", self.source, destination, "images-publish-all",
                                                 "nvcr.io/test/images", groups=groups)
                config = yaml.safe_load(path.read_text())
                steps = config["workflows"]["images-publish-all"]
                self.assertEqual([(Path(step["config"]["work_dir"]).name, step["config"]["groups"])
                                  for step in steps], expected)
                self.assertEqual(config["tasks"]["publish-dsx-images"]["sources"],
                                 original["tasks"]["publish-dsx-images"]["sources"])
                for step in steps:
                    name = Path(step["config"]["work_dir"]).name
                    previous = next(item for item in original["workflows"]["images-publish-all"]
                                    if Path(item["config"]["work_dir"]).name == name)
                    self.assertEqual(step["config"].get("sources"), previous["config"].get("sources"))

    def test_partial_chart_selection_does_not_select_unrelated_groups(self):
        path = self.source / "docs/examples/dsx/charts/dante.yaml"
        path.write_text((SCRIPTS.parents[1] / "docs/examples/dsx/charts/dante.yaml").read_text())
        prepared = prepare_workspace.prepare("charts", self.source, self.root / "selected-charts", "charts-inventory",
                                             "oci://nvcr.io/test/charts", groups="launch-layer,vmaas")
        selected = yaml.safe_load(prepared.read_text())["workflows"]["charts-inventory"]
        self.assertEqual(selected[0]["config"]["groups"], ["launch-layer", "vmaas"])

    def test_unknown_duplicate_and_empty_intersection_groups_fail_without_workspace(self):
        for groups in ("vmaas", "launch-layer,", "nico,nico", "unknown"):
            with self.subTest(groups=groups), self.assertRaises(ValueError):
                prepare_workspace.prepare("images", self.source, self.root / "invalid-groups", "images-publish",
                                          "nvcr.io/test/images", groups=groups)
        self.assertFalse((self.root / "invalid-groups").exists())
        config = {"tasks": {"publish-dsx-images": {"groups": ["nico"]}},
                  "workflows": {"selected": ["publish-dsx-images"]}}
        with self.assertRaisesRegex(ValueError, "no source profiles"):
            prepare_workspace.select_groups(config, "images", "selected", "launch-layer")

    def make_mocks(self):
        self.mock_bin = self.root / "mock-bin"
        self.mock_bin.mkdir()
        self.log = self.root / "commands.jsonl"
        publisher = self.root / "mock-publisher.py"
        publisher.write_text(self.python_script("""
            import json, os, pathlib, stat, subprocess, sys
            keys = ('DSX_NVCR_KEY', 'DSX_BUILD_SSH_KEY', 'NGC_PERSONAL_API_KEY',
                    'NGC_LAUNCHLAYER_API_KEY', 'NGC_EXCHANGE_API_KEY')
            with open(os.environ['DSX_TEST_LOG'], 'a') as stream:
                stream.write(json.dumps({'tool': 'publish', 'credentials': {k: bool(os.getenv(k)) for k in keys}}) + '\\n')
            root = pathlib.Path(sys.argv[sys.argv.index('--workspace') + 1])
            if os.environ.get('DSX_TEST_CHECK_SSH') == '1':
                subprocess.run(['ssh', 'git@source.example', "git-upload-pack 'project.git'"], check=True)
            if os.environ.get('DSX_TEST_CHECK_HELM') == '1':
                # Source builds deliberately replace Docker's NVCR credentials
                # for public bases. Helm must retain its separate private store.
                anonymous = root / 'auth/anonymous-docker'
                anonymous.mkdir()
                (anonymous / 'config.json').write_text('{"auths":{"nvcr.io":{}}}')
                subprocess.run(['helm', 'pull', 'oci://nvcr.io/test/images/nico-dhcp-server',
                                '--version', '0.1.0'],
                               env=dict(os.environ, DOCKER_CONFIG=str(anonymous)), check=True)
            output = root / 'build/profile'
            output.mkdir(parents=True)
            build_input = output / 'source.txt'
            build_input.write_text('source copied into a container build')
            permissions = {name: stat.S_IMODE(path.stat().st_mode) for name, path in {
                'input': build_input, 'build_directory': output, 'workspace': root, 'auth': root / 'auth',
            }.items()}
            (root / 'reports/permissions.json').write_text(json.dumps(permissions))
            (output / 'publication.json').write_text('{"result":"report"}')
            (root / 'reports/publication.json').write_text('{"result":"batch"}')
            sys.exit(int(os.environ.get('DSX_TEST_PUBLISH_EXIT', '0')))
        """))
        publisher.chmod(0o700)
        common = self.python_script("""
            import base64, json, os, pathlib, shutil, sys
            tool = pathlib.Path(sys.argv[0]).name
            args = sys.argv[1:]
            keys = ('DSX_NVCR_KEY', 'DSX_BUILD_SSH_KEY', 'DSX_BUILD_KNOWN_HOSTS',
                    'NGC_PERSONAL_API_KEY', 'NGC_LAUNCHLAYER_API_KEY', 'NGC_EXCHANGE_API_KEY')
            event = {'tool': tool, 'args': args, 'credentials': {k: bool(os.getenv(k)) for k in keys}}
            login = ((tool == 'docker' and args[:1] == ['login']) or
                     (tool == 'helm' and args[:2] == ['registry', 'login']))
            if login:
                key = sys.stdin.read().strip()
                event['key_received'] = key == 'test-ngc-key'
                if '--password-stdin' not in args or not event['key_received']:
                    sys.exit('Registry login did not receive its key through stdin')
                if tool != 'helm' or not os.environ.get('DSX_TEST_HELM_LOGIN_EXIT'):
                    target = (pathlib.Path(os.environ['DOCKER_CONFIG']) / 'config.json' if tool == 'docker'
                              else pathlib.Path(os.environ['HELM_REGISTRY_CONFIG']))
                    target.write_text(json.dumps({'auths': {'nvcr.io': {
                        'auth': base64.b64encode(('$oauthtoken:' + key).encode()).decode()}}}))
                    target.chmod(0o600)
            if tool == 'helm' and args[:1] == ['pull']:
                helm = pathlib.Path(os.environ['HELM_REGISTRY_CONFIG'])
                auth = json.loads(helm.read_text()).get('auths', {}).get('nvcr.io', {}) if helm.is_file() else {}
                event['helm_authenticated'] = base64.b64decode(auth.get('auth', '')).decode() == '$oauthtoken:test-ngc-key'
                docker = pathlib.Path(os.environ['DOCKER_CONFIG']) / 'config.json'
                event['docker_anonymous'] = json.loads(docker.read_text())['auths']['nvcr.io'] == {}
            if tool == 'ssh-add':
                event['key_received'] = bool(sys.stdin.read().strip())
            if tool == 'ssh':
                event['config'] = pathlib.Path(args[args.index('-F') + 1]).read_text()
            with open(os.environ['DSX_TEST_LOG'], 'a') as stream:
                stream.write(json.dumps(event) + '\\n')
            if tool == 'git':
                print('a' * 40)
            elif tool == 'go':
                shutil.copyfile(os.environ['DSX_TEST_PUBLISHER'], args[args.index('-o') + 1])
                pathlib.Path(args[args.index('-o') + 1]).chmod(0o700)
            elif tool == 'ssh-agent' and args == ['-s']:
                print('SSH_AUTH_SOCK=/tmp/mock-dante-agent; export SSH_AUTH_SOCK; SSH_AGENT_PID=12345; export SSH_AGENT_PID;')
            elif tool == 'helm' and login:
                sys.exit(int(os.environ.get('DSX_TEST_HELM_LOGIN_EXIT', '0')))
            elif tool == 'helm' and args[:1] == ['pull']:
                if not event['helm_authenticated'] or not event['docker_anonymous']:
                    sys.exit('Private Helm authentication did not survive anonymous Docker configuration')
            elif tool == 'docker' and not login and args[:2] != ['buildx', 'rm']:
                sys.exit('Unexpected Docker operation in inventory/chart test')
        """)
        for command in ("git", "go", "docker", "helm", "builder", "ssh", "ssh-agent", "ssh-add"):
            path = self.mock_bin / command
            path.write_text(common)
            path.chmod(0o700)
        python = self.mock_bin / "python3"
        python.write_text(self.python_script("""
            import os, sys
            os.execv(sys.executable, [sys.executable, *sys.argv[1:]])
        """))
        python.chmod(0o700)
        runner_temp = self.root / "runner-temp"
        runner_temp.mkdir()
        inherited_auth = self.root / "existing-auth"
        inherited_auth.mkdir()
        (inherited_auth / "config.json").write_text("existing runner credentials")
        env = os.environ.copy()
        env.update(PATH=str(self.mock_bin) + os.pathsep + env["PATH"], RUNNER_TEMP=str(runner_temp),
                   GITHUB_RUN_ID="123", GITHUB_RUN_ATTEMPT="2", DSX_TEST_LOG=str(self.log),
                   DSX_TEST_PUBLISHER=str(publisher), DSX_REPOSITORY="nvcr.io/test/images",
                   DSX_NVCR_KEY="test-ngc-key", DSX_BUILD_SSH_KEY="test-source-key",
                   DSX_BUILD_KNOWN_HOSTS="worker.example ssh-ed25519 test-host-key",
                   NGC_LAUNCHLAYER_API_KEY="test-launchlayer-key", NGC_EXCHANGE_API_KEY="test-exchange-key",
                   DOCKER_CONFIG=str(inherited_auth), HELM_REGISTRY_CONFIG=str(inherited_auth / "helm.json"))
        return env

    @staticmethod
    def python_script(body):
        return f"#!{sys.executable}\n" + textwrap.dedent(body).lstrip()

    def run_job(self, mode, workflow, stub_builder=False, **overrides):
        env = self.make_mocks()
        env.update(DSX_WORKFLOW=workflow, **overrides)
        scripts = SCRIPTS
        if stub_builder:
            scripts = self.root / "job-tooling/ci/dsx-publication"
            scripts.mkdir(parents=True)
            stage_pxe_tooling(scripts.parents[1])
            for name in ("run-publication.sh", "prepare-workspace.py", "prepare-publisher.py", "buck2", "docker-native-cache.py",
                         "docker-cargo-cache.py", "registry-retry.py", "helm-ngc-retry.sh", "source-ssh.py"):
                shutil.copyfile(SCRIPTS / name, scripts / name)
            (scripts / "prepare-builder.sh").write_text(
                'prepare_vm_binary() { [[ ${DSX_TEST_FORBID_VM:-false} != true ]]; }\n'
                'prepare_builder() { builder "$@"; builder_created=true; }\n')
            native = self.root / "native-images.json"
            native.write_text(json.dumps({"version": 1, "complete": True, "publisher_commit": "a" * 40,
                                          "workflow": workflow, "repository": env["DSX_REPOSITORY"], "images": []}))
            env["DSX_NATIVE_IMAGES"] = str(native)
        result = subprocess.run(["bash", str(scripts / "run-publication.sh"), mode, str(self.source)],
                                env=env, text=True, capture_output=True, timeout=30, umask=0o022)
        for value in ("test-ngc-key", "test-source-key", "test-launchlayer-key", "test-exchange-key"):
            self.assertNotIn(value, result.stdout + result.stderr)
            self.assertNotIn(value, self.log.read_text())
        events = [json.loads(line) for line in self.log.read_text().splitlines()]
        root = Path(env["RUNNER_TEMP"]) / "dante-publication-123-2"
        self.assertFalse((root / "auth").exists(), result.stderr)
        self.assertFalse((root / "build").exists(), result.stderr)
        self.assertEqual((self.root / "existing-auth/config.json").read_text(), "existing runner credentials")
        for event in events:
            if event["tool"] != "publish":
                self.assertFalse(any(event["credentials"].values()), event)
        return result, events, root

    def test_image_inventory_needs_no_builder_or_registry_credentials(self):
        result, events, root = self.run_job("images", "images-inventory-all", DSX_NVCR_KEY="")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertNotIn("docker", [event["tool"] for event in events])
        self.assertNotIn("helm", [event["tool"] for event in events])
        publisher = next(event for event in events if event["tool"] == "publish")
        self.assertFalse(any(publisher["credentials"].values()))
        self.assertEqual(json.loads((root / "reports/profile-01.json").read_text()), {"result": "report"})
        self.assertEqual(json.loads((root / "reports/source.json").read_text())["publisher_commit"], "a" * 40)
        build = next(event for event in events if event["tool"] == "go")
        overlay = Path(build["args"][build["args"].index("-overlay") + 1])
        self.assertTrue(json.loads(overlay.read_text())["Replace"])
        adapter = json.loads((root / "reports/publisher-adapter.json").read_text())
        self.assertEqual(adapter["publisher_commit"], "a" * 40)
        self.assertTrue(adapter["complete"])

    def test_partial_launch_layer_skips_native_metadata_and_vm_setup(self):
        path = self.source / "docs/examples/dsx/images/dante.yaml"
        config = yaml.safe_load(path.read_text())
        config["workflows"]["images-publish-all"] = config["workflows"]["images-publish"]
        path.write_text(yaml.safe_dump(config))
        result, _, root = self.run_job("images", "images-publish-all", stub_builder=True,
                                      DSX_IMAGE_GROUPS="launch-layer", DSX_BUILD_VM_IMAGES="false",
                                      DSX_BUILD_NATIVE="false", DSX_TEST_FORBID_VM="true")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse((root / "bin/docker").exists())
        selected = yaml.safe_load((root / "dante.yaml").read_text())["workflows"]["images-publish-all"]
        self.assertEqual(selected[0]["config"]["groups"], ["launch-layer"])

    def test_source_ssh_wrapper_preserves_strict_scoped_trust(self):
        result, events, root = self.run_job("images", "images-inventory-all", DSX_TEST_CHECK_SSH="1")
        self.assertEqual(result.returncode, 0, result.stderr)
        ssh = next(event for event in events if event["tool"] == "ssh")
        self.assertEqual(ssh["args"], ["-F", str(root / "auth/ssh-config"),
                                       "git@source.example", "git-upload-pack 'project.git'"])
        self.assertIn("StrictHostKeyChecking yes", ssh["config"])
        self.assertIn("BatchMode yes", ssh["config"])
        self.assertIn(str(root / "auth/known_hosts"), ssh["config"])

    def test_chart_keys_are_scoped_and_cleanup_preserves_failure_status(self):
        result, events, root = self.run_job("charts", "charts-publish", DSX_TEST_PUBLISH_EXIT="19")
        self.assertEqual(result.returncode, 19, result.stderr)
        publisher = next(event for event in events if event["tool"] == "publish")
        self.assertEqual(publisher["credentials"], {
            "DSX_NVCR_KEY": False, "DSX_BUILD_SSH_KEY": False, "NGC_PERSONAL_API_KEY": True,
            "NGC_LAUNCHLAYER_API_KEY": True, "NGC_EXCHANGE_API_KEY": True,
        })
        self.assertTrue((root / "reports/profile-01.json").exists())
        self.assertTrue(any(event["tool"] == "ssh-agent" and event["args"] == ["-k"] for event in events))

    def test_build_inputs_remain_readable_while_authentication_is_private(self):
        result, _, root = self.run_job("images", "images-inventory-all", DSX_NVCR_KEY="")
        self.assertEqual(result.returncode, 0, result.stderr)
        permissions = json.loads((root / "reports/permissions.json").read_text())
        self.assertEqual(permissions, {
            "input": 0o644, "build_directory": 0o755, "workspace": 0o755, "auth": 0o700,
        })

    def test_missing_image_push_key_fails_before_registry_or_builder_mutation(self):
        result, events, _ = self.run_job("images", "images-publish", DSX_NVCR_KEY="")
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertIn("DSX_NVCR_KEY", result.stderr)
        self.assertNotIn("docker", [event["tool"] for event in events])
        self.assertNotIn("publish", [event["tool"] for event in events])

    def test_image_publication_keeps_helm_authenticated_during_anonymous_docker_builds(self):
        result, events, _ = self.run_job("images", "images-publish", stub_builder=True, DSX_TEST_CHECK_HELM="1")
        self.assertEqual(result.returncode, 0, result.stderr)
        logins = [event for event in events if event["tool"] in ("docker", "helm") and "login" in event["args"]]
        self.assertEqual([(event["tool"], event["args"], event["key_received"]) for event in logins], [
            ("docker", ["login", "nvcr.io", "--username", "$oauthtoken", "--password-stdin"], True),
            ("helm", ["registry", "login", "nvcr.io", "--username", "$oauthtoken", "--password-stdin"], True),
        ])
        self.assertLess(events.index(logins[1]), next(index for index, event in enumerate(events) if event["tool"] == "builder"))
        publisher = next(event for event in events if event["tool"] == "publish")
        self.assertFalse(any(publisher["credentials"].values()))
        pull = next(event for event in events if event["tool"] == "helm" and event["args"][0] == "pull")
        self.assertTrue(pull["helm_authenticated"])
        self.assertTrue(pull["docker_anonymous"])

    def test_failed_helm_login_aborts_before_builder_or_image_publication(self):
        result, events, _ = self.run_job("images", "images-publish", stub_builder=True, DSX_TEST_HELM_LOGIN_EXIT="17")
        self.assertEqual(result.returncode, 17, result.stderr)
        self.assertNotIn("builder", [event["tool"] for event in events])
        self.assertNotIn("publish", [event["tool"] for event in events])
        helm = next(event for event in events if event["tool"] == "helm")
        self.assertTrue(helm["key_received"])

if __name__ == "__main__":
    unittest.main()
