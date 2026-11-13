#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES.
# SPDX-License-Identifier: Apache-2.0
"""Check generated DPF topology, local paths, and refresh behavior without networking."""
import importlib.util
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
            revision="a"*40,git_sha="a"*40,force=options.get("force",False))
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
            (output/".env").write_text("SSH_USER=chosen\n")
            (output/"operator-note.txt").write_text("keep")
            with self.assertRaises(FileExistsError): self.generate(output)
            self.generate(output,force=True)
            self.assertEqual((output/".env").read_text(),"SSH_USER=chosen\n")
            self.assertEqual((output/"operator-note.txt").read_text(),"keep")
if __name__=="__main__": unittest.main()
