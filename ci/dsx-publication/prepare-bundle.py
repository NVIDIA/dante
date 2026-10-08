#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Render the full publication bundle using the selected NICo source pin."""
import argparse
import os
import json
from pathlib import Path
import re
import yaml


def prepare(source, run_dir, repository, builder):
    source, run_dir = Path(source).resolve(), Path(run_dir).resolve()
    publication = yaml.safe_load((run_dir / "dante.yaml").read_text())
    nico = publication["tasks"]["publish-dsx-images"]["sources"]["nico"]
    if not re.fullmatch(r"[0-9a-f]{40}", nico["revision"]):
        raise ValueError("bundle requires a pinned full NICo commit")
    text = (source / "docs/examples/dsx/images/bundle.yaml").read_text()
    text = text.replace("/var/tmp/dante-dsx-bundle", str(run_dir / "build/bundle"))
    config = yaml.safe_load(text)
    config["global"]["image_registry"]["repository"] = repository
    config["global"]["chart_registry"]["repository"] = "oci://" + repository
    tasks = config["tasks"]
    tag = os.environ.get("DSX_BUNDLE_TAG", "")
    if tag and not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}", tag):
        raise ValueError("invalid bundle tag")
    if tag:
        report = json.loads((run_dir / "reports/bundle-images.json").read_text())
        if report.get("complete") is not True or report.get("bundle_tag") != tag or report.get("repository") != repository:
            raise ValueError("full VM build requires the completed container publication for this bundle")
        profiles = [p for p in report["profiles"] if p.get("name") == "base"]
        if len(profiles) != 1 or profiles[0].get("source_revisions", {}).get("nico") != nico["revision"]:
            raise ValueError("VM runtime and published container profile must use the same NICo revision")
        config["global"]["image_registry"] = profiles[0]["image_registry"]
    tasks["build-dpf"]["registry"] = repository
    for image in tasks["publish-nico-vm-images"]["images"]:
        image["destination"] = repository + "/" + image["destination"].rsplit("/", 1)[1]
        if tag:
            image["destination"] = image["destination"].rsplit(":", 1)[0] + ":" + tag
    tasks["publish-nico-vm-images"]["runtime_destination"] = repository + "/nico-dpf-runtime:" + (tag or "v1")
    tasks["build-dpf"].update(source_revision=nico["revision"], builder_name=builder)
    tasks["build-nico-vm-images"]["image_tag"] = nico["revision"]
    for name in ("build-nico-vm-images", "publish-nico-vm-images"):
        tasks[name]["vm_binary_path"] = str(run_dir / "bin/vm")
    (run_dir / "bundle.yaml").write_text(yaml.safe_dump(config, sort_keys=False))
    return nico


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    for name in ("source", "run_dir", "repository", "builder"):
        p.add_argument(name)
    args = p.parse_args()
    nico = prepare(**vars(args))
    # Printed only for the shell's argument array, never evaluated as shell code.
    print(nico["repository"])
    print(nico["revision"])
