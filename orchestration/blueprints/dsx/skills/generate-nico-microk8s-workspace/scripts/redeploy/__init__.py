# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Generate two canonical workspaces and their ordered redeployment plan."""
import copy
import json
from pathlib import Path
import tempfile


def register_arguments(parser):
    group = parser.add_mutually_exclusive_group()
    group.add_argument("--dsx-mirage-redeploy", choices=("warm", "full"), help="Generate paired Mirage destroy and deploy workspaces; warm mode verifies retained NICo images")
    group.add_argument("--dsx-redeploy", choices=("warm", "full"), help="Generate separate destroy and full-deploy workspaces with an explicit success gate between them")


def validate_arguments(parser, args, ports):
    if not args.dsx_redeploy:
        return
    if args.full_deploy or args.full_destroy or args.warm_destroy or args.full_stack:
        parser.error("--dsx-redeploy selects both phases; omit standalone profile flags")
    if args.force:
        parser.error("--dsx-redeploy creates a fresh plan; regenerate corrections in the selected phase workspace")
    # Both phases operate on the selected deployment identity. In particular,
    # warm retention must not accidentally apply to a different remote root.
    expected = "/home/" + args.remote_user + "/nico/" + args.workspace_name
    if args.full_destroy_root != expected:
        parser.error("--dsx-redeploy requires the selected workspace identity to match --full-destroy-root")


def generate_if_selected(args):
    if not args.dsx_redeploy:
        return False
    from full_deploy import FILE as DEPLOY_FILE, generate_if_selected as deploy
    from full_destroy import FILE as DESTROY_FILE, WARM_FILE, generate_if_selected as destroy
    output = args.output.expanduser().resolve()
    if output.exists() and any(output.iterdir()):
        raise FileExistsError("redeployment requires a new local plan workspace; existing reports are never replaced")
    output.parent.mkdir(parents=True, exist_ok=True)
    destroy_file = WARM_FILE if args.dsx_redeploy == "warm" else DESTROY_FILE
    deploy_file = DEPLOY_FILE
    if args.dsx_mirage_redeploy:
        from mirage_profile import MIRAGE_WORKFLOWS
        destroy_file = MIRAGE_WORKFLOWS[args.dsx_mirage_redeploy+"_destroy"] + ".yaml"
        deploy_file = MIRAGE_WORKFLOWS["full_deploy"] + ".yaml"
    # Render both canonical graphs off to the side. An invalid deployment input
    # cannot leave a usable destroy-only half of a requested redeployment plan.
    with tempfile.TemporaryDirectory(prefix=".dsx-plan-", dir=output.parent) as tmp:
        staged = Path(tmp)
        first = copy.deepcopy(args)
        first.full_destroy = args.dsx_redeploy == "full"
        first.warm_destroy = args.dsx_redeploy == "warm"
        first.dsx_redeploy = None
        first.output = staged / "destroy"
        first.final_output = output / "destroy"
        if args.dsx_mirage_redeploy:
            first.mirage_mode = args.dsx_mirage_redeploy+"_destroy"
        destroy(first)
        if args.dsx_mirage_redeploy == "full":
            import yaml
            rendered = yaml.safe_load((first.output / destroy_file).read_bytes())
            stage = rendered["tasks"]["destroy-nico"]["destroy-nico-microk8s"]
            if stage.get("mirage_mode") and not stage.get("delete_management_storage"):
                raise ValueError("a fresh full management redeployment requires delete_management_storage: true; use standalone full destroy to retain detached volumes")
        second = copy.deepcopy(args)
        second.full_deploy = True
        second.dsx_redeploy = None
        second.output = staged / "deploy"
        if args.dsx_mirage_redeploy:
            second.mirage_mode = "full_deploy"
        deploy(second)
        plan = {
            "schema_version": 1,
            "operation": "dsx-mirage-redeploy" if args.dsx_mirage_redeploy else "dsx-redeploy",
            "destroy_mode": args.dsx_redeploy,
            "target": {"host": args.target_host, "user": args.remote_user, "remote_root": args.full_destroy_root},
            "phases": [
                {"id": "destroy", "workspace": "destroy", "config": destroy_file,
                 "workflow": Path(destroy_file).stem},
                {"id": "deploy", "workspace": "deploy", "config": deploy_file,
                 "workflow": Path(deploy_file).stem, "requires_phase": "destroy",
                 "requires_terminal_status": "completed", "requires_resource_checks": True},
            ],
        }
        (staged / "dsx-plan.json").write_text(json.dumps(plan, indent=2) + "\n")
        (staged / "README.md").write_text(
            "# DSX redeployment plan\n\n"
            "Execute the separate destroy/ and deploy/ workflows in dsx-plan.json order. "
            "The deployment phase requires a successful terminal destroy report and resource checks. "
            "Use separate reports and runners; do not mix their task lists. "
            "Resume the interrupted phase through its existing report instead of repeating completed phases.\n")
        if output.exists():
            output.rmdir()  # Only an empty destination was accepted above.
        staged.rename(output)
    return True
