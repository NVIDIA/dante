# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Separate NICo/StratumSIM workspace renderer; legacy graphs are not transformed."""
import re
import shlex
from pathlib import Path

from generate_workspace import (
    WORKFLOW_FILES as LEGACY_FILES, VM_LIFECYCLE_TASKS,
    apply_minimum_disk_gb, render_workflow, resolve_git_sha, resolve_ssh_key_path,
)

WORKFLOW_FILES = ("dante-deploy-nico-stratumsim.yaml", "dante-destroy-nico-stratumsim.yaml")
FORBIDDEN = (*VM_LIFECYCLE_TASKS, "nico-add-machine-a-tron-instance",
             "destroy-nico-machine-a-tron", "populate-mock-aifactory-data",
             "destroy-mock-aifactory-data", "nico/machine-a-tron", "nico-mat")


def validate(text, deploy):
    for task in FORBIDDEN:
        if task in text:
            raise ValueError("StratumSIM-only template contains excluded component: " + task)
    required = ["  block_on_exit: always", "  visualizer:\n    enabled: true", "    host: 0.0.0.0"]
    if deploy:
        required += ["    include_machine_a_tron: false", "    expected_machine_count: 1",
                     "    simulate_host_lifecycle: true", "    recreate_linked_machine: false",
                     "    - deploy-stratum-sim", "    - integrate-nico-stratum-sim"]
    else:
        required += ["    - destroy-stratum-sim"]
    for setting in required:
        if setting not in text:
            raise ValueError("StratumSIM-only template missing " + setting.strip())


def generate_stratumsim_workspace(args):
    if args.no_vm_lifecycle:
        raise ValueError("--stratumsim-only is separate from --no-vm-lifecycle; do not combine them")
    output = args.output.expanduser().resolve()
    if any((output / name).exists() for name in LEGACY_FILES):
        raise ValueError("refusing a mixed legacy/StratumSIM workspace; select a new output directory")
    destinations = (*WORKFLOW_FILES, "README.md")
    if not args.force and any((output / name).exists() for name in destinations):
        raise FileExistsError("refusing to overwrite an existing StratumSIM workspace without --force")
    source = args.dante_repo.resolve() / "docs/examples/dsx/stratumsim"
    sha = resolve_git_sha(args.repository, args.revision, args.git_sha)
    key = resolve_ssh_key_path(args.ssh_key_path)
    image = getattr(args, "stratumsim_image", None)
    if image and not re.fullmatch(r"[a-z0-9][a-z0-9./:_-]*(?::(?!latest$)[A-Za-z0-9_][A-Za-z0-9_.-]*|@sha256:[a-f0-9]{64})", image):
        raise ValueError("StratumSIM image requires an explicit version tag or SHA256 digest")
    files = {}
    for name in WORKFLOW_FILES:
        text = render_workflow((source / name).read_text(), args.visualizer_port, args.openapi_port,
                               args.kubernetes_proxy_port, args.workspace_name,
                               args.target_host, args.remote_user, args.repository, args.revision, sha, key)
        text = re.sub(r"(?m)^(      local_port: |    remote_forward_port: )18089$",
                      lambda match: match[1] + str(args.stratumsim_proxy_port), text)
        if image and name == WORKFLOW_FILES[0]:
            text, count = re.subn(r"(?m)^    image: [^\n]+/dante/stratumsim:[^\n]+$", "    image: " + image, text)
            if count != 1:
                raise ValueError("expected exactly one StratumSIM image in the deploy template")
        if args.minimum_disk_gb is not None:
            text = apply_minimum_disk_gb(name, text, args.minimum_disk_gb)
        validate(text, name == WORKFLOW_FILES[0])
        files[name] = text
    readme = (source / "README.md").read_text()
    readme = readme.replace("nico-workspace-1", args.workspace_name).replace("nico-host-1", args.target_host)
    readme = readme.replace("username1", args.remote_user).replace("8888", str(args.visualizer_port))
    readme = readme.replace("@SSH_KEY_MOUNT@", "" if not key else " -v " + shlex.quote(key + ":" + key + ":ro"))
    # Prepare every output before replacing anything, so template validation
    # failures leave an existing workspace intact.
    files["README.md"] = readme
    output.mkdir(parents=True, exist_ok=True)
    (output / "reports").mkdir(exist_ok=True)
    for name, text in files.items():
        (output / name).parent.mkdir(parents=True, exist_ok=True)
        (output / name).write_text(text)
    env = output / ".env"
    if not env.exists():
        env.write_text("SSH_USER=\nSSH_PASSWORD=\n")
        env.chmod(0o600)
