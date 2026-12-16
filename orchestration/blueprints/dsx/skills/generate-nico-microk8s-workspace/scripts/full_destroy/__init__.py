# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Render canonical full or warm teardown, each as a separate workflow."""
import json
from pathlib import Path, PurePosixPath
import re

FILE = "destroy-dsx-full.yaml"
WARM_FILE = "destroy-dsx-warm.yaml"


def register_arguments(parser):
    parser.add_argument("--full-destroy", "--full-dsx-destroy", dest="full_destroy", action="store_true", help="Generate the separate full DSX teardown: NICo, StratumSIM, RMS, DPF and VM resources")
    parser.add_argument("--warm-destroy", "--warm-dsx-destroy", dest="warm_destroy", action="store_true", help="Remove the DSX workloads and modeled VMs while retaining host infrastructure and build inputs")
    parser.add_argument("--full-destroy-root", help="Existing dedicated remote deployment root; required for --full-destroy")
    parser.add_argument("--cleanup-builder-name", help="Exact existing DANTE-owned Buildx builder; required for --full-destroy")
    parser.add_argument("--cleanup-dpf-builder-name", help="Optional second owned builder, taken from the selected deployment's build-dpf configuration")
    parser.add_argument("--cleanup-stratum-namespace", default="stratumsim")
    parser.add_argument("--cleanup-stratum-name", default="stratumsim")
    parser.add_argument("--cleanup-rms-namespace", default="rack-manager")
    parser.add_argument("--cleanup-rms-release", default="rack-manager")


def validate_arguments(parser, args, ports):
    redeploy = getattr(args, "dsx_redeploy", None)
    if args.full_destroy and args.warm_destroy:
        parser.error("select either full or warm destroy")
    if not (args.full_destroy or args.warm_destroy or redeploy):
        if args.full_destroy_root or args.cleanup_builder_name or args.cleanup_dpf_builder_name:
            parser.error("cleanup paths and builders require full/warm destroy or --dsx-redeploy")
        return
    if args.full_stack or getattr(args, "full_deploy", False):
        parser.error("--full-destroy is a separate profile with both VM and DPF cleanup enabled")
    warm = args.warm_destroy or redeploy == "warm"
    if not args.full_destroy_root or (not warm and not args.cleanup_builder_name):
        parser.error("teardown requires --full-destroy-root; full teardown also requires --cleanup-builder-name")
    # Never infer cleanup paths from a new local workspace or accept a parent
    # directory: this profile targets one existing deployment under ~/nico/.
    root = PurePosixPath(args.full_destroy_root)
    parent = PurePosixPath("/home") / args.remote_user / "nico"
    if root.parent != parent or root.name in (".", "..") or str(root) != args.full_destroy_root or not re.fullmatch(r"[a-z0-9][a-z0-9_-]*", root.name):
        parser.error("--full-destroy-root must name one dedicated /home/<remote-user>/nico/<deployment> directory")
    if args.cleanup_builder_name and not re.fullmatch(r"dante-[a-z0-9][a-z0-9_-]*", args.cleanup_builder_name):
        parser.error("--cleanup-builder-name must select an explicitly named dante- builder")
    if args.cleanup_dpf_builder_name and not re.fullmatch(r"dante-[a-z0-9][a-z0-9_-]*", args.cleanup_dpf_builder_name):
        parser.error("--cleanup-dpf-builder-name must select an explicitly named dante- builder")
    for value in (args.cleanup_stratum_namespace, args.cleanup_stratum_name, args.cleanup_rms_namespace, args.cleanup_rms_release):
        if len(value) > 40 or not re.fullmatch(r"[a-z0-9](?:[-a-z0-9]*[a-z0-9])?", value):
            parser.error("cleanup component names must be DNS labels of at most 40 characters")


def generate_if_selected(args):
    if not (args.full_destroy or args.warm_destroy):
        return False
    from generate_workspace import examples_directory, workflow_directory, render_workflow, resolve_ssh_key_path
    warm = args.warm_destroy
    filename = WARM_FILE if warm else FILE
    workflow = "destroy-dsx-warm" if warm else "destroy-dsx-full"
    from devlab_profile import DEVLAB_WORKFLOWS, configure_devlab, devlab_only, write_private_workflow
    template = filename
    guestless = getattr(args, "devlab_mode", None)
    if guestless:
        workflow = DEVLAB_WORKFLOWS[guestless]
        filename = workflow + ".yaml"
    output = args.output.expanduser().resolve()
    # Refuse a mixed workspace so its only runnable workflow is full teardown.
    if output.exists() and any(p.name != filename for p in output.glob("*.yaml")):
        raise ValueError("full teardown requires a separate workspace without other workflow YAML files")
    if not args.force and any((output / name).exists() for name in (filename, "README.md")):
        raise FileExistsError("refusing to replace a full teardown workspace without --force")
    text = (workflow_directory(args.dante_repo) / template).read_text()
    text = render_workflow(text, args.visualizer_port, args.openapi_port, args.kubernetes_proxy_port,
                           args.workspace_name, args.target_host, args.remote_user,
                           args.repository, args.revision, args.git_sha or "", resolve_ssh_key_path(args.ssh_key_path))
    text = text.replace('  user: ""', "  user: " + json.dumps(args.remote_user))
    for marker, value in {
        "REMOTE_ROOT": args.full_destroy_root,
        "BUILD_CACHE_BUILDER": args.cleanup_builder_name or "",
        "DPF_CACHE_BUILDER": args.cleanup_dpf_builder_name or "",
        "DPF_CACHE_SKIP": "false" if args.cleanup_dpf_builder_name else "true",
        "STRATUM_NAMESPACE": args.cleanup_stratum_namespace,
        "STRATUM_NAME": args.cleanup_stratum_name,
        "RMS_NAMESPACE": args.cleanup_rms_namespace,
        "RMS_RELEASE": args.cleanup_rms_release,
    }.items():
        text = text.replace("@" + marker + "@", value)
    if re.search(r"@[A-Z_]+@|REPLACE_WITH_", text):
        raise ValueError("unresolved full teardown template input")
    retention = ("Warm teardown removes workloads, their managed databases/PVs and modeled VMs; "
                 "it retains source, images, both build caches, MicroK8s, registry/data, VM disks, daemon and host dependencies. "
                 if warm else "Full teardown removes the selected owned host/runtime/build resources and VM disks after VM teardown succeeds. ")
    sequence = ("NICo applications, StratumSIM, RMS, then NICo infrastructure. " if warm else
                "NICo applications, StratumSIM, RMS, optional DPF build-cache cleanup, then NICo infrastructure. ")
    if getattr(args, "devlab_profile", None):
        sequence = "`destroy-devlab`, " + sequence
    if guestless:
        retention = ("Warm teardown retains the registry, sources and build caches. " if warm else
                     "Full teardown removes the deployment-owned infrastructure and build caches. ")
    readme = ("# DSX " + ("warm" if warm else "full") + " teardown\n\n"
              "Generated from the canonical " + ("warm" if warm else "full") + " teardown template. No deployment workflow is included.\n\n"
              "Remote deployment root: `" + args.full_destroy_root + "`.\n\n"
              "Run `dante execute --workspace " + str(getattr(args, "final_output", output)) + " --config " + filename +
              " --workflow " + workflow + "`.\n\n"
              "The task order is " + sequence +
              "Runtime ownership and caller checks remain enabled. A failure stops later tasks; "
              "inspect the report before retrying. " + retention +
              "SSH keys stay outside the workspace. Container launches must mount the selected key read-only "
              "and publish 127.0.0.1:" + str(args.visualizer_port) + ":" + str(args.visualizer_port) + ".\n")
    # Resolve and validate all inputs before writing either output.
    text = configure_devlab(text, template, getattr(args, "devlab_profile", None), guestless=bool(guestless), remote_root=args.full_destroy_root)
    if guestless:
        text = devlab_only(text, Path(template).stem, workflow)
        import yaml
        rendered = yaml.safe_load(text)
        teardown = rendered["tasks"]["destroy-devlab"]
        extra_images = teardown.pop("retire_image_fingerprints", [])
        if not warm:
            if not isinstance(extra_images, list):
                raise ValueError("retire_image_fingerprints must be a list of full Incus fingerprints")
            pins = extra_images.copy()
            for component in ("router", "management"):
                pin = teardown.get(component, {}).get("image_fingerprint")
                if pin:
                    pins.append(pin)
            if any(not isinstance(pin, str) or not re.fullmatch(r"[0-9a-f]{64}", pin) for pin in pins):
                raise ValueError("full DevLab image cleanup requires full lowercase Incus fingerprints")
            pins = sorted(set(pins))
            rendered["workflows"][workflow].append({"name": "destroy-devlab", "config": {
                "finalize_root": args.full_destroy_root, "rack_builder": args.cleanup_builder_name,
                "retire_image_fingerprints": pins}})
            readme += ("\nThe last destroy-devlab step verifies infrastructure teardown and removes the "
                       "rack build cache, its imported images, fleet software service groups, staged inputs "
                       "and management ownership files. For legacy shared caches supply legacy_rack_images "
                       "from the matching deploy-devlab checkpoint and inspect the host for other recorded artifacts.\n")
            if pins:
                readme += "\nFull destroy removes the following Incus images and their aliases once unused:\n\n"
                readme += "".join(f"- `{pin}`\n" for pin in pins)
        text = yaml.safe_dump(rendered, sort_keys=False)
        stage = rendered["tasks"]["destroy-nico"]["destroy-nico-microk8s"]
        if stage.get("devlab_mode"):
            storage = ("retains the running management instance and its volumes" if stage.get("skip") else
                       "removes the management instance and its two data volumes")
            readme += f"\nThis workflow {storage} for `default/dsx-management` (deployment `{stage['management']['deployment_id']}`).\n"
            if stage["delete_management_storage"]:
                readme += ("\nVerify the old management instance, its two owned volumes and exported host kubeconfig "
                           "are gone before deploying. Record the new instance UUID and Kubernetes kube-system UID after deployment.\n")
        elif warm:
            readme += "\nThis host-mode workflow retains the MicroK8s installation.\n"
    output.mkdir(parents=True, exist_ok=True)
    (output / "reports").mkdir(exist_ok=True)
    if getattr(args, "devlab_profile", None):
        write_private_workflow(output / filename, text.encode())
    else:
        (output / filename).write_text(text)
    (output / "README.md").write_text(readme)
    env = output / ".env"
    if guestless:
        from generate_workspace import write_workspace_env
        write_workspace_env(output)
    elif not env.exists():
        env.write_text("SSH_USER=\nSSH_PASSWORD=\nNICO_DEV_CLIENT_SECRET=\nNICO_DEV_ADMIN_PASSWORD=\n")
        env.chmod(0o600)
    return True
