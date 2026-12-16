#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Check generated DPF topology, local paths, and refresh behavior without networking."""
import importlib.util
import os
import re
import shlex
import subprocess
from pathlib import Path
import tempfile
import unittest
import yaml
SPEC=importlib.util.spec_from_file_location("generator",Path(__file__).with_name("generate_workspace.py"))
generator=importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(generator)
REPO=Path(__file__).resolve().parents[5]
class DPFWorkspaceTests(unittest.TestCase):
    def generate(self, output, **options):
        generator.generate_workspace(repo_root=REPO,output=output,workspace_name="dpf-test",
            visualizer_port=8889,openapi_port=8092,kubernetes_proxy_port=18002,
            target_host="spark3",remote_user="dt-admin",repository="https://example.invalid/nico.git",
            revision=options.get("revision", "a"*40),git_sha="a"*40,force=options.get("force",False),
            ssh_key_path=options.get("ssh_key_path"))
    def test_generated_deployments_prepare_vm_artifacts_on_the_target(self):
        with tempfile.TemporaryDirectory() as directory:
            output=Path(directory)/"workspace"
            self.generate(output)
            for name in ("dante-deploy-nico-microk8s.yaml", "dante-nico-microk8s.yaml"):
                with self.subTest(name=name):
                    settings=yaml.safe_load((output/name).read_text())["tasks"]["deploy-nico"]
                    images=settings.get("build-nico-vm-images", {})
                    runtime=settings.get("build-nico-vm-runtime", {})
                    self.assertTrue(images.get("enabled"), "fresh deployment must build VM images")
                    self.assertTrue(runtime.get("enabled"), "DPF preparation requires runtime artifacts")
                    self.assertFalse(images["local"])
                    self.assertFalse(runtime["local"])
                    working=settings["install-nico-vm-prereqs"]["working_directory"]
                    self.assertEqual(images["working_directory"], working)
                    self.assertEqual(runtime["working_directory"], working)
                    self.assertEqual(images["vm_binary_path"], working+"/bin/vm")
                    self.assertEqual(images["source_path"], settings["prepare-nico-dpf"]["source_path"])
                    self.assertEqual(images["scout_binary_path"], settings["build-nico-images"]["source_path"]+
                        "/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout")
                    self.assertEqual(images["registry"], settings["prepare-nico-dpf"]["dpf"]["registry"])
                    self.assertEqual(images["image_tag"], "a"*40)
                    self.assertEqual(images["architecture"], "arm64")
    def test_branch_checkout_uses_resolved_commit_for_service_cache(self):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "workspace"
            self.generate(output, revision="main")
            for name in ("dante-deploy-nico-microk8s.yaml", "dante-nico-microk8s.yaml"):
                settings = yaml.safe_load((output / name).read_text())["tasks"]["deploy-nico"]
                self.assertEqual(settings["checkout-nico-source"]["revision"], "main")
                self.assertEqual(settings["build-nico-images"]["source_revision"], "a" * 40)
                self.assertEqual(settings["build-nico-images"]["tag"], "a" * 40)

    def test_docker_commands_mount_an_external_ssh_key_read_only(self):
        with tempfile.TemporaryDirectory() as directory:
            # Match the generator's canonical paths on systems where the
            # temporary directory is reached through a symlink (for example macOS).
            root=Path(directory).resolve()
            key=root/"operator's keys"/"id_ed25519"
            key.parent.mkdir()
            key.write_text("test fixture; not a private key\n")
            output=root/"workspace"
            self.generate(output, ssh_key_path=key)
            readme=(output/"README.md").read_text()
            self.assertIn("SSH_KEY_PATH="+shlex.quote(str(key)), readme)
            self.assertIn("--ssh-key-path "+shlex.quote(str(key)), readme)
            commands=readme.count("--name dante-local-run-dpf-test ")
            self.assertGreater(commands, 0)
            self.assertEqual(readme.count('source="$SSH_KEY_PATH",target="$SSH_KEY_PATH",readonly'), commands)
            # Execute the generated shell examples with a Docker stub so key
            # paths must survive shell parsing as one read-only mount argument.
            block=next(block for block in re.findall(r"```bash\n(.*?)```", readme, re.S)
                if "docker run" in block)
            block=re.sub(r"(?m)^cd .*\n", "", block)
            arguments=root/"docker-arguments"
            result=subprocess.run(["bash", "-euc",
                'docker() { printf "%s\\n" "$@" >> "$TEST_DOCKER_ARGS"; }\n'+block],
                cwd=output, env={**os.environ, "TEST_DOCKER_ARGS": str(arguments)},
                capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(arguments.read_text().splitlines().count(
                f"type=bind,source={key},target={key},readonly"), commands)
            self.assertNotIn('source="$SSH_KEY_PATH"', generator.render_readme(
                (generator.examples_directory(REPO)/"NICO_MICROK8S_WORKSPACE.md").read_text(),
                "dpf-test", 8889, 8092, 18002, "spark3", "dt-admin", "https://example.invalid/nico.git", "a"*40))
            for name in generator.WORKFLOW_FILES:
                config=yaml.safe_load((output/name).read_text())
                self.assertEqual(config["ssh"]["ssh_key_path"], str(key))
    def test_deploy_and_teardown_use_dpf_with_no_direct_provisioning_options(self):
        with tempfile.TemporaryDirectory() as directory:
            output=Path(directory)/"workspace"
            self.generate(output)
            self.assertEqual({p.name for p in output.glob("*.yaml")},set(generator.WORKFLOW_FILES))
            for name in generator.WORKFLOW_FILES:
                config=yaml.safe_load((output/name).read_text())
                self.assertEqual(config["ssh"]["ip_address"],"spark3")
                self.assertEqual(config["global"]["block_on_exit"],"always")
                self.assertTrue(config["global"]["visualizer"]["enabled"])
                self.assertEqual(config["global"]["visualizer"]["port"],8889)
                for task in ("deploy-nico","destroy-nico"):
                    if task not in config["tasks"]: continue
                    settings=config["tasks"][task]
                    self.assertTrue(settings["dpf_lifecycle"]["enabled"])
                    self.assertNotIn("recreate_hosts",settings)
                    if task=="deploy-nico":
                        vm=settings["deploy-nico-vms"]
                        self.assertNotIn("force_inject",vm)
                        self.assertNotIn("nested_virtualization",vm)
                        self.assertNotIn("bundle",vm)
                        self.assertNotIn("dpf",settings["exercise-nico-machine-flow"])
    def test_refresh_preserves_credentials_and_unrelated_files(self):
        with tempfile.TemporaryDirectory() as directory:
            output=Path(directory)/"workspace"
            self.generate(output)
            custom_env = "SSH_USER=chosen\nNICO_DEV_CLIENT_SECRET=custom-client\nNICO_DEV_ADMIN_PASSWORD=custom-admin\n"
            (output/".env").write_text(custom_env)
            (output/"operator-note.txt").write_text("keep")
            with self.assertRaises(FileExistsError): self.generate(output)
            self.generate(output,force=True)
            self.assertEqual((output/".env").read_text(),custom_env)
            self.assertEqual((output/"operator-note.txt").read_text(),"keep")
if __name__=="__main__": unittest.main()
