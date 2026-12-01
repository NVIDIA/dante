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
import os
import re
import shlex
import subprocess
import tempfile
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
DEFAULT_IMAGE_REPOSITORY = "nvcr.io/0494871591892252/devtech-core"
DEFAULT_CHART_REPOSITORY = "oci://nvcr.io/0494871591892252/devtech-core"
DPF_MACHINE_COUNT = 3
NICO_SOURCE_VM_IMAGE_KEYS = (
    "nico-vm-arm64-builder", "nico-vm-arm64-binaries", "nico-vm-forge-dpu-agent",
    "nico-vm-forge-dhcp-server", "nico-vm-otelcol-contrib",
)


# Public bootstrap credentials from NICo's development realm/chart. These do
# not provision or rotate Keycloak. Custom deployments must override them.
LAB_CREDENTIALS = {
    "NICO_DEV_CLIENT_SECRET": "nico-local-secret",
    "NICO_DEV_ADMIN_PASSWORD": "admin",
}


def write_workspace_env(output: Path) -> None:
    """Fill missing/empty slots, preserving nonempty values and unrelated lines.

    Precedence is existing workspace, process environment, development lab
    defaults. Docker env files are literal data, never shell-evaluated.
    """
    destination = output / ".env"
    if destination.is_symlink():
        raise ValueError("refusing to update a symlinked workspace .env")
    original = destination.read_text() if destination.exists() else "SSH_USER=\nSSH_PASSWORD=\n"
    lines = original.splitlines(keepends=True)
    for name, default in LAB_CREDENTIALS.items():
        matches = [i for i, line in enumerate(lines) if line.startswith(name + "=")]
        if len(matches) > 1:
            raise ValueError("duplicate credential setting in workspace .env: " + name)
        if matches and lines[matches[0]].split("=", 1)[1].strip():
            continue
        value = os.environ.get(name) or default
        if any(character in value for character in "\r\n\0"):
            raise ValueError("credential must be a single-line Docker env value: " + name)
        replacement = name + "=" + value + "\n"
        if matches:
            lines[matches[0]] = replacement
        else:
            if lines and not lines[-1].endswith("\n"):
                lines[-1] += "\n"
            lines.append(replacement)
    # Create with private permissions from the first byte, then replace
    # atomically. Never expose a briefly world-readable credential file.
    with tempfile.NamedTemporaryFile(mode="w", dir=output, prefix=".env-", delete=False) as stream:
        temporary = Path(stream.name)
        try:
            stream.write("".join(lines))
            stream.flush()
            os.replace(temporary, destination)
        finally:
            temporary.unlink(missing_ok=True)


def examples_directory(repo_root: Path) -> Path:
    repo_root = orchestration_root(repo_root)
    canonical = repo_root.resolve() / "blueprints/dsx/examples"
    return canonical if canonical.is_dir() else repo_root.resolve() / "docs/examples/dsx"


def workflow_directory(repo_root: Path) -> Path:
    repo_root = orchestration_root(repo_root)
    canonical = repo_root.resolve() / "blueprints/dsx/workflows"
    return canonical if canonical.is_dir() else examples_directory(repo_root)


def orchestration_root(path: Path) -> Path:
    path = path.resolve()
    nested = path / "orchestration"
    return nested if (nested / "blueprints/dsx/blueprint.yaml").is_file() else path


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
    examples_dir = examples_directory(repo_root)
    template_path = workflow_directory(repo_root) / FULL_STACK_TEMPLATE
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
    rendered = rendered.replace("--target-host nico-host-1", f"--target-host {target_host}")
    rendered = rendered.replace("--remote-user username1", f"--remote-user {remote_user}")
    rendered = rendered.replace("username1@nico-host-1", f"{remote_user}@{target_host}")
    rendered = rendered.replace("/home/username1", f"/home/{remote_user}")
    rendered = rendered.replace("$HOME/nico-workspace-1", f"$HOME/{workspace_name}")
    rendered = rendered.replace("https://github.com/OWNER/infra-controller.git", repository)
    rendered = rendered.replace("BRANCH_OR_COMMIT", revision)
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
    return rendered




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










# --- Profile edits -----------------------------------------------------------




def apply_minimum_disk_gb(name: str, rendered: str, minimum_disk_gb: int) -> str:
    """Rewrite the validate-nico-build-host disk floor where the build host is validated."""
    keys = ("tasks", DEPLOY_TASK, "validate-nico-build-host", "minimum_disk_gb")
    if not has_block(rendered, *keys[:-1]):
        return rendered
    try:
        return set_scalar(rendered, keys, minimum_disk_gb)
    except KeyError:
        raise ValueError(f"failed to rewrite minimum_disk_gb in {name}") from None








# --- Entry point -------------------------------------------------------------


def generate_workspace(*, repo_root: Path, output: Path, workspace_name: str,
    visualizer_port: int, openapi_port: int, force: bool, kubernetes_proxy_port: int = 18001,
    target_host: str = "nico-host-1", remote_user: str = "username1",
    repository: str = "REPLACE_WITH_INFRA_CONTROLLER_REPOSITORY",
    revision: str = "REPLACE_WITH_INFRA_CONTROLLER_REVISION", git_sha: str | None = None,
    ssh_key_path: Path | None = None, minimum_disk_gb: int | None = None,
    image_repository: str = DEFAULT_IMAGE_REPOSITORY, chart_repository: str = DEFAULT_CHART_REPOSITORY,
) -> None:
    """Generate the official-BFB DPF VM deployment, teardown, and combined workflows."""
    examples = examples_directory(repo_root)
    sha = resolve_git_sha(repository, revision, git_sha)
    key = resolve_ssh_key_path(ssh_key_path)
    rendered = {}
    for name in WORKFLOW_FILES:
        text = render_workflow((workflow_directory(repo_root)/name).read_text(), visualizer_port, openapi_port,
            kubernetes_proxy_port, workspace_name, target_host, remote_user, repository, revision, sha, key)
        text = set_scalar(text, ("global", "image_registry", "repository"), image_repository)
        text = set_scalar(text, ("global", "chart_registry", "repository"), chart_repository)
        if minimum_disk_gb is not None:
            text = apply_minimum_disk_gb(name, text, minimum_disk_gb)
        validate_analysis_settings(name, text)
        rendered[name] = text
    readme = render_readme((examples/README_TEMPLATE).read_text(), workspace_name,
        visualizer_port, openapi_port, kubernetes_proxy_port, target_host, remote_user, repository, revision, key)
    readme = readme.replace("DPF_HOST_ARCH", "arm64")
    output = output.expanduser().resolve()
    destinations = [output/name for name in (*WORKFLOW_FILES, "README.md")]
    if not force and any(path.exists() for path in destinations):
        raise FileExistsError("refusing to overwrite existing workspace files")
    output.mkdir(parents=True, exist_ok=True)
    (output/"reports").mkdir(exist_ok=True)
    for name,text in rendered.items(): (output/name).write_text(text)
    (output/"README.md").write_text(readme)
    write_workspace_env(output)


def workspace_plugins(names=None):
    """Load optional workflow families; removing a plugin leaves legacy generation usable."""
    import importlib
    import importlib.util
    plugins = []
    # The DSX entrypoint supplies its own families; legacy callers retain theirs.
    if names is None:
        names = ("stratumsim",)
    for name in names:
        entrypoint = Path(__file__).resolve().parent / name / "__init__.py"
        if not entrypoint.is_file():
            continue
        spec = importlib.util.find_spec(name)
        if spec is None or Path(spec.origin).resolve() != entrypoint:
            raise RuntimeError("workspace plugin must resolve inside the generator: " + name)
        plugins.append(importlib.import_module(name))
    return plugins


def parse_args(plugin_names=None) -> argparse.Namespace:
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
        "--openapi-port",
        type=int,
        default=8091,
        help="Target-host Swagger port and matching DANTE-private SSH-forward port",
    )
    parser.add_argument("--dante-repo", type=Path, default=default_repo_root(), help="Dante repository root")
    parser.add_argument("--force", action="store_true", help="Refresh generated YAML and README files")
    for plugin in workspace_plugins(plugin_names):
        plugin.register_arguments(parser)
    parser.add_argument(
        "--full-stack",
        action="store_true",
        help=(
            "Copy the full-stack template (NICo+DPF, RMS, DSX Exchange, Launch Layer, "
            "VMaaS chained as one workflows: entry) to <output>/dante.yaml instead of "
            "generating the three-file NICo workspace. "
            "Uses the full-stack template settings."
        ),
    )
    parser.add_argument(
        "--ssh-port",
        type=int,
        help="Target-host SSH port for --full-stack, when the target is reached through a forwarded port",
    )
    parser.add_argument(
        "--minimum-disk-gb",
        type=int,
        help="Override the validate-nico-build-host disk floor; defaults to 150 GB, or 300 GB with DPF",
    )
    args = parser.parse_args()
    if hasattr(args, "mirage_mode"):
        from mirage_profile import select_mirage
        select_mirage(args, parser)
    if args.minimum_disk_gb is not None and args.minimum_disk_gb < 1:
        parser.error("--minimum-disk-gb must be a positive whole number of GB")
    if not 1 <= args.visualizer_port <= 65535:
        parser.error("--visualizer-port must be between 1 and 65535")
    if not 1 <= args.openapi_port <= 65535:
        parser.error("--openapi-port must be between 1 and 65535")
    if args.openapi_port == args.visualizer_port:
        parser.error("--openapi-port must differ from --visualizer-port")
    if not 1 <= args.kubernetes_proxy_port <= 65535:
        parser.error("--kubernetes-proxy-port must be between 1 and 65535")
    ports = [args.visualizer_port, args.openapi_port, args.kubernetes_proxy_port]
    for plugin in workspace_plugins(plugin_names):
        plugin.validate_arguments(parser, args, ports)
    if len(set(ports)) != len(ports):
        parser.error("Visualizer, OpenAPI, and Kubernetes proxy ports must be distinct")
    if args.output is None:
        args.output = default_output(args.workspace_name)
    return args


def main(plugin_names=None) -> None:
    args = parse_args(plugin_names)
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
    for plugin in workspace_plugins(plugin_names):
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
        minimum_disk_gb=args.minimum_disk_gb,
        image_repository=args.image_repository,
        chart_repository=args.chart_repository,
    )


if __name__ == "__main__":
    main()
