# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Check warm retention, DSX public names and gated separate redeployment plans."""
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import yaml

try:
    import tomllib
except ModuleNotFoundError:  # Python 3.10
    import tomli as tomllib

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

    def test_new_devlab_deployments_require_the_guestless_route_and_full_rack(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.inputs(root)
            profile = root / "devlab.yaml"
            profile.write_text("deploy-devlab: {rack: nvl72}\n")
            for flags, error in (
                (["--dsx-redeploy", "warm"], "use --dsx-devlab-deploy"),
                (["--dsx-starter-kit-deploy"], "use --dsx-devlab-deploy"),
                (["--dsx-devlab-redeploy", "warm"], "bundled full NVL72"),
                (["--dsx-devlab-deploy"], "bundled full NVL72"),
                (["--dsx-devlab-deploy", "--with-stratum-sim"], "bundled full NVL72"),
            ):
                with self.subTest(flags=flags):
                    plan = root / "plan"
                    args = self.command(root, plan, *flags, "--devlab-profile", str(profile),
                                        "--full-deploy-inputs", str(root / "inputs.json"),
                                        "--full-deploy-dataset", str(root / "equipment.yaml"))
                    if "warm" not in flags:
                        index = args.index("--full-destroy-root")
                        del args[index:index+2]
                    result = subprocess.run(args, capture_output=True, text=True)
                    self.assertNotEqual(result.returncode, 0)
                    self.assertIn(error, result.stderr)
                    self.assertFalse(plan.exists())

    def test_devlab_lifecycle_profiles(self):
        image = "registry.example/devlab@sha256:" + "a"*64
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.inputs(root)
            profile = root / "devlab.yaml"
            profile.write_text(yaml.safe_dump({
                "set-equipment-inventory": {"racks": ["workshop"]},
                "deploy-devlab": {"site": {"existing_core_service": "nico-api"},
                                  "router": {"workers": ["worker-1"]},
                                  "fleet": {"name": "course", "devlab_image": image, "dpu_agent_image": image,
                                            "require_dpf_ingestion": True}},
                "destroy-devlab": {"name": "fleet"},
            }))
            for operation in ("deploy", "warm-destroy", "full-destroy"):
                with self.subTest(operation=operation):
                    output = root / operation
                    args = self.command(root, output, "--dsx-devlab-" + operation,
                                        "--devlab-profile", str(profile))
                    if operation == "deploy":
                        i = args.index("--full-destroy-root")
                        del args[i:i+2]
                        args.extend(["--full-deploy-inputs", str(root / "inputs.json"),
                                     "--with-stratum-sim"])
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
                        self.assertEqual(config["tasks"]["deploy-devlab"]["site"]["provider_ipv4_cidr"], "10.60.0.0/16")
                        self.assertEqual(config["tasks"]["deploy-devlab"]["fleet"]["simulated_node_access_secret"], "course-node-access")
                        self.assertEqual(config["tasks"]["deploy-nico"]["prepare-nico-lab-config"]["dpf"]["bootstrap_ca_config_map"], "course-bootstrap-ca")
                        self.assertEqual(config["tasks"]["deploy-stratum-sim"]["restore_image"], image)
                        self.assertEqual(names, ["deploy-nico", "deploy-stratum-sim",
                                                 "set-equipment-inventory", "build-dpf", "deploy-dpf", "deploy-rms",
                                                 "deploy-nico", "deploy-devlab", "deploy-nico"])
                        self.assertTrue(config["tasks"]["deploy-nico"]["deploy-nico-core"]["devlab_credentials"]["enabled"])
                        early = config["tasks"]["deploy-nico"]["deploy-nico-core"]["devlab_dpf_access"]
                        devlab = config["tasks"]["deploy-devlab"]
                        self.assertEqual(early["fleet"], "course")
                        self.assertEqual(early["tenant_endpoint"], devlab["tenant_endpoint"])
                        self.assertEqual(early["chart_registry"], devlab["chart_registry"])
                        self.assertNotIn("reuse_retained_images", config["tasks"]["deploy-nico"]["build-nico-images"])
                        self.assertFalse(steps[-1]["config"]["validate-nico"]["skip"])
                        values = config["tasks"]["deploy-nico"]["deploy-nico-core"]["values"]
                        self.assertEqual({e["name"]: e["value"] for e in values["nico-api.extraEnv"]}, {
                            "CARBIDE_API_MACHINE_STATE_CONTROLLER": '{dpu_wait_time="5s",controller={iteration_time="10s"}}',
                            "CARBIDE_API_SITE_EXPLORER": '{run_interval="10s"}',
                        })
                        self.assertEqual(config["tasks"]["deploy-devlab"]["tenant_endpoint"],
                                         {"address": "192.0.2.10", "namespace": "dpf-operator-system", "cluster": "carbide-dpf-cluster"})
                        self.assertEqual(config["tasks"]["deploy-devlab"]["chart_registry"],
                                         {"namespace":"dpf-operator-system", "registry":"remote-node.example:5000", "endpoint":"192.0.2.10:5000"})
                        self.assertTrue(config["global"]["visualizer"]["nico_ui"]["enabled"])
                        self.assertEqual(config["global"]["dsx_workshop"]["execution_mode"], "live")
                        self.assertNotIn("nico-vm", (output / "config/dpf/cluster.yaml").read_text())
                        argo = yaml.safe_load((output / "config/dpf/argo-cd.yaml").read_bytes())
                        registry = config["tasks"]["build-dpf"]["registry"]
                        self.assertEqual(argo["configs"]["repositories"]["devlab-dpf"],
                                         {"type": "helm", "url": registry, "enableOCI": "true", "insecureOCIForceHttp": "true"})
                        self.assertIn({"ip": "192.0.2.10", "hostnames": ["remote-node.example"]},
                                      argo["global"]["hostAliases"])
                    else:
                        self.assertIn("destroy-stratum-sim", names)
                        self.assertTrue(config["tasks"]["destroy-stratum-sim"]["confirm"])
                        self.assertEqual(names[0], "destroy-devlab")
                        self.assertEqual(config["tasks"]["destroy-devlab"]["chart_namespace"], "dpf-operator-system")

    def test_router_stream_pins_latest_usable_container_and_reuses_explicit_pin(self):
        from devlab_profile import pin_router_image
        product = "debian:bookworm:arm64:default"
        pin = "a" * 64
        versions = {"20261214_05:24": {"items": {"disk-kvm.img": {}}},
                    "20261213_05:24": {"items": {"root.squashfs": {},
                                                "incus.tar.xz": {"combined_squashfs_sha256": pin}}}}
        index = {"products": {product: {"versions": versions}}}
        router = {"image_stream": product}
        with patch("devlab_profile.urlopen", return_value=io.StringIO(json.dumps(index))) as fetch:
            pin_router_image(router)
            self.assertEqual(router, {"image_fingerprint": pin})
            pin_router_image(router)
            fetch.assert_called_once()
            with self.assertRaisesRegex(ValueError, "set either"):
                pin_router_image({**router, "image_stream": product})
        with patch("devlab_profile.urlopen", return_value=io.StringIO("{}")):
            with self.assertRaisesRegex(ValueError, "cannot resolve"):
                pin_router_image({"image_stream": product})

    def test_bundled_devlab_racks(self):
        blueprint = REPO / "blueprints/dsx"
        if blueprint.is_dir():
            workshop = blueprint / "ui/workshop"
            racks = blueprint / "devlab/container/rack-configs"
            profiles_dir = blueprint / "lib/stratumsim/lab"
        else:
            workshop = REPO / "src/dsx/workshop"
            racks = REPO / "devlab/racks"
            profiles_dir = REPO / "src/dante/pkg/dsx/stratumsim/lab"
        profile_file = profiles_dir / "nvl72-rack-profile.toml"
        projection = workshop / "scripts/build-rack-inventory.py"
        subprocess.run([sys.executable, str(projection), "--check"], check=True)
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.inputs(root)
            pins = json.loads((root / "inputs.json").read_bytes())
            profile = root / "devlab.yaml"
            profile.write_text(yaml.safe_dump({
                "set-equipment-inventory": {"racks": ["old-rack"]},
                "deploy-devlab": {"site": {"existing_core_service": "nico-api"},
                                  "router": {"workers": ["old-worker"]}, "fleet": {"name": "course"}},
            }))
            for rack, workers, with_sim in [("nvl72", 36, False), ("nvl72", 36, True)]:
                with self.subTest(rack=rack, with_sim=with_sim):
                    output = root / (rack + ("-sim" if with_sim else ""))
                    args = self.command(root, output, "--dsx-devlab-deploy", "--devlab-rack", rack,
                                        "--devlab-profile", str(profile), "--full-deploy-inputs", str(root / "inputs.json"))
                    # Native deploy uses the default. The simulator route selects the preset explicitly.
                    settings = yaml.safe_load(profile.read_bytes())
                    if not with_sim:
                        settings["deploy-devlab"].pop("rack", None)
                        index = args.index("--devlab-rack")
                        del args[index:index+2]
                    else:
                        settings["deploy-devlab"].pop("rack", None)
                    profile.write_text(yaml.safe_dump(settings))
                    index = args.index("--full-destroy-root")
                    del args[index:index+2]
                    values = pins.copy()
                    if with_sim:
                        args.append("--with-stratum-sim")
                    else:
                        for key in ("stratum_repository", "stratum_revision", "bazel_path"):
                            del values[key]
                    (root / "inputs.json").write_text(json.dumps(values))
                    result = subprocess.run(args, capture_output=True, text=True)
                    self.assertEqual(result.returncode, 0, result.stderr)
                    receipt = json.loads((output / "inputs-manifest.json").read_bytes())
                    self.assertEqual((receipt["devlab_rack"], receipt["stratum_sim"]), (rack, with_sim))
                    canonical = racks / rack / "equipment.yaml"
                    self.assertEqual((output / "datasets/equipment.yaml").read_bytes(), canonical.read_bytes())
                    config = yaml.safe_load((output / "deploy-dsx-devlab.yaml").read_bytes())
                    self.assertEqual(config["tasks"]["deploy-devlab"]["rack"], rack)
                    self.assertFalse(config["tasks"]["deploy-devlab"]["site"]["auto_register_expected_rack"])
                    self.assertTrue(config["tasks"]["deploy-devlab"]["fleet"]["wait_expected_inventory"])
                    self.assertEqual(len(set(config["tasks"]["deploy-devlab"]["router"]["workers"])), workers)
                    router = config["tasks"]["deploy-devlab"]["router"]
                    switches = router["switches"]
                    self.assertEqual(len(switches), 6)
                    links = [p for switch in switches for p in switch["ports"]]
                    self.assertEqual(len(links), 152)
                    self.assertEqual(len({(p["instance"], p["nic"]) for p in links}), 152)
                    self.assertEqual(sum(p["instance"] in router["workers"] for p in links), 72)
                    lab = config["tasks"]["deploy-nico"]["prepare-nico-lab-config"]
                    self.assertEqual(lab["devlab_rack_profile"], "nvl72")
                    site = config["tasks"]["deploy-devlab"]["site"]
                    self.assertEqual(site["rack_profile_id"], site["rack_group_topology"].upper() + "_NVIDIA")
                    self.assertEqual(config["tasks"]["deploy-nico"]["validate-nico"]["expected_machine_count"], 18)
                    profiles = tomllib.loads(profile_file.read_text())["rack_profiles"]
                    caps = profiles[site["rack_profile_id"]]["rack_capabilities"]
                    for kind in ("compute", "switch", "power_shelf"):
                        self.assertEqual(caps[kind]["count"], site[f"rack_{kind}_count"])
                    self.assertEqual(lab["lab_admin_cidr"], config["tasks"]["deploy-devlab"]["fleet"]["admin_network"])
                    self.assertNotEqual(lab["lab_oob_cidr"], lab["lab_admin_cidr"])
                    steps = config["workflows"]["deploy-dsx-devlab"]
                    names = [s["name"] if isinstance(s, dict) else s for s in steps]
                    for required in ("deploy-nico", "deploy-rms", "deploy-dpf", "deploy-devlab"):
                        self.assertIn(required, names)
                    self.assertFalse(config["tasks"]["deploy-nico"]["vm_lifecycle"])
                    self.assertFalse(any("vm" in name for name in names))
                    self.assertEqual("deploy-stratum-sim" in names, with_sim)
                    inventory = config["tasks"]["set-equipment-inventory"]
                    if with_sim:
                        self.assertLess(names.index("deploy-stratum-sim"), names.index("set-equipment-inventory"))
                        self.assertNotIn("dataset_file", inventory)
                        sim = config["tasks"]["deploy-stratum-sim"]
                        self.assertEqual(sim["dataset_file"], "datasets/equipment.yaml")
                        self.assertEqual(sim["builder_design"], "devlab-nvl72")
                        self.assertEqual(receipt["equipment_source"], "stratumsim-builder-revision-1")
                    else:
                        self.assertEqual(inventory["dataset_file"], "datasets/equipment.yaml")
                        self.assertEqual(receipt["equipment_source"], "bundled")
                    build = config["tasks"]["deploy-nico"]["build-nico-simulator-images"]
                    self.assertEqual(build.get("skip_stratum", False), not with_sim)
                    self.assertTrue(config["tasks"]["set-equipment-inventory"]["authored"])

    def test_rejects_conflicting_and_unknown_rack_selectors(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.inputs(root)
            profile = root / "devlab.yaml"
            for rack, flags, error in [
                ("unsupported", ["--devlab-rack", "nvl72"], "deploy-devlab.rack must be nvl72"),
                ("unknown", [], "deploy-devlab.rack must be"),
            ]:
                with self.subTest(rack=rack):
                    profile.write_text(yaml.safe_dump({"deploy-devlab": {"rack": rack}}))
                    args = self.command(root, root / "out", "--dsx-devlab-deploy", "--devlab-profile",
                                        str(profile), "--full-deploy-inputs", str(root / "inputs.json"), *flags)
                    index = args.index("--full-destroy-root")
                    del args[index:index+2]
                    result = subprocess.run(args, capture_output=True, text=True)
                    self.assertNotEqual(result.returncode, 0)
                    self.assertIn(error, result.stderr)
                    self.assertFalse((root / "out").exists())

    def test_management_placement_propagates_through_both_redeploy_modes(self):
        deployment = "54dd1abe-2953-4285-a18a-469b712a17af"
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.inputs(root)
            profile = root / "devlab.yaml"
            profile.write_text(yaml.safe_dump({
                "set-equipment-inventory": {"racks": ["workshop"]},
                "deploy-devlab": {"site": {"existing_core_service": "nico-api"}, "fleet": {"devlab_image": "registry.example/devlab@sha256:"+"b"*64},
                                  "router": {"image_fingerprint": "c"*64}},
                "destroy-devlab": {"name": "fleet"},
                "management_cluster": {"devlab_mode": True, "deployment_id": deployment,
                                       "image_fingerprint": "a"*64, "delete_management_storage": True},
            }))
            for mode in ("full","warm"):
                out=root/mode
                cmd=self.command(root,out,"--dsx-devlab-redeploy",mode,"--devlab-profile",str(profile),
                                 "--full-deploy-inputs",str(root/"inputs.json"))
                if mode=="full":
                    cmd.extend(["--cleanup-builder-name","dante-existing-lab"])
                result=subprocess.run(cmd,capture_output=True,text=True)
                self.assertEqual(result.returncode,0,result.stderr)
                plan=json.loads((out/"dsx-plan.json").read_bytes())
                for phase in plan["phases"]:
                    data=yaml.safe_load((out/phase["workspace"]/phase["config"]).read_bytes())
                    task=phase["id"]+"-nico"
                    stage=data["tasks"][task][task+"-microk8s"]
                    self.assertTrue(stage["devlab_mode"])
                    self.assertEqual(stage["management"]["deployment_id"],deployment)
                    self.assertEqual(stage["management"]["ethernet_subnet"], "198.19.65.0/28")
                    self.assertNotIn("bluefield_image", stage["management"])
                    self.assertEqual(data["k8s"]["kubeconfig_path"],"/var/lib/dsx-devlab-management/"+deployment+"/kubeconfig")
                    if phase["id"]=="destroy":
                        self.assertTrue(stage["delete_management_storage"])
                        self.assertFalse(stage.get("skip", False))
                        self.assertEqual(phase["workflow"],"destroy-dsx-devlab-"+mode)
                    else:
                        self.assertEqual(data["tasks"]["deploy-dpf"]["kubeconfig_path"],data["k8s"]["kubeconfig_path"])
                        self.assertNotIn("/snap/",data["tasks"]["deploy-dpf"]["kubectl_path"])
                        self.assertIs(data["tasks"]["deploy-nico"]["deploy-nico-rest"]["values"]["nico-rest-api.nodePort.enabled"], False)

    def test_devlab_warm_redeploy(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.inputs(root)
            profile = root / "devlab.yaml"
            profile.write_text(yaml.safe_dump({
                "set-equipment-inventory": {"racks": ["workshop"]},
                "deploy-devlab": {"site": {"existing_core_service": "nico-api"}, "router": {}, "fleet": {}},
                "deploy-stratum-sim": {"initial_uefi_password_secret": "site-uefi"},
                "deploy-dpf": {"operator_chart_path": "/srv/charts/dpf-operator-v26.4.0.tgz"},
                "deploy-nico": {"build-nico-simulator-images": {"source_root": "/srv/checkout", "bazel_cache_path": "/srv/bazel-cache"}},
                "destroy-devlab": {"name": "fleet"},
            }))
            output = root / "plan"
            args = self.command(root, output, "--dsx-devlab-redeploy", "warm",
                                "--full-deploy-inputs", str(root / "inputs.json"),
                                "--with-stratum-sim")
            missing_profile = subprocess.run(args, capture_output=True, text=True)
            self.assertIn("requires --devlab-profile", missing_profile.stderr)
            args += ["--devlab-profile", str(profile)]
            for flags in (["--dsx-redeploy", "warm"], ["--dsx-devlab-deploy"], ["--full-deploy"],
                          ["--warm-destroy"], ["--workspace-name", "different"]):
                with self.subTest(flags=flags):
                    self.assertNotEqual(subprocess.run(args + flags, capture_output=True).returncode, 0)
                    self.assertFalse(output.exists())
            result = subprocess.run(args, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            plan = json.loads((output / "dsx-plan.json").read_bytes())
            self.assertEqual(plan["operation"], "dsx-devlab-redeploy")
            destroy, deploy = plan["phases"]
            self.assertEqual(deploy["requires_phase"], destroy["id"])
            self.assertEqual(deploy["requires_terminal_status"], "completed")
            self.assertTrue(deploy["requires_resource_checks"])
            for phase, workflow in ((destroy, "destroy-dsx-devlab-warm"), (deploy, "deploy-dsx-devlab")):
                self.assertEqual(phase["workflow"], workflow)
                self.assertEqual(phase["config"], workflow + ".yaml")
                config = yaml.safe_load((output / phase["workspace"] / phase["config"]).read_bytes())
                steps = config["workflows"][workflow]
                self.assertIn(phase["id"] + "-devlab", steps)
                nico = config["tasks"][phase["id"] + "-nico"]
                self.assertFalse(nico["vm_lifecycle"])
                stage = nico[phase["id"] + "-nico-microk8s"]
                self.assertTrue(stage["devlab_mode"])
                if phase == destroy:
                    management_id = stage["management"]["deployment_id"]
                    self.assertTrue(stage["delete_management_storage"])
                    self.assertFalse(stage["skip"])
                else:
                    self.assertEqual(stage["management"]["deployment_id"], management_id)
                    self.assertEqual(config["k8s"]["kubeconfig_path"], "/var/lib/dsx-devlab-management/"+management_id+"/kubeconfig")
                if phase == destroy:
                    self.assertTrue(nico["destroy-nico-registry"]["skip"])
                    self.assertFalse(nico["destroy-nico-registry"]["remove_data_volume"])
                else:
                    self.assertTrue(nico["build-nico-images"]["reuse_retained_images"])
                    self.assertEqual(config["tasks"]["deploy-stratum-sim"]["initial_uefi_password_secret"], "site-uefi")
                    release, = [r for r in config["tasks"]["deploy-dpf"]["releases"] if r["name"] == "dpf-operator"]
                    self.assertEqual(release["chart"], "/srv/charts/dpf-operator-v26.4.0.tgz")
                    self.assertEqual(release["version"], "v26.4.0")
                    self.assertEqual(nico["build-nico-simulator-images"]["source_root"], "/srv/checkout")
                    self.assertEqual(nico["build-nico-simulator-images"]["bazel_cache_path"], "/srv/bazel-cache/.dsx-existing-lab")
                    self.assertEqual(config["tasks"]["deploy-rms"]["chart_path"], "/srv/checkout/nv-rms/helm")
                    first_nico = next(step["config"] for step in steps if isinstance(step, dict))
                    self.assertFalse(first_nico["build-nico-images"]["skip"])
                    self.assertFalse(steps[-1]["config"]["validate-nico"]["skip"])

    def test_warm_custom_placement_retains_management_without_storage_deletion(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            placement = {"devlab_mode": True, "deployment_id": "54dd1abe-2953-4285-a18a-469b712a17af",
                         "image_fingerprint": "a" * 64}
            profile = root / "devlab.yaml"
            for setting in (None, False):
                if setting is not None:
                    placement["delete_management_storage"] = setting
                profile.write_text(yaml.safe_dump({"management_cluster": placement, "destroy-devlab": {"name": "fleet"}}))
                output = root / str(setting)
                cmd = self.command(root, output, "--dsx-devlab-warm-destroy", "--devlab-profile", str(profile))
                subprocess.run(cmd, capture_output=True, check=True)
                config = yaml.safe_load((output / "destroy-dsx-devlab-warm.yaml").read_bytes())
                stage = config["tasks"]["destroy-nico"]["destroy-nico-microk8s"]
                self.assertTrue(stage["skip"])
                self.assertFalse(stage["delete_management_storage"])
                self.assertIn("retains the running management instance", (output / "README.md").read_text())

    def test_full_devlab_overrides_warm_retention_and_finalizes(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            profile = root / "profile.yaml"
            profile.write_text(yaml.safe_dump({
                "management_cluster": {"devlab_mode": True, "deployment_id": "54dd1abe-2953-4285-a18a-469b712a17af",
                                       "image_fingerprint": "a"*64, "delete_management_storage": False},
                "destroy-devlab": {"name": "fleet", "remove_workers": False,
                                   "retire_image_fingerprints": ["c"*64, "a"*64],
                                   "router": {"workers": ["worker1"], "image_fingerprint": "b"*64}}
            }))
            for mode in ("warm", "full"):
                out = root / mode
                args = ["--cleanup-builder-name", "dante-existing-lab"] if mode == "full" else []
                subprocess.run(self.command(root, out, "--dsx-devlab-" + mode + "-destroy", "--devlab-profile",
                                            str(profile), *args), check=True, capture_output=True)
                workflow = "destroy-dsx-devlab-" + mode
                config = yaml.safe_load((out / (workflow + ".yaml")).read_bytes())
                self.assertEqual(config["tasks"]["destroy-devlab"]["remove_workers"], mode == "full")
                self.assertEqual(config["tasks"]["destroy-nico"]["destroy-nico-microk8s"]["delete_management_storage"], mode == "full")
                final = config["workflows"][workflow][-1]
                self.assertEqual("finalize_root" in final["config"], mode == "full")
                self.assertNotIn("retire_image_fingerprints", config["tasks"]["destroy-devlab"])
                if mode == "full":
                    self.assertEqual(final["config"]["retire_image_fingerprints"], [c*64 for c in "abc"])
                else:
                    self.assertNotIn("retire_image_fingerprints", final["config"])
            invalid = yaml.safe_load(profile.read_text())
            invalid["destroy-devlab"]["retire_image_fingerprints"] = ["old-migration"]
            profile.write_text(yaml.safe_dump(invalid))
            result = subprocess.run(self.command(root, root/"bad", "--dsx-devlab-full-destroy", "--devlab-profile",
                                                 str(profile), "--cleanup-builder-name", "dante-existing-lab"),
                                    capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("full lowercase Incus fingerprints", result.stderr)


    def test_default_full_devlab_pair_and_explicit_host_placement(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.inputs(root)
            profile = {"set-equipment-inventory": {"racks": ["workshop"]},
                       "deploy-devlab": {"site": {"existing_core_service": "nico-api"}, "router": {}, "fleet": {}},
                       "destroy-devlab": {"name": "fleet", "router": {"workers": ["workshop-worker"]}}}
            for legacy in (False, True):
                with self.subTest(legacy=legacy):
                    if legacy:
                        profile["management_cluster"] = {"devlab_mode": False}
                    p = root / "profile.yaml"
                    p.write_text(yaml.safe_dump(profile))
                    out = root / str(legacy)
                    cmd = self.command(root, out, "--dsx-devlab-redeploy", "full", "--devlab-profile", str(p),
                                       "--full-deploy-inputs", str(root/"inputs.json"),
                                       "--cleanup-builder-name", "dante-existing-lab")
                    result = subprocess.run(cmd, capture_output=True, text=True)
                    self.assertEqual(result.returncode, 0, result.stderr)
                    manifest = json.loads((out/"deploy/inputs-manifest.json").read_bytes())
                    destroy = yaml.safe_load((out/"destroy/destroy-dsx-devlab-full.yaml").read_bytes())
                    stage = destroy["tasks"]["destroy-nico"]["destroy-nico-microk8s"]
                    self.assertTrue(destroy["tasks"]["destroy-devlab"]["remove_workers"])
                    self.assertEqual(bool(stage.get("devlab_mode")), not legacy)
                    self.assertEqual("management_cluster" in manifest, not legacy)
                    staging = (out / "deploy/stage-inputs.sh").read_text()
                    config = yaml.safe_load((out / "deploy/deploy-dsx-devlab.yaml").read_bytes())
                    self.assertEqual(config["global"]["dsx_workshop"].get("allow_container_exec", False), not legacy)
                    rest_values = config["tasks"]["deploy-nico"]["deploy-nico-rest"]["values"]
                    self.assertEqual(rest_values.get("nico-rest-api.nodePort.enabled") is False, not legacy)
                    self.assertEqual("Management kubelet host sysctls" in staging, not legacy)
                    if not legacy:
                        self.assertLess(staging.index("Management kubelet host sysctls"), staging.index("python3 -"))
                        self.assertTrue(stage["delete_management_storage"])
                        self.assertEqual(manifest["management_cluster"]["deployment_id"],stage["management"]["deployment_id"])
                        self.assertEqual(manifest["management_cluster"]["instance"],"dsx-management")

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
