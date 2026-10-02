#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Relocate publication profiles without importing the deployment generator."""

import argparse
from pathlib import Path

import yaml


def prepare(mode, source, run_dir, workflow, repository, platform="linux/arm64", builder=""):
    source = Path(source).resolve()
    run_dir = Path(run_dir).resolve()
    template = source / "docs/examples/dsx" / mode / "dante.yaml"
    # Relocate base and anchored profile directories together.
    text = template.read_text().replace(f"/var/tmp/dante-dsx-{mode}", str(run_dir / "build"))
    config = yaml.safe_load(text)
    if workflow not in config.get("workflows", {}):
        raise ValueError(f"Publisher source does not define workflow {workflow!r}")
    task = config["tasks"][f"publish-dsx-{mode}"]
    registry = "image_registry" if mode == "images" else "chart_registry"
    config["global"][registry]["repository"] = repository
    if mode == "images":
        task.update(
            dante_source_path=str(source),
            platform=platform,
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
    args = parser.parse_args()
    prepare(**vars(args))
