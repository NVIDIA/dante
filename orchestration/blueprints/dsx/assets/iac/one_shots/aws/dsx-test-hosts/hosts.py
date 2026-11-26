#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Manage an isolated DSX host workspace without persisting AWS credentials."""

import argparse
import base64
import contextlib
import fcntl
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys


SOURCE_FILES = (
    "providers.tf", "variables.tf", "main.tf", "outputs.tf", "user_data.sh.tftpl",
)
MANIFEST = "workspace.json"
VARIABLES = "terraform.tfvars.json"
PLAN = "reviewed.tfplan"
PLAN_METADATA = "reviewed-plan.json"


class Error(Exception):
    """An actionable operational error, containing no credential material."""


def run(command, *, cwd=None, env=None, capture=False, allowed=(0,)):
    result = subprocess.run(command, cwd=cwd, env=env, text=True, capture_output=capture)
    if result.returncode not in allowed:
        # Captured output can include credential-process output. Never echo it.
        raise Error(f"{Path(command[0]).name} {command[1]} failed (exit {result.returncode}).")
    return result


def json_command(command, **kwargs):
    result = run(command, capture=True, **kwargs)
    try:
        return json.loads(result.stdout)
    except (ValueError, TypeError) as exc:
        raise Error(f"{Path(command[0]).name} returned invalid JSON.") from exc


def write_json(path, value):
    path.write_text(json.dumps(value, indent=2, sort_keys=True) + "\n")
    path.chmod(0o600)


def read_json(path):
    try:
        return json.loads(path.read_text())
    except (OSError, ValueError) as exc:
        raise Error(f"Cannot read valid JSON from {path.name}.") from exc


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def clean_environment():
    env = os.environ.copy()
    for key in list(env):
        if key.startswith(("AWS_ACCESS_KEY", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN",
                           "AWS_SECURITY_TOKEN", "AWS_CONTAINER_CREDENTIALS_", "TF_VAR_",
                           "TF_CLI_ARGS", "TF_LOG")) or key in {
            "AWS_PROFILE", "AWS_DEFAULT_PROFILE", "AWS_ROLE_ARN", "AWS_WEB_IDENTITY_TOKEN_FILE",
            "AWS_ROLE_SESSION_NAME", "TF_DATA_DIR", "TF_WORKSPACE",
        }:
            env.pop(key)
    env.update(AWS_PAGER="", AWS_CLI_AUTO_PROMPT="off")
    return env


def session_environment(config):
    """Use the chosen CLI profile, then independently verify its account."""
    env = clean_environment()
    try:
        credentials = json_command([
            config["aws_bin"], "configure", "export-credentials", "--profile", config["profile"],
            "--format", "process",
        ], env=env)
    except Error as exc:
        raise Error(f"Cannot export credentials for profile {config['profile']!r}; refresh its login.") from exc
    fields = {"AccessKeyId": "AWS_ACCESS_KEY_ID", "SecretAccessKey": "AWS_SECRET_ACCESS_KEY"}
    if not all(isinstance(credentials.get(field), str) and credentials[field] for field in fields):
        raise Error("AWS CLI returned incomplete credentials; refresh the selected profile.")
    env = env.copy()
    for field, name in fields.items():
        env[name] = credentials[field]
    if credentials.get("SessionToken"):
        env["AWS_SESSION_TOKEN"] = credentials["SessionToken"]
    # Terraform and subsequent AWS calls cannot fall back to another SDK profile.
    env.update(AWS_CONFIG_FILE=os.devnull, AWS_SHARED_CREDENTIALS_FILE=os.devnull,
               AWS_EC2_METADATA_DISABLED="true", AWS_REGION=config["region"],
               AWS_DEFAULT_REGION=config["region"])
    identity = json_command([
        config["aws_bin"], "--region", config["region"], "sts", "get-caller-identity",
        "--output", "json", "--no-cli-pager",
    ], env=env)
    if identity.get("Account") != config["expected_account_id"]:
        raise Error("AWS account does not match expected_account_id; no operation was performed.")
    return env


def external_workspace(value):
    workspace = Path(value).expanduser().resolve()
    if any((parent / ".git").exists() for parent in (workspace, *workspace.parents)):
        raise Error("The workspace must be outside every Git checkout; it contains private state and plans.")
    return workspace


def public_key_path(value):
    path = Path(value).expanduser().resolve()
    if path.suffix != ".pub" or not path.is_file():
        raise Error("Select an existing .pub file explicitly; private keys are not accepted.")
    text = path.read_text().strip()
    match = re.fullmatch(r"(ssh-ed25519|ssh-rsa|ecdsa-sha2-\S+) ([A-Za-z0-9+/=]+)(?: [^\r\n]*)?", text)
    if not match:
        raise Error("Each selected .pub file must contain exactly one public SSH key.")
    try:
        base64.b64decode(match[2], validate=True)
    except ValueError as exc:
        raise Error("The selected public key has invalid base64 data.") from exc
    return str(path)


def ssh_cidr(value):
    try:
        network = ipaddress.IPv4Network(value, strict=False)
    except ValueError as exc:
        raise Error("SSH sources must be explicit IPv4 CIDRs.") from exc
    if network.prefixlen == 0:
        raise Error("Unrestricted SSH access is not accepted.")
    return str(network)


def resolve_ami(config, architecture, explicit_ami):
    """Pin a reviewed image once; subsequent plans do not track a moving AMI."""
    env = session_environment(config)
    if explicit_ami:
        args = ["--image-ids", explicit_ami]
    else:
        image_arch = "arm64" if architecture == "arm64" else "amd64"
        args = ["--owners", "099720109477", "--filters",
                f"Name=name,Values=ubuntu/images/hvm-ssd-gp3/ubuntu-noble-24.04-{image_arch}-server-*",
                f"Name=architecture,Values={architecture}", "Name=root-device-type,Values=ebs",
                "Name=virtualization-type,Values=hvm", "Name=state,Values=available"]
    images = aws_json(config, env, "ec2", "describe-images", *args).get("Images", [])
    if not images:
        raise Error("No matching Ubuntu 24.04 AMI is available in this region.")
    image = max(images, key=lambda item: item.get("CreationDate", ""))
    if image.get("Architecture") != architecture or image.get("State") != "available" or image.get("RootDeviceType") != "ebs" or image.get("VirtualizationType") != "hvm":
        raise Error("The AMI must be available, EBS-backed, HVM, and match the requested architecture.")
    print(f"Pinned AMI {image['ImageId']} ({image.get('Name', 'custom image')}); verify it in the saved plan.")
    return image["ImageId"]


def initialize(args):
    workspace = external_workspace(args.workspace)
    if workspace.exists():
        raise Error("The workspace already exists. Use its existing configuration or select a new path.")
    if not re.fullmatch(r"[0-9]{12}", args.expected_account_id):
        raise Error("expected-account-id must contain exactly 12 digits.")
    if not re.fullmatch(r"[a-z][a-z0-9-]{2,29}", args.name):
        raise Error("name must be 3–30 lowercase letters, digits or hyphens, starting with a letter.")
    if args.host_count < 1 or not all(zone.startswith(args.region) for zone in args.zone):
        raise Error("Choose at least one host and availability zones in the selected region.")
    keys = [public_key_path(value) for value in args.ssh_public_key]
    cidrs = [ssh_cidr(value) for value in args.ssh_cidr]
    config = {
        "format_version": 1, "profile": args.profile, "region": args.region, "name": args.name,
        "expected_account_id": args.expected_account_id,
        "aws_bin": args.aws_bin, "terraform_bin": args.terraform_bin,
    }
    ami_id = resolve_ami(config, args.architecture, args.ami_id)
    variables = {
        "name": args.name, "region": args.region, "expected_account_id": args.expected_account_id,
        "ssh_public_key_paths": keys, "ssh_allowed_cidrs": cidrs,
        "instances": {
            f"lab-{index + 1:02d}": {
                "instance_type": args.instance_type, "architecture": args.architecture,
                "availability_zone": args.zone[index % len(args.zone)],
                "ami_id": ami_id,
            }
            for index in range(args.host_count)
        },
    }
    workspace.mkdir(parents=True, mode=0o700)
    workspace.chmod(0o700)
    source = Path(__file__).resolve().parent
    for name in SOURCE_FILES:
        shutil.copyfile(source / name, workspace / name)
        (workspace / name).chmod(0o600)
    config["source_sha256"] = {name: digest(workspace / name) for name in SOURCE_FILES}
    write_json(workspace / MANIFEST, config)
    write_json(workspace / VARIABLES, variables)
    print(f"Created {workspace}. Review {VARIABLES} before planning.", flush=True)
    terraform(workspace, config, clean_environment(), "init", "-input=false")
    terraform(workspace, config, clean_environment(), "validate")


def load_workspace(value):
    workspace = external_workspace(value)
    config = read_json(workspace / MANIFEST)
    variables = read_json(workspace / VARIABLES)
    if config.get("format_version") != 1:
        raise Error("Unsupported workspace format.")
    for name in SOURCE_FILES:
        if not (workspace / name).is_file() or digest(workspace / name) != config.get("source_sha256", {}).get(name):
            raise Error("Workspace Terraform sources changed; preserve this workspace and create a new one for new sources.")
    tf_files = {path.name for path in workspace.glob("*.tf")}
    if tf_files != {name for name in SOURCE_FILES if name.endswith(".tf")} or any(workspace.glob("*.tf.json")):
        raise Error("Unexpected Terraform source files in workspace.")
    if (workspace / "terraform.tfvars").exists() or any(workspace.glob("*.auto.tfvars*")):
        raise Error(f"Use only {VARIABLES}; additional variable files are not accepted.")
    for key in ("name", "region", "expected_account_id"):
        if variables.get(key) != config.get(key):
            raise Error(f"{key} must match the workspace identity; create a new workspace to change it.")
    environment = workspace / ".terraform" / "environment"
    if environment.exists() and environment.read_text().strip() != "default":
        raise Error("Only the default Terraform workspace is supported inside this isolated directory.")
    backend_file = workspace / ".terraform" / "terraform.tfstate"
    if backend_file.exists():
        backend = read_json(backend_file).get("backend", {})
        if backend.get("type") != "local" or backend.get("config", {}).get("path") != "terraform.tfstate":
            raise Error("This workspace must use its original local Terraform state backend.")
    return workspace, config


@contextlib.contextmanager
def operation_lock(workspace):
    with (workspace / ".operation.lock").open("a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError as exc:
            raise Error("Another helper operation is using this workspace.") from exc
        yield


def terraform(workspace, config, env, *args, capture=False, allowed=(0,)):
    return run([config["terraform_bin"], *args], cwd=workspace, env=env, capture=capture, allowed=allowed)


def terraform_json(workspace, config, env, *args):
    return json_command([config["terraform_bin"], *args], cwd=workspace, env=env)


def input_hashes(workspace):
    files = [*SOURCE_FILES, MANIFEST, VARIABLES, ".terraform.lock.hcl"]
    hashes = {name: digest(workspace / name) for name in files if (workspace / name).exists()}
    variables = read_json(workspace / VARIABLES)
    key_paths = list(variables.get("ssh_public_key_paths", []))
    for instance in variables.get("instances", {}).values():
        key_paths.extend(instance.get("ssh_public_key_paths", []))
    for value in key_paths:
        path = Path(public_key_path(value))
        hashes["public-key:" + str(path)] = digest(path)
    return hashes


def plan(workspace, config, env, destroy=False):
    for name in (PLAN, PLAN_METADATA):
        (workspace / name).unlink(missing_ok=True)
    args = ["plan", "-input=false", "-detailed-exitcode", f"-out={PLAN}"]
    if destroy:
        args.append("-destroy")
    terraform(workspace, config, env, *args, allowed=(0, 2))
    write_json(workspace / PLAN_METADATA, {
        "destroy": destroy, "plan_sha256": digest(workspace / PLAN), "inputs": input_hashes(workspace),
    })
    print(f"Saved {workspace / PLAN}. Review the plan above before {'destroy' if destroy else 'apply'}.")


def reviewed_plan(workspace, config, env, destroy, allow_delete):
    metadata = read_json(workspace / PLAN_METADATA)
    if metadata.get("destroy") is not destroy:
        raise Error("This operation needs a new matching plan; use plan --destroy before destroy.")
    if not (workspace / PLAN).is_file() or digest(workspace / PLAN) != metadata.get("plan_sha256"):
        raise Error("The saved plan changed or is missing; create and review a new plan.")
    if input_hashes(workspace) != metadata.get("inputs"):
        raise Error("Configuration, provider lock, or public keys changed since planning; create and review a new plan.")
    data = terraform_json(workspace, config, env, "show", "-json", PLAN)
    deletions = [change["address"] for change in data.get("resource_changes", [])
                 if "delete" in change.get("change", {}).get("actions", [])]
    if deletions and not (destroy or allow_delete):
        raise Error("The plan deletes or replaces resources. Review it and explicitly use --allow-delete if intended.")
    return deletions


def confirm(action, name, yes):
    if yes:
        return
    expected = f"{action} {name}"
    if not sys.stdin.isatty() or input(f"Type {expected!r} to continue: ") != expected:
        raise Error("Operation cancelled. For an already reviewed operation, pass --yes explicitly.")


def apply(workspace, config, env, args):
    destroy = args.command == "destroy"
    reviewed_plan(workspace, config, env, destroy, getattr(args, "allow_delete", False))
    terraform(workspace, config, env, "show", "-no-color", PLAN)
    confirm(args.command, config["name"], args.yes)
    try:
        # Applying this exact saved plan performs no implicit re-plan.
        terraform(workspace, config, env, "apply", "-input=false", PLAN)
    finally:
        (workspace / PLAN_METADATA).unlink(missing_ok=True)


def state_hosts(state):
    hosts = {}
    for resource in state.get("values", {}).get("root_module", {}).get("resources", []):
        if resource.get("mode") != "managed" or resource.get("type") != "aws_instance" or resource.get("name") != "hosts":
            continue
        instance_id = resource.get("values", {}).get("id", "")
        if not re.fullmatch(r"i-(?:[0-9a-f]{8}|[0-9a-f]{17})", instance_id):
            raise Error("Workspace state contains an invalid host instance ID.")
        hosts[instance_id] = resource.get("index")
    return hosts


def aws_json(config, env, *args):
    return json_command([config["aws_bin"], "--region", config["region"], *args,
                         "--output", "json", "--no-cli-pager"], env=env)


def live_hosts(workspace, config, env):
    owned = state_hosts(terraform_json(workspace, config, env, "show", "-json"))
    if not owned:
        return []
    data = aws_json(config, env, "ec2", "describe-instances", "--instance-ids", *sorted(owned))
    instances = [instance for reservation in data["Reservations"] for instance in reservation["Instances"]]
    if {instance["InstanceId"] for instance in instances} != set(owned):
        raise Error("AWS did not return every state-owned host; refusing a partial operation.")
    rows = []
    for instance in instances:
        tags = {tag["Key"]: tag["Value"] for tag in instance.get("Tags", [])}
        name = owned[instance["InstanceId"]]
        if tags.get("Deployment") != config["name"] or tags.get("ManagedBy") != "dante" or tags.get("Name") != f"{config['name']}-{name}":
            raise Error("A state-owned instance has unexpected ownership tags; no instance action was performed.")
        rows.append({"name": name, "instance_id": instance["InstanceId"],
                     "state": instance["State"]["Name"], "instance_type": instance["InstanceType"],
                     "public_ip": instance.get("PublicIpAddress"), "private_ip": instance.get("PrivateIpAddress"),
                     "ssh_command": f"ssh ubuntu@{instance['PublicIpAddress']}" if instance.get("PublicIpAddress") else None})
    return sorted(rows, key=lambda row: row["name"])


def host_action(workspace, config, env, args):
    rows = live_hosts(workspace, config, env)
    print(json.dumps(rows, indent=2), flush=True)
    if args.command == "status":
        return
    if not rows:
        raise Error("There are no hosts in this workspace state.")
    permitted = {"stop": {"running", "stopped"}, "start": {"stopped", "running"}}[args.command]
    if any(row["state"] not in permitted for row in rows):
        raise Error("A host is transitioning or terminated; check status before retrying.")
    desired = "stopped" if args.command == "stop" else "running"
    ids = [row["instance_id"] for row in rows if row["state"] != desired]
    if not ids:
        print(f"All workspace hosts are already {desired}.")
        return
    confirm(args.command, config["name"], args.yes)
    result = aws_json(config, env, "ec2", args.command + "-instances", "--instance-ids", *ids)
    print(json.dumps(result, indent=2))
    print("Request accepted; use status to check progress. EBS and Elastic IPs remain allocated.")


def parser():
    root = argparse.ArgumentParser(description=__doc__)
    commands = root.add_subparsers(dest="command", required=True)
    init = commands.add_parser("init", help="Copy the module into a new private workspace and initialize Terraform.")
    init.add_argument("--workspace", required=True)
    init.add_argument("--profile", required=True)
    init.add_argument("--region", required=True)
    init.add_argument("--expected-account-id", required=True)
    init.add_argument("--name", required=True)
    init.add_argument("--zone", action="append", required=True, help="Repeat to distribute hosts across explicit AZs.")
    init.add_argument("--ssh-public-key", action="append", required=True, help="Explicit .pub path; may be repeated.")
    init.add_argument("--ssh-cidr", action="append", required=True)
    init.add_argument("--host-count", type=int, default=1)
    init.add_argument("--instance-type", default="m8g.metal-24xl")
    init.add_argument("--architecture", choices=("arm64", "x86_64"), default="arm64")
    init.add_argument("--ami-id", help="Pin a reviewed Ubuntu 24.04 AMI in the selected region.")
    init.add_argument("--aws-bin", default="aws")
    init.add_argument("--terraform-bin", default="terraform")
    for command in ("plan", "apply", "status", "stop", "start", "destroy"):
        sub = commands.add_parser(command)
        sub.add_argument("--workspace", required=True)
        if command == "plan":
            sub.add_argument("--destroy", action="store_true", help="Save a destroy plan for the destroy command.")
        if command == "apply":
            sub.add_argument("--allow-delete", action="store_true", help="Allow reviewed deletions and replacements.")
        if command in ("apply", "stop", "start", "destroy"):
            sub.add_argument("--yes", action="store_true", help="Execute the already reviewed operation without a prompt.")
    return root


def main(argv=None):
    os.umask(0o077)
    args = parser().parse_args(argv)
    try:
        if args.command == "init":
            initialize(args)
            return 0
        workspace, config = load_workspace(args.workspace)
        with operation_lock(workspace):
            env = session_environment(config)
            if args.command == "plan":
                plan(workspace, config, env, args.destroy)
            elif args.command in ("apply", "destroy"):
                apply(workspace, config, env, args)
            else:
                host_action(workspace, config, env, args)
        return 0
    except (Error, OSError, KeyboardInterrupt) as exc:
        print(f"Error: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
