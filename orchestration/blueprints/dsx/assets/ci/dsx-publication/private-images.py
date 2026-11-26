#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Import reviewed private-source images without contacting their Git servers."""

import argparse
import copy
from functools import lru_cache
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import sys
from urllib.parse import urlsplit


CONTRACT_VERSION = 1
ARCHITECTURES = ("amd64", "arm64")
PRIVATE_GROUPS = {
    **{key: "launch-layer" for key in (
        "mono-settings", "mono-tenant-mgmt", "mono-vpc", "mono-sg", "mono-compute-api",
        "mono-events", "mono-events-monitor", "mono-inventory", "mono-baremetal-instance-controller",
        "mono-shard-allocation", "mono-compute-provisioning", "mono-vpc-shard",
        "mono-virtual-instance-controller", "mono-vm-image-controller", "mono-vm-images", "mono-sg-shard",
    )},
    "stratumsim": "simulators",
    "stratumsim-rust-builder": "simulators",
    "rms-test-device-environment": "rms-tests",
}
PRIVATE_KEYS = frozenset(PRIVATE_GROUPS)
DIGEST = re.compile(r"sha256:[0-9a-f]{64}\Z")
MANIFEST_TYPES = {"application/vnd.oci.image.manifest.v1+json",
                  "application/vnd.docker.distribution.manifest.v2+json"}
INDEX_TYPES = {"application/vnd.oci.image.index.v1+json",
               "application/vnd.docker.distribution.manifest.list.v2+json"}


@lru_cache(maxsize=None)
def helper(name):
    # The bundle helpers also load this module. Load dependencies only when an
    # operation needs them, rather than introducing an import-time cycle.
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(name + ".py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def encoded(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":")).encode()


def digest_bytes(value):
    return "sha256:" + hashlib.sha256(value).hexdigest()


def validate_repository(repository):
    if not isinstance(repository, str) or not re.fullmatch(r"nvcr\.io/[a-z0-9][a-z0-9_.-]*/[a-z0-9][a-z0-9_.-]*", repository):
        raise ValueError("Private images require a trusted NGC organization/team repository")
    return repository


def source_identity(image):
    key = image.get("key")
    if key not in PRIVATE_GROUPS or image.get("group") != PRIVATE_GROUPS[key]:
        raise ValueError("Private image key has an unexpected publication group")
    source = image.get("source", {})
    repository, revision = source.get("Repository"), source.get("Revision")
    if not isinstance(repository, str) or any(character.isspace() for character in repository):
        raise ValueError("Private image requires an explicit source repository")
    if repository.startswith(("ssh://", "https://")):
        parsed = urlsplit(repository)
        valid = bool(parsed.hostname and parsed.path and not parsed.password and not parsed.query and not parsed.fragment)
        valid = valid and (parsed.scheme == "ssh" or not parsed.username)
    else:
        valid = bool(re.fullmatch(r"git@[A-Za-z0-9.-]+:[A-Za-z0-9_./-]+", repository))
    if not valid:
        raise ValueError("Private image source URL is invalid or contains credentials")
    if not isinstance(revision, str) or not re.fullmatch(r"(?:[0-9a-f]{40}|v?[0-9]+\.[0-9]+\.[0-9]+[A-Za-z0-9_.-]*)", revision):
        raise ValueError("Private image source must select a full commit or a versioned release")
    helper("bundle-tags").validate_tag(revision)
    return {"Repository": repository, "Revision": revision}


def image_identity(image):
    return hashlib.sha256(encoded({"contract_version": CONTRACT_VERSION, "key": image["key"],
                                  "group": image["group"], "source": source_identity(image)})).hexdigest()


def seed_reference(repository, image, architecture):
    """A source/recipe-contract tag independent of the bundling Dante commit."""
    validate_repository(repository)
    if architecture not in ARCHITECTURES:
        raise ValueError("Private image requires AMD64 or ARM64")
    source = source_identity(image)
    tags = helper("bundle-tags")
    base = tags.image_tag("prebuilt-v" + str(CONTRACT_VERSION), source["Revision"], limit=88)
    source_hash = hashlib.sha256(encoded(source)).hexdigest()[:12]
    tag = tags.image_tag(base, source_hash + "-" + architecture)
    return repository + "/" + image["key"] + ":" + tag


def profile_id(profile, index):
    return profile.get("id") or f"publication-{index:02}"


def requirements(inventory):
    """Capture exact private-source selections before native tags are rewritten."""
    repository = validate_repository(inventory.get("repository"))
    records, bindings = {}, set()
    profiles = inventory.get("profiles")
    if not isinstance(profiles, list):
        raise ValueError("Private image requirements need publication profiles")
    for index, profile in enumerate(profiles, 1):
        name = profile_id(profile, index)
        for image in profile["images"]:
            if image.get("key") not in PRIVATE_KEYS:
                continue
            identity = image_identity(image)
            platform = image.get("platform")
            if platform not in {"linux/" + arch for arch in ARCHITECTURES}:
                raise ValueError("Private image inventory must select one native platform")
            binding = (name, image["key"], platform)
            if binding in bindings:
                raise ValueError("Private image inventory repeats a profile/key/platform")
            bindings.add(binding)
            record = records.setdefault(identity, {
                "identity": identity, "key": image["key"], "group": image["group"], "source": source_identity(image),
                "seed_references": {arch: seed_reference(repository, image, arch) for arch in ARCHITECTURES},
                "bindings": [],
            })
            record["bindings"].append({"profile": name, "platform": platform})
    result = {"version": 1, "contract_version": CONTRACT_VERSION, "repository": repository,
              "images": [records[key] for key in sorted(records)]}
    for field in ("publisher_commit", "bundle_tag", "workflow"):
        result[field] = inventory.get(field, "")
    return result


def validate_requirements(plan):
    if plan.get("version") != 1 or plan.get("contract_version") != CONTRACT_VERSION:
        raise ValueError("Private image requirements use an unsupported contract")
    repository = validate_repository(plan.get("repository"))
    identities, bindings = set(), set()
    for image in plan["images"]:
        identity = image_identity(image)
        if image.get("identity") != identity or identity in identities:
            raise ValueError("Private image requirement has a duplicate or changed source identity")
        identities.add(identity)
        expected = {arch: seed_reference(repository, image, arch) for arch in ARCHITECTURES}
        if image.get("seed_references") != expected:
            raise ValueError("Private image seed references differ from their source contract")
        if not image.get("bindings"):
            raise ValueError("Private image requirement has no selected profile")
        for binding in image["bindings"]:
            item = (binding.get("profile"), image["key"], binding.get("platform"))
            if (not isinstance(item[0], str) or not item[0] or item[2] not in {"linux/" + arch for arch in ARCHITECTURES}
                    or item in bindings):
                raise ValueError("Private image requirement has invalid profile/platform bindings")
            bindings.add(item)
    return repository


def bind_destinations(plan, build_plan):
    """Attach only the validated current worker's exact native cache destinations."""
    repository = validate_requirements(plan)
    for field in ("publisher_commit", "bundle_tag", "workflow", "repository"):
        if plan.get(field) != build_plan.get(field):
            raise ValueError("Private image destinations belong to different publication inputs")
    expected = {(binding["profile"], image["key"], binding["platform"]): image["identity"]
                for image in plan["images"] for binding in image["bindings"]}
    found, destinations = {}, {}
    for index, profile in enumerate(build_plan["profiles"], 1):
        for image in profile["images"]:
            if image.get("key") not in PRIVATE_KEYS:
                continue
            binding = (profile_id(profile, index), image["key"], image.get("platform"))
            identity = image_identity(image)
            if binding in found or expected.get(binding) != identity:
                raise ValueError("Private image destinations changed the selected source or native platform")
            reference = image.get("canonical_reference", "")
            architecture = image["platform"].removeprefix("linux/")
            prefix = repository + "/" + image["key"] + ":ma2-"
            if not reference.startswith(prefix) or not re.fullmatch(r"[0-9a-f]{32}-" + architecture, reference[len(prefix):]):
                raise ValueError("Private image destination must be its isolated native canonical reference")
            found[binding] = identity
            destinations.setdefault(identity, []).append({"profile": binding[0], "platform": binding[2], "reference": reference})
    if found != expected:
        raise ValueError("Private image destinations omit required source images")
    result = copy.deepcopy(plan)
    for image in result["images"]:
        image["destinations"] = destinations[image["identity"]]
    return result


def apply_seed_overrides(config, inventory, workflow):
    """Give a manual native publisher stable seed tags; keep companion tags isolated."""
    result = copy.deepcopy(config)
    steps = result["workflows"][workflow]
    if len(steps) != len(inventory["profiles"]):
        raise ValueError("Manual private-image workspace changed its selected profiles")
    repository = validate_repository(inventory.get("repository"))
    for index, profile in enumerate(inventory["profiles"]):
        step = {"name": steps[index]} if isinstance(steps[index], str) else steps[index]
        if step.get("name") != "publish-dsx-images":
            raise ValueError("Manual private-image workflow must contain image publication tasks")
        overrides = step.setdefault("config", {}).setdefault("image_registry", {}).setdefault("images", {})
        for image in profile["images"]:
            if image.get("key") in PRIVATE_KEYS:
                architecture = image.get("platform", "").removeprefix("linux/")
                reference = seed_reference(repository, image, architecture)
                overrides[image["key"]] = {"repository": repository, "path": image["key"], "tag": reference.rsplit(":", 1)[1]}
        steps[index] = step
    return result


class Registry:
    def __init__(self, authfile):
        self.authfile = authfile
        self.base = helper("bundle").Registry(authfile)

    def resolve(self, reference):
        return self.base.resolve(reference)

    def alias(self, entry):
        return self.base.alias(entry)

    def content(self, kind, reference):
        return helper("bundle").VMCTL.RETRY.run(
            ["oras", kind, "fetch", "--output", "-", "--registry-config", self.authfile, reference],
            check=True, capture_output=True).stdout


def verified_json(registry, kind, reference, digest, size=None):
    if not isinstance(digest, str) or not DIGEST.fullmatch(digest):
        raise ValueError("Private image has an invalid content digest")
    raw = registry.content(kind, reference + "@" + digest)
    if digest_bytes(raw) != digest or (size is not None and len(raw) != size):
        raise ValueError("Private image content digest or size mismatch")
    return json.loads(raw), len(raw)


def verify_seed(registry, reference, architecture):
    """Verify immutable manifest and OCI config bytes, never just a platform label."""
    selected = registry.resolve(reference)
    if selected is None:
        raise ValueError("Required prepublished private image is missing: " + reference)
    repository = reference.rsplit(":", 1)[0]
    manifest, size = verified_json(registry, "manifest", repository, selected)
    digest = selected
    if manifest.get("schemaVersion") != 2:
        raise ValueError("Private image has an unsupported manifest schema")
    if manifest.get("mediaType") in INDEX_TYPES:
        candidates = [entry for entry in manifest.get("manifests", [])
                      if entry.get("platform", {}).get("os") == "linux"
                      and entry.get("platform", {}).get("architecture") == architecture]
        if len(candidates) != 1:
            raise ValueError("Private image must contain exactly one linux/" + architecture + " leaf")
        descriptor = candidates[0]
        digest = descriptor.get("digest")
        if not isinstance(descriptor.get("size"), int) or descriptor["size"] <= 0:
            raise ValueError("Private image has an invalid leaf size")
        manifest, size = verified_json(registry, "manifest", repository, digest, descriptor["size"])
        if descriptor.get("mediaType") != manifest.get("mediaType"):
            raise ValueError("Private image leaf media type differs from its index")
    if manifest.get("schemaVersion") != 2 or manifest.get("mediaType") not in MANIFEST_TYPES:
        raise ValueError("Private image must resolve to a single container manifest")
    descriptor = manifest.get("config", {})
    if not isinstance(descriptor.get("size"), int) or descriptor["size"] <= 0:
        raise ValueError("Private image has an invalid config size")
    config, _ = verified_json(registry, "blob", repository, descriptor.get("digest"), descriptor["size"])
    if (config.get("os"), config.get("architecture")) != ("linux", architecture):
        raise ValueError("Private image config does not match linux/" + architecture)
    return {"reference": reference, "source_digest": selected, "pinned_reference": repository + "@" + digest,
            "digest": digest, "config_digest": descriptor["digest"], "platform": "linux/" + architecture,
            "media_type": manifest["mediaType"], "size": size}


def check_requirements(plan, registry):
    """Read and validate both architectures for every source before any write."""
    validate_requirements(plan)
    verified, images = {}, []
    for image in sorted(plan["images"], key=lambda item: item["identity"]):
        platforms = {}
        for architecture in ARCHITECTURES:
            reference = image["seed_references"][architecture]
            key = (reference, architecture)
            if key not in verified:
                verified[key] = verify_seed(registry, reference, architecture)
            platforms[architecture] = verified[key]
        images.append({key: copy.deepcopy(image[key]) for key in ("identity", "key", "group", "source")}
                      | {"platforms": platforms})
    lock = {"contract_version": CONTRACT_VERSION, "repository": plan["repository"], "images": images}
    return {**lock, "lock_digest": digest_bytes(encoded(lock))}


def validate_imports(report, build_plan):
    """Validate worker evidence and return its architecture-independent input lock.

    The import step verifies registry bytes. Publication and joining then require
    this complete evidence to match their exact inventory, pins and destinations.
    """
    expected = requirements(build_plan)
    if report is None:
        if expected["images"]:
            raise ValueError("Private image publication requires a complete import report")
        return None
    if not isinstance(report, dict) or report.get("complete") is not True or report.get("version") != 1:
        raise ValueError("Private image publication requires a complete import report")
    for field in ("contract_version", "repository", "publisher_commit", "bundle_tag", "workflow"):
        if report.get(field) != expected[field]:
            raise ValueError("Private image imports belong to different publication inputs")
    expected = bind_destinations(expected, build_plan)
    images = report.get("images")
    if not isinstance(images, list) or not all(isinstance(image, dict) for image in images):
        raise ValueError("Private image imports contain invalid image records")
    records = {}
    for image in images:
        identity = image.get("identity")
        if not isinstance(identity, str) or identity in records:
            raise ValueError("Private image imports repeat or omit a source identity")
        records[identity] = image
    if set(records) != {image["identity"] for image in expected["images"]}:
        raise ValueError("Private image imports differ from the selected private image set")
    published = {(profile_id(profile, index), image["key"], image["platform"]): image.get("digest")
                 for index, profile in enumerate(build_plan["profiles"], 1)
                 for image in profile["images"] if image.get("key") in PRIVATE_KEYS and "digest" in image}
    common = {"contract_version": CONTRACT_VERSION, "repository": expected["repository"], "images": []}
    platform_fields = {"reference", "source_digest", "pinned_reference", "digest", "config_digest",
                       "platform", "media_type", "size"}
    for selected in expected["images"]:
        image = records[selected["identity"]]
        if any(image.get(field) != selected[field] for field in ("key", "group", "source")):
            raise ValueError("Private image imports changed their selected source")
        destinations = image.get("destinations")
        if (not isinstance(destinations, list)
                or sorted(encoded(item) for item in destinations) != sorted(encoded(item) for item in selected["destinations"])):
            raise ValueError("Private image imports changed their native destinations")
        platforms = image.get("platforms")
        if not isinstance(platforms, dict) or set(platforms) != set(ARCHITECTURES):
            raise ValueError("Private image imports require both native platform records")
        for architecture in ARCHITECTURES:
            native = platforms[architecture]
            if not isinstance(native, dict) or set(native) != platform_fields:
                raise ValueError("Private image imports have invalid native verification fields")
            seed = selected["seed_references"][architecture]
            if (native["reference"] != seed or native["platform"] != "linux/" + architecture
                    or any(not isinstance(native[field], str) or not DIGEST.fullmatch(native[field])
                           for field in ("source_digest", "digest", "config_digest"))
                    or native["pinned_reference"] != seed.rsplit(":", 1)[0] + "@" + native["digest"]
                    or not isinstance(native["media_type"], str) or native["media_type"] not in MANIFEST_TYPES
                    or type(native["size"]) is not int or native["size"] <= 0):
                raise ValueError("Private image imports have invalid source pins or native metadata")
        for destination in selected["destinations"]:
            binding = (destination["profile"], selected["key"], destination["platform"])
            architecture = destination["platform"].removeprefix("linux/")
            if binding in published and published[binding] != platforms[architecture]["digest"]:
                raise ValueError("Private image publication digest differs from its imported native pin")
        common["images"].append({field: copy.deepcopy(image[field])
                                 for field in ("identity", "key", "group", "source", "platforms")})
    lock_digest = digest_bytes(encoded(common))
    if report.get("lock_digest") != lock_digest:
        raise ValueError("Private image import lock digest does not match its verified inputs")
    return {**common, "lock_digest": lock_digest}


def import_images(root, authfile, registry=None):
    root = Path(root)
    output = root / "reports/private-image-imports.json"
    # Invalidate previous successful evidence even if this retry fails while
    # reading or binding its plans, before registry work starts.
    output.write_text(json.dumps({"version": 1, "complete": False}) + "\n")
    planned = json.loads((root / "reports/private-image-requirements.json").read_text())
    build_plan = json.loads((root / "reports/bundle-image-build-plan.json").read_text())
    plan = bind_destinations(planned, build_plan)
    source = json.loads((root / "reports/source.json").read_text())
    if any(plan.get(key) != source.get(key) for key in ("publisher_commit", "bundle_tag", "workflow")):
        raise ValueError("Private image imports require the current publisher source")
    report = {"version": 1, "complete": False,
              **{key: plan[key] for key in ("contract_version", "repository", "publisher_commit", "bundle_tag", "workflow")},
              "images": []}
    try:
        registry = registry or Registry(authfile)
        checked = check_requirements(plan, registry)
        report.update(checked)
        inputs = {image["identity"]: image for image in checked["images"]}
        copies = {}
        for image in plan["images"]:
            inputs[image["identity"]]["destinations"] = copy.deepcopy(image["destinations"])
            for destination in image["destinations"]:
                native = inputs[image["identity"]]["platforms"][destination["platform"].removeprefix("linux/")]
                reference = destination["reference"]
                entry = {"canonical_reference": native["pinned_reference"], "reference": reference,
                         "expected_digest": native["digest"]}
                if reference in copies and copies[reference] != entry:
                    raise ValueError("Private image imports conflict on a native canonical destination")
                copies[reference] = entry
        # Detect every conflicting destination before copying even one image.
        for reference, entry in copies.items():
            existing = registry.resolve(reference)
            if existing is not None and existing != entry["expected_digest"]:
                raise ValueError("Private image destination already contains different content: " + reference)
        for entry in copies.values():
            result = registry.alias(entry)
            if result.get("digest") != entry["expected_digest"]:
                raise ValueError("Private image import failed immutable digest verification")
        report["complete"] = True
        return report
    finally:
        output.write_text(json.dumps(report, sort_keys=True, indent=2) + "\n")


def prepare_manual(root, workflow):
    import yaml
    root = Path(root)
    source = json.loads((root / "reports/source.json").read_text())
    inventory = helper("bundle-images").inventory(root, workflow, source["bundle_tag"],
                                                   "bundle-image-inventory.json", planned=True, suffix=False)
    config = yaml.safe_load((root / "dante.yaml").read_text())
    config = apply_seed_overrides(config, inventory, workflow)
    (root / "dante.yaml").write_text(yaml.safe_dump(config, sort_keys=False))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    importing = commands.add_parser("import")
    importing.add_argument("root")
    importing.add_argument("authfile")
    manual = commands.add_parser("prepare-manual")
    manual.add_argument("root")
    manual.add_argument("workflow")
    args = parser.parse_args()
    if args.command == "import":
        import_images(args.root, args.authfile)
    else:
        prepare_manual(args.root, args.workflow)


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, RuntimeError) as error:
        sys.exit(str(error))
