#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Generate a NICo MicroK8s workspace from Dante's canonical templates.

Every NICo stage runs inside the two orchestrator tasks, `deploy-nico` and
`destroy-nico`, whose stage selection is config-driven. The generator therefore
never assembles a task graph: it copies the checked-in templates and edits
values in place (hosts, paths, ports, the image tag, the workspace name, and
the selection flags such as `vm_lifecycle`). The emitted files keep the
templates' comments and layout, so the YAML is edited as text; the helpers
below address a value by its mapping path and fail when it is absent or
ambiguous rather than guessing.
"""

from __future__ import annotations

import argparse
import json
import re
import shlex
import subprocess
from pathlib import Path

WORKFLOW_FILES = (
    "dante-deploy-nico-microk8s.yaml",
    "dante-destroy-nico-microk8s.yaml",
    "dante-nico-microk8s.yaml",
)
README_TEMPLATE = "NICO_MICROK8S_WORKSPACE.md"
DPF_TEMPLATE = "dante-nico-dpf.yaml"
DPF_README_TEMPLATE = "NICO_DPF_WORKSPACE.md"
# The full-stack template chains NICo+DPF, RMS, DSX Exchange, Launch Layer,
# and VMaaS as independent workflow steps rather than orchestrator stages, so
# it does not fit the WORKFLOW_FILES/FILE_TASKS three-file model above. It is
# copied and lightly rendered (target host, remote user, SSH key, ports) as a
# single dante.yaml, without the per-stage validation the DPF/normal profiles
# get, because there is no proven canonical run to validate against yet.
FULL_STACK_TEMPLATE = "dante-nico-full-stack.yaml"
FULL_STACK_OUTPUT = "dante.yaml"
GIT_SHA_PLACEHOLDER = "REPLACE_WITH_INFRA_CONTROLLER_GIT_SHA"
FULL_GIT_SHA = re.compile(r"^[0-9a-fA-F]{40}$")
DIAGNOSE_TAIL_LINES = 200
DIAGNOSE_FOLLOW_SECONDS = 0
DEPLOY_TASK = "deploy-nico"
DESTROY_TASK = "destroy-nico"
# The orchestrator task(s) each canonical file defines, in file order.
FILE_TASKS = {
    "dante-deploy-nico-microk8s.yaml": (DEPLOY_TASK,),
    "dante-destroy-nico-microk8s.yaml": (DESTROY_TASK,),
    "dante-nico-microk8s.yaml": (DEPLOY_TASK, DESTROY_TASK),
}
# Stages owned by `vm_lifecycle`. With the flag off the orchestrators never run
# them, and --no-vm-lifecycle also drops their configuration so a reduced
# workspace does not carry a VM topology that will never be created.
VM_LIFECYCLE_STAGES = {
    DEPLOY_TASK: ("install-nico-vm-prereqs", "deploy-nico-vms", "exercise-nico-machine-flow"),
    DESTROY_TASK: ("deregister-nico-machines", "destroy-nico-vms", "uninstall-nico-vm-prereqs"),
}
ALL_VM_LIFECYCLE_STAGES = tuple(stage for stages in VM_LIFECYCLE_STAGES.values() for stage in stages)
FULL_EXPECTED_MACHINE_COUNT = 3
REDUCED_EXPECTED_MACHINE_COUNT = 0
DEFAULT_VM_MACHINE_COUNT = 3
DEFAULT_FORCE_INJECT_COUNT = 1
DEFAULT_IMAGE_REPOSITORY = "nvcr.io/0494871591892252/devtech-core"
DEFAULT_CHART_REPOSITORY = "oci://nvcr.io/0494871591892252/devtech-core"
DPF_MACHINE_COUNT = 3
# Modeled ARM DPF builds its firmware through prepare-nico-dpf and observes
# DPF readiness; its lifecycle does not consume the machine-validation image.
DPF_IMAGE_TARGETS = {"arm64": "images", "amd64": "images-all"}
# This CI source has the combined multi-architecture targets, but predates
# images-machine-validation-arm and images-bfb-arm required by images-arm64.
NICO_IMAGES_ALL_ONLY_REVISIONS = {"956544eb66ab86b60df9452d9ec649a711f82304"}
NICO_BFB_KERNEL_VERSIONS = {
    "956544eb66ab86b60df9452d9ec649a711f82304": "6.8.0-1064-nvidia-64k",
}
NICO_SOURCE_VM_IMAGE_KEYS = (
    "nico-vm-arm64-builder", "nico-vm-arm64-binaries", "nico-vm-forge-dpu-agent",
    "nico-vm-forge-dhcp-server", "nico-vm-otelcol-contrib",
)


# --- Path-addressed editing of the canonical templates -----------------------
#
# The templates indent every mapping level by two spaces: `tasks:` at column 0,
# `deploy-nico:` at 2, a stage such as `deploy-nico-vms:` at 4, and its settings
# at 6. A block ends at the first non-blank line indented no deeper than its
# header, so a comment introducing the next sibling ends the previous block.


def _indent(line: str) -> int:
    return len(line) - len(line.lstrip(" "))


def _block_end(lines: list[str], start: int, indent: int, limit: int) -> int:
    end = start + 1
    while end < limit and (not lines[end].strip() or _indent(lines[end]) > indent):
        end += 1
    return end


def _find_block(lines: list[str], keys: tuple[str, ...]) -> tuple[int, int]:
    """Return the [start, end) line span of the mapping block at `keys`."""
    start, end = -1, len(lines)
    for depth, key in enumerate(keys):
        indent = depth * 2
        header = re.compile(rf"^ {{{indent}}}{re.escape(key)}:\s*$")
        matches = [index for index in range(start + 1, end) if header.match(lines[index])]
        if not matches:
            raise KeyError(".".join(keys))
        if len(matches) > 1:
            raise ValueError(f"template defines {'.'.join(keys[:depth + 1])} more than once")
        start = matches[0]
        end = _block_end(lines, start, indent, end)
    return start, end


def has_block(text: str, *keys: str) -> bool:
    try:
        _find_block(text.splitlines(keepends=True), keys)
    except KeyError:
        return False
    return True


def block_text(text: str, *keys: str) -> str:
    """Return the block at `keys`, header included, without trailing blank lines."""
    lines = text.splitlines(keepends=True)
    start, end = _find_block(lines, keys)
    while end > start + 1 and not lines[end - 1].strip():
        end -= 1
    return "".join(lines[start:end])


def replace_block(text: str, keys: tuple[str, ...], replacement: str) -> str:
    """Replace the block at `keys`, keeping any blank lines that followed it."""
    lines = text.splitlines(keepends=True)
    start, end = _find_block(lines, keys)
    while end > start + 1 and not lines[end - 1].strip():
        end -= 1
    return "".join(lines[:start]) + replacement + "".join(lines[end:])


def remove_block(text: str, *keys: str) -> str:
    """Drop the block at `keys`, including the blank lines that followed it."""
    lines = text.splitlines(keepends=True)
    start, end = _find_block(lines, keys)
    return "".join(lines[:start] + lines[end:])


def _scalar_line(lines: list[str], keys: tuple[str, ...]) -> int:
    parent, key = keys[:-1], keys[-1]
    start, end = _find_block(lines, parent) if parent else (-1, len(lines))
    pattern = re.compile(rf"^ {{{len(parent) * 2}}}{re.escape(key)}:[ \t]*\S")
    matches = [index for index in range(start + 1, end) if pattern.match(lines[index])]
    if len(matches) != 1:
        raise KeyError(".".join(keys))
    return matches[0]


def get_scalar(text: str, *keys: str) -> str:
    lines = text.splitlines(keepends=True)
    line = lines[_scalar_line(lines, keys)]
    value = line.split(":", 1)[1].strip()
    if len(value) >= 2 and value[0] == value[-1] and value[0] in "'\"":
        value = value[1:-1]
    return value


def set_scalar(text: str, keys: tuple[str, ...], value: object) -> str:
    """Replace one existing scalar value, preserving its key and indentation."""
    lines = text.splitlines(keepends=True)
    index = _scalar_line(lines, keys)
    prefix = lines[index].split(":", 1)[0]
    rendered = str(value).lower() if isinstance(value, bool) else str(value)
    lines[index] = f"{prefix}: {rendered}\n"
    return "".join(lines)


def is_enabled(text: str, *keys: str) -> bool:
    return get_scalar(text, *keys) == "true"


def stage_skipped(text: str, task: str, stage: str) -> bool:
    try:
        return is_enabled(text, "tasks", task, stage, "skip")
    except KeyError:
        return False


def file_tasks(text: str) -> tuple[str, ...]:
    return tuple(task for task in (DEPLOY_TASK, DESTROY_TASK) if has_block(text, "tasks", task))


def workflow_body(text: str, workflow: str) -> str:
    try:
        return block_text(text, "workflows", workflow)
    except KeyError:
        raise ValueError(f"canonical workflow is missing {workflow}") from None


def task_block_with_comments(text: str, task: str) -> str:
    """Return a top-level task block together with the comment lines introducing it."""
    lines = text.splitlines(keepends=True)
    start, end = _find_block(lines, ("tasks", task))
    while start > 0 and lines[start - 1].startswith("  #"):
        start -= 1
    while end > start + 1 and not lines[end - 1].strip():
        end -= 1
    return "".join(lines[start:end])


def uncommented(text: str) -> str:
    return "".join(line for line in text.splitlines(keepends=True) if not line.lstrip().startswith("#"))


# --- Workspace identity -------------------------------------------------------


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


def generate_full_stack_workspace(
    *,
    repo_root: Path,
    output: Path,
    force: bool,
    target_host: str = "nico-host-1",
    remote_user: str = "username1",
    ssh_key_path: Path | None = None,
    ssh_port: int | None = None,
    visualizer_port: int = 8888,
    image_repository: str = DEFAULT_IMAGE_REPOSITORY,
    chart_repository: str = DEFAULT_CHART_REPOSITORY,
) -> None:
    """Copy and lightly render the full-stack template into `output/dante.yaml`.

    Unlike `generate_workspace`, this does not validate stage selection or
    require the three-file NICo workflow convention: DSX Exchange, Launch
    Layer, and VMaaS are independent tasks chained by a single `workflows:`
    entry in one file.
    """
    if not 1 <= visualizer_port <= 65535:
        raise ValueError("visualizer_port must be between 1 and 65535")
    examples_dir = repo_root.resolve() / "docs" / "examples" / "dsx"
    template_path = examples_dir / FULL_STACK_TEMPLATE
    if not template_path.is_file():
        raise FileNotFoundError(f"missing canonical full-stack template: {template_path}")

    resolved_ssh_key_path = resolve_ssh_key_path(ssh_key_path)
    text = template_path.read_text()
    text = set_scalar(text, ("global", "image_registry", "repository"), image_repository)
    text = set_scalar(text, ("global", "chart_registry", "repository"), chart_repository)

    text, block_on_exit_count = re.subn(
        r"(?m)^  block_on_exit:\s*\S+\s*$", "  block_on_exit: always", text, count=1
    )
    if block_on_exit_count != 1:
        raise ValueError("full-stack template is missing global.block_on_exit")

    text, port_count = re.subn(
        r"(?m)^(  visualizer:\n(?:    .*\n)*?    port:) 8888$",
        rf"\g<1> {visualizer_port}",
        text,
        count=1,
    )
    if port_count != 1:
        raise ValueError("full-stack template is missing global.visualizer.port")

    text = text.replace("REMOTE_USER", remote_user).replace("TARGET_HOST", target_host)
    text = set_scalar(text, ("ssh", "ip_address"), target_host)
    text = set_scalar(text, ("ssh", "user"), remote_user)
    text = set_scalar(text, ("ssh", "ssh_key_path"), resolved_ssh_key_path)
    if ssh_port is not None:
        if not 1 <= ssh_port <= 65535:
            raise ValueError("ssh_port must be between 1 and 65535")
        text, count = re.subn(
            r"(?m)^(  ip_address:.*)$",
            rf"\1\n  port: {ssh_port}",
            text,
            count=1,
        )
        if count != 1:
            raise ValueError("full-stack template is missing ssh.ip_address")

    output.mkdir(parents=True, exist_ok=True)
    destination = output / FULL_STACK_OUTPUT
    if destination.exists() and not force:
        raise FileExistsError(f"{destination} already exists; pass --force to overwrite")
    destination.write_text(text)


# --- Rendering ---------------------------------------------------------------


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

    if has_block(rendered, "tasks", DEPLOY_TASK, "diagnose-nico"):
        diagnose = ("tasks", DEPLOY_TASK, "diagnose-nico")
        try:
            rendered = set_scalar(rendered, (*diagnose, "tail_lines"), DIAGNOSE_TAIL_LINES)
            rendered = set_scalar(rendered, (*diagnose, "follow_seconds"), DIAGNOSE_FOLLOW_SECONDS)
        except KeyError:
            raise ValueError("canonical diagnose-nico stage is missing bounded log settings") from None

    rendered, count = re.subn(
        r"(?m)^(  visualizer:\n(?:    .*\n)*?    port:) 8888$",
        rf"\g<1> {visualizer_port}",
        rendered,
        count=1,
    )
    if count != 1:
        raise ValueError("canonical workflow is missing global.visualizer.port: 8888")
    rendered = re.sub(r"(?m)^( +local_port:) 18001$", rf"\g<1> {kubernetes_proxy_port}", rendered)
    rendered = rendered.replace("dante-nico-openapi", f"dante-nico-openapi-{workspace_name}")
    rendered = re.sub(r"(?m)^( +remote_port:) 8091$", rf"\g<1> {openapi_port}", rendered)
    rendered = re.sub(r"(?m)^( +local_port:) 8091$", rf"\g<1> {openapi_port}", rendered)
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


# --- Contracts on the canonical templates ------------------------------------


def validate_selection(name: str, rendered: str, dpf: bool) -> None:
    """Require the orchestrators to select the stages this profile promises.

    This replaces the ordering assertions of the former task-list templates:
    with a single orchestrator task per direction, the stage order is fixed in
    code and the only thing a template can get wrong is which stages it selects.
    """
    expected = FILE_TASKS[name]
    if file_tasks(rendered) != expected:
        raise ValueError(f"canonical workflow {name} must define exactly: {', '.join(expected)}")
    flags = {
        ("dpf_lifecycle", "enabled"): dpf,
        ("vm_lifecycle",): True,
    }
    deploy_flags = {
        ("simulator_site_lifecycle", "enabled"): False,
        ("recreate_hosts",): False,
        ("hardware_validation",): False,
    }
    wrong = []
    for task in expected:
        for keys, value in (flags | (deploy_flags if task == DEPLOY_TASK else {})).items():
            try:
                actual = is_enabled(rendered, "tasks", task, *keys)
            except KeyError:
                actual = None
            if actual is not value:
                wrong.append(f"{task}.{'.'.join(keys)}: {str(value).lower()}")
    if wrong:
        raise ValueError(f"canonical workflow {name} has unexpected stage selection: " + ", ".join(wrong))


def validate_analysis_settings(name: str, rendered: str) -> None:
    for task in file_tasks(rendered):
        if not has_block(rendered, "tasks", task, "analyze-nico-run") or stage_skipped(rendered, task, "analyze-nico-run"):
            continue
        try:
            complete = is_enabled(rendered, "tasks", task, "analyze-nico-run", "include_metrics")
        except KeyError:
            complete = False
        if not complete:
            raise ValueError(
                f"canonical {task}.analyze-nico-run in {name} is missing portable-bundle settings: include_metrics: true"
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

    if not has_block(rendered, "tasks", DEPLOY_TASK, "build-nico-images"):
        return

    missing = []
    build = block_text(rendered, "tasks", DEPLOY_TASK, "build-nico-images")
    if f"      registry: {target_host}:5000/nico\n" not in build:
        missing.append(f"build-nico-images.registry: {target_host}:5000/nico")
    core = block_text(rendered, "tasks", DEPLOY_TASK, "deploy-nico-core")
    if f"        global.image.repository: {target_host}:5000/nico/nico\n" not in core:
        missing.append(f"deploy-nico-core global.image.repository: {target_host}:5000/nico/nico")
    expected_core_validations = 2 if name == "dante-deploy-nico-microk8s.yaml" else 1
    if rendered.count("            - nico/nico\n") != expected_core_validations:
        missing.append(
            f"nico/nico validation in all {expected_core_validations} image-consuming workflow(s)"
        )
    if missing:
        raise ValueError(
            f"canonical workflow {name} is missing canonical NICo Core image settings: "
            + ", ".join(missing)
        )


def validate_prerequisite_opt_outs(name: str, rendered: str) -> None:
    """Require stage-level DPF opt-outs as well as prerequisite environment."""
    missing = []
    # Lifecycle selection only controls whether stages run. Selected stages
    # have their own DPF configuration, whose default is enabled.
    for task, stages in (
        (DEPLOY_TASK, ("build-nico-images", "prepare-nico-lab-config", "deploy-nico-prerequisites",
                       "deploy-nico-vms", "exercise-nico-machine-flow")),
        (DESTROY_TASK, ("destroy-nico-vms",)),
    ):
        for stage in stages:
            if not has_block(rendered, "tasks", task, stage):
                continue
            keys = ("tasks", task, stage, "dpf", "enabled")
            try:
                enabled = get_scalar(rendered, *keys)
            except KeyError:
                enabled = None
            if enabled != "false":
                missing.append(f"{task}.{stage}.dpf.enabled: false")

    if has_block(rendered, "tasks", DEPLOY_TASK, "deploy-nico-prerequisites"):
        environment = ("tasks", DEPLOY_TASK, "deploy-nico-prerequisites", "environment")
        for variable in ("NICO_SKIP_DPF", "NICO_SKIP_RMS"):
            try:
                if get_scalar(rendered, *environment, variable) != "true":
                    missing.append(f'{variable}: "true"')
            except KeyError:
                missing.append(f'{variable}: "true"')
    if missing:
        raise ValueError(
            f"canonical workflow {name} is missing prerequisite opt-outs: "
            + ", ".join(missing)
        )


def validate_repeat_deployment_contract(name: str, rendered: str, target_host: str) -> None:
    """Validate the opt-in warm teardown and immutable cached deployment.

    The regular workflows remain clean-room paths. These additional named
    workflows are safe only when the cached deploy proves every expected
    manifest exists before changing MicroK8s, and when warm teardown leaves
    the registry, source, builder cache, cluster, and owned packages intact.
    """
    if name == "dante-deploy-nico-microk8s.yaml":
        body = workflow_body(rendered, "deploy-nico-microk8s-cached")
        required = (
            "        validate-nico-registry:\n",
            "            - nico/nico\n",
            "          pxe_artifact_base_image: 127.0.0.1:5000/nico/nico:",
        )
        missing = [setting.strip() for setting in required if setting not in body]
        if "        build-nico-images:\n          skip: true\n" not in body:
            missing.append("cached workflow must not build images (build-nico-images.skip: true)")
        if missing:
            raise ValueError(
                "canonical cached deploy workflow violates its immutable image contract: "
                + ", ".join(missing)
            )
    elif name == "dante-destroy-nico-microk8s.yaml":
        body = workflow_body(rendered, "destroy-nico-microk8s-warm")
        required = (
            "          remove_source: false\n",
            "          remove_images: false\n",
            "          remove_build_cache: false\n",
            "          reset: false\n",
            "          remove_snap: false\n",
        )
        missing = [setting.strip() for setting in required if setting not in body]
        retained = [
            f"must retain {stage}"
            for stage in ("destroy-nico-registry", "uninstall-nico-vm-prereqs")
            if f"        {stage}:\n          skip: true\n" not in body
        ]
        if missing or retained:
            raise ValueError(
                "canonical warm destroy workflow violates its retention contract: "
                + ", ".join(missing + retained)
            )


def validate_dpf_template(source: str) -> None:
    """Require the DPF template to select the DPF lifecycle and retain the host."""
    problems = []

    def expect(keys: tuple[str, ...], value: str) -> None:
        try:
            actual = get_scalar(source, "tasks", *keys)
        except KeyError:
            actual = None
        if actual != value:
            problems.append(f"{'.'.join(keys)}: {value}")

    for task in (DEPLOY_TASK, DESTROY_TASK):
        expect((task, "dpf_lifecycle", "enabled"), "true")
        expect((task, "vm_lifecycle"), "true")
    for stage in ("build-nico-images", "prepare-nico-lab-config", "prepare-nico-dpf",
                  "deploy-nico-prerequisites", "deploy-nico-vms", "exercise-nico-machine-flow"):
        expect((DEPLOY_TASK, stage, "dpf", "enabled"), "true")
    expect((DESTROY_TASK, "destroy-nico-vms", "dpf", "enabled"), "true")
    expect((DEPLOY_TASK, "checkout-nico-source", "skip"), "true")
    expect((DEPLOY_TASK, "build-nico-images", "target"), DPF_IMAGE_TARGETS["arm64"])
    expect((DEPLOY_TASK, "deploy-nico-microk8s", "install_if_missing"), "true")
    expect((DEPLOY_TASK, "exercise-nico-machine-flow", "register_only"), "false")
    expect((DEPLOY_TASK, "deploy-nico-vms", "machines"), str(DPF_MACHINE_COUNT))
    # prepare-nico-dpf needs VM artifacts that only these stages build on a
    # fresh host, and binds only to artifacts built with its own settings.
    for stage in ("build-nico-vm-images", "build-nico-vm-runtime"):
        expect((DEPLOY_TASK, stage, "enabled"), "true")
        expect((DEPLOY_TASK, stage, "local"), "false")
    prepare = ("tasks", DEPLOY_TASK, "prepare-nico-dpf")
    for stage, key, prepare_keys in (
        ("build-nico-vm-images", "working_directory", ("working_directory",)),
        ("build-nico-vm-runtime", "working_directory", ("working_directory",)),
        ("build-nico-vm-images", "registry", ("dpf", "registry")),
        ("build-nico-vm-images", "image_tag", ("dpf", "image_tag")),
        ("build-nico-vm-images", "chart_version", ("dpf", "chart_version")),
        ("build-nico-vm-images", "scout_binary_path", ("dpf", "scout_binary_path")),
    ):
        try:
            wanted = get_scalar(source, *prepare, *prepare_keys)
        except KeyError:
            problems.append(f"{DEPLOY_TASK}.prepare-nico-dpf.{'.'.join(prepare_keys)} must be set")
            continue
        expect((DEPLOY_TASK, stage, key), wanted)
    # The DPF lifecycle reuses the host's MicroK8s, registry, sources, images,
    # and VM runtime, so destroy-nico must leave all of them in place.
    for stage in ("destroy-nico-lab", "destroy-nico-microk8s", "destroy-nico-registry", "uninstall-nico-vm-prereqs"):
        expect((DESTROY_TASK, stage, "skip"), "true")
    # NICo's prerequisites install DPF on a fresh host; a standalone
    # deploy-dpf would need a preinstalled cluster and controllers.
    try:
        skip_dpf = get_scalar(source, "tasks", DEPLOY_TASK, "deploy-nico-prerequisites", "environment", "NICO_SKIP_DPF")
    except KeyError:
        skip_dpf = None
    if skip_dpf is not None:
        problems.append("deploy-nico-prerequisites.environment.NICO_SKIP_DPF must be unset")
    if has_block(source, "tasks", "deploy-dpf"):
        problems.append("standalone deploy-dpf task must not be selected")
    if problems:
        raise ValueError("DPF template has unexpected settings: " + ", ".join(problems))


# --- Profile edits -----------------------------------------------------------


def strip_vm_lifecycle(name: str, rendered: str) -> str:
    """Deselect the VM lifecycle and drop the configuration only it consumes.

    `vm_lifecycle: false` alone is what stops the orchestrators from creating
    the fleet. The six stage blocks, and any per-workflow overrides of them,
    are removed as well so a reviewer reading the reduced workspace does not
    find a VM topology that will never be created.
    """
    for task in file_tasks(rendered):
        rendered = set_scalar(rendered, ("tasks", task, "vm_lifecycle"), False)
        for stage in VM_LIFECYCLE_STAGES[task]:
            if has_block(rendered, "tasks", task, stage):
                rendered = remove_block(rendered, "tasks", task, stage)

    # Step-level overrides sit under `workflows.<name>[i].config.<stage>`.
    lines = rendered.splitlines(keepends=True)
    override = re.compile(rf"^        ({'|'.join(map(re.escape, ALL_VM_LIFECYCLE_STAGES))}):\s*$")
    kept: list[str] = []
    index = 0
    while index < len(lines):
        if override.match(lines[index]):
            index = _block_end(lines, index, 8, len(lines))
            continue
        kept.append(lines[index])
        index += 1
    rendered = "".join(kept)

    if DEPLOY_TASK in file_tasks(rendered):
        # Without the VM fleet, only native service images are needed; the
        # ARM boot and machine-validation images belong to the full lifecycle.
        rendered = set_scalar(
            rendered, ("tasks", DEPLOY_TASK, "build-nico-images", "target"), "images",
        )
        rendered = set_scalar(
            rendered,
            ("tasks", DEPLOY_TASK, "validate-nico", "expected_machine_count"),
            REDUCED_EXPECTED_MACHINE_COUNT,
        )
        # The populated-topology API suite requires racks and allocations even
        # when expected_machine_count is zero. Keep workload/stability checks
        # and probe the existing REST forward for an intentionally empty lab.
        proxy = ("global", "visualizer", "nico_rest_proxy")
        if not is_enabled(rendered, *proxy, "enabled"):
            raise ValueError(f"reduced workflow {name} requires the NICo REST forward")
        rest_port = int(get_scalar(rendered, *proxy, "local_port"))
        validation = ("tasks", DEPLOY_TASK, "validate-nico")
        rendered = set_scalar(rendered, (*validation, "api_validation_mode"), "probe")
        for key, value in (
            ("api_url", f"http://127.0.0.1:{rest_port}/readyz"),
            ("api_expected_status", 200),
        ):
            block = block_text(rendered, *validation)
            indent = " " * (2 * len(validation))
            if re.search(rf"^{indent}{key}:", block, re.MULTILINE):
                rendered = set_scalar(rendered, (*validation, key), value)
            else:
                rendered = replace_block(rendered, validation, block + f"{indent}{key}: {value}\n")

    remaining = [stage for stage in ALL_VM_LIFECYCLE_STAGES if stage in uncommented(rendered)]
    if remaining:
        raise ValueError(
            f"failed to remove the NICo VM lifecycle from {name}: " + ", ".join(remaining)
        )
    return rendered


def apply_minimum_disk_gb(name: str, rendered: str, minimum_disk_gb: int) -> str:
    """Rewrite the validate-nico-build-host disk floor where the build host is validated."""
    keys = ("tasks", DEPLOY_TASK, "validate-nico-build-host", "minimum_disk_gb")
    if not has_block(rendered, *keys[:-1]):
        return rendered
    try:
        return set_scalar(rendered, keys, minimum_disk_gb)
    except KeyError:
        raise ValueError(f"failed to rewrite minimum_disk_gb in {name}") from None


def apply_vm_partition(name: str, rendered: str, machines: int, force_inject: int) -> str:
    """Set the scalable VM topology and its two onboarding populations."""
    if not has_block(rendered, "tasks", DEPLOY_TASK, "deploy-nico-vms"):
        return rendered
    try:
        rendered = set_scalar(rendered, ("tasks", DEPLOY_TASK, "deploy-nico-vms", "machines"), machines)
        rendered = set_scalar(rendered, ("tasks", DEPLOY_TASK, "deploy-nico-vms", "force_inject"), force_inject)
        rendered = set_scalar(
            rendered, ("tasks", DEPLOY_TASK, "validate-nico", "expected_machine_count"), machines,
        )
    except KeyError:
        raise ValueError(f"failed to apply the NICo VM machine partition in {name}") from None
    return rendered


def dpf_workflow_sources(examples: Path, host_arch: str) -> dict[str, str]:
    """Derive the three DPF workflow files from the DPF template.

    The template defines one `deploy-nico` and one `destroy-nico` block with the
    DPF lifecycle selected. The deploy, destroy, and combined files each carry
    the block(s) they run. Only three values change: checkout-nico-source is
    enabled from the normal template so --repository/--revision take effect,
    the image target follows --dpf-host-arch, and analysis runs once, at the end
    of whichever orchestrator runs last.
    """
    source = (examples / DPF_TEMPLATE).read_text()
    validate_dpf_template(source)
    header = source.split("\ntasks:\n", 1)[0] + "\n"
    deploy = task_block_with_comments(source, DEPLOY_TASK)
    destroy = task_block_with_comments(source, DESTROY_TASK)
    deploy = deploy.replace(
        "The existing checkout is used as-is, so\n"
        "  # checkout-nico-source, validate-nico-registry, and validate-nico are skipped.\n",
        "The generator enables\n"
        "  # checkout-nico-source for --repository and --revision; validate-nico-registry\n"
        "  # and validate-nico are skipped.\n",
    )
    if not re.search(rf"(?m)^  {DESTROY_TASK}:\n    run_when:", destroy):
        # Cleanup and its analysis must still be attempted after a failed deploy.
        destroy = destroy.replace(f"  {DESTROY_TASK}:\n", f"  {DESTROY_TASK}:\n    run_when: always\n", 1)

    canonical = (examples / "dante-deploy-nico-microk8s.yaml").read_text()
    checkout = block_text(canonical, "tasks", DEPLOY_TASK, "checkout-nico-source")
    analysis = block_text(source, "tasks", DEPLOY_TASK, "analyze-nico-run")
    deferred_analysis = "    analyze-nico-run:\n      skip: true\n"

    blocks = {DEPLOY_TASK: deploy, DESTROY_TASK: destroy}
    selected = dict(FILE_TASKS)
    workflows = {
        "dante-deploy-nico-microk8s.yaml": "deploy-nico-microk8s",
        "dante-destroy-nico-microk8s.yaml": "destroy-nico-microk8s",
        "dante-nico-microk8s.yaml": "deploy-and-destroy-nico-microk8s",
    }
    outputs = {
        name: header + "tasks:\n" + "".join(blocks[task] for task in selected[name])
        + f"workflows:\n  {workflow}:\n" + "".join(f"    - {task}\n" for task in selected[name])
        for name, workflow in workflows.items()
    }
    for name, text in outputs.items():
        tasks = file_tasks(text)
        if DEPLOY_TASK in tasks:
            text = replace_block(text, ("tasks", DEPLOY_TASK, "checkout-nico-source"), checkout)
            text = set_scalar(text, ("tasks", DEPLOY_TASK, "build-nico-images", "target"), DPF_IMAGE_TARGETS[host_arch])
        if DESTROY_TASK in tasks:
            text = replace_block(text, ("tasks", DESTROY_TASK, "analyze-nico-run"), analysis)
            if DEPLOY_TASK in tasks:
                text = replace_block(text, ("tasks", DEPLOY_TASK, "analyze-nico-run"), deferred_analysis)
        outputs[name] = text
    return outputs


def dpf_readme_source(examples: Path) -> str:
    standard = (examples / README_TEMPLATE).read_text()
    bootstrap = "## Prepare a new Ubuntu 22.04 or 24.04 target host\n" + standard.split(
        "## Prepare a new Ubuntu 22.04 or 24.04 target host\n", 1,
    )[1].split("## Generate the workspace\n", 1)[0]
    bootstrap = bootstrap.replace("at least 150 GB", "at least 300 GB")
    bootstrap = bootstrap.replace(
        "Use `--no-vm-lifecycle` only when `/dev/kvm` or `/dev/vhost-vsock` cannot be\nprovided. That reduced graph deploys the NICo control plane and\nMachine-a-Tron, but it does not exercise the managed-host VM lifecycle.",
        "DPF requires the VM lifecycle; `--no-vm-lifecycle` cannot be combined with `--dpf`.",
    )
    return (examples / DPF_README_TEMPLATE).read_text().replace("<!-- NICO_HOST_BOOTSTRAP -->", bootstrap.rstrip())


# --- Entry point -------------------------------------------------------------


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
    force_inject: int = DEFAULT_FORCE_INJECT_COUNT,
    dpf: bool = False,
    dpf_host_arch: str | None = None,
    image_repository: str = DEFAULT_IMAGE_REPOSITORY,
    chart_repository: str = DEFAULT_CHART_REPOSITORY,
    bfb_kernel_version: str | None = None,
) -> None:
    if bfb_kernel_version:
        if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+-[0-9]+-nvidia-64k", bfb_kernel_version):
            raise ValueError("bfb_kernel_version must be an explicit NVIDIA 64K kernel ABI such as 6.8.0-1064-nvidia-64k")
        if dpf or no_vm_lifecycle:
            raise ValueError("bfb_kernel_version requires physical BFB builds with the VM lifecycle and DPF disabled")
    if not 1 <= machines <= 99:
        raise ValueError("machines must be between 1 and 99")
    if not dpf and not 0 <= force_inject <= machines:
        raise ValueError("force_inject must be between 0 and machines")
    if dpf:
        if no_vm_lifecycle or machines != DPF_MACHINE_COUNT:
            raise ValueError(f"--dpf requires the VM lifecycle and --machines {DPF_MACHINE_COUNT}")
        if dpf_host_arch not in (None, *DPF_IMAGE_TARGETS):
            raise ValueError("--dpf-host-arch must be arm64 or amd64")
        dpf_host_arch = dpf_host_arch or "arm64"
    elif dpf_host_arch is not None:
        raise ValueError("--dpf-host-arch requires --dpf")

    examples_dir = repo_root.resolve() / "docs" / "examples" / "dsx"
    required_templates = [examples_dir / name for name in (*WORKFLOW_FILES, README_TEMPLATE)]
    if dpf:
        required_templates += [examples_dir / name for name in (DPF_TEMPLATE, DPF_README_TEMPLATE)]
    missing = [str(path) for path in required_templates if not path.is_file()]
    if missing:
        raise FileNotFoundError(f"missing canonical NICo template(s): {', '.join(missing)}")

    resolved_git_sha = resolve_git_sha(repository, revision, git_sha)
    resolved_ssh_key_path = resolve_ssh_key_path(ssh_key_path)

    # Render and validate everything before touching the output directory.
    sources = (
        dpf_workflow_sources(examples_dir, dpf_host_arch)
        if dpf else {name: (examples_dir / name).read_text() for name in WORKFLOW_FILES}
    )
    rendered_workflows: dict[str, str] = {}
    for name in WORKFLOW_FILES:
        validate_selection(name, sources[name], dpf)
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
        rendered = set_scalar(rendered, ("global", "image_registry", "repository"), image_repository)
        rendered = set_scalar(rendered, ("global", "chart_registry", "repository"), chart_repository)
        if resolved_git_sha != GIT_SHA_PLACEHOLDER and GIT_SHA_PLACEHOLDER in rendered:
            raise ValueError(f"failed to replace the infra-controller Git SHA in {name}")
        if "  block_on_exit: always" not in rendered or "  block_on_exit: never" in rendered:
            raise ValueError(f"failed to enforce global.block_on_exit: always in {name}")
        validate_analysis_settings(name, rendered)
        if not dpf:
            validate_core_image_contract(name, rendered, target_host)
            validate_prerequisite_opt_outs(name, rendered)
            validate_repeat_deployment_contract(name, rendered, target_host)
            if no_vm_lifecycle:
                rendered = strip_vm_lifecycle(name, rendered)
            else:
                rendered = apply_vm_partition(name, rendered, machines, force_inject)
        if minimum_disk_gb is not None:
            rendered = apply_minimum_disk_gb(name, rendered, minimum_disk_gb)
        if (
            resolved_git_sha in NICO_IMAGES_ALL_ONLY_REVISIONS
            and has_block(rendered, "tasks", DEPLOY_TASK, "build-nico-images")
            and get_scalar(rendered, "tasks", DEPLOY_TASK, "build-nico-images", "target") == "images-arm64"
        ):
            rendered = set_scalar(rendered, ("tasks", DEPLOY_TASK, "build-nico-images", "target"), "images-all")
        if not dpf and has_block(rendered, "tasks", DEPLOY_TASK, "build-nico-images"):
            kernel = bfb_kernel_version
            if kernel is None:
                kernel = "" if no_vm_lifecycle else NICO_BFB_KERNEL_VERSIONS.get(resolved_git_sha, "")
            if kernel and get_scalar(rendered, "tasks", DEPLOY_TASK, "build-nico-images", "target") != "images-all":
                raise ValueError("bfb_kernel_version requires build-nico-images.target: images-all")
            rendered = set_scalar(
                rendered, ("tasks", DEPLOY_TASK, "build-nico-images", "bfb_kernel_version"), kernel or '""',
            )
        if resolved_git_sha in NICO_IMAGES_ALL_ONLY_REVISIONS and not no_vm_lifecycle and has_block(rendered, "tasks", DEPLOY_TASK):
            # The first publication uses 0.0.1 for the base b2a72e VM images.
            # Keep this other concrete source pin isolated from those binaries.
            cache_images = block_text(rendered, "global", "image_registry", "images")
            for key in NICO_SOURCE_VM_IMAGE_KEYS:
                cache_images += f"      {key}:\n        tag: {resolved_git_sha[:12]}\n"
            rendered = replace_block(rendered, ("global", "image_registry", "images"), cache_images)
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
        if minimum_disk_gb is not None:
            readme = readme.replace("at least 300 GB", f"at least {minimum_disk_gb} GB")

    output = output.expanduser().resolve()
    destinations = [output / name for name in (*WORKFLOW_FILES, "README.md")]
    existing = [str(path) for path in destinations if path.exists()]
    if existing and not force:
        raise FileExistsError(f"refusing to overwrite existing workspace files: {', '.join(existing)}")
    output.mkdir(parents=True, exist_ok=True)
    (output / "reports").mkdir(exist_ok=True)
    for name, rendered in rendered_workflows.items():
        (output / name).write_text(rendered)
    (output / "README.md").write_text(readme)

    env_path = output / ".env"
    if not env_path.exists():
        env_path.write_text("SSH_USER=\nSSH_PASSWORD=\n")
        env_path.chmod(0o600)


def workspace_plugins():
    """Load optional workflow families; removing a plugin leaves legacy generation usable."""
    import importlib
    import importlib.util
    plugins = []
    for name in ("stratumsim",):
        entrypoint = Path(__file__).resolve().parent / name / "__init__.py"
        if not entrypoint.is_file():
            continue
        spec = importlib.util.find_spec(name)
        if spec is None or Path(spec.origin).resolve() != entrypoint:
            raise RuntimeError("workspace plugin must resolve inside the generator: " + name)
        plugins.append(importlib.import_module(name))
    return plugins


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__.split("\n", 1)[0])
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
        "--image-repository", default=DEFAULT_IMAGE_REPOSITORY,
        help="Shared image repository checked before source builds; the local deployment registry is retained",
    )
    parser.add_argument(
        "--chart-repository", default=DEFAULT_CHART_REPOSITORY,
        help="Shared OCI chart repository checked before original Helm sources",
    )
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
        "--bfb-kernel-version",
        help="Physical BFB Scout/loader kernel pin; known CI sources select a reviewed version by default, and an empty value keeps upstream selection",
    )
    parser.add_argument(
        "--openapi-port",
        type=int,
        default=8091,
        help="Target-host Swagger port and matching DANTE-private SSH-forward port",
    )
    parser.add_argument("--dante-repo", type=Path, default=default_repo_root(), help="Dante repository root")
    parser.add_argument("--force", action="store_true", help="Refresh generated YAML and README files")
    for plugin in workspace_plugins():
        plugin.register_arguments(parser)
    parser.add_argument(
        "--dpf", action=argparse.BooleanOptionalAction, default=None,
        help=(
            "Select dpf_lifecycle (DPF with 13 VMs on existing MicroK8s) from the DPF template. "
            "The default whenever the VM lifecycle is generated: the non-DPF VM lab ran the "
            "NVUE DPU shim, which Dante no longer ships"
        ),
    )
    parser.add_argument(
        "--dpf-host-arch", choices=tuple(DPF_IMAGE_TARGETS),
        help="DPF target-host architecture; defaults to arm64 (amd64 includes x86 host PXE artifacts)",
    )
    parser.add_argument(
        "--full-stack",
        action="store_true",
        help=(
            "Copy the full-stack template (NICo+DPF, RMS, DSX Exchange, Launch Layer, "
            "VMaaS chained as one workflows: entry) to <output>/dante.yaml instead of "
            "generating the three-file NICo workspace. Ignores --dpf, --machines, "
            "--no-vm-lifecycle, and the other NICo-only options."
        ),
    )
    parser.add_argument(
        "--ssh-port",
        type=int,
        help="Target-host SSH port for --full-stack, when the target is reached through a forwarded port",
    )
    parser.add_argument(
        "--no-vm-lifecycle",
        action="store_true",
        help="Set vm_lifecycle: false on deploy-nico and destroy-nico, for targets without hardware virtualization",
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
        help="Managed hosts to model; the deploy-nico-vms stage creates four guests per host",
    )
    parser.add_argument(
        "--force-inject",
        type=int,
        default=DEFAULT_FORCE_INJECT_COUNT,
        help="Leading managed hosts to register directly; the machine-flow stage fully onboards the remainder",
    )
    args = parser.parse_args()
    if args.bfb_kernel_version and (args.full_stack or args.stratumsim_only):
        parser.error("--bfb-kernel-version requires the physical NICo VM workspace")
    if args.minimum_disk_gb is not None and args.minimum_disk_gb < 1:
        parser.error("--minimum-disk-gb must be a positive whole number of GB")
    if not 1 <= args.machines <= 99:
        parser.error("--machines must be between 1 and 99")
    if not args.dpf and not 0 <= args.force_inject <= args.machines:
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
    for plugin in workspace_plugins():
        plugin.validate_arguments(parser, args, ports)
    # The non-DPF VM lab ran the NVUE DPU shim, which Dante no longer ships, so
    # a generated VM lifecycle is always the DPF one.
    other_mode = args.full_stack or getattr(args, "stratumsim_only", False)
    if args.dpf is None:
        args.dpf = not (args.no_vm_lifecycle or other_mode)
    elif not args.dpf and not (args.no_vm_lifecycle or other_mode):
        parser.error("--no-dpf requires --no-vm-lifecycle: the non-DPF VM lab ran the NVUE DPU shim, which Dante no longer ships")
    if len(set(ports)) != len(ports):
        parser.error("Visualizer, OpenAPI, and Kubernetes proxy ports must be distinct")
    if args.output is None:
        args.output = default_output(args.workspace_name)
    return args


def main() -> None:
    args = parse_args()
    if args.full_stack:
        generate_full_stack_workspace(
            repo_root=args.dante_repo,
            output=args.output,
            force=args.force,
            target_host=args.target_host,
            remote_user=args.remote_user,
            ssh_key_path=args.ssh_key_path,
            ssh_port=args.ssh_port,
            visualizer_port=args.visualizer_port,
            image_repository=args.image_repository,
            chart_repository=args.chart_repository,
        )
        return
    for plugin in workspace_plugins():
        if plugin.generate_if_selected(args):
            return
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
        image_repository=args.image_repository,
        chart_repository=args.chart_repository,
        bfb_kernel_version=args.bfb_kernel_version,
    )


if __name__ == "__main__":
    main()
