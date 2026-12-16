# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Validate the full workflow's phase boundaries and standalone dependencies."""
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest

import yaml

REPO = Path(__file__).resolve().parents[5]
SCRIPT = Path(__file__).resolve().parents[2] / "generate-dsx-workspace/scripts/generate_workspace.py"


class FullDeployWorkspaceTests(unittest.TestCase):
    def test_full_deploy_initializes_private_credentials_and_preserves_overrides(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            inputs, dataset = self.inputs(root)
            output = root / "workspace"
            result = self.generate(output, inputs, dataset)
            self.assertEqual(result.returncode, 0, result.stderr)
            env = output / ".env"
            self.assertIn("NICO_DEV_CLIENT_SECRET=", env.read_text())
            self.assertTrue(dict(line.split("=", 1) for line in env.read_text().splitlines())["NICO_DEV_CLIENT_SECRET"])
            self.assertEqual(env.stat().st_mode & 0o777, 0o600)
            custom = "SSH_USER=operator\nNICO_DEV_CLIENT_SECRET=custom-value\nNICO_DEV_ADMIN_PASSWORD=custom-password\n"
            env.write_text(custom)
            result = self.generate(output, inputs, dataset, "--force")
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(env.read_text(), custom)
            for path in output.rglob("*"):
                if path.is_file() and path != env:
                    self.assertNotIn("custom-value", path.read_text())
            self.assertNotIn("custom-value", result.stdout + result.stderr)

    def inputs(self, directory):
        values = {"nico_repository": "https://example.com/nico.git", "nico_revision": "a" * 40,
                  "stratum_repository": "https://example.com/stratum.git", "stratum_revision": "b" * 40,
                  "rms_repository": "https://example.com/rms.git", "rms_revision": "c" * 40,
                  "bazel_path": "/opt/bazel", "control_plane_ip": "192.0.2.10", "target_node_name": "spark-test"}
        path = directory / "inputs.json"
        path.write_text(json.dumps(values))
        dataset = directory / "equipment.yaml"
        dataset.write_text("racks: []\n")
        return path, dataset

    def generate(self, output, inputs, dataset, *extra, profile="--full-deploy"):
        return subprocess.run([sys.executable, str(SCRIPT), "--dante-repo", str(REPO),
                               "--output", str(output), "--workspace-name", "full-lab",
                               "--target-host", "spark-test", "--remote-user", "operator",
                               profile, "--full-deploy-inputs", str(inputs),
                               "--full-deploy-dataset", str(dataset), *extra], capture_output=True, text=True)

    def test_explicit_infrasim_runtime_is_pinned_in_workspace_and_receipt(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            inputs, dataset = self.inputs(root)
            values = json.loads(inputs.read_text())
            values["stratum_runtime_binary"] = "/infrasim"
            inputs.write_text(json.dumps(values))
            output = root / "workspace"
            result = self.generate(output, inputs, dataset)
            self.assertEqual(result.returncode, 0, result.stderr)
            config = yaml.safe_load((output / "deploy-dsx-full.yaml").read_text())
            self.assertEqual(config["tasks"]["deploy-stratum-sim"]["runtime_binary"], "/infrasim")
            self.assertEqual(json.loads((output / "inputs-manifest.json").read_text())["sources"]["stratum_runtime_binary"], "/infrasim")
            values["stratum_runtime_binary"] = "/bin/sh"
            inputs.write_text(json.dumps(values))
            result = self.generate(root / "invalid", inputs, dataset)
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse((root / "invalid" / "deploy-dsx-full.yaml").exists())

    def test_dsx_alias_generates_identical_workspace(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            inputs, dataset = self.inputs(root)
            original, alias, starter = root / "original", root / "alias", root / "starter"
            for output, profile in ((original, "--full-deploy"), (alias, "--full-dsx-deploy"),
                                    (starter, "--dsx-starter-kit-deploy")):
                result = self.generate(output, inputs, dataset, profile=profile)
                self.assertEqual(result.returncode, 0, result.stderr)
            def files(directory):
                return {str(p.relative_to(directory)): p.read_bytes() for p in directory.rglob("*") if p.is_file()}
            self.assertEqual(files(original), files(alias))
            self.assertEqual(files(original), files(starter))

    def test_named_remote_host_and_user_reach_all_generated_inputs(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            inputs, dataset = self.inputs(root)
            data = json.loads(inputs.read_text())
            data["target_node_name"] = "remote-node-42"
            inputs.write_text(json.dumps(data))
            output = root / "workspace"
            result = self.generate(output, inputs, dataset,
                                   "--target-host", "remote-node-42.example", "--remote-user", "labops",
                                   profile="--full-dsx-deploy")
            self.assertEqual(result.returncode, 0, result.stderr)
            config = yaml.safe_load((output / "deploy-dsx-full.yaml").read_text())
            self.assertEqual(config["ssh"]["ip_address"], "remote-node-42.example")
            self.assertEqual(config["ssh"]["user"], "labops")
            nico = config["tasks"]["deploy-nico"]
            self.assertEqual(nico["build-nico-images"]["registry"], "remote-node-42.example:5000/nico")
            self.assertEqual(nico["checkout-nico-source"]["source_path"], "/home/labops/nico/full-lab/infra-controller")
            self.assertEqual(config["k8s"]["kubeconfig_path"], "/home/labops/.kube/config")
            cluster = list(yaml.safe_load_all((output / "config/dpf/cluster.yaml").read_text()))[-1]
            self.assertEqual(cluster["spec"]["clusterEndpoint"]["keepalived"]["nodeSelector"],
                             {"kubernetes.io/hostname": "remote-node-42"})
            self.assertIn("/home/labops/nico/full-lab/config/dpf", (output / "README.md").read_text())
            self.assertEqual(json.loads((output / "inputs-manifest.json").read_text())["remote_root"],
                             "/home/labops/nico/full-lab")

    def test_order_phases_and_published_inputs(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            inputs, dataset = self.inputs(root)
            output = root / "workspace"
            result = self.generate(output, inputs, dataset)
            self.assertEqual(result.returncode, 0, result.stderr)
            file = output / "deploy-dsx-full.yaml"
            config = yaml.safe_load(file.read_text())
            steps = config["workflows"]["deploy-dsx-full"]
            self.assertEqual([s["name"] if isinstance(s, dict) else s for s in steps],
                             ["deploy-nico", "deploy-stratum-sim", "build-dpf", "deploy-dpf", "deploy-rms",
                              "build-nico-vm-images", "build-nico-vm-runtime", "deploy-nico"])
            task_types = REPO / "blueprints/dsx/tasks/deploy_nico/types/lib.go"
            if not task_types.is_file():
                task_types = REPO / "src/dante/tasks/deploy_nico/types/lib.go"
            go = task_types.read_text().split("// DPFLifecycleConfig")[0]
            stages = set(re.findall(r'`yaml:"([a-z][a-z0-9]*-[a-z0-9-]+)"', go))
            first, last = steps[0]["config"], steps[-1]["config"]
            self.assertEqual(set(first), stages)
            self.assertEqual(set(last), stages)
            self.assertFalse(first["build-nico-images"]["skip"])
            self.assertTrue(last["build-nico-images"]["skip"])
            self.assertTrue(first["prepare-nico-dpf"]["skip"])
            self.assertFalse(last["prepare-nico-dpf"]["skip"])
            self.assertTrue(first["validate-nico"]["skip"])
            self.assertFalse(last["validate-nico"]["skip"])
            self.assertFalse(first["install-nico-vm-prereqs"]["skip"])
            self.assertTrue(last["install-nico-vm-prereqs"]["skip"])
            for phase in (first, last):
                for key in ("deploy-rms", "deploy-stratum-sim", "build-nico-vm-images", "build-nico-vm-runtime"):
                    self.assertFalse(phase[key]["enabled"])
            nico = config["tasks"]["deploy-nico"]
            self.assertTrue(nico["vm_lifecycle"])
            self.assertTrue(nico["dpf_lifecycle"]["enabled"])
            # Discovery and installation must select the same Flow chart.
            flow_chart = nico["deploy-nico-flow"]["chart_path"]
            self.assertTrue(flow_chart.endswith("/helm/nico-flow"))
            self.assertEqual(nico["configure-nico"]["flow_values_path"], flow_chart + "/values.yaml")
            self.assertTrue(Path(flow_chart).is_absolute())
            self.assertTrue(nico["configure-nico"]["require_all"])
            self.assertEqual(nico["deploy-nico-prerequisites"]["environment"]["NICO_SKIP_DPF"], "true")
            self.assertEqual(nico["deploy-nico-prerequisites"]["environment"]["NICO_SKIP_RMS"], "true")
            self.assertFalse(nico["prepare-nico-lab-config"]["rms"]["enforce_tls"])
            self.assertTrue(nico["prepare-nico-lab-config"]["rms"]["api_url"].startswith("http://"))
            self.assertFalse(nico["build-nico-images"]["dpf"]["enabled"])
            self.assertTrue(nico["validate-nico"]["fail_on_error"])
            self.assertEqual(nico["validate-nico"]["api_validation_mode"], "lifecycle")
            self.assertEqual(nico["prepare-nico-dpf"]["dpf"]["chart_version"], "1.0.0")
            tasks = config["tasks"]
            self.assertTrue(tasks["build-nico-vm-images"]["rebuild"])
            self.assertFalse(tasks["build-nico-vm-images"]["artifact_cache"])
            self.assertFalse(tasks["build-nico-vm-runtime"]["artifact_cache"])
            self.assertEqual(nico["validate-nico"]["expected_machine_count"],
                             nico["deploy-nico-vms"]["machines"])
            self.assertEqual(nico["deploy-nico-vms"]["machines"], 3)
            self.assertTrue(tasks["build-nico-vm-images"]["build_support_images"])
            self.assertFalse(tasks["build-nico-vm-images"]["local"])
            self.assertEqual(tasks["deploy-rms"]["image_tag"], "c" * 12)
            self.assertEqual(config["global"]["block_on_exit"], "always")
            self.assertTrue(config["global"]["visualizer"]["enabled"])
            manifest = json.loads((output / "inputs-manifest.json").read_text())
            for name, digest in manifest["files"].items():
                self.assertEqual(hashlib.sha256((output / "config/dpf" / name).read_bytes()).hexdigest(), digest)
            self.assertEqual((output / "datasets/equipment.yaml").read_bytes(), dataset.read_bytes())
            kamaji = yaml.safe_load((output / "config/dpf/kamaji.yaml").read_text())
            self.assertEqual(kamaji["defaultDatastoreName"], "")
            self.assertFalse(kamaji["kamaji-etcd"]["datastore"]["enabled"])
            # Teardown must select resources from this exact deployment,
            # including its second builder, rather than a new workspace identity.
            destroy_output = root / "destroy"
            result = subprocess.run([sys.executable, str(SCRIPT), "--dante-repo", str(REPO),
                                     "--output", str(destroy_output), "--workspace-name", "full-lab",
                                     "--target-host", "spark-test", "--remote-user", "operator",
                                     "--full-dsx-destroy", "--full-destroy-root", manifest["remote_root"],
                                     "--cleanup-builder-name", nico["build-nico-images"]["builder_name"],
                                     "--cleanup-dpf-builder-name", tasks["build-dpf"]["builder_name"]],
                                    capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            destroy = yaml.safe_load((destroy_output / "destroy-dsx-full.yaml").read_text())
            cleanup = destroy["tasks"]["destroy-nico"]
            self.assertEqual(cleanup["destroy-nico-lab"]["source_path"], nico["checkout-nico-source"]["source_path"])
            self.assertEqual(cleanup["destroy-nico-lab"]["build_cache_builder"], nico["build-nico-images"]["builder_name"])
            self.assertEqual(cleanup["destroy-nico-vms"]["working_directory"], tasks["build-nico-vm-images"]["working_directory"])
            self.assertEqual(cleanup["destroy-nico-openapi"]["container_name"], nico["deploy-nico-openapi"]["container_name"])
            self.assertEqual(destroy["tasks"]["destroy-rms"]["namespace"], tasks["deploy-rms"]["namespace"])
            self.assertEqual(destroy["tasks"]["destroy-stratum-sim"]["namespace"], tasks["deploy-stratum-sim"]["namespace"])
            caches = destroy["workflows"]["destroy-dsx-full"][-2]["config"]["destroy-nico-lab"]
            self.assertEqual(caches["build_cache_builder"], tasks["build-dpf"]["builder_name"])
            self.assertFalse(caches["skip"])
            self.assertEqual(len(list(output.glob("*.yaml"))), 1)
            original = {str(p.relative_to(output)): p.read_bytes() for p in output.rglob("*") if p.is_file()}
            self.assertEqual(self.generate(output, inputs, dataset, "--force").returncode, 0)
            self.assertEqual({str(p.relative_to(output)): p.read_bytes() for p in output.rglob("*") if p.is_file()}, original)

    def test_fail_closed_before_writes(self):
        for field, value in (("nico_revision", "main"), ("stratum_revision", "latest"),
                             ("rms_revision", "a" * 12), ("control_plane_ip", "hostname"),
                             ("bazel_path", "bazel"), ("password", "secret")):
            with self.subTest(field=field), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                inputs, dataset = self.inputs(root)
                data = json.loads(inputs.read_text()); data[field] = value
                inputs.write_text(json.dumps(data))
                output = root / "workspace"
                self.assertNotEqual(self.generate(output, inputs, dataset).returncode, 0)
                self.assertFalse(output.exists())

    def test_rejects_other_profiles(self):
        for extra in (("--dpf",), ("--full-stack",), ("--stratumsim-only",), ("--machines", "2")):
            with self.subTest(extra=extra), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp); inputs, dataset = self.inputs(root)
                self.assertNotEqual(self.generate(root / "workspace", inputs, dataset, *extra).returncode, 0)
