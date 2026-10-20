#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Render the full publication bundle using the selected NICo source pin."""
import argparse
import copy
import importlib.util
import json
import os
from pathlib import Path
import re
import yaml

SPEC = importlib.util.spec_from_file_location("bundle_tags", Path(__file__).with_name("bundle-tags.py"))
TAGS = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(TAGS)


def published_profile(run_dir, repository, tag, revision, report_path=None):
    report = json.loads(Path(report_path or run_dir / "reports/bundle-images.json").read_text())
    source = json.loads((run_dir / "reports/source.json").read_text())
    if (report.get("complete") is not True or report.get("failures")
            or report.get("repository") != repository or report.get("bundle_tag") != tag
            or report.get("publisher_commit") != source.get("publisher_commit")):
        raise ValueError("VM builds require the completed container publication for this bundle")
    matches = [profile for profile in report["profiles"]
               if profile.get("source_revisions", {}).get("nico") == revision]
    # The base profile is the source pin selected by the standalone DPF build.
    base = [profile for profile in matches if profile.get("name", profile.get("id")) in ("base", "publication-01")]
    if base:
        matches = base
    if (len(matches) != 1 or not isinstance(matches[0].get("image_registry"), dict)
            or not matches[0].get("images")):
        raise ValueError("VM builds require one container profile matching their pinned NICo source")
    return matches[0]


def published_inputs(run_dir, repository, tag, revision, architecture="arm64"):
    profile = published_profile(run_dir, repository, tag, revision)
    selected = copy.deepcopy(profile["image_registry"])
    required = {"nico-dpf-bmc-mock", "nico-dpf-pxe-builder", "nico"}
    if architecture == "arm64":
        required.add("nico-dpf-build-artifacts")
    else:
        required.add("boot-artifacts-x86_64")
    if not required.issubset(selected.get("images", {})):
        raise ValueError("VM builds require published BMC, PXE builder, Scout and NICo base inputs")
    for key in required:
        entries = [entry for entry in profile["images"] if entry.get("key") == key]
        if len(entries) != 1 or not re.fullmatch(r"sha256:[0-9a-f]{64}", entries[0].get("digest", "")):
            raise ValueError("VM container inputs must have verified registry digests")
    # Runtime outputs use canonical cache identities during the build. Their
    # bundle aliases are published once after content and input hashes exist.
    for key in ("nico-dpf-pxe-static", "nico-dpf-pxe-artifacts"):
        selected["images"].pop(key, None)
    guest_profile = profile
    if architecture == "amd64":
        guest_profile = published_profile(run_dir, repository, tag, revision, os.environ["DSX_ARM_IMAGES_REPORT"])
    cni = [entry for entry in guest_profile["images"] if entry.get("key") == "nico-dpf-ovs-cni"]
    if cni:
        canonical = cni[0].get("canonical_reference", "")
        match = re.fullmatch(re.escape(repository) + r"/([a-z0-9][a-z0-9_.-]*):(.+)-inputs[0-9a-f]{64}", canonical)
        if len(cni) != 1 or not match:
            raise ValueError("VM CNI input requires its canonical source identity")
        selected["images"]["nico-dpf-ovs-cni"] = {"repository": repository, "path": match[1], "tag": match[2]}
    elif "nico-dpf-ovs-cni" in selected["images"]:
        raise ValueError("VM CNI override has no verified canonical source identity")
    selected.pop("vm_images", None)
    return selected


def prepare(source, run_dir, repository, builder, bundle_tag="", accelerator="auto", native_builder_image="", architecture="arm64"):
    if architecture not in ("amd64", "arm64"):
        raise ValueError("VM host architecture must be amd64 or arm64")
    source, run_dir = Path(source).resolve(), Path(run_dir).resolve()
    publication = yaml.safe_load((run_dir / "dante.yaml").read_text())
    nico = publication["tasks"]["publish-dsx-images"]["sources"]["nico"]
    if not re.fullmatch(r"[0-9a-f]{40}", nico["revision"]):
        raise ValueError("bundle requires a pinned full NICo commit")
    if accelerator not in ("auto", "kvm", "tcg"):
        raise ValueError("VM accelerator must be auto, kvm or tcg")
    if native_builder_image and not re.fullmatch(r"(?:[A-Za-z0-9][A-Za-z0-9._:/-]*@)?sha256:[0-9a-f]{64}", native_builder_image):
        raise ValueError("Native builder requires an immutable Docker image digest")
    text = (source / "docs/examples/dsx/images/bundle.yaml").read_text()
    text = text.replace("/var/tmp/dante-dsx-bundle", str(run_dir / "build/bundle"))
    config = yaml.safe_load(text)
    config["global"]["image_registry"]["repository"] = repository
    if bundle_tag:
        TAGS.validate_tag(bundle_tag)
        config["global"]["image_registry"] = published_inputs(run_dir, repository, bundle_tag, nico["revision"], architecture)
    # Canonical build-input artifacts can be reused across bundle tags. A tag
    # selects read-only aliases and therefore must not be set while publishing.
    config["global"]["image_registry"].pop("artifact_tag", None)
    config["global"]["image_registry"]["artifact_publish"] = True
    config["global"]["chart_registry"]["repository"] = "oci://" + repository
    tasks = config["tasks"]
    tasks["build-dpf"]["registry"] = repository
    for image in tasks["publish-nico-vm-images"]["images"]:
        image["destination"] = repository + "/" + image["destination"].rsplit("/", 1)[1]
        if bundle_tag:
            path, tag = image["destination"].rsplit(":", 1)
            image["destination"] = path + ":" + TAGS.image_tag("v2-" + architecture, bundle_tag)
    tasks["build-dpf"].update(source_revision=nico["revision"], builder_name=builder)
    tasks["build-nico-vm-images"]["image_tag"] = nico["revision"]
    tasks["build-nico-vm-images"]["architecture"] = architecture
    if architecture == "amd64":
        arm = json.loads(Path(os.environ["DSX_ARM_VM_REPORT"]).read_text())
        source_metadata = json.loads((run_dir / "reports/source.json").read_text())
        if (arm.get("complete") is not True or arm.get("host_architecture", "arm64") != "arm64"
                or arm.get("publisher_commit") != source_metadata["publisher_commit"]
                or arm.get("repository") != repository or arm.get("bundle_tag") != bundle_tag
                or arm.get("nico_source_revision") != nico["revision"]):
            raise ValueError("AMD64 VM builds require the matching completed ARM64 VM profile")
        shared = {}
        for entry in arm.get("vm_images", []):
            if entry.get("name") in ("dpu-os", "dpu-target"):
                if (entry["name"] in shared or entry.get("architecture") != "arm64"
                        or not re.fullmatch(re.escape(repository) + r"/nico-vm-" + entry["name"] + r":[A-Za-z0-9_.-]+", entry.get("reference", ""))
                        or not re.fullmatch(r"sha256:[a-f0-9]{64}", entry.get("digest", ""))):
                    raise ValueError("Shared DPU disk must be a verified ARM64 image")
                shared[entry["name"]] = entry["reference"].rsplit(":", 1)[0] + "@" + entry["digest"]
        if set(shared) != {"dpu-os", "dpu-target"}:
            raise ValueError("Completed ARM profile is missing its DPU disks")
        tasks["build-nico-vm-images"]["shared_dpu_images"] = shared
        for image in tasks["publish-nico-vm-images"]["images"]:
            if image["image"] == "nico-local/bmc-aarch64":
                image["image"] = "nico-local/bmc-x86_64"
            image["destination"] = image["destination"].replace("nico-vm-bmc-arm64:", "nico-vm-bmc-amd64:")
    tasks["build-nico-vm-images"].update(accelerator=accelerator, artifact_cache=True,
                                         rebuild=False, setup_daemon=False)
    if native_builder_image:
        tasks["build-nico-vm-images"].update(image_builder="native", native_builder_image=native_builder_image)
    tasks["build-nico-vm-runtime"]["artifact_cache"] = True
    if bundle_tag:
        # The container publication already builds/restores Scout. Consume its
        # verified output rather than compiling and republishing DPF services.
        config["workflows"]["build-bundle"] = ["build-nico-vm-images", "build-nico-vm-runtime", "publish-nico-vm-images"]
    for name in ("build-nico-vm-images", "publish-nico-vm-images"):
        tasks[name]["vm_binary_path"] = str(run_dir / "bin/vm")
    (run_dir / "bundle.yaml").write_text(yaml.safe_dump(config, sort_keys=False))
    return nico


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    for name in ("source", "run_dir", "repository", "builder"):
        p.add_argument(name)
    p.add_argument("--bundle-tag", default="")
    p.add_argument("--accelerator", choices=("auto", "kvm", "tcg"), default="auto")
    p.add_argument("--native-builder-image", default="")
    p.add_argument("--architecture", choices=("amd64", "arm64"), default="arm64")
    args = p.parse_args()
    nico = prepare(**vars(args))
    # Printed only for the shell's argument array, never evaluated as shell code.
    print(nico["repository"])
    print(nico["revision"])
