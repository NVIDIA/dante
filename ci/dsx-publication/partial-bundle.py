#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Compose complete bundles while publishing only explicitly selected components."""

import copy
from concurrent.futures import ThreadPoolExecutor
import importlib.util
import json
import os
from pathlib import Path
import re


COMPONENTS = {
    "launch-layer": ({"launch-layer"}, {"launch-layer"}),
    # VMaaS controllers share the Launch Layer service image/chart release.
    "vmaas": ({"launch-layer"}, {"launch-layer", "vmaas"}),
    "exchange": ({"exchange"}, {"exchange"}),
    "nico": ({"nico", "vm-support"}, {"nico", "nico-dpf"}),
    "rms": ({"simulators", "rms-tests"}, {"rms"}),
    "vmctl": (set(), set()),
}
SOURCES = {"launch-layer": {"launch-layer"}, "exchange": {"exchange"},
           "nico": {"nico"}, "vm-support": {"nico", "nico-vm-bmc"},
           "simulators": {"stratum", "rms"}, "rms-tests": {"rms-tests", "stratum-tests"}}
PROFILE_NAMES = {"publication-01": "base", "publication-02": "ci-nico", "publication-03": "rms-release"}


def helper(name):
    spec = importlib.util.spec_from_file_location(name.replace("-", "_"), Path(__file__).with_name(name + ".py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def resolve_latest(repository):
    return helper("bundle-base").resolve_latest(repository, os.environ.get("GITHUB_REPOSITORY", ""),
        os.environ.get("GH_TOKEN", ""), os.environ.get("GITHUB_API_URL", "https://api.github.com"))["tag"]


def validate_compatibility(source, base, selected):
    helper("bundle-compatibility").validate(source, base, selected)


def selection(value):
    parts = [part.strip() for part in value.split(",")]
    if not parts or any(not part for part in parts) or len(set(parts)) != len(parts):
        raise ValueError("components must be a nonempty, comma-separated list without duplicates")
    if parts == ["all"]:
        return {"components": ["all"], "image_groups": [], "chart_groups": [],
                **{"build_" + name: True for name in ("images", "charts", "native", "vm_images", "vmctl", "rms")}}
    if any(part not in COMPONENTS for part in parts):
        raise ValueError("Choose all, or one or more of: " + ", ".join(COMPONENTS))
    images = set().union(*(COMPONENTS[part][0] for part in parts))
    charts = set().union(*(COMPONENTS[part][1] for part in parts))
    return {"components": sorted(parts), "image_groups": sorted(images), "chart_groups": sorted(charts),
            "build_images": bool(images), "build_charts": bool(charts), "build_native": "nico" in parts,
            "build_rms": "rms" in parts, "build_vm_images": "nico" in parts, "build_vmctl": "vmctl" in parts}


def emit_outputs(plan):
    path = os.environ.get("GITHUB_OUTPUT")
    if path:
        with open(path, "a") as stream:
            for key, value in plan.items():
                if key.startswith("build_"):
                    stream.write(f"{key}={str(value).lower()}\n")
                elif key in ("image_groups", "chart_groups"):
                    stream.write(f"{key}={','.join(value)}\n")


def references(core, manifest):
    return [entry for field in core.manifest_fields(manifest) for entry in manifest[field]] + [
        {"reference": item["cache_reference"], "digest": item["cache_digest"]}
        for item in manifest.get("vm_images", [])]


def load_base(core, registry, repository, descriptor):
    tag, digest = descriptor.get("tag", ""), descriptor.get("digest", "")
    core.VMCTL.validate(repository, tag)
    if not core.DIGEST.fullmatch(digest):
        raise ValueError("Base bundle must have an immutable registry digest")
    base = registry.fetch_bundle(repository + "/dsx-bundles@" + digest)
    if (base.get("repository") != repository or base.get("tag") != tag
            or base.get("schema_version") not in (2, 3) or base.get("complete") is not True):
        raise ValueError("Base must be a complete schema2 or schema3 bundle in the selected repository")
    core.identity(repository, tag, base.get("publisher_commit", ""), base.get("tooling_commit", ""))
    core.verify_references(registry, repository, references(core, base))
    return base


def reserve(core, expected, source, registry, selected, requested, output):
    """Resolve latest once; retries reuse the base digest already reserved for the tag."""
    reservation = expected["repository"] + "/dsx-bundle-inputs:" + expected["tag"]
    existing_digest = registry.resolve(reservation)
    if existing_digest:
        existing = registry.fetch_bundle(reservation.rsplit(":", 1)[0] + "@" + existing_digest)
        if any(existing.get(key) != value for key, value in expected.items()):
            raise ValueError("Bundle tag is already reserved for different source/tooling inputs")
        composition = existing.get("composition", {})
        descriptor = composition.get("base", {})
        if (composition.get("version") != 1 or composition.get("components") != selected["components"]
                or (requested != "latest" and descriptor.get("tag") != requested)):
            raise ValueError("Bundle tag is already reserved for a different base or component selection")
    else:
        tag = requested
        if requested == "latest":
            tag = resolve_latest(expected["repository"])
        core.VMCTL.validate(expected["repository"], tag)
        if tag == expected["tag"]:
            raise ValueError("A partial bundle must use a different base tag")
        digest = registry.resolve(expected["repository"] + "/dsx-bundles:" + tag)
        if not digest:
            raise ValueError("Base bundle does not exist: " + tag)
        descriptor = {"tag": tag, "digest": digest}
        composition = {"version": 1, "base": descriptor, "components": selected["components"]}
    base = load_base(core, registry, expected["repository"], descriptor)
    validate_compatibility(source, base, selected)
    if expected["schema_version"] == 3:
        for profile in base["profiles"]:
            for image in profile["images"]:
                if image["group"] not in selected["image_groups"]:
                    core.validate_native_image(image, expected["repository"])
        if not selected["build_vm_images"] and set(base.get("vm_profiles", {})) != {"amd64", "arm64"}:
            raise ValueError("Base lacks both VM host architectures; select nico to rebuild or choose a schema3 base")
    result = dict(expected, composition=composition)
    core.write_json(Path(output).with_name("plan.json"), {"identity": result, "selection": selected})
    # Useful to reviewers and later jobs; finalization fetches the authoritative
    # base again by digest rather than trusting the uploaded copy.
    core.write_json(Path(output).with_name("base.json"), base)
    summary = os.environ.get("GITHUB_STEP_SUMMARY")
    if summary:
        with open(summary, "a") as stream:
            stream.write("Selected components: `" + ", ".join(selected["components"]) + "`.\n\n")
            stream.write("Inherited base: `" + expected["repository"] + "/dsx-bundles:" + descriptor["tag"]
                         + "@" + descriptor["digest"] + "`.\n\n")
    return result


def finalize_identity(core, root, expected, selected):
    plan = core.single_report(root, "dsx-bundle-plan-*/plan.json")
    identity = plan.get("identity", {})
    if (plan.get("selection") != selected or any(identity.get(key) != value for key, value in expected.items())
            or identity.get("composition", {}).get("version") != 1
            or identity.get("composition", {}).get("components") != selected["components"]):
        raise ValueError("Partial publication plan differs from the reserved bundle inputs")
    return identity


def profile_name(profile):
    return profile.get("name", PROFILE_NAMES.get(profile.get("id")))


def validate_profile(profile, repository):
    registry = profile.get("image_registry", {})
    images = profile.get("images", [])
    selections = registry.get("images", {})
    if (registry.get("repository") != repository or not images
            or len({image["key"] for image in images}) != len(images)
            or set(selections) != {image["key"] for image in images}):
        raise ValueError("Image profile lacks unique, exact registry selections")
    for image in images:
        choice = selections[image["key"]]
        if (choice.get("repository", repository) != repository
                or not re.fullmatch(r"[a-z0-9][a-z0-9_.-]*", choice.get("path", ""))
                or not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}", choice.get("tag", ""))):
            raise ValueError("Image profile has an invalid registry selection")
        raw = repository + "/" + choice["path"] + ":" + choice["tag"]
        published = image.get("publication_reference", image["reference"])
        suffix = ""
        if image["key"] in ("nico-dpf-forge-dpu-agent", "nico-dpf-forge-dhcp-server"):
            suffix = r"-dpf-[0-9a-f]{64}"
        elif image["key"] == "nico-dpf-ovs-cni":
            suffix = r"-inputs[0-9a-f]{64}"
        if published != raw and (not suffix or not re.fullmatch(re.escape(raw) + suffix, published)):
            raise ValueError("Image profile selection does not resolve to its verified publication reference")


def merge_profiles(base, fresh, groups):
    result = copy.deepcopy(base)
    indexed = {profile_name(profile): profile for profile in result}
    if None in indexed or len(indexed) != len(result):
        raise ValueError("Base image profiles must have unique stable names")
    seen = set()
    for profile in fresh:
        name = profile_name(profile)
        if name not in indexed or name in seen:
            raise ValueError("Selected publication has an unknown or duplicate image profile")
        seen.add(name)
        target = indexed[name]
        items = profile.get("images", [])
        if not items or any(item.get("group") not in groups for item in items):
            raise ValueError("Selected image report contains missing or unselected groups")
        required_groups = {item["group"] for item in target["images"]} & groups
        if not required_groups <= {item["group"] for item in items}:
            raise ValueError("Selected image report is missing a selected group in profile " + name)
        target["images"] = [item for item in target["images"] if item.get("group") not in groups] + copy.deepcopy(items)
        overrides = target["image_registry"]["images"]
        wanted = {item["key"] for item in target["images"]}
        for key in list(overrides):
            if key not in wanted:
                del overrides[key]
        replacements = profile.get("image_registry", {}).get("images", {})
        if set(replacements) != {item["key"] for item in items}:
            raise ValueError("Selected image profile lacks exact image selections")
        overrides.update(copy.deepcopy(replacements))
        if "nico-dpf-ovs-cni" in replacements:
            policy = profile["image_registry"].get("dpf_cni_source", "")
            if policy:
                target["image_registry"]["dpf_cni_source"] = policy
            else:
                target["image_registry"].pop("dpf_cni_source", None)
        target["groups"] = sorted({item["group"] for item in target["images"]})
        source_keys = set().union(*(SOURCES[item["group"]] for item in items))
        for key in source_keys:
            revision = profile.get("source_revisions", {}).get(key)
            if not isinstance(revision, str) or not revision:
                raise ValueError("Selected image profile has no source revision for " + key)
            target.setdefault("source_revisions", {})[key] = revision
    for name, profile in indexed.items():
        if any(item.get("group") in groups for item in profile["images"]) and name not in seen:
            raise ValueError("Selected publication is missing image profile " + name)
    if not groups <= {item["group"] for profile in fresh for item in profile["images"]}:
        raise ValueError("Selected image report is missing a requested image group")
    # Secondary profiles overlay the base profile in configure-bundle.py.
    # Their unrelated default pins must not overwrite newly selected base pins.
    for profile in result:
        keys = set().union(*(SOURCES[image["group"]] for image in profile["images"]))
        profile["source_revisions"] = {key: value for key, value in profile.get("source_revisions", {}).items() if key in keys}
    return result


def merge_charts(base, fresh, groups):
    """Retain shared packages for their unselected owners and reject ambiguity."""
    if not groups <= {group for chart in fresh for group in chart.get("groups", [])}:
        raise ValueError("Selected chart report is missing a requested chart group")
    result = []
    for chart in base:
        owners = set(chart.get("groups", []))
        if not owners:
            raise ValueError("Base chart has no ownership metadata")
        if owners - groups:
            retained = copy.deepcopy(chart)
            if owners & groups:
                retained["groups"] = sorted(owners - groups)
            result.append(retained)
    for chart in fresh:
        owners = set(chart.get("groups", []))
        if not owners or not owners <= groups:
            raise ValueError("Selected chart report contains an unselected group")
        if not chart.get("dependency", False) and any(
                not old.get("dependency", False) and old.get("name") == chart.get("name")
                and old.get("original_version") == chart.get("original_version") for old in result):
            raise ValueError("Shared top-level chart requires selecting all its owning components: " + chart["name"])
        result.append(copy.deepcopy(chart))
    return result


def inherited_aliases(core, result, base, registry, selected):
    aliases = {}

    def alias(entry, destination):
        source, digest = core.reference_identity(result["repository"], entry)
        if destination in aliases and aliases[destination]["expected_digest"] != digest:
            raise ValueError("Inherited artifact aliases have conflicting digests")
        aliases[destination] = {"canonical_reference": source.rsplit(":", 1)[0] + "@" + digest,
                                "reference": destination, "expected_digest": digest}
        entry["reference"] = destination

    if not selected["build_vmctl"]:
        for entry in result["vmctl"]:
            key = core.VMCTL.key_hex(entry["input_key"])
            repository = entry["reference"].rsplit(":", 1)[0]
            if not repository.startswith(result["repository"] + "/vmctl-"):
                raise ValueError("Inherited vmctl artifact has an unexpected repository")
            alias(entry, repository + ":" + core.VMCTL.TAGS.image_tag("inputs-" + key, result["tag"]))
    if not selected["build_vm_images"]:
        profiles = result.get("vm_profiles", {"arm64": result})
        for architecture, profile in profiles.items():
            cache = {}
            for entry in profile["vm_image_cache"]:
                key = core.VMCTL.key_hex(entry["input_key"])
                destination = result["repository"] + "/vmctl-images:" + core.VMCTL.TAGS.image_tag("inputs-" + key, result["tag"])
                alias(entry, destination)
                cache[key] = destination
            for entry in profile["vm_images"]:
                version = "v2-" + architecture if "vm_profiles" in result else "v1"
                alias(entry, result["repository"] + "/nico-vm-" + entry["name"] + ":" + core.VMCTL.TAGS.image_tag(version, result["tag"]))
                entry["cache_reference"] = cache[entry["input_key"]]
        if "vm_profiles" in result:
            for field in ("vm_images", "vm_runtime", "vm_image_cache"):
                result[field] = list({entry["reference"]: entry for profile in profiles.values() for entry in profile[field]}.values())
    # All architecture, profile and rewritten alias identities must be valid
    # before the first inherited artifact is published under the new tag.
    core.manifest_fields(dict(result, complete=True))
    with ThreadPoolExecutor(max_workers=core.REGISTRY_WORKERS) as executor:
        published = list(executor.map(registry.alias, [aliases[key] for key in sorted(aliases)]))
    if any(item.get("digest") != aliases[key]["expected_digest"] for key, item in zip(sorted(aliases), published)):
        raise ValueError("Inherited alias publication changed an artifact digest")


def private_image_provenance(manifest):
    """Retain original verified reports while identifying their active groups."""
    if "private_image_import_provenance" in manifest:
        records = copy.deepcopy(manifest["private_image_import_provenance"])
    elif "private_image_imports" in manifest:
        imports = manifest["private_image_imports"]
        records = [{"groups": sorted({image["group"] for image in imports["images"]}), "imports": copy.deepcopy(imports)}]
    else:
        return []
    if not isinstance(records, list):
        raise ValueError("Private image provenance must contain original import reports")
    seen = set()
    for record in records:
        if not isinstance(record, dict) or not isinstance(record.get("imports"), dict):
            raise ValueError("Private image provenance has an invalid import report")
        imports, groups = record["imports"], record.get("groups")
        available = {image["group"] for image in imports.get("images", [])}
        if (imports.get("complete") is not True or not isinstance(groups, list)
                or any(not isinstance(group, str) for group in groups)
                or len(set(groups)) != len(groups) or not set(groups) <= available or seen & set(groups)):
            raise ValueError("Private image provenance has invalid or overlapping active groups")
        seen.update(groups)
    return records


def merge_private_image_provenance(base, fresh, groups):
    records = []
    for record in private_image_provenance(base):
        record["groups"] = sorted(set(record["groups"]) - groups)
        if record["groups"]:
            records.append(record)
    for record in private_image_provenance(fresh):
        record["groups"] = sorted(set(record["groups"]) & groups)
        if record["groups"]:
            records.append(record)
    return records


def assemble(core, root, expected, registry, selected):
    base = load_base(core, registry, expected["repository"], expected["composition"]["base"])
    result = copy.deepcopy(base)
    result.update(expected)
    result["complete"] = False
    provenance = copy.deepcopy(base.get("component_provenance", {}))
    producer = {"publisher_commit": base["publisher_commit"], "tooling_commit": base["tooling_commit"],
                "bundle_tag": base["tag"]}
    chart_groups = {group for chart in base["charts"] for group in chart.get("groups", [])}
    for group in (*SOURCES, *("charts:" + group for group in chart_groups), "vmctl", "vm-images"):
        provenance.setdefault(group, copy.deepcopy(producer))
    current = {"publisher_commit": expected["publisher_commit"], "tooling_commit": expected["tooling_commit"],
               "bundle_tag": expected["tag"]}
    if selected["build_images"]:
        pattern = "dsx-bundle-images-joined-*/bundle-images.json" if expected["schema_version"] == 3 else "dsx-bundle-images-*/bundle-images.json"
        report = core.single_report(root, pattern)
        core.validate_component(report, expected)
        for profile in report["profiles"]:
            validate_profile(profile, expected["repository"])
        result["profiles"] = merge_profiles(base["profiles"], report["profiles"], set(selected["image_groups"]))
        # Profiles are the authority: ensure the aggregate has exactly their
        # reference/digest pairs before constructing the combined image set.
        aggregate = {(x["reference"], x["digest"]) for x in report["images"]}
        entries = {(x["reference"], x["digest"]) for p in report["profiles"] for x in p["images"]}
        if aggregate != entries:
            raise ValueError("Selected image aggregate differs from its profile inventory")
        result["images"] = list({image["reference"]: image for profile in result["profiles"]
                                 for image in profile["images"]}.values())
        private_provenance = merge_private_image_provenance(base, report, set(selected["image_groups"]))
        # A partial publication has multiple original locks. Preserve them;
        # none alone describes all newly composed image groups.
        result.pop("private_image_imports", None)
        result.pop("private_image_import_provenance", None)
        if private_provenance:
            result["private_image_import_provenance"] = private_provenance
        for group in selected["image_groups"]:
            provenance[group] = copy.deepcopy(current)
    if selected["build_charts"]:
        report = core.single_report(root, "dsx-bundle-charts-*/bundle-charts.json")
        core.validate_component(report, expected, "tag")
        if not report.get("charts"):
            raise ValueError("Selected publication has no charts")
        result["charts"] = merge_charts(base["charts"], report["charts"], set(selected["chart_groups"]))
        for group in selected["chart_groups"]:
            provenance["charts:" + group] = copy.deepcopy(current)
    if selected["build_vmctl"]:
        result["vmctl"] = []
        exclusions = []
        for architecture in ("amd64", "arm64"):
            report = core.single_report(root, f"dsx-bundle-vmctl-{architecture}-*/vmctl-{architecture}.json")
            core.validate_component(report, expected)
            if report.get("architecture") != architecture or not report.get("artifacts"):
                raise ValueError("Selected vmctl publication requires both complete architectures")
            result["vmctl"].extend(report["artifacts"])
            exclusions.extend(report.get("excluded", []))
        result.setdefault("excluded", {})["vmctl"] = [json.loads(item) for item in sorted({json.dumps(item, sort_keys=True)
            for item in exclusions if not isinstance(item, dict) or item.get("kind") != "provisioned-vm-disks"})]
        provenance["vmctl"] = copy.deepcopy(current)
    if selected["build_vm_images"]:
        if expected["schema_version"] == 3:
            vm = core.read_vm_profiles(root, expected)
            for field in ("vm_images", "vm_runtime", "vm_image_cache", "vm_profiles"):
                result[field] = vm[field]
            result.pop("vm_profile", None)
        else:
            report = core.single_report(root, "dsx-bundle-images-*/vm-images.json")
            core.validate_component(report, expected)
            for field in ("vm_images", "vm_runtime", "vm_image_cache"):
                result[field] = report[field]
            result["vm_profile"] = {"nico_source_revision": report["nico_source_revision"],
                                    "runtime_image_registry": report["runtime_image_registry"]}
        provenance["vm-images"] = copy.deepcopy(current)
    if expected["schema_version"] == 3 and set(result.get("vm_profiles", {})) != {"amd64", "arm64"}:
        raise ValueError("Base lacks both VM host architectures; select nico to rebuild or choose a schema3 base")
    base_profile = [p for p in result["profiles"] if profile_name(p) == "base"]
    revisions = ({profile["nico_source_revision"] for profile in result["vm_profiles"].values()}
                 if expected["schema_version"] == 3 else {result["vm_profile"]["nico_source_revision"]})
    if len(base_profile) != 1 or revisions != {base_profile[0]["source_revisions"].get("nico")}:
        raise ValueError("VM runtime source differs from the composed base image profile")
    for profile in result["profiles"]:
        validate_profile(profile, expected["repository"])
    profile_entries = {(item["reference"], item["digest"]) for profile in result["profiles"] for item in profile["images"]}
    if profile_entries != {(item["reference"], item["digest"]) for item in result["images"]}:
        raise ValueError("Composed image profiles differ from the verified image catalog")
    inherited_aliases(core, result, base, registry, selected)
    result["component_provenance"] = provenance
    result["complete"] = True
    core.verify_references(registry, expected["repository"], references(core, result))
    for field in core.manifest_fields(result):
        unique = {}
        for entry in result[field]:
            reference, digest = core.reference_identity(expected["repository"], entry)
            if reference in unique and unique[reference]["digest"] != digest:
                raise ValueError("Composed bundle contains conflicting artifact digests")
            unique[reference] = core.stable_metadata(dict(entry, reference=reference))
        result[field] = [unique[key] for key in sorted(unique)]
    return core.stable_metadata(result)
