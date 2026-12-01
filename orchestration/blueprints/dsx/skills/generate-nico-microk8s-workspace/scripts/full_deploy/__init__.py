# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Render the canonical eight-task deployment and its explicit DPF inputs."""
import base64
import hashlib
import ipaddress
import json
from pathlib import Path
import re

FILE = "deploy-dsx-full.yaml"
INPUT_FILES = ("argo-cd.yaml", "kamaji.yaml", "maintenance-operator.yaml",
               "node-feature-discovery.yaml", "operator.yaml", "datastore.yaml", "cluster.yaml")
REQUIRED = {"nico_repository", "nico_revision", "stratum_repository", "stratum_revision",
            "rms_repository", "rms_revision", "bazel_path", "control_plane_ip", "target_node_name"}


def register_arguments(parser):
    parser.add_argument("--full-deploy", "--full-dsx-deploy", dest="full_deploy", action="store_true", help="Generate the canonical eight-task full DSX deployment: NICo/RMS/StratumSIM/DPF/VM")
    group = parser.add_mutually_exclusive_group()
    for flag, mode in (("--dsx-mirage-deploy", "full_deploy"),
                       ("--dsx-mirage-warm-destroy", "warm_destroy"),
                       ("--dsx-mirage-full-destroy", "full_destroy")):
        group.add_argument(flag, dest="mirage_mode", action="store_const", const=mode,
                           help="Generate the Mirage-only " + mode.replace("_", " ") + " workflow")
    parser.add_argument("--mirage-profile", type=Path, help="Private YAML with set-equipment-inventory, deploy-mirage and/or destroy-mirage task settings for the selected phases")
    parser.add_argument("--full-deploy-inputs", type=Path, help="Private JSON containing exact source commits and target build inputs")
    parser.add_argument("--full-deploy-dataset", type=Path, help="Equipment YAML copied into the new full deployment workspace")


def validate_arguments(parser, args, ports):
    if not (args.full_deploy or getattr(args, "dsx_redeploy", None)):
        if args.full_deploy_inputs or args.full_deploy_dataset:
            parser.error("full deployment inputs require --full-deploy")
        return
    if args.full_destroy or args.warm_destroy or args.full_stack:
        parser.error("--full-deploy is a separate profile; do not combine workflow families")
    if not args.full_deploy_inputs or not args.full_deploy_dataset:
        parser.error("--full-deploy requires --full-deploy-inputs and --full-deploy-dataset")


def read_inputs(path):
    values = json.loads(path.expanduser().read_text())
    if not isinstance(values, dict) or not REQUIRED <= values.keys() or values.keys() - REQUIRED - {"git_config_path", "stratum_runtime_binary"}:
        raise ValueError("full deployment JSON must contain the documented inputs only")
    for key, value in values.items():
        if not isinstance(value, str) or not value or not re.fullmatch(r"[A-Za-z0-9:/._@+-]+", value):
            raise ValueError("invalid full deployment input: " + key)
    for name in ("nico_revision", "stratum_revision", "rms_revision"):
        if not re.fullmatch(r"[a-f0-9]{40}", values[name]):
            raise ValueError(name + " must be a full immutable Git commit")
    for name in ("bazel_path", "git_config_path"):
        if name in values and not values[name].startswith("/"):
            raise ValueError(name + " must be absolute on the target host")
    if values.get("stratum_runtime_binary", "/stratumsim") not in {"/stratumsim", "/infrasim"}:
        raise ValueError("stratum_runtime_binary must be /stratumsim or /infrasim")
    ipaddress.IPv4Address(values["control_plane_ip"])
    if not re.fullmatch(r"[a-z0-9](?:[-a-z0-9.]*[a-z0-9])?", values["target_node_name"]):
        raise ValueError("target_node_name must match the target Kubernetes hostname")
    return values


def generate_if_selected(args):
    if not args.full_deploy:
        return False
    from generate_workspace import examples_directory, orchestration_root, workflow_directory, render_workflow, resolve_ssh_key_path
    from mirage_profile import MIRAGE_WORKFLOWS, configure_chart_registry, configure_chassis_login, configure_mirage, mirage_dpf_input, mirage_only, write_private_workflow
    guestless = getattr(args, "mirage_mode", None)
    filename = MIRAGE_WORKFLOWS[guestless] + ".yaml" if guestless else FILE
    values = read_inputs(args.full_deploy_inputs)
    if not re.fullmatch(r"[a-z_][a-z0-9_-]*", args.remote_user):
        raise ValueError("full deployment requires a simple target login name")
    if not re.fullmatch(r"[a-z0-9][a-z0-9.-]*", args.target_host):
        raise ValueError("full deployment requires a target hostname")
    output = args.output.expanduser().resolve()
    if output.exists() and any(p.name != filename for p in output.glob("*.yaml")):
        raise ValueError("full deployment requires a separate workspace without other workflow YAML files")
    if not args.force and any((output / name).exists() for name in (filename, "README.md", "configuration.md", "stage-inputs.sh", "inputs-manifest.json", "datasets/equipment.yaml")):
        raise FileExistsError("refusing to replace a full deployment workspace without --force")
    dataset = args.full_deploy_dataset.expanduser().read_bytes()
    if not dataset.strip() or args.full_deploy_dataset.suffix.lower() not in (".yaml", ".yml"):
        raise ValueError("full deployment requires a nonempty equipment YAML")
    remote_root = "/home/" + args.remote_user + "/nico/" + args.workspace_name
    markers = {key.upper(): value for key, value in values.items()}
    markers.update(FULL_ROOT=remote_root, WORKSPACE_NAME=args.workspace_name, REMOTE_USER=args.remote_user,
                   STRATUM_TAG=values["stratum_revision"][:12], RMS_TAG=values["rms_revision"][:12],
                   GIT_CONFIG_PATH=values.get("git_config_path", ""),
                   STRATUM_RUNTIME_BINARY=values.get("stratum_runtime_binary", "/stratumsim"))
    def render(text):
        for marker, value in markers.items():
            text = text.replace("@" + marker + "@", value)
        if re.search(r"@[A-Z_]+@|REPLACE_WITH_", text):
            raise ValueError("unresolved full deployment template input")
        return text
    examples = examples_directory(args.dante_repo)
    text = render_workflow((workflow_directory(args.dante_repo) / FILE).read_text(), args.visualizer_port, args.openapi_port,
                           args.kubernetes_proxy_port, args.workspace_name, args.target_host, args.remote_user,
                           values["nico_repository"], values["nico_revision"], values["nico_revision"],
                           resolve_ssh_key_path(args.ssh_key_path))
    text = configure_mirage(render(text), FILE, getattr(args, "mirage_profile", None), guestless=bool(guestless), remote_root=remote_root)
    if guestless:
        text = mirage_only(text, Path(FILE).stem, Path(filename).stem)
        import yaml
        mirage_config = yaml.safe_load(text)
        if mirage_config["tasks"]["deploy-nico"]["deploy-nico-microk8s"].get("mirage_mode"):
            markers["TARGET_NODE_NAME"] = "dsx-management"
        if getattr(args, "dsx_mirage_redeploy", None) == "warm":
            mirage_config["tasks"]["deploy-nico"]["build-nico-images"]["reuse_retained_images"] = True
        configure_chart_registry(mirage_config, values["control_plane_ip"])
    files = {filename: text.encode(), "datasets/equipment.yaml": dataset}
    inputs = {}
    for name in INPUT_FILES:
        template = render((examples / "full-deploy-inputs" / name).read_text())
        if guestless:
            template = mirage_dpf_input(name, template, mirage_config, values["control_plane_ip"])
        content = template.encode()
        files["config/dpf/" + name] = content
        inputs[name] = {"sha256": hashlib.sha256(content).hexdigest(), "base64": base64.b64encode(content).decode()}
    manifest = {"remote_root": remote_root, "files": inputs}
    # The staging script only writes these seven generated configuration files.
    # Host provisioning, source builds and Kubernetes changes remain task-owned.
    stage = (Path(__file__).with_name("stage-inputs.py.tmpl")).read_text()
    stage = stage.replace("@PAYLOAD_JSON@", repr(json.dumps(manifest, sort_keys=True)))
    precheck = ""
    if guestless and mirage_config["tasks"]["deploy-nico"]["deploy-nico-microk8s"].get("mirage_mode"):
        repo = orchestration_root(args.dante_repo)
        lib = repo / "blueprints/dsx/lib" if (repo / "blueprints/dsx").is_dir() else repo / "src/dante/pkg/dsx"
        precheck = (lib / "mirage/management/check-kubelet-sysctls.sh").read_text()
    files["stage-inputs.sh"] = ("#!/usr/bin/env bash\nset -euo pipefail\n" + precheck + "\npython3 - <<'DANTE_FULL_DEPLOY_INPUTS'\n" + stage + "\nDANTE_FULL_DEPLOY_INPUTS\n").encode()
    receipt = {"remote_root": remote_root, "sources": values,
               "dataset_sha256": hashlib.sha256(dataset).hexdigest(),
               "files": {name: item["sha256"] for name, item in inputs.items()}}
    if guestless:
        stage = mirage_config["tasks"]["deploy-nico"]["deploy-nico-microk8s"]
        if stage.get("mirage_mode"):
            receipt["management_cluster"] = {
                "instance": "dsx-management", "project": "default",
                "deployment_id": stage["management"]["deployment_id"],
                "storage_pool": stage["management"]["storage_pool"],
            }
    files["inputs-manifest.json"] = (json.dumps(receipt, indent=2, sort_keys=True) + "\n").encode()
    if guestless:
        _, cluster = yaml.safe_load_all(files["config/dpf/cluster.yaml"])
        target = {"cluster": cluster["metadata"]["name"], "namespace": cluster["metadata"]["namespace"],
                  "address": values["control_plane_ip"]}
        mirage = mirage_config["tasks"]["deploy-mirage"]
        if mirage.setdefault("tenant_endpoint", target) != target:
            raise ValueError("Mirage tenant_endpoint must match the generated DPUCluster and control_plane_ip")
        files[filename] = yaml.safe_dump(mirage_config, sort_keys=False).encode()
        files["README.md"] = (examples / "full-deploy-inputs/mirage.md").read_bytes()
    else:
        readme = render((examples / "full-deploy-inputs/README.md").read_text()).replace("8888", str(args.visualizer_port))
        if getattr(args, "mirage_profile", None):
            readme = readme.replace("The canonical order is:", "The workflow starts with `set-equipment-inventory`. "
                                    "It runs the following platform tasks in order and finishes with `deploy-mirage`.")
        files["README.md"] = readme.encode()
        files["configuration.md"] = render((examples / "full-deploy-inputs/configuration.md").read_text()).encode()
    # Validate every source/input before the first workspace write. Credentials
    # and the external SSH key are never included in this generated manifest.
    output.mkdir(parents=True, exist_ok=True)
    (output / "reports").mkdir(exist_ok=True)
    if guestless and mirage.get("router", {}).get("workers") and mirage.get("fleet", {}).get("require_dpf_ingestion"):
        configure_chassis_login(output, mirage)
        files[filename] = yaml.safe_dump(mirage_config, sort_keys=False).encode()
    for name, content in files.items():
        destination = output / name
        destination.parent.mkdir(parents=True, exist_ok=True)
        if name == filename and getattr(args, "mirage_profile", None):
            write_private_workflow(destination, content)
        else:
            destination.write_bytes(content)
    (output / "stage-inputs.sh").chmod(0o700)
    from generate_workspace import examples_directory, workflow_directory, write_workspace_env
    write_workspace_env(output)
    return True
