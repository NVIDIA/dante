#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Project a verified bundle into an existing Dante deployment configuration."""

import argparse
import copy
import json
from pathlib import Path
import re
import subprocess

import yaml


PROFILES = {"base": "publication-01", "ci-nico": "publication-02", "rms-release": "publication-03"}
DIGEST = re.compile(r"sha256:[0-9a-f]{64}\Z")
NAME = re.compile(r"[a-z0-9][a-z0-9_.-]*\Z")
TAG = re.compile(r"[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}\Z")


def source_matches(source, publisher):
    if not re.fullmatch(r"[0-9a-f]{40}", publisher):
        raise ValueError("Bundle publisher must be an exact source commit")
    actual = subprocess.run(["git", "-C", str(source), "rev-parse", "HEAD"],
                            capture_output=True, text=True, check=True).stdout.strip()
    if actual != publisher:
        raise ValueError("Source checkout HEAD does not match the bundle publisher commit")
    dirty = subprocess.run(["git", "-C", str(source), "status", "--porcelain", "--untracked-files=normal"],
                           capture_output=True, text=True, check=True).stdout
    if dirty:
        raise ValueError("Source checkout has tracked or untracked changes; use the clean publisher commit")


def profile_metadata(manifest, name):
    matches = [profile for profile in manifest.get("profiles", [])
               if profile.get("name", profile.get("id")) in (name, PROFILES[name])]
    if len(matches) != 1:
        raise ValueError(f"Bundle has no unique {name} image profile")
    return matches[0]


def selected_profile(manifest, name):
    profile = profile_metadata(manifest, name)
    registry = profile.get("image_registry", {})
    if registry.get("repository") != manifest["repository"] or not registry.get("images"):
        raise ValueError(f"Bundle {name} profile is missing exact image registry selections")
    keys = {item.get("key") for item in profile.get("images", []) if DIGEST.fullmatch(item.get("digest", ""))}
    for key, item in registry["images"].items():
        if (key not in keys or item.get("repository", manifest["repository"]) != manifest["repository"]
                or not NAME.fullmatch(item.get("path", "")) or not TAG.fullmatch(item.get("tag", ""))):
            raise ValueError(f"Bundle image profile has an unverified or invalid selection: {key}")
    return registry


def validate_known_source_pins(config, revisions):
    """Reject explicit mismatches in the supported deployment source fields."""
    fields = {
        "checkout-nico-source": {"revision": "nico"},
        "build-nico-images": {"source_revision": "nico"},
        "build-nico-simulator-images": {"stratum_revision": "stratum", "rms_revision": "rms"},
        "deploy-rms": {"revision": "rms"},
        "build-rms-tests": {"rms_revision": "rms-tests"},
        "deploy-rms-tests": {"rms_revision": "rms-tests"},
    }

    def check(task, values):
        if not isinstance(values, dict):
            return
        for field, name in fields.get(task, {}).items():
            value, expected = values.get(field), revisions.get(name)
            if value and expected and value != expected:
                raise ValueError(f"{task}.{field} does not match the selected bundle source_revisions[{name}]")
        if task == "build-nico-images" and not values.get("source_revision"):
            tag = values.get("tag", "")
            if re.fullmatch(r"[0-9a-f]{40}", tag) and revisions.get("nico") and tag != revisions["nico"]:
                raise ValueError("build-nico-images.tag does not match the selected NICo source revision")

    def walk(value):
        if isinstance(value, dict):
            check(value.get("name"), value.get("config"))
            for key, child in value.items():
                check(key, child)
                walk(child)
        elif isinstance(value, list):
            for child in value:
                walk(child)

    walk(config)


def chart_selections(manifest, config, requested):
    versions = {}
    supplied = set()
    for value in requested:
        name, separator, version = value.partition("=")
        if not separator or not NAME.fullmatch(name) or not version or name in supplied:
            raise ValueError("Chart choices must be unique NAME=ORIGINAL_VERSION selections")
        supplied.add(name)
        versions[name] = version
    existing = config.get("global", {}).get("chart_registry", {}).get("charts", {})
    for name, selection in existing.items():
        if name in supplied or selection.get("enabled") is False:
            continue
        if not selection.get("version"):
            raise ValueError(f"Existing chart selection needs an exact version: {name}")
        versions[name] = selection["version"]
    if not versions:
        raise ValueError("Select top-level deployment charts with --chart NAME=ORIGINAL_VERSION")
    selected = {}
    for name, original in versions.items():
        matches = [chart for chart in manifest.get("charts", [])
                   if chart.get("name") == name and chart.get("dependency", False) is False
                   and (chart.get("original_version") == original or
                        (name not in supplied and chart.get("version") == original))]
        if len(matches) != 1:
            raise ValueError(f"Chart choice is unknown, ambiguous or only a dependency: {name}={original}")
        chart = matches[0]
        reference = manifest["repository"] + "/" + name + ":" + chart["version"].replace("+", "_")
        if chart.get("reference", "").removeprefix("oci://") != reference or not DIGEST.fullmatch(chart.get("digest", "")):
            raise ValueError(f"Chart selection has no verified bundle reference: {name}")
        selected[name] = {"repository": manifest["repository"], "path": name,
                          "version": chart["version"], "enabled": True}
    # No blanket repository: unselected descendants stay inside their parent
    # package with original dependency versions and constraints unchanged.
    return {"enabled": True, "repository": "", "version": "", "charts": selected}


def replace_registries(value, images, charts):
    if isinstance(value, dict):
        for key in list(value):
            if key in ("image_registry", "chart_registry"):
                value[key] = copy.deepcopy(images if key == "image_registry" else charts)
            else:
                replace_registries(value[key], images, charts)
    elif isinstance(value, list):
        for item in value:
            replace_registries(item, images, charts)


def configure(bundle, config, output, source, profile="base", chart=()):
    manifest = json.loads(Path(bundle).read_text())
    if (manifest.get("schema_version") != 1 or manifest.get("complete") is not True
            or not re.fullmatch(r"nvcr\.io/[a-z0-9][a-z0-9_.-]*/[a-z0-9][a-z0-9_.-]*", manifest.get("repository", ""))
            or any(not manifest.get(field) for field in ("images", "charts", "vmctl"))):
        raise ValueError("Use a complete bundle manifest fetched and verified by bundle.py fetch")
    source_matches(source, manifest.get("publisher_commit", ""))
    if profile not in PROFILES:
        raise ValueError("Image profile must be base, ci-nico or rms-release")
    config_path, output_path = Path(config).resolve(), Path(output).resolve()
    if config_path == output_path:
        raise ValueError("Output must be a new configuration path; the input workspace remains unchanged")
    if output_path.is_relative_to(Path(source).resolve()):
        raise ValueError("Write the deployment configuration outside the verified source checkout")
    selected = yaml.safe_load(config_path.read_text())
    if not isinstance(selected, dict):
        raise ValueError("Deployment configuration must contain a YAML mapping")
    images = copy.deepcopy(selected_profile(manifest, "base"))
    revisions = dict(profile_metadata(manifest, "base").get("source_revisions", {}))
    if profile != "base":
        images["images"].update(copy.deepcopy(selected_profile(manifest, profile)["images"]))
        revisions.update(profile_metadata(manifest, profile).get("source_revisions", {}))
    validate_known_source_pins(selected, revisions)
    images["artifact_publish"] = False
    charts = chart_selections(manifest, selected, chart)
    replace_registries(selected, images, charts)
    selected.setdefault("global", {})["image_registry"] = images
    selected["global"]["chart_registry"] = charts
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(yaml.safe_dump(selected, sort_keys=False))
    return selected


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__, epilog=(
        "Deployment upstream source revisions must match the chosen bundle profile. "
        "Known explicit NICo/RMS source fields are checked; source overrides are never rewritten. "
        "Place output beside the input YAML to preserve relative workspace paths."))
    parser.add_argument("bundle")
    parser.add_argument("config")
    parser.add_argument("--output", required=True)
    parser.add_argument("--source", required=True, help="Clean checkout at the bundle publisher commit")
    parser.add_argument("--profile", choices=PROFILES, default="base")
    parser.add_argument("--chart", action="append", default=[], help="Top-level NAME=ORIGINAL_VERSION selection")
    configure(**vars(parser.parse_args()))
