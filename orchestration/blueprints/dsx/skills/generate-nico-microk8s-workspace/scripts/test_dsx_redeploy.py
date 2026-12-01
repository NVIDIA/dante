# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Check warm retention, DSX public names and gated separate redeployment plans."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

import yaml

REPO = Path(__file__).parents[5]
SCRIPT = Path(__file__).resolve().parents[2] / "generate-dsx-workspace/scripts/generate_workspace.py"


class DSXRedeployTests(unittest.TestCase):
    def test_dsx_entrypoint_excludes_standalone_stratumsim(self):
        result = subprocess.run([sys.executable, str(SCRIPT), "--help"], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("--full-dsx-deploy", result.stdout)
        self.assertNotIn("--stratumsim-only", result.stdout)
        # Unsupported flags must fail before a workspace can be written.
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "workspace"
            result = subprocess.run([sys.executable, str(SCRIPT), "--workspace-name", "dsx-lab",
                                     "--output", str(output), "--stratumsim-only"], capture_output=True, text=True)
            self.assertEqual(result.returncode, 2)
            self.assertIn("unrecognized arguments: --stratumsim-only", result.stderr)
            self.assertFalse(output.exists())

    def inputs(self, root):
        values = {"nico_repository": "https://example.com/nico.git", "nico_revision": "a" * 40,
                  "stratum_repository": "https://example.com/stratum.git", "stratum_revision": "b" * 40,
                  "rms_repository": "https://example.com/rms.git", "rms_revision": "c" * 40,
                  "bazel_path": "/opt/bazel", "control_plane_ip": "192.0.2.10", "target_node_name": "remote-node"}
        (root / "inputs.json").write_text(json.dumps(values))
        (root / "equipment.yaml").write_text("racks: []\n")

    def command(self, root, output, *extra):
        return [sys.executable, str(SCRIPT), "--dante-repo", str(REPO), "--output", str(output),
                "--workspace-name", "existing-lab", "--target-host", "remote-node.example",
                "--remote-user", "operator", "--full-destroy-root", "/home/operator/nico/existing-lab", *extra]

    def test_warm_alias_and_retention_without_builder_names(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            results = []
            for index, flag in enumerate(("--warm-destroy", "--warm-dsx-destroy")):
                output = root / str(index)
                result = subprocess.run(self.command(root, output, flag), capture_output=True, text=True)
                self.assertEqual(result.returncode, 0, result.stderr)
                files = list(output.glob("*.yaml"))
                self.assertEqual([p.name for p in files], ["destroy-dsx-warm.yaml"])
                results.append(files[0].read_bytes())
                config = yaml.safe_load(results[-1])
                steps = config["workflows"]["destroy-dsx-warm"]
                self.assertEqual([s["name"] if isinstance(s, dict) else s for s in steps],
                                 ["destroy-nico", "destroy-stratum-sim", "destroy-rms", "destroy-nico"])
                task = config["tasks"]["destroy-nico"]
                for stage in ("destroy-nico-lab", "destroy-nico-microk8s", "destroy-nico-registry", "uninstall-nico-vm-prereqs"):
                    self.assertTrue(task[stage]["skip"])
                for field in ("remove_source", "remove_images", "remove_build_cache"):
                    self.assertFalse(task["destroy-nico-lab"][field])
                self.assertFalse(task["destroy-nico-microk8s"]["reset"])
                self.assertFalse(task["destroy-nico-microk8s"]["remove_snap"])
                self.assertFalse(task["destroy-nico-registry"]["remove_data_volume"])
                self.assertFalse(task["uninstall-nico-vm-prereqs"]["remove_vm_dir"])
                self.assertTrue(task["vm_lifecycle"])
                self.assertTrue(task["dpf_lifecycle"]["enabled"])
                self.assertNotIn("nico-microk8s", (output / "README.md").read_text())
            self.assertEqual(results[0], results[1])

    def test_both_redeploy_modes_are_separate_and_gated(self):
        for mode, count in (("warm", 4), ("full", 5)):
            with self.subTest(mode=mode), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp); self.inputs(root); output = root / "plan"
                args = self.command(root, output, "--dsx-redeploy", mode,
                                    "--full-deploy-inputs", str(root / "inputs.json"),
                                    "--full-deploy-dataset", str(root / "equipment.yaml"),
                                    "--cleanup-builder-name", "dante-nico-existing-lab",
                                    "--cleanup-dpf-builder-name", "dante-dpf-existing-lab")
                result = subprocess.run(args, capture_output=True, text=True)
                self.assertEqual(result.returncode, 0, result.stderr)
                plan = json.loads((output / "dsx-plan.json").read_text())
                first, second = plan["phases"]
                self.assertEqual(first["config"], "destroy-dsx-" + mode + ".yaml")
                self.assertEqual(second["config"], "deploy-dsx-full.yaml")
                self.assertEqual(second["requires_phase"], "destroy")
                self.assertEqual(second["requires_terminal_status"], "completed")
                self.assertTrue(second["requires_resource_checks"])
                for phase, expected in ((first, count), (second, 8)):
                    directory = output / phase["workspace"]
                    self.assertEqual([p.name for p in directory.glob("*.yaml")], [phase["config"]])
                    config = yaml.safe_load((directory / phase["config"]).read_text())
                    self.assertEqual(list(config["workflows"]), [phase["workflow"]])
                    self.assertEqual(len(config["workflows"][phase["workflow"]]), expected)
                    self.assertTrue((directory / "reports").is_dir())
                    self.assertNotIn(".dsx-plan-", (directory / "README.md").read_text())
                self.assertNotIn("reuse_retained_images", (output / "deploy" / second["config"]).read_text())
                self.assertEqual(plan["target"]["host"], "remote-node.example")
                self.assertFalse(list(output.glob("*.yaml")))
                # Existing plans/reports must not be replaced by regeneration.
                original = (output / "dsx-plan.json").read_bytes()
                self.assertNotEqual(subprocess.run(args, capture_output=True).returncode, 0)
                self.assertEqual((output / "dsx-plan.json").read_bytes(), original)

    def test_mirage_profile_owns_router_in_both_phases(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.inputs(root)
            profile = root / "mirage.yaml"
            router = {"name": "workshop-tor", "workers": ["workshop-worker"]}
            profile.write_text(yaml.safe_dump({
                "prepare-nico-simulator-inventory": {"dataset_file": "equipment.yaml"},
                "deploy-mirage": {"router": router},
                "destroy-mirage": {"router": router, "remove_workers": True},
            }))
            plan = root / "plan"
            args = self.command(root, plan, "--dsx-redeploy", "full", "--mirage-profile", str(profile),
                                "--full-deploy-inputs", str(root / "inputs.json"),
                                "--full-deploy-dataset", str(root / "equipment.yaml"),
                                "--cleanup-builder-name", "dante-nico-existing-lab",
                                "--cleanup-dpf-builder-name", "dante-dpf-existing-lab")
            result = subprocess.run(args, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            for phase, position in (("deploy", -1), ("destroy", 0)):
                name = phase + "-dsx-full"
                config = yaml.safe_load((plan / phase / (name + ".yaml")).read_bytes())
                self.assertEqual(config["workflows"][name][position], phase + "-mirage")
                self.assertEqual(config["tasks"][phase + "-mirage"]["router"], router)
                if phase == "deploy":
                    self.assertEqual(config["workflows"][name][0], "set-equipment-inventory")
                    self.assertNotIn("prepare-nico-simulator-inventory", config["tasks"])
                    self.assertNotIn("nico-api.extraEnv", config["tasks"]["deploy-nico"]["deploy-nico-core"]["values"])

    def test_mirage_lifecycle_profiles(self):
        image = "registry.example/mirage@sha256:" + "a"*64
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.inputs(root)
            profile = root / "mirage.yaml"
            profile.write_text(yaml.safe_dump({
                "set-equipment-inventory": {"racks": ["workshop"]},
                "deploy-mirage": {"site": {"existing_core_service": "nico-api"}, "fleet": {"mirage_image": image}},
                "destroy-mirage": {"name": "fleet"},
            }))
            for operation in ("deploy", "warm-destroy", "full-destroy"):
                with self.subTest(operation=operation):
                    output = root / operation
                    args = self.command(root, output, "--dsx-mirage-" + operation,
                                        "--mirage-profile", str(profile))
                    if operation == "deploy":
                        i = args.index("--full-destroy-root")
                        del args[i:i+2]
                        args.extend(["--full-deploy-inputs", str(root / "inputs.json"),
                                     "--full-deploy-dataset", str(root / "equipment.yaml")])
                    elif operation == "full-destroy":
                        args.extend(["--cleanup-builder-name", "dante-example"])
                    result = subprocess.run(args, capture_output=True, text=True)
                    self.assertEqual(result.returncode, 0, result.stderr)
                    file, = output.glob("*.yaml")
                    config = yaml.safe_load(file.read_bytes())
                    steps = config["workflows"][file.stem]
                    names = [s if isinstance(s, str) else s["name"] for s in steps]
                    verb = "deploy" if operation == "deploy" else "destroy"
                    self.assertFalse(config["tasks"][verb + "-nico"]["vm_lifecycle"])
                    self.assertNotIn("nico-vm", file.read_text())
                    if operation == "deploy":
                        self.assertEqual(config["tasks"]["deploy-stratum-sim"]["database_storage_class"], "local-path")
                        self.assertEqual(config["tasks"]["deploy-stratum-sim"]["restore_image"], image)
                        self.assertEqual(names, ["set-equipment-inventory", "deploy-nico",
                                                 "deploy-stratum-sim", "build-dpf", "deploy-dpf", "deploy-rms",
                                                 "deploy-nico", "deploy-mirage", "deploy-nico"])
                        self.assertNotIn("reuse_retained_images", config["tasks"]["deploy-nico"]["build-nico-images"])
                        self.assertFalse(steps[-1]["config"]["validate-nico"]["skip"])
                        values = config["tasks"]["deploy-nico"]["deploy-nico-core"]["values"]
                        self.assertEqual({e["name"]: e["value"] for e in values["nico-api.extraEnv"]}, {
                            "CARBIDE_API_MACHINE_STATE_CONTROLLER": '{dpu_wait_time="5s",controller={iteration_time="10s"}}',
                            "CARBIDE_API_SITE_EXPLORER": '{run_interval="10s"}',
                        })
                        self.assertEqual(config["tasks"]["deploy-mirage"]["tenant_endpoint"],
                                         {"address": "192.0.2.10", "namespace": "dpf-operator-system", "cluster": "carbide-dpf-cluster"})
                        self.assertEqual(config["tasks"]["deploy-mirage"]["chart_registry"],
                                         {"namespace":"dpf-operator-system", "registry":"remote-node.example:5000", "endpoint":"192.0.2.10:5000"})
                        self.assertTrue(config["global"]["visualizer"]["nico_ui"]["enabled"])
                        self.assertEqual(config["global"]["dsx_workshop"]["execution_mode"], "live")
                        self.assertNotIn("nico-vm", (output / "config/dpf/cluster.yaml").read_text())
                        argo = yaml.safe_load((output / "config/dpf/argo-cd.yaml").read_bytes())
                        registry = config["tasks"]["build-dpf"]["registry"]
                        self.assertEqual(argo["configs"]["repositories"]["mirage-dpf"],
                                         {"type": "helm", "url": registry, "enableOCI": "true", "insecureOCIForceHttp": "true"})
                        self.assertIn({"ip": "192.0.2.10", "hostnames": ["remote-node.example"]},
                                      argo["global"]["hostAliases"])
                    else:
                        self.assertIn("destroy-stratum-sim", names)
                        self.assertTrue(config["tasks"]["destroy-stratum-sim"]["confirm"])
                        self.assertEqual(names[0], "destroy-mirage")
                        self.assertEqual(config["tasks"]["destroy-mirage"]["chart_namespace"], "dpf-operator-system")

    def test_mirage_warm_redeploy(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.inputs(root)
            profile = root / "mirage.yaml"
            profile.write_text(yaml.safe_dump({
                "set-equipment-inventory": {"racks": ["workshop"]},
                "deploy-mirage": {"site": {"existing_core_service": "nico-api"}},
                "destroy-mirage": {"name": "fleet"},
            }))
            output = root / "plan"
            args = self.command(root, output, "--dsx-mirage-redeploy", "warm",
                                "--full-deploy-inputs", str(root / "inputs.json"),
                                "--full-deploy-dataset", str(root / "equipment.yaml"))
            missing_profile = subprocess.run(args, capture_output=True, text=True)
            self.assertIn("requires --mirage-profile", missing_profile.stderr)
            args += ["--mirage-profile", str(profile)]
            for flags in (["--dsx-redeploy", "warm"], ["--dsx-mirage-deploy"], ["--full-deploy"],
                          ["--warm-destroy"], ["--workspace-name", "different"]):
                with self.subTest(flags=flags):
                    self.assertNotEqual(subprocess.run(args + flags, capture_output=True).returncode, 0)
                    self.assertFalse(output.exists())
            result = subprocess.run(args, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            plan = json.loads((output / "dsx-plan.json").read_bytes())
            self.assertEqual(plan["operation"], "dsx-mirage-redeploy")
            destroy, deploy = plan["phases"]
            self.assertEqual(deploy["requires_phase"], destroy["id"])
            self.assertEqual(deploy["requires_terminal_status"], "completed")
            self.assertTrue(deploy["requires_resource_checks"])
            for phase, workflow in ((destroy, "destroy-dsx-mirage-warm"), (deploy, "deploy-dsx-mirage")):
                self.assertEqual(phase["workflow"], workflow)
                self.assertEqual(phase["config"], workflow + ".yaml")
                config = yaml.safe_load((output / phase["workspace"] / phase["config"]).read_bytes())
                steps = config["workflows"][workflow]
                self.assertIn(phase["id"] + "-mirage", steps)
                nico = config["tasks"][phase["id"] + "-nico"]
                self.assertFalse(nico["vm_lifecycle"])
                if phase == destroy:
                    self.assertTrue(nico["destroy-nico-registry"]["skip"])
                    self.assertFalse(nico["destroy-nico-registry"]["remove_data_volume"])
                else:
                    self.assertTrue(nico["build-nico-images"]["reuse_retained_images"])
                    first_nico = next(step["config"] for step in steps if isinstance(step, dict))
                    self.assertFalse(first_nico["build-nico-images"]["skip"])
                    self.assertFalse(steps[-1]["config"]["validate-nico"]["skip"])

    def test_redeploy_failure_does_not_publish_half_plan(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp); self.inputs(root); output = root / "plan"
            result = subprocess.run(self.command(root, output, "--dsx-redeploy", "warm",
                                                "--full-deploy-inputs", str(root / "inputs.json"),
                                                "--full-deploy-dataset", str(root / "missing.yaml")), capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse(output.exists())

    def test_mixed_profiles_and_mismatched_identity_rejected(self):
        for flags in (("--full-destroy",), ("--warm-destroy",),
                      ("--full-deploy",), ("--force",), ("--workspace-name", "different")):
            with self.subTest(flags=flags), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp); self.inputs(root); output = root / "plan"
                result = subprocess.run(self.command(root, output, "--dsx-redeploy", "warm",
                                                    "--full-deploy-inputs", str(root / "inputs.json"),
                                                    "--full-deploy-dataset", str(root / "equipment.yaml"), *flags), capture_output=True)
                self.assertNotEqual(result.returncode, 0)
                self.assertFalse(output.exists())
