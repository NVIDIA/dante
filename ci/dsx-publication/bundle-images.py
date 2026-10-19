#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Publish immutable bundle aliases for every completed DSX image profile."""

import argparse
from concurrent.futures import ThreadPoolExecutor, as_completed
import copy
import importlib.util
import json
from pathlib import Path
import re
import subprocess
import sys

import yaml


_spec = importlib.util.spec_from_file_location("bundle_artifacts", Path(__file__).with_name("vmctl-artifacts.py"))
artifacts = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(artifacts)
_private_spec = importlib.util.spec_from_file_location("bundle_private_images", Path(__file__).with_name("private-images.py"))
PRIVATE = importlib.util.module_from_spec(_private_spec)
_private_spec.loader.exec_module(PRIVATE)
TAGS = artifacts.TAGS
IMAGE_TAG = TAGS.IMAGE_TAG
MAX_WORKERS = 4
# The native AMD64 recipes adapt all five services; ARM64 adapts only the
# forge pair. Only tags with a recipe suffix need special alias handling.
DPF_SERVICE_KEYS = {"nico-dpf-forge-dpu-agent", "nico-dpf-forge-dhcp-server",
                    "nico-dpf-carbide-fmds", "nico-dpf-otelcol-contrib",
                    "nico-dpf-transceiver-exporter"}


def suffixed_reference(reference, bundle_tag):
    repository, tag = reference.rsplit(":", 1)
    return repository + ":" + TAGS.image_tag(tag, bundle_tag)


def successful(result, planned):
    if result.get("failures"):
        return False
    if planned:
        return result.get("planned") is True
    return result.get("complete") is True and result.get("planned") is False


def inventory(root, workflow, bundle_tag, report_name="image-publication.json", planned=False, suffix=True):
    root = Path(root).resolve()
    config = yaml.safe_load((root / "dante.yaml").read_text())
    repository = config["global"]["image_registry"]["repository"]
    artifacts.validate(repository, bundle_tag)
    report = root / "reports" / report_name
    aggregate = json.loads(report.read_text())
    if aggregate.get("workflow") != workflow or not successful(aggregate, planned):
        raise ValueError("Bundle requires a successful, complete image publication report")
    profiles = aggregate.get("profiles", [])
    if not profiles:
        raise ValueError("Bundle image publication profiles are missing")
    source = json.loads((root / "reports/source.json").read_text())
    if source.get("workflow") != workflow or source.get("bundle_tag") != bundle_tag:
        raise ValueError("Bundle image source report has the wrong workflow or bundle tag")
    commit = source.get("publisher_commit", "")
    if not re.fullmatch(r"[0-9a-f]{40}", commit):
        raise ValueError("Bundle image source report must identify an immutable publisher commit")
    plan = {"version": 1, "complete": False, "publisher_commit": commit, "repository": repository,
            "bundle_tag": bundle_tag, "workflow": workflow, "profiles": [], "images": []}
    unique = {}
    for index, profile in enumerate(profiles, 1):
        profile_report = report if len(profiles) == 1 else report.with_name(f"{report.stem}-{index:02}{report.suffix}")
        result = json.loads(profile_report.read_text())
        if not successful(result, planned) or not result.get("images"):
            raise ValueError(f"Bundle image publication profile {index} is incomplete")
        images = []
        for image in result["images"]:
            if not planned and image.get("status") != "available":
                raise ValueError(f"Bundle image was not verified available: {image.get('key')}")
            key, reference = image["key"], image["reference"]
            prefix, separator, tag = reference.rpartition(":")
            name = prefix.removeprefix(repository + "/")
            if (not separator or not prefix.startswith(repository + "/") or
                    not re.fullmatch(r"[a-z0-9][a-z0-9_.-]*", name) or not IMAGE_TAG.fullmatch(tag)):
                raise ValueError(f"Bundle inventory image must stay in the selected repository: {key}")
            suffixed = TAGS.image_tag(tag, bundle_tag) if suffix else tag
            candidate = dict(image, source_reference=reference, canonical_reference=reference,
                             reference=prefix + ":" + suffixed)
            images.append(candidate)
            unique.setdefault(reference, copy.deepcopy(candidate))
        # Build-directory paths contain run IDs and must not become part of an
        # immutable bundle's identity when the same inputs are retried.
        metadata = {key: copy.deepcopy(profile[key]) for key in ("groups", "source_revisions") if key in profile}
        metadata.update(id=f"publication-{index:02}", images=images)
        plan["profiles"].append(metadata)
    plan["images"] = list(unique.values())
    return plan


def validate(root, workflow, bundle_tag):
    root = Path(root).resolve()
    config = yaml.safe_load((root / "dante.yaml").read_text())
    steps = config.get("workflows", {}).get(workflow)
    if not workflow.startswith("images-publish") or not steps:
        raise ValueError("Select a nonempty images-publish workflow")
    selected = []
    for entry in steps:
        step = {"name": entry} if isinstance(entry, str) else copy.deepcopy(entry)
        if step.get("name") != "publish-dsx-images":
            raise ValueError("Bundle image workflow may contain only publish-dsx-images tasks")
        step.setdefault("config", {})["inventory_only"] = True
        selected.append(step)
    config["workflows"][workflow] = selected
    config["tasks"]["publish-dsx-images"]["inventory_only"] = True
    path = root / "bundle-image-inventory.yaml"
    path.write_text(yaml.safe_dump(config, sort_keys=False))
    report = root / "reports/bundle-image-inventory.json"
    subprocess.run([str(root / "bin/publish"), "--workspace", str(root), "--config", path.name,
                    "--workflow", workflow, "--report", str(report)], check=True)
    inventory(root, workflow, bundle_tag, report.name, planned=True)


def prepare(root, workflow, bundle_tag):
    root = Path(root).resolve()
    # Keep canonical destinations intact so the publisher can pull existing
    # artifacts before building misses. Only the deployment plan selects aliases.
    validate(root, workflow, bundle_tag)
    plan = inventory(root, workflow, bundle_tag, "bundle-image-inventory.json", planned=True)
    native_path = root / "reports/multiarch-image-plan.json"
    native = json.loads(native_path.read_text()) if native_path.exists() else None
    if native:
        for field in ("publisher_commit", "repository", "bundle_tag", "workflow"):
            if native.get(field) != plan[field]:
                raise ValueError("Native image preparation belongs to different bundle inputs")
        if len(native["profiles"]) != len(plan["profiles"]):
            raise ValueError("Native image preparation changed the selected profiles")
    original = yaml.safe_load((root / "dante.yaml").read_text())
    selected = original["workflows"][workflow]
    if len(selected) != len(plan["profiles"]):
        raise ValueError("Publisher inventory profile count differs from the selected workflow")
    steps = []
    for index, (entry, profile) in enumerate(zip(selected, plan["profiles"])):
        step = {"name": entry} if isinstance(entry, str) else copy.deepcopy(entry)
        work_dir = step.get("config", {}).get("work_dir", original["tasks"]["publish-dsx-images"].get("work_dir", ""))
        profile["name"] = Path(work_dir).name if work_dir else profile["id"]
        registry = step.setdefault("config", {}).setdefault("image_registry", {})
        overrides = registry.setdefault("images", {})
        for image in profile["images"]:
            if native:
                identity = native["profiles"][index]["images"].get(image["key"])
                if not identity:
                    raise ValueError("Native image preparation is missing an image identity")
                image["multiarch"] = copy.deepcopy(identity)
            prefix, tag = image["source_reference"].rsplit(":", 1)
            selected_tag = TAGS.image_tag(tag, bundle_tag)
            adapted = re.fullmatch(r"(.+)-dpf-([0-9a-f]{64})", tag)
            if adapted and image["key"] in DPF_SERVICE_KEYS:
                selected_tag = TAGS.image_tag(adapted[1], bundle_tag, limit=52)
                publication = prefix + ":" + selected_tag + "-dpf-" + adapted[2]
            elif image["key"] == "nico-dpf-ovs-cni" and (cni := re.fullmatch(r"(.+)-inputs([0-9a-f]{64})", tag)):
                selected_tag = TAGS.image_tag(cni[1], bundle_tag, limit=57)
                publication = prefix + ":" + selected_tag + "-inputs" + cni[2]
            else:
                publication = prefix + ":" + selected_tag
            overrides[image["key"]] = {"repository": plan["repository"],
                                        "path": prefix.removeprefix(plan["repository"] + "/"), "tag": selected_tag}
            image.update(original_reference=image["source_reference"], publication_reference=publication,
                         canonical_reference=image["source_reference"])
        # Export the exact raw alias selections used by Dante, including adapted
        # service tags whose content identity is appended by the resolver.
        profile["image_registry"] = {"repository": plan["repository"], "images": copy.deepcopy(overrides)}
        if native:
            profile["image_registry"]["dpf_cni_source"] = "public-v26.4.0"
        steps.append(step)
    verification = copy.deepcopy(original)
    verification["workflows"][workflow] = steps
    verification["tasks"]["publish-dsx-images"]["inventory_only"] = True
    for step in verification["workflows"][workflow]:
        step["config"]["inventory_only"] = True
    path = root / "bundle-image-prepared.yaml"
    path.write_text(yaml.safe_dump(verification, sort_keys=False))
    report = root / "reports/bundle-image-prepared.json"
    subprocess.run([str(root / "bin/publish"), "--workspace", str(root), "--config", path.name,
                    "--workflow", workflow, "--report", str(report)], check=True)
    resolved = inventory(root, workflow, bundle_tag, report.name, planned=True, suffix=False)
    if len(resolved["profiles"]) != len(plan["profiles"]):
        raise ValueError("Prepared bundle inventory changed the selected profiles")
    for expected, actual in zip(plan["profiles"], resolved["profiles"]):
        wanted = {(image["key"], image.get("platform", ""), image["publication_reference"]) for image in expected["images"]}
        found = {(image["key"], image.get("platform", ""), image["reference"]) for image in actual["images"]}
        if wanted != found:
            raise ValueError("Publisher resolved unexpected bundle image versions; "
                             f"missing={sorted(wanted - found)!r}; unexpected={sorted(found - wanted)!r}")
    plan["images"] = list({image["reference"]: image for profile in plan["profiles"] for image in profile["images"]}.values())
    (root / "reports/bundle-image-build-plan.json").write_text(json.dumps(plan, indent=2) + "\n")
    return plan


def publish(root, workflow, bundle_tag, authfile):
    root = Path(root).resolve()
    plan = inventory(root, workflow, bundle_tag, suffix=False)
    prepared = json.loads((root / "reports/bundle-image-build-plan.json").read_text())
    for field in ("publisher_commit", "repository", "bundle_tag", "workflow"):
        if prepared.get(field) != plan[field]:
            raise ValueError("Bundle image build plan belongs to different inputs")
    if len(prepared["profiles"]) != len(plan["profiles"]):
        raise ValueError("Bundle publication profile count changed after preparation")
    for actual, expected in zip(plan["profiles"], prepared["profiles"]):
        wanted = {(image["key"], image.get("platform", "")): image for image in expected["images"]}
        if len(actual["images"]) != len(wanted):
            raise ValueError("Bundle publication image count changed after preparation")
        for image in actual["images"]:
            original = wanted.get((image["key"], image.get("platform", "")))
            if not original or image["reference"] != original["canonical_reference"]:
                raise ValueError("Publisher did not produce the prepared canonical image version")
            if original["canonical_reference"] != original["original_reference"] or original["source_reference"] != original["original_reference"]:
                raise ValueError("Bundle image build plan changed a canonical image version")
            if (original["reference"] != suffixed_reference(original["original_reference"], bundle_tag) or
                    not IMAGE_TAG.fullmatch(original["reference"].rsplit(":", 1)[-1])):
                raise ValueError("Bundle image build plan has an invalid final alias")
            image.update({key: original[key] for key in ("source_reference", "original_reference", "reference",
                                                        "publication_reference", "canonical_reference")})
            if "multiarch" in original:
                image["multiarch"] = copy.deepcopy(original["multiarch"])
        actual["image_registry"] = expected["image_registry"]
        actual["name"] = expected["name"]
    imports_path = root / "reports/private-image-imports.json"
    imports = json.loads(imports_path.read_text()) if imports_path.exists() else None
    PRIVATE.validate_imports(imports, plan)
    private_digests = {}
    if imports is not None:
        plan["private_image_imports"] = copy.deepcopy(imports)
        for image in imports["images"]:
            for destination in image["destinations"]:
                architecture = destination["platform"].removeprefix("linux/")
                private_digests[destination["reference"]] = image["platforms"][architecture]["digest"]
    aliases, destinations = {}, {}
    for profile in plan["profiles"]:
        for image in profile["images"]:
            source = image["canonical_reference"]
            for field in ("reference", "publication_reference"):
                reference = image[field]
                if reference in aliases and aliases[reference] != source:
                    raise ValueError("Bundle alias selects conflicting canonical images: " + reference)
                aliases[reference] = source
                destinations.setdefault(source, set()).add(reference)
    plan["images"] = list({image["reference"]: image for profile in plan["profiles"] for image in profile["images"]}.values())
    report = root / "reports/bundle-images.json"
    report.write_text(json.dumps(plan, indent=2) + "\n")
    registry = artifacts.Registry(authfile)
    def publish_image(image):
        source = image["canonical_reference"]
        entry = {"canonical_reference": source, "reference": image["reference"]}
        if source in private_digests:
            entry["expected_digest"] = private_digests[source]
        result = registry.alias(entry)
        if source in private_digests and result["digest"] != private_digests[source]:
            raise ValueError("Bundle private image differs from its verified imported source")
        # Adapted DPF/CNI resolvers append their input hash to a raw selected tag.
        # Publish that runtime-compatible alias too, after canonical publication,
        # and require it to retain the exact same digest as the bundle alias.
        for reference in sorted(destinations[source] - {image["reference"]}):
            runtime = registry.alias({"canonical_reference": source, "reference": reference,
                                      "expected_digest": result["digest"]})
            if runtime["digest"] != result["digest"]:
                raise ValueError("Bundle runtime alias differs from the verified canonical image")
        return {"digest": result["digest"], "registry_source": result["source"]}

    verified, errors = {}, {}
    with ThreadPoolExecutor(max_workers=MAX_WORKERS) as executor:
        pending = {executor.submit(publish_image, image): index for index, image in enumerate(plan["images"])}
        for future in as_completed(pending):
            index = pending[future]
            image = plan["images"][index]
            try:
                verified[image["canonical_reference"]] = future.result()
            except Exception as error:
                errors[index] = error
    for profile in plan["profiles"]:
        for image in profile["images"]:
            image.update(verified.get(image["canonical_reference"], {}))
    if errors:
        plan["failures"] = {plan["images"][key]["reference"]: str(errors[key]) for key in sorted(errors)}
        report.write_text(json.dumps(plan, indent=2) + "\n")
        raise errors[min(errors)]
    plan["complete"] = True
    report.write_text(json.dumps(plan, indent=2) + "\n")
    return plan


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--validate", action="store_true")
    parser.add_argument("--prepare", action="store_true")
    parser.add_argument("root")
    parser.add_argument("workflow")
    parser.add_argument("bundle_tag")
    parser.add_argument("authfile", nargs="?")
    arguments = parser.parse_args()
    if arguments.prepare:
        prepare(arguments.root, arguments.workflow, arguments.bundle_tag)
    elif arguments.validate:
        validate(arguments.root, arguments.workflow, arguments.bundle_tag)
    elif not arguments.authfile:
        parser.error("authfile is required to publish bundle aliases")
    else:
        try:
            publish(arguments.root, arguments.workflow, arguments.bundle_tag, arguments.authfile)
        except (ValueError, RuntimeError, OSError, subprocess.CalledProcessError) as error:
            print(f"Bundle image publication: {error}", file=sys.stderr)
            sys.exit(1)
