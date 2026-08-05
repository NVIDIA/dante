#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Generate a NICo MicroK8s Spark workspace from Dante's canonical templates."""

from __future__ import annotations

import argparse
import re
from pathlib import Path


WORKFLOW_FILES = (
    "dante-deploy-nico-microk8s-spark.yaml",
    "dante-destroy-nico-microk8s-spark.yaml",
    "dante-nico-microk8s-spark.yaml",
)
README_TEMPLATE = "NICO_SPARK_WORKSPACE.md"


def workspace_slug(value: str) -> str:
    slug = re.sub(r"[^a-z0-9_.-]+", "-", value.strip().lower()).strip("-._")
    if not slug:
        raise argparse.ArgumentTypeError("workspace name must contain a letter or number")
    return slug


def default_repo_root() -> Path:
    return Path(__file__).resolve().parents[5]


def default_output(workspace_name: str) -> Path:
    return Path.home() / f"nico_workspace_{workspace_name}"


def render_visualizer_port(text: str, port: int) -> str:
    rendered, count = re.subn(
        r"(?m)^(  visualizer:\n(?:    .*\n)*?    port:) 8888$",
        rf"\g<1> {port}",
        text,
        count=1,
    )
    if count != 1:
        raise ValueError("canonical workflow is missing global.visualizer.port: 8888")
    return rendered


def render_readme(text: str, workspace_name: str, visualizer_port: int) -> str:
    container_name = f"dante-local-run-{workspace_name}"
    rendered = text.replace("--name dante-local-run \\", f"--name {container_name} \\")
    rendered = rendered.replace(
        "same `dante-local-run` container name",
        f"same `{container_name}` container name",
    )
    rendered = rendered.replace("127.0.0.1:8888:8888", f"127.0.0.1:{visualizer_port}:{visualizer_port}")
    rendered = rendered.replace("127.0.0.1:8888", f"127.0.0.1:{visualizer_port}")
    rendered = rendered.replace("--workspace-name spark1", f"--workspace-name {workspace_name}")
    rendered = rendered.replace("--visualizer-port 8888", f"--visualizer-port {visualizer_port}")
    if "--name dante-local-run \\" in rendered:
        raise ValueError("failed to specialize the canonical Docker container name")
    return rendered


def generate_workspace(
    *,
    repo_root: Path,
    output: Path,
    workspace_name: str,
    visualizer_port: int,
    force: bool,
) -> None:
    examples_dir = repo_root.resolve() / "docs" / "examples"
    required_templates = [examples_dir / name for name in (*WORKFLOW_FILES, README_TEMPLATE)]
    missing = [str(path) for path in required_templates if not path.is_file()]
    if missing:
        raise FileNotFoundError(f"missing canonical NICo template(s): {', '.join(missing)}")

    output = output.expanduser().resolve()
    output.mkdir(parents=True, exist_ok=True)
    (output / "reports").mkdir(exist_ok=True)

    destinations = [output / name for name in (*WORKFLOW_FILES, "README.md")]
    existing = [str(path) for path in destinations if path.exists()]
    if existing and not force:
        raise FileExistsError(f"refusing to overwrite existing workspace files: {', '.join(existing)}")

    for name in WORKFLOW_FILES:
        source = examples_dir / name
        rendered = render_visualizer_port(source.read_text(), visualizer_port)
        (output / name).write_text(rendered)

    readme = render_readme(
        (examples_dir / README_TEMPLATE).read_text(),
        workspace_name,
        visualizer_port,
    )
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
        help="Workspace directory; defaults to ~/nico_workspace_<workspace-name>",
    )
    parser.add_argument(
        "--workspace-name",
        type=workspace_slug,
        required=True,
        help="Logical name appended to dante-local-run, for example spark2",
    )
    parser.add_argument("--visualizer-port", type=int, default=8888, help="Visualizer host and container port")
    parser.add_argument("--dante-repo", type=Path, default=default_repo_root(), help="Dante repository root")
    parser.add_argument("--force", action="store_true", help="Refresh generated YAML and README files")
    args = parser.parse_args()
    if not 1 <= args.visualizer_port <= 65535:
        parser.error("--visualizer-port must be between 1 and 65535")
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
        force=args.force,
    )


if __name__ == "__main__":
    main()
