#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Project a verified bundle into an existing Dante deployment configuration."""

import argparse
import copy
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import subprocess
import sys

import yaml


PROFILES = {"base": "publication-01", "ci-nico": "publication-02", "rms-release": "publication-03"}
DIGEST = re.compile(r"sha256:[0-9a-f]{64}\Z")
NAME = re.compile(r"[a-z0-9][a-z0-9_.-]*\Z")
TAG = re.compile(r"[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}\Z")
SPEC = importlib.util.spec_from_file_location("bundle", Path(__file__).with_name("bundle.py"))
BUNDLE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(BUNDLE)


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


def chart_matches_profile(chart, revisions):
    """Use source origins to distinguish same-name charts from different profiles."""
    commits = {match.group(1) for origin in chart.get("origins", [])
               if (match := re.search(r"@([0-9a-f]{40})/", origin))}
    expected = {revisions[group] for group in chart.get("groups", []) if group in revisions}
    return not commits or not expected or bool(commits & expected)


def chart_selections(manifest, config, requested, revisions=None):
    versions = {}
    supplied = set()
    for value in requested:
        name, separator, version = value.partition("=")
        if not NAME.fullmatch(name) or (separator and not version) or name in supplied:
            raise ValueError("Chart choices must be unique NAME or NAME=ORIGINAL_VERSION selections")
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
        raise ValueError("Select top-level deployment charts with --chart NAME or NAME=ORIGINAL_VERSION")
    selected = {}
    for name, original in versions.items():
        matches = [chart for chart in manifest.get("charts", [])
                   if chart.get("name") == name and chart.get("dependency", False) is False
                   and chart_matches_profile(chart, revisions or {})
                   and (not original or chart.get("original_version") == original or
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


def artifact_selection(source, tag):
    """Older published runtimes only know the original input-addressed cache."""
    config = Path(source) / "src/dante/pkg/dsx/imagecache/types/config.go"
    if config.is_file() and 'yaml:"artifact_tag' in config.read_text():
        return {"artifact_tag": tag}
    print("Selected publisher predates vmctl bundle-tag support: vmctl will use the "
          "bundle repository's canonical input-addressed cache and build cache misses. "
          "Images and charts use the exact bundle references.", file=sys.stderr)
    return {}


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


def vmctl_selection(manifest, directory):
    root = Path(directory).resolve()
    receipt = json.loads((root / "selection.json").read_text())
    if receipt.get("schema_version") != 1 or any(receipt.get(key) != manifest.get(key)
                                                for key in ("repository", "tag", "publisher_commit")):
        raise ValueError("vmctl selection belongs to a different bundle")
    matches = [entry for entry in manifest["vmctl"] if entry.get("kind") == "cli"
               and all(entry.get(key) == receipt.get(key) for key in ("reference", "digest", "platform", "executables"))]
    if len(matches) != 1 or not DIGEST.fullmatch(receipt.get("digest", "")):
        raise ValueError("vmctl selection has no unique verified bundle artifact")
    executables = receipt.get("executables", [])
    if {entry.get("path") for entry in executables} != {"bin/vm", "bin/vm-library"} or len(executables) != 2:
        raise ValueError("vmctl selection must contain both published executables")
    for entry in executables:
        path = root / Path(entry["path"]).name
        if path.is_symlink() or not path.is_file():
            raise ValueError("vmctl selection requires regular executable files")
        with path.open("rb") as stream:
            actual = hashlib.file_digest(stream, "sha256").hexdigest()
        if actual != entry.get("sha256"):
            raise ValueError("Downloaded vmctl executable no longer matches the bundle")
    vm = next(entry for entry in executables if entry["path"] == "bin/vm")
    return {"local_vm_binary_path": str(root / "vm"), "vm_binary_sha256": vm["sha256"],
            "remote_vm_binary_path": "", "remote_vm_source_path": ""}


def replace_vmctl(value, selection):
    def task(name, config):
        if not isinstance(config, dict):
            return
        if name == "deploy-nico":
            config.setdefault("install-nico-vm-prereqs", {}).update(selection)
        elif name == "install-nico-vm-prereqs":
            config.update(selection)

    if isinstance(value, dict):
        task(value.get("name"), value.get("config"))
        for key, child in list(value.items()):
            task(key, child)
            replace_vmctl(child, selection)
    elif isinstance(value, list):
        for item in value:
            replace_vmctl(item, selection)


def vm_selections(manifest, source, revisions, architecture=None):
    if manifest["schema_version"] == 1:
        return {}, {}
    if manifest["schema_version"] == 3:
        if architecture not in ("amd64", "arm64"):
            raise ValueError("Select the deployment host with --architecture or a verified vmctl directory")
        catalog = manifest["vm_profiles"][architecture]
        profile = catalog
    else:
        if architecture not in (None, "arm64"):
            raise ValueError("This legacy bundle contains only an ARM64 VM host profile")
        catalog = manifest
        profile = manifest["vm_profile"]
    if revisions.get("nico") != profile["nico_source_revision"]:
        print("Selected profile uses a different NICo revision from the published VM/runtime catalog; "
              "provisioned disk and generated runtime overrides are not selected. Compatible cache misses can build locally.", file=sys.stderr)
        return {}, {}
    config = Path(source) / "src/dante/pkg/dsx/imagecache/types/config.go"
    if not config.is_file() or 'yaml:"vm_images' not in config.read_text():
        raise ValueError("Matching publisher source cannot consume explicit provisioned VM image selections")
    disks = {entry["name"]: entry["reference"].rsplit(":", 1)[0] + "@" + entry["digest"]
             for entry in catalog["vm_images"]}
    return disks, copy.deepcopy(profile["runtime_image_registry"])


def configure(bundle, config, output, source, profile="base", chart=(), vmctl_directory=None, architecture=None):
    manifest = json.loads(Path(bundle).read_text())
    if not re.fullmatch(r"nvcr\.io/[a-z0-9][a-z0-9_.-]*/[a-z0-9][a-z0-9_.-]*", manifest.get("repository", "")):
        raise ValueError("Use a complete bundle manifest fetched and verified by bundle.py fetch")
    BUNDLE.manifest_fields(manifest)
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
    # Provisioned disks are selected only from the verified VM host catalog.
    images.pop("vm_images", None)
    validate_known_source_pins(selected, revisions)
    images["artifact_publish"] = False
    if not TAG.fullmatch(manifest.get("tag", "")):
        raise ValueError("Bundle tag must be a valid OCI tag")
    images.update(artifact_selection(source, manifest["tag"]))
    vmctl = None
    if vmctl_directory:
        vmctl = vmctl_selection(manifest, vmctl_directory)
        receipt = json.loads((Path(vmctl_directory) / "selection.json").read_text())
        vmctl_architecture = receipt.get("platform", "").removeprefix("linux/")
        if vmctl_architecture not in ("amd64", "arm64") or architecture not in (None, vmctl_architecture):
            raise ValueError("vmctl artifact architecture differs from the requested deployment host")
        architecture = vmctl_architecture
    disks, runtime = vm_selections(manifest, source, revisions, architecture)
    if disks:
        images["vm_images"] = disks
        images["images"].update(runtime)
    charts = chart_selections(manifest, selected, chart, revisions)
    replace_registries(selected, images, charts)
    selected.setdefault("global", {})["image_registry"] = images
    selected["global"]["chart_registry"] = charts
    if vmctl is not None:
        replace_vmctl(selected, vmctl)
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
    parser.add_argument("--architecture", choices=("amd64", "arm64"), help="Deployment host architecture; inferred only from a verified vmctl receipt")
    parser.add_argument("--chart", action="append", default=[], help=(
        "Top-level NAME (unique for the profile) or NAME=ORIGINAL_VERSION selection"))
    parser.add_argument("--vmctl-directory", help=(
        "Verified fetch-vmctl.py output for this workspace's target host architecture; "
        "must be readable at the same path by the Dante controller"))
    configure(**vars(parser.parse_args()))
