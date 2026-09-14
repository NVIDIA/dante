#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Generate a NICo MicroK8s workspace from Dante's canonical templates."""

from __future__ import annotations

import argparse
import json
import re
import shlex
import subprocess
from pathlib import Path

from dpf_workspace import DPF_README_TEMPLATE, DPF_TEMPLATE, dpf_readme_source, dpf_workflow_sources

WORKFLOW_FILES = (
    "dante-deploy-nico-microk8s.yaml",
    "dante-destroy-nico-microk8s.yaml",
    "dante-nico-microk8s.yaml",
)
README_TEMPLATE = "NICO_MICROK8S_WORKSPACE.md"
GIT_SHA_PLACEHOLDER = "REPLACE_WITH_INFRA_CONTROLLER_GIT_SHA"
FULL_GIT_SHA = re.compile(r"^[0-9a-fA-F]{40}$")
DIAGNOSE_TAIL_LINES = 200
DIAGNOSE_FOLLOW_SECONDS = 0
ANALYSIS_SAFETY_SETTINGS = (
    "    include_metrics: true\n",
)
# The tasks that own the scalable managed-host lab and its NICo Machines. They
# are dropped as a set, never individually: deploy-nico-vms
# needs the prereqs task to have installed KVM and vhost_vsock, the Machine flow
# needs the deployed topology, and deregistration must not outlive that flow.
VM_LIFECYCLE_TASKS = (
    "install-nico-vm-prereqs",
    "deploy-nico-vms",
    "exercise-nico-machine-flow",
    "deregister-nico-machines",
    "destroy-nico-vms",
    "uninstall-nico-vm-prereqs",
)
FULL_EXPECTED_MACHINE_COUNT = 13
REDUCED_EXPECTED_MACHINE_COUNT = 10
DEFAULT_VM_MACHINE_COUNT = 3
DEFAULT_FORCE_INJECT_COUNT = 1
VM_LIFECYCLE_REQUIREMENTS = {
    "dante-deploy-nico-microk8s.yaml": (
        "  install-nico-vm-prereqs:\n",
        "  deploy-nico-vms:\n",
        "  exercise-nico-machine-flow:\n",
        "    metallb_internal_range: 192.168.176.200-192.168.176.220\n",
        "    metallb_external_range: 192.168.176.221-192.168.176.230\n",
        "    lab_admin_cidr: 192.168.49.0/24\n",
        "    lab_oob_cidr: 192.168.50.0/24\n",
        "    machines: 3\n",
        "    force_inject: 1\n",
        "    expected_machine_count: 13\n",
        "    - deploy-nico-site-agent\n"
        "    - install-nico-vm-prereqs\n"
        "    - deploy-nico-vms\n"
        "    - exercise-nico-machine-flow\n"
        "    - nico-add-machine-a-tron-instance\n"
        "    - populate-mock-aifactory-data\n",
        "    - exercise-nico-machine-flow\n"
        "    - name: nico-add-machine-a-tron-instance\n",
    ),
    "dante-destroy-nico-microk8s.yaml": (
        "  deregister-nico-machines:\n",
        "  destroy-nico-vms:\n",
        "  uninstall-nico-vm-prereqs:\n",
        "    deregister_all: true\n",
        "    cleanup_expected_machines: false\n",
        "    - destroy-nico-machine-a-tron\n"
        "    - deregister-nico-machines\n"
        "    - destroy-nico-vms\n"
        "    - destroy-nico-site-agent\n",
        "    - destroy-nico-registry\n"
        "    - uninstall-nico-vm-prereqs\n"
        "    - analyze-nico-run\n",
    ),
    "dante-nico-microk8s.yaml": (
        "  install-nico-vm-prereqs:\n",
        "  deploy-nico-vms:\n",
        "  exercise-nico-machine-flow:\n",
        "    metallb_internal_range: 192.168.176.200-192.168.176.220\n",
        "    metallb_external_range: 192.168.176.221-192.168.176.230\n",
        "    lab_admin_cidr: 192.168.49.0/24\n",
        "    lab_oob_cidr: 192.168.50.0/24\n",
        "    machines: 3\n",
        "    force_inject: 1\n",
        "  deregister-nico-machines:\n",
        "  destroy-nico-vms:\n",
        "  uninstall-nico-vm-prereqs:\n",
        "    expected_machine_count: 13\n",
        "    deregister_all: true\n",
        "    cleanup_expected_machines: false\n",
        "    - deploy-nico-site-agent\n"
        "    - install-nico-vm-prereqs\n"
        "    - deploy-nico-vms\n"
        "    - exercise-nico-machine-flow\n"
        "    - nico-add-machine-a-tron-instance\n"
        "    - populate-mock-aifactory-data\n",
        "    - destroy-nico-machine-a-tron\n"
        "    - deregister-nico-machines\n"
        "    - destroy-nico-vms\n"
        "    - destroy-nico-site-agent\n",
        "    - destroy-nico-registry\n"
        "    - uninstall-nico-vm-prereqs\n"
        "    - analyze-nico-run\n",
    ),
}

# The orderings --no-vm-lifecycle is expected to leave behind, asserted for the
# same reason VM_LIFECYCLE_REQUIREMENTS is asserted for the canonical shape: a
# reduced graph is still a graph whose order matters, and a template edit that
# renamed or reordered a neighbouring task would otherwise silently produce a
# different reduced graph under the same flag.
NO_VM_LIFECYCLE_REQUIREMENTS = {
    "dante-deploy-nico-microk8s.yaml": (
        "    expected_machine_count: 10\n",
        "    - deploy-nico-site-agent\n"
        "    - nico-add-machine-a-tron-instance\n"
        "    - populate-mock-aifactory-data\n",
    ),
    "dante-destroy-nico-microk8s.yaml": (
        "    - destroy-nico-machine-a-tron\n"
        "    - destroy-nico-site-agent\n",
        "    - destroy-nico-registry\n"
        "    - analyze-nico-run\n",
    ),
    "dante-nico-microk8s.yaml": (
        "    expected_machine_count: 10\n",
        "    - deploy-nico-site-agent\n"
        "    - nico-add-machine-a-tron-instance\n"
        "    - populate-mock-aifactory-data\n",
        "    - destroy-nico-machine-a-tron\n"
        "    - destroy-nico-site-agent\n",
        "    - destroy-nico-registry\n"
        "    - analyze-nico-run\n",
    ),
}


def workspace_slug(value: str) -> str:
    slug = re.sub(r"[^a-z0-9_.-]+", "-", value.strip().lower()).strip("-._")
    if not slug:
        raise argparse.ArgumentTypeError("workspace name must contain a letter or number")
    return slug


def default_repo_root() -> Path:
    return Path(__file__).resolve().parents[5]


def default_output(workspace_name: str) -> Path:
    return Path.home() / workspace_name


def workspace_display_name(workspace_name: str) -> str:
    return " ".join(
        "NICo" if part == "nico" else part.capitalize()
        for part in re.split(r"[-_.]+", workspace_name)
        if part
    )


def resolve_git_sha(repository: str, revision: str, explicit_git_sha: str | None = None) -> str:
    if explicit_git_sha:
        if not FULL_GIT_SHA.fullmatch(explicit_git_sha.strip()):
            raise ValueError("--git-sha must be a complete 40-character hexadecimal commit SHA")
        return explicit_git_sha.strip().lower()

    revision = revision.strip()
    if FULL_GIT_SHA.fullmatch(revision):
        return revision.lower()
    if repository.startswith("REPLACE_WITH_") or revision.startswith("REPLACE_WITH_"):
        return GIT_SHA_PLACEHOLDER

    try:
        result = subprocess.run(
            ["git", "ls-remote", "--exit-code", repository, revision],
            check=True,
            capture_output=True,
            text=True,
        )
    except (OSError, subprocess.CalledProcessError) as error:
        raise ValueError(
            f"could not resolve revision {revision!r} from {repository!r}; "
            "pass --git-sha with the checked-out commit"
        ) from error

    candidates = [line.split()[0] for line in result.stdout.splitlines() if line.split()]
    if not candidates or not FULL_GIT_SHA.fullmatch(candidates[0]):
        raise ValueError(
            f"revision {revision!r} did not resolve to a complete commit SHA; "
            "pass --git-sha explicitly"
        )
    return candidates[0].lower()


def resolve_ssh_key_path(ssh_key_path: Path | None) -> str:
    if ssh_key_path is None:
        return ""

    resolved = ssh_key_path.expanduser().resolve()
    if not resolved.is_file():
        raise FileNotFoundError(f"SSH private key is not a regular file: {resolved}")
    return str(resolved)


def render_workflow(
    text: str,
    visualizer_port: int,
    openapi_port: int,
    kubernetes_proxy_port: int,
    workspace_name: str,
    target_host: str,
    remote_user: str,
    repository: str,
    revision: str,
    git_sha: str,
    ssh_key_path: str = "",
) -> str:
    rendered, block_on_exit_count = re.subn(
        r"(?m)^  block_on_exit:\s*\S+\s*$",
        "  block_on_exit: always",
        text,
        count=1,
    )
    if block_on_exit_count != 1:
        raise ValueError("canonical workflow is missing global.block_on_exit")

    if "  diagnose-nico:\n" in rendered:
        rendered, tail_lines_count = re.subn(
            r"(?m)^    tail_lines:\s*-?\d+\s*$",
            f"    tail_lines: {DIAGNOSE_TAIL_LINES}",
            rendered,
            count=1,
        )
        rendered, follow_seconds_count = re.subn(
            r"(?m)^    follow_seconds:\s*\d+\s*$",
            f"    follow_seconds: {DIAGNOSE_FOLLOW_SECONDS}",
            rendered,
            count=1,
        )
        if tail_lines_count != 1 or follow_seconds_count != 1:
            raise ValueError("canonical diagnose-nico task is missing bounded log settings")

    rendered, count = re.subn(
        r"(?m)^(  visualizer:\n(?:    .*\n)*?    port:) 8888$",
        rf"\g<1> {visualizer_port}",
        rendered,
        count=1,
    )
    if count != 1:
        raise ValueError("canonical workflow is missing global.visualizer.port: 8888")
    rendered = re.sub(r"(?m)^(      local_port:) 18001$", rf"\g<1> {kubernetes_proxy_port}", rendered)
    rendered = rendered.replace("dante-nico-openapi", f"dante-nico-openapi-{workspace_name}")
    rendered = re.sub(r"(?m)^(    remote_port:) 8091$", rf"\g<1> {openapi_port}", rendered)
    rendered = re.sub(r"(?m)^(      local_port:) 8091$", rf"\g<1> {openapi_port}", rendered)
    rendered = rendered.replace("nico-host-1", target_host)
    rendered = rendered.replace("/home/username1", f"/home/{remote_user}")
    rendered, ssh_key_path_count = re.subn(
        r'(?m)^  ssh_key_path:.*$',
        f"  ssh_key_path: {json.dumps(ssh_key_path)}",
        rendered,
        count=1,
    )
    if ssh_key_path_count != 1:
        raise ValueError("canonical workflow is missing ssh.ssh_key_path")
    rendered = rendered.replace("nico-workspace-1-lab", f"{workspace_name}-lab")
    rendered = rendered.replace("NICo Workspace 1 Diagnostics", f"{workspace_display_name(workspace_name)} Diagnostics")
    rendered = rendered.replace("REPLACE_WITH_INFRA_CONTROLLER_REPOSITORY", repository)
    rendered = rendered.replace("REPLACE_WITH_INFRA_CONTROLLER_REVISION", revision)
    rendered = rendered.replace(GIT_SHA_PLACEHOLDER, git_sha)
    return rendered


def render_readme(
    text: str,
    workspace_name: str,
    visualizer_port: int,
    openapi_port: int,
    kubernetes_proxy_port: int,
    target_host: str,
    remote_user: str,
    repository: str,
    revision: str,
    ssh_key_path: str = "",
    machine_count: int = DEFAULT_VM_MACHINE_COUNT,
    force_inject: int = DEFAULT_FORCE_INJECT_COUNT,
) -> str:
    container_name = f"dante-local-run-{workspace_name}"
    rendered = text.replace("--name dante-local-run \\", f"--name {container_name} \\")
    rendered = rendered.replace(
        "same `dante-local-run` container name",
        f"same `{container_name}` container name",
    )
    rendered = rendered.replace("127.0.0.1:8888:8888", f"127.0.0.1:{visualizer_port}:{visualizer_port}")
    rendered = rendered.replace("127.0.0.1:8888", f"127.0.0.1:{visualizer_port}")
    rendered = rendered.replace("--workspace-name nico-workspace-1", f"--workspace-name {workspace_name}")
    rendered = rendered.replace("--visualizer-port 8888", f"--visualizer-port {visualizer_port}")
    rendered = rendered.replace("--openapi-port 8091", f"--openapi-port {openapi_port}")
    rendered = rendered.replace("--kubernetes-proxy-port 18001", f"--kubernetes-proxy-port {kubernetes_proxy_port}")
    rendered = rendered.replace("--machines 3", f"--machines {machine_count}")
    rendered = rendered.replace("--force-inject 1", f"--force-inject {force_inject}")
    rendered = rendered.replace("--target-host nico-host-1", f"--target-host {target_host}")
    rendered = rendered.replace("--remote-user username1", f"--remote-user {remote_user}")
    rendered = rendered.replace("username1@nico-host-1", f"{remote_user}@{target_host}")
    rendered = rendered.replace("/home/username1", f"/home/{remote_user}")
    rendered = rendered.replace("$HOME/nico-workspace-1", f"$HOME/{workspace_name}")
    rendered = rendered.replace("https://github.com/OWNER/infra-controller.git", repository)
    rendered = rendered.replace("BRANCH_OR_COMMIT", revision)
    rendered = rendered.replace("12-VM NICo managed-host lab", f"{4 * machine_count}-VM NICo managed-host lab")
    rendered = rendered.replace(
        "three\nhosts, three DPUs, and their six BMC VMs",
        f"{machine_count}\nhosts, {machine_count} DPUs, and their {2 * machine_count} BMC VMs",
    )
    if ssh_key_path:
        quoted_key_path = shlex.quote(ssh_key_path)
        remote_user_arg = f"  --remote-user {remote_user} \\\n"
        if remote_user_arg not in rendered:
            raise ValueError("canonical README is missing the --remote-user generator argument")
        rendered = rendered.replace(
            remote_user_arg,
            remote_user_arg + f"  --ssh-key-path {quoted_key_path} \\\n",
            1,
        )

        workspace_assignment = 'WORKSPACE="$PWD"\n'
        if workspace_assignment not in rendered:
            raise ValueError("canonical README is missing the workspace assignment")
        rendered = rendered.replace(
            workspace_assignment,
            workspace_assignment + f"SSH_KEY_PATH={quoted_key_path}\n",
            1,
        )

        workspace_mount = '  --mount type=bind,source="$WORKSPACE",target=/workspace \\\n'
        if workspace_mount not in rendered:
            raise ValueError("canonical README is missing the workspace bind mount")
        rendered = rendered.replace(
            workspace_mount,
            workspace_mount
            + '  --mount type=bind,source="$SSH_KEY_PATH",target="$SSH_KEY_PATH",readonly \\\n',
        )
    if "--name dante-local-run \\" in rendered:
        raise ValueError("failed to specialize the canonical Docker container name")
    return rendered


def validate_vm_lifecycle(name: str, rendered: str) -> None:
    missing = [
        requirement
        for requirement in VM_LIFECYCLE_REQUIREMENTS[name]
        if requirement not in rendered
    ]
    if missing:
        raise ValueError(
            f"canonical workflow {name} is missing its NICo VM lifecycle task configuration or ordering"
        )


def validate_core_image_contract(name: str, rendered: str, target_host: str) -> None:
    """Require generated workflows to use the canonical NICo Core image.

    The retired nvmetal-carbide alias is not built anymore. Keeping either its
    old build switch or repository name in a generated workspace causes registry
    validation to fail after a successful image build, then causes Core deploys
    to pull the same missing manifest.
    """
    retired_settings = (
        "create_core_alias",
        "nvmetal-carbide",
    )
    present_retired_settings = [setting for setting in retired_settings if setting in rendered]
    if present_retired_settings:
        raise ValueError(
            f"canonical workflow {name} contains retired NICo Core image settings: "
            + ", ".join(present_retired_settings)
        )

    if "  build-nico-images:\n" not in rendered:
        return

    required_settings = (
        f"    registry: {target_host}:5000/nico\n",
        f"      global.image.repository: {target_host}:5000/nico/nico\n",
    )
    missing = [setting.strip() for setting in required_settings if setting not in rendered]
    expected_core_validations = 2 if name == "dante-deploy-nico-microk8s.yaml" else 1
    if rendered.count("          - nico/nico\n") != expected_core_validations:
        missing.append(
            f"nico/nico validation in all {expected_core_validations} image-consuming workflow(s)"
        )
    if missing:
        raise ValueError(
            f"canonical workflow {name} is missing canonical NICo Core image settings: "
            + ", ".join(missing)
        )


def validate_prerequisite_opt_outs(name: str, rendered: str) -> None:
    """Require explicit opt-outs for unsupported default prerequisite stacks."""
    if "  deploy-nico-prerequisites:\n" not in rendered:
        return

    required_settings = (
        '      NICO_SKIP_DPF: "true"\n',
        '      NICO_SKIP_RMS: "true"\n',
    )
    missing = [setting.strip() for setting in required_settings if setting not in rendered]
    if missing:
        raise ValueError(
            f"canonical workflow {name} is missing prerequisite opt-outs: "
            + ", ".join(missing)
        )


def named_workflow_body(rendered: str, workflow_name: str) -> str:
    match = re.search(
        rf"(?ms)^  {re.escape(workflow_name)}:\n(?P<body>.*?)(?=^  [a-z0-9][^:\n]*:\n|\Z)",
        rendered,
    )
    if match is None:
        raise ValueError(f"canonical workflow is missing {workflow_name}")
    return match.group("body")


def validate_repeat_deployment_contract(name: str, rendered: str, target_host: str) -> None:
    """Validate the opt-in warm teardown and immutable cached deployment.

    The regular workflows remain clean-room paths. These additional named
    workflows are safe only when the cached deploy proves every expected
    manifest exists before changing MicroK8s, and when warm teardown leaves
    the registry, source, builder cache, cluster, and owned packages intact.
    """
    if name == "dante-deploy-nico-microk8s.yaml":
        body = named_workflow_body(rendered, "deploy-nico-microk8s-cached")
        required = (
            "    - deploy-nico-registry\n"
            "    - name: validate-nico-registry\n",
            "          - nico/nico\n",
            "          - nico/machine-a-tron\n",
            "        pxe_artifact_base_image: 127.0.0.1:5000/nico/nico:",
            f"        image_registry: {target_host}:5000/nico\n",
            "        image_tag: ",
        )
        missing = [setting.strip() for setting in required if setting not in body]
        if missing or "build-nico-images" in body:
            details = missing + (["cached workflow must not build images"] if "build-nico-images" in body else [])
            raise ValueError(
                "canonical cached deploy workflow violates its immutable image contract: "
                + ", ".join(details)
            )
    elif name == "dante-destroy-nico-microk8s.yaml":
        body = named_workflow_body(rendered, "destroy-nico-microk8s-warm")
        required = (
            "        remove_source: false\n",
            "        remove_images: false\n",
            "        remove_build_cache: false\n",
            "        reset: false\n",
            "        remove_snap: false\n",
        )
        missing = [setting.strip() for setting in required if setting not in body]
        forbidden = [
            task
            for task in ("destroy-nico-registry", "uninstall-nico-vm-prereqs")
            if task in body
        ]
        if missing or forbidden:
            details = missing + [f"must retain {task}" for task in forbidden]
            raise ValueError(
                "canonical warm destroy workflow violates its retention contract: "
                + ", ".join(details)
            )


def remove_task_definition(text: str, task: str) -> str:
    """Drop one task's whole block from the top-level `tasks:` mapping.

    Task names sit at two spaces and their settings at four or more, so the block
    ends at the next non-blank line that is not indented past two spaces. Trailing
    blank lines are consumed with the block so removing a task does not leave a
    widening gap behind. Absent tasks are not an error: the three canonical
    configs each carry a different subset of the lifecycle.
    """
    lines = text.splitlines(keepends=True)
    header = f"  {task}:\n"
    if header not in lines:
        return text

    start = lines.index(header)
    end = start + 1
    while end < len(lines) and (not lines[end].strip() or lines[end].startswith("   ")):
        end += 1
    return "".join(lines[:start] + lines[end:])


def remove_sequence_entries(text: str, tasks: tuple[str, ...]) -> str:
    """Drop plain and configured workflow invocations naming `tasks`."""
    lines = text.splitlines(keepends=True)
    unwanted_plain = {f"    - {task}\n" for task in tasks}
    unwanted_named = {f"    - name: {task}\n" for task in tasks}
    kept: list[str] = []
    index = 0
    while index < len(lines):
        line = lines[index]
        if line in unwanted_plain:
            index += 1
            continue
        if line in unwanted_named:
            index += 1
            while index < len(lines):
                candidate = lines[index]
                if candidate.strip() and len(candidate) - len(candidate.lstrip()) <= 4:
                    break
                index += 1
            continue
        kept.append(line)
        index += 1
    return "".join(kept)


def strip_vm_lifecycle(name: str, rendered: str) -> str:
    """Remove the VM lifecycle from a rendered config, definitions included.

    The definitions go too, rather than being left defined but unreachable, so
    the emitted workspace lists exactly the tasks that can run. A reviewer
    reading it should not have to cross-check a workflow sequence to know whether
    12 VMs are about to be created.
    """
    rendered = remove_sequence_entries(rendered, VM_LIFECYCLE_TASKS)
    for task in VM_LIFECYCLE_TASKS:
        rendered = remove_task_definition(rendered, task)

    if name != "dante-destroy-nico-microk8s.yaml":
        rendered, count = re.subn(
            rf"(?m)^    expected_machine_count: {FULL_EXPECTED_MACHINE_COUNT}$",
            f"    expected_machine_count: {REDUCED_EXPECTED_MACHINE_COUNT}",
            rendered,
            count=1,
        )
        if count != 1:
            raise ValueError(
                f"failed to reduce validate-nico.expected_machine_count in {name}"
            )

    # A plain substring check, because it also catches the block form
    # (`- name: deploy-nico-vms`) and any other reference the line-oriented
    # removals above are not looking for.
    remaining = [task for task in VM_LIFECYCLE_TASKS if task in rendered]
    if remaining:
        raise ValueError(
            f"failed to remove the NICo VM lifecycle from {name}: "
            + ", ".join(remaining)
        )

    missing = [
        requirement
        for requirement in NO_VM_LIFECYCLE_REQUIREMENTS[name]
        if requirement not in rendered
    ]
    if missing:
        raise ValueError(
            f"removing the NICo VM lifecycle from {name} did not leave the expected task ordering"
        )
    return rendered


def apply_minimum_disk_gb(name: str, rendered: str, minimum_disk_gb: int) -> str:
    """Rewrite the validate-nico-build-host disk floor.

    Only the deploy and combined configs validate the build host, so a config
    without the setting is left alone rather than treated as a failure.
    """
    if "    minimum_disk_gb:" not in rendered:
        return rendered

    rendered, count = re.subn(
        r"(?m)^    minimum_disk_gb: \d+$",
        f"    minimum_disk_gb: {minimum_disk_gb}",
        rendered,
    )
    if count != 1:
        raise ValueError(f"failed to rewrite minimum_disk_gb in {name}")
    return rendered


def apply_vm_partition(name: str, rendered: str, machines: int, force_inject: int) -> str:
    """Set the scalable VM topology and its two onboarding populations."""
    if "  deploy-nico-vms:\n" not in rendered:
        return rendered

    rendered, machine_count = re.subn(
        r"(?m)^    machines: \d+$",
        f"    machines: {machines}",
        rendered,
        count=1,
    )
    rendered, force_count = re.subn(
        r"(?m)^    force_inject: \d+$",
        f"    force_inject: {force_inject}",
        rendered,
        count=1,
    )
    rendered, validation_count = re.subn(
        rf"(?m)^    expected_machine_count: {FULL_EXPECTED_MACHINE_COUNT}$",
        f"    expected_machine_count: {REDUCED_EXPECTED_MACHINE_COUNT + machines}",
        rendered,
        count=1,
    )
    if machine_count != 1 or force_count != 1 or validation_count != 1:
        raise ValueError(f"failed to apply the NICo VM machine partition in {name}")
    return rendered


def generate_workspace(
    *,
    repo_root: Path,
    output: Path,
    workspace_name: str,
    visualizer_port: int,
    openapi_port: int,
    kubernetes_proxy_port: int = 18001,
    force: bool,
    target_host: str = "nico-host-1",
    remote_user: str = "username1",
    repository: str = "REPLACE_WITH_INFRA_CONTROLLER_REPOSITORY",
    revision: str = "REPLACE_WITH_INFRA_CONTROLLER_REVISION",
    git_sha: str | None = None,
    ssh_key_path: Path | None = None,
    no_vm_lifecycle: bool = False,
    minimum_disk_gb: int | None = None,
    machines: int = DEFAULT_VM_MACHINE_COUNT,
    force_inject: int | None = None,
    dpf: bool = False,
    dpf_host_arch: str | None = None,
    dpf_vm_binary_path: str | None = None,
) -> None:
    if force_inject is None:
        force_inject = 0 if dpf else DEFAULT_FORCE_INJECT_COUNT
    if not 1 <= machines <= 99:
        raise ValueError("machines must be between 1 and 99")
    if not 0 <= force_inject <= machines:
        raise ValueError("force_inject must be between 0 and machines")
    if dpf:
        if no_vm_lifecycle or machines != 3 or force_inject != 0:
            raise ValueError("--dpf requires the VM lifecycle, --machines 3, and --force-inject 0")
        if not dpf_vm_binary_path or not dpf_vm_binary_path.startswith("/") or "\n" in dpf_vm_binary_path:
            raise ValueError("--dpf requires --dpf-vm-binary-path with an absolute target-host path to a current vmctl binary")
        if dpf_host_arch not in (None, "arm64", "amd64"):
            raise ValueError("--dpf-host-arch must be arm64 or amd64")
        dpf_host_arch = dpf_host_arch or "arm64"
    elif dpf_host_arch is not None or dpf_vm_binary_path is not None:
        raise ValueError("--dpf-host-arch and --dpf-vm-binary-path require --dpf")

    examples_dir = repo_root.resolve() / "docs" / "examples" / "dsx"
    required_templates = [examples_dir / name for name in (*WORKFLOW_FILES, README_TEMPLATE)]
    if dpf:
        required_templates += [examples_dir / name for name in (DPF_TEMPLATE, DPF_README_TEMPLATE)]
    missing = [str(path) for path in required_templates if not path.is_file()]
    if missing:
        raise FileNotFoundError(f"missing canonical NICo template(s): {', '.join(missing)}")

    resolved_git_sha = resolve_git_sha(repository, revision, git_sha)
    resolved_ssh_key_path = resolve_ssh_key_path(ssh_key_path)

    output = output.expanduser().resolve()
    output.mkdir(parents=True, exist_ok=True)
    (output / "reports").mkdir(exist_ok=True)

    destinations = [output / name for name in (*WORKFLOW_FILES, "README.md")]
    existing = [str(path) for path in destinations if path.exists()]
    if existing and not force:
        raise FileExistsError(f"refusing to overwrite existing workspace files: {', '.join(existing)}")

    sources = (
        dpf_workflow_sources(examples_dir, dpf_host_arch, dpf_vm_binary_path)
        if dpf else {name: (examples_dir / name).read_text() for name in WORKFLOW_FILES}
    )
    rendered_workflows: dict[str, str] = {}
    for name in WORKFLOW_FILES:
        rendered = render_workflow(
            sources[name],
            visualizer_port,
            openapi_port,
            kubernetes_proxy_port,
            workspace_name,
            target_host,
            remote_user,
            repository,
            revision,
            resolved_git_sha,
            resolved_ssh_key_path,
        )
        if resolved_git_sha != GIT_SHA_PLACEHOLDER and GIT_SHA_PLACEHOLDER in rendered:
            raise ValueError(f"failed to replace the infra-controller Git SHA in {name}")
        if "  block_on_exit: always" not in rendered or "  block_on_exit: never" in rendered:
            raise ValueError(f"failed to enforce global.block_on_exit: always in {name}")
        if "  diagnose-nico:\n" in rendered:
            if f"    tail_lines: {DIAGNOSE_TAIL_LINES}\n" not in rendered:
                raise ValueError(f"failed to bound diagnose-nico.tail_lines in {name}")
            if f"    follow_seconds: {DIAGNOSE_FOLLOW_SECONDS}\n" not in rendered:
                raise ValueError(f"failed to disable diagnose-nico live log following in {name}")
        if "  analyze-nico-run:\n" in rendered:
            missing_analysis_settings = [setting.strip() for setting in ANALYSIS_SAFETY_SETTINGS if setting not in rendered]
            if missing_analysis_settings:
                raise ValueError(
                    f"canonical analyze-nico-run task in {name} is missing portable-bundle settings: "
                    + ", ".join(missing_analysis_settings)
                )
        if not dpf:
            validate_core_image_contract(name, rendered, target_host)
            validate_prerequisite_opt_outs(name, rendered)
            validate_repeat_deployment_contract(name, rendered, target_host)
            # Assert the canonical ordering before deriving a reduced graph.
            validate_vm_lifecycle(name, rendered)
            if no_vm_lifecycle:
                rendered = strip_vm_lifecycle(name, rendered)
            else:
                rendered = apply_vm_partition(name, rendered, machines, force_inject)
        if minimum_disk_gb is not None:
            rendered = apply_minimum_disk_gb(name, rendered, minimum_disk_gb)
        rendered_workflows[name] = rendered

    readme = render_readme(
        dpf_readme_source(examples_dir) if dpf else (examples_dir / README_TEMPLATE).read_text(),
        workspace_name,
        visualizer_port,
        openapi_port,
        kubernetes_proxy_port,
        target_host,
        remote_user,
        repository,
        revision,
        resolved_ssh_key_path,
        machines,
        force_inject,
    )
    if dpf:
        readme = readme.replace("DPF_HOST_ARCH", dpf_host_arch)
        readme = readme.replace("DPF_VM_BINARY_PATH", shlex.quote(dpf_vm_binary_path))
        if minimum_disk_gb is not None:
            readme = readme.replace("at least 300 GB", f"at least {minimum_disk_gb} GB")
    for name, rendered in rendered_workflows.items():
        (output / name).write_text(rendered)
    (output / "README.md").write_text(readme)

    env_path = output / ".env"
    if not env_path.exists():
        env_path.write_text("SSH_USER=\nSSH_PASSWORD=\n")
        env_path.chmod(0o600)


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--output",
        type=Path,
        help="Workspace directory; defaults to ~/<workspace-name>",
    )
    parser.add_argument(
        "--kubernetes-proxy-port",
        type=int,
        default=18001,
        help="Target-host read-only Kubernetes API proxy port and matching DANTE-private SSH-forward port",
    )
    parser.add_argument(
        "--workspace-name",
        type=workspace_slug,
        required=True,
        help="Logical workspace identity appended to DANTE-owned resources, for example nico-workspace-2",
    )
    parser.add_argument("--visualizer-port", type=int, default=8888, help="Visualizer host and container port")
    parser.add_argument("--target-host", default="nico-host-1", help="Target SSH and registry hostname")
    parser.add_argument("--remote-user", default="username1", help="Target-host login name used in remote paths")
    parser.add_argument(
        "--ssh-key-path",
        type=Path,
        help="Optional host path to an unencrypted SSH private key; generated Docker commands mount it read-only",
    )
    parser.add_argument(
        "--repository",
        default="REPLACE_WITH_INFRA_CONTROLLER_REPOSITORY",
        help="infra-controller repository URL written to the workflow",
    )
    parser.add_argument(
        "--revision",
        default="REPLACE_WITH_INFRA_CONTROLLER_REVISION",
        help="infra-controller branch, tag, or commit written to the workflow",
    )
    parser.add_argument(
        "--git-sha",
        help="Exact infra-controller commit used for image tags; defaults to resolving --revision with git ls-remote",
    )
    parser.add_argument(
        "--openapi-port",
        type=int,
        default=8091,
        help="Target-host Swagger port and matching DANTE-private SSH-forward port",
    )
    parser.add_argument("--dante-repo", type=Path, default=default_repo_root(), help="Dante repository root")
    parser.add_argument("--force", action="store_true", help="Refresh generated YAML and README files")
    parser.add_argument(
        "--dpf", action=argparse.BooleanOptionalAction, default=False,
        help="Deploy the 13-VM DPF example on existing MicroK8s; disabled by default",
    )
    parser.add_argument(
        "--dpf-host-arch", choices=("arm64", "amd64"),
        help="DPF target-host architecture; defaults to arm64 (amd64 includes x86 host PXE artifacts)",
    )
    parser.add_argument(
        "--dpf-vm-binary-path",
        help="Required with --dpf: absolute target-host path to a current vmctl binary supporting the DPF example",
    )
    parser.add_argument(
        "--no-vm-lifecycle",
        action="store_true",
        help="Emit a reduced graph with the managed-host VM lifecycle tasks removed, for targets without hardware virtualization",
    )
    parser.add_argument(
        "--minimum-disk-gb",
        type=int,
        help="Override the validate-nico-build-host disk floor; defaults to 150 GB, or 300 GB with DPF",
    )
    parser.add_argument(
        "--machines",
        type=int,
        default=DEFAULT_VM_MACHINE_COUNT,
        help="Managed hosts to model; deploy-nico-vms creates four guests per host",
    )
    parser.add_argument(
        "--force-inject",
        type=int,
        help="Leading managed hosts to register directly; defaults to 1, or 0 with DPF",
    )
    args = parser.parse_args()
    if args.force_inject is None:
        args.force_inject = 0 if args.dpf else DEFAULT_FORCE_INJECT_COUNT
    if args.minimum_disk_gb is not None and args.minimum_disk_gb < 1:
        parser.error("--minimum-disk-gb must be a positive whole number of GB")
    if not 1 <= args.machines <= 99:
        parser.error("--machines must be between 1 and 99")
    if not 0 <= args.force_inject <= args.machines:
        parser.error("--force-inject must be between 0 and --machines")
    if not 1 <= args.visualizer_port <= 65535:
        parser.error("--visualizer-port must be between 1 and 65535")
    if not 1 <= args.openapi_port <= 65535:
        parser.error("--openapi-port must be between 1 and 65535")
    if args.openapi_port == args.visualizer_port:
        parser.error("--openapi-port must differ from --visualizer-port")
    if not 1 <= args.kubernetes_proxy_port <= 65535:
        parser.error("--kubernetes-proxy-port must be between 1 and 65535")
    ports = [args.visualizer_port, args.openapi_port, args.kubernetes_proxy_port]
    if len(set(ports)) != len(ports):
        parser.error("Visualizer, OpenAPI, and Kubernetes proxy ports must be distinct")
    if args.output is None:
        args.output = default_output(args.workspace_name)
    return args


def main() -> None:
    args = parse_args()
    generate_workspace(
        repo_root=args.dante_repo,
        output=args.output,
        workspace_name=args.workspace_name,
        visualizer_port=args.visualizer_port,
        openapi_port=args.openapi_port,
        kubernetes_proxy_port=args.kubernetes_proxy_port,
        force=args.force,
        target_host=args.target_host,
        remote_user=args.remote_user,
        repository=args.repository,
        revision=args.revision,
        git_sha=args.git_sha,
        ssh_key_path=args.ssh_key_path,
        no_vm_lifecycle=args.no_vm_lifecycle,
        minimum_disk_gb=args.minimum_disk_gb,
        machines=args.machines,
        force_inject=args.force_inject,
        dpf=args.dpf,
        dpf_host_arch=args.dpf_host_arch,
        dpf_vm_binary_path=args.dpf_vm_binary_path,
    )


if __name__ == "__main__":
    main()
