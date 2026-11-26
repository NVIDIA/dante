#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Relocate publication profiles without importing the deployment generator."""

import argparse
import copy
from pathlib import Path

import yaml


GROUPS = {
    "images": ("launch-layer", "exchange", "nico", "simulators", "rms-tests", "vm-support"),
    "charts": ("launch-layer", "exchange", "vmaas", "nico", "nico-dpf", "rms"),
}


def select_groups(config, mode, workflow, groups):
    """Intersect every source profile; an empty group list would select all."""
    if not groups:
        return
    selected = [group.strip() for group in groups.split(",")]
    if (any(group not in GROUPS[mode] for group in selected)
            or len(selected) != len(set(selected))):
        raise ValueError(f"Invalid {mode} publication groups: {groups}")
    task_name = f"publish-dsx-{mode}"
    task = config["tasks"][task_name]
    steps = []
    for entry in config["workflows"][workflow]:
        step = {"name": entry} if isinstance(entry, str) else copy.deepcopy(entry)
        if step.get("name") != task_name:
            raise ValueError(f"Selected workflow may contain only {task_name} tasks")
        settings = step.setdefault("config", {})
        effective = settings.get("groups", task.get("groups")) or GROUPS[mode]
        intersection = [group for group in effective if group in selected]
        if intersection:
            settings["groups"] = intersection
            steps.append(step)
    if not steps:
        raise ValueError("Selected publication groups have no source profiles")
    config["workflows"][workflow] = steps


def prepare(mode, source, run_dir, workflow, repository, platform="linux/arm64", builder="", groups="", single_platform=False, fail_fast=False):
    source = Path(source).resolve()
    run_dir = Path(run_dir).resolve()
    template = source / "docs/examples/dsx" / mode / "dante.yaml"
    # Relocate base and anchored profile directories together.
    text = template.read_text().replace(f"/var/tmp/dante-dsx-{mode}", str(run_dir / "build"))
    config = yaml.safe_load(text)
    if workflow not in config.get("workflows", {}):
        raise ValueError(f"Publisher source does not define workflow {workflow!r}")
    select_groups(config, mode, workflow, groups)
    task = config["tasks"][f"publish-dsx-{mode}"]
    registry = "image_registry" if mode == "images" else "chart_registry"
    config["global"][registry]["repository"] = repository
    if mode == "images":
        if fail_fast:
            task["fail_fast"] = True
        task.update(
            dante_source_path=str(source),
            platform=platform,
            single_platform=single_platform,
            builder_name=builder,
            reuse_builder=True,
            packaging_builder_name="default",
        )
    run_dir.mkdir(parents=True, exist_ok=True)
    path = run_dir / "dante.yaml"
    path.write_text(yaml.safe_dump(config, sort_keys=False))
    return path


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("images", "charts"))
    parser.add_argument("source")
    parser.add_argument("run_dir")
    parser.add_argument("workflow")
    parser.add_argument("repository")
    parser.add_argument("--platform", default="linux/arm64")
    parser.add_argument("--builder", default="")
    parser.add_argument("--groups", default="", help="Comma-separated groups; omitted preserves the full workflow")
    parser.add_argument("--single-platform", action="store_true", help="Build native leaves for verified multi-architecture bundle assembly")
    parser.add_argument("--fail-fast", action="store_true", help="Stop bundle publication on a failed group or profile")
    args = parser.parse_args()
    prepare(**vars(args))
