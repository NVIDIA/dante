#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Build native RMS leaves and join verified leaves into immutable bundle indexes."""

import copy
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import sys
import tempfile

import yaml


def helper(name):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(name + ".py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


BUNDLE = helper("bundle-images")
CORE = helper("bundle")
GROUPS = {"simulators", "rms-tests"}
ARCHITECTURES = ("amd64", "arm64")
INDEX_TYPE = "application/vnd.oci.image.index.v1+json"
MANIFEST_TYPES = {"application/vnd.oci.image.manifest.v1+json",
                  "application/vnd.docker.distribution.manifest.v2+json"}


def prepare(root, workflow, tag):
    """Use separate cache tags so an old ARM-only canonical tag cannot collide."""
    root = Path(root)
    BUNDLE.validate(root, workflow, tag)
    plan = BUNDLE.inventory(root, workflow, tag, "bundle-image-inventory.json", planned=True, suffix=False)
    path = root / "dante.yaml"
    config = yaml.safe_load(path.read_text())
    steps = config["workflows"][workflow]
    for index, profile in enumerate(plan["profiles"]):
        entry = steps[index]
        step = {"name": entry} if isinstance(entry, str) else copy.deepcopy(entry)
        overrides = step.setdefault("config", {}).setdefault("image_registry", {}).setdefault("images", {})
        for image in profile["images"]:
            if image["group"] not in GROUPS:
                continue
            architecture = image["platform"].removeprefix("linux/")
            if architecture not in ARCHITECTURES:
                raise ValueError("RMS publication requires a native AMD64 or ARM64 platform")
            prefix, version = image["reference"].rsplit(":", 1)
            name = prefix.removeprefix(plan["repository"] + "/")
            # Existing Stratum cache names encode the host architecture. The
            # bundle's exact overrides instead select one portable image name.
            if image["key"] == "stratumsim":
                name = "stratumsim"
            elif image["key"] == "stratumsim-rust-builder":
                version = version.removesuffix("-" + architecture)
            leaf_tag = version + "-multiarch-v1-" + architecture
            if not BUNDLE.IMAGE_TAG.fullmatch(leaf_tag):
                raise ValueError("RMS architecture cache tag is invalid")
            overrides[image["key"]] = {"repository": plan["repository"], "path": name, "tag": leaf_tag}
        steps[index] = step
    path.write_text(yaml.safe_dump(config, sort_keys=False))


class Registry(CORE.Registry):
    def content(self, kind, reference):
        return CORE.VMCTL.RETRY.run(
            ["oras", kind, "fetch", "--output", "-", "--registry-config", self.authfile, reference],
            check=True, capture_output=True).stdout

    def leaf(self, reference, digest, architecture):
        if not CORE.DIGEST.fullmatch(digest):
            raise ValueError("RMS leaf has an invalid digest")
        repository = reference.rsplit(":", 1)[0]
        pinned = repository + "@" + digest
        raw = self.content("manifest", pinned)
        if "sha256:" + hashlib.sha256(raw).hexdigest() != digest or self.resolve(reference) != digest:
            raise ValueError("RMS leaf differs from its publication report")
        manifest = json.loads(raw)
        if manifest.get("schemaVersion") != 2 or manifest.get("mediaType") not in MANIFEST_TYPES:
            raise ValueError("RMS build must publish a single image manifest")
        descriptor = manifest["config"]
        if not CORE.DIGEST.fullmatch(descriptor["digest"]):
            raise ValueError("RMS image has an invalid config digest")
        config_raw = self.content("blob", repository + "@" + descriptor["digest"])
        if ("sha256:" + hashlib.sha256(config_raw).hexdigest() != descriptor["digest"]
                or len(config_raw) != descriptor["size"]):
            raise ValueError("RMS image config digest or size mismatch")
        config = json.loads(config_raw)
        if (config.get("os"), config.get("architecture")) != ("linux", architecture):
            raise ValueError("RMS image config has the wrong architecture")
        return {"mediaType": manifest["mediaType"], "digest": digest, "size": len(raw),
                "platform": {"os": "linux", "architecture": architecture}}

    def publish_index(self, reference, descriptors):
        raw = json.dumps({"schemaVersion": 2, "mediaType": INDEX_TYPE, "manifests": descriptors},
                         sort_keys=True, separators=(",", ":")).encode()
        digest = "sha256:" + hashlib.sha256(raw).hexdigest()
        existing = self.resolve(reference)
        if existing is not None and existing != digest:
            raise ValueError("RMS multi-platform tag already contains different content: " + reference)
        if existing is None:
            with tempfile.TemporaryDirectory() as directory:
                path = Path(directory) / "index.json"
                path.write_bytes(raw)
                CORE.VMCTL.RETRY.run(["oras", "manifest", "push", "--registry-config", self.authfile,
                                     "--media-type", INDEX_TYPE, reference, str(path)], check=True)
        if self.resolve(reference) != digest:
            raise ValueError("RMS multi-platform index failed digest verification")
        return digest


def entries(report, architecture, repository, tag):
    result = {}
    for profile in report["profiles"]:
        name = profile.get("name")
        if not name:
            raise ValueError("RMS publication requires stable profile names")
        for image in profile["images"]:
            if image["group"] not in GROUPS:
                continue
            CORE.reference_identity(repository, image)
            key = (name, image["key"])
            canonical = image["canonical_reference"]
            suffix = "-multiarch-v1-" + architecture
            if (key in result or image.get("platform") != "linux/" + architecture
                    or image.get("status") != "available" or not canonical.endswith(suffix)
                    or not canonical.startswith(repository + "/")
                    or image["reference"] != BUNDLE.suffixed_reference(canonical, tag)
                    or image.get("publication_reference") != image["reference"]):
                raise ValueError("RMS leaf report has an invalid identity, platform, or alias")
            result[key] = (image, canonical.removesuffix("-" + architecture))
    return result


def merge(root, repository, tag, commit, authfile, registry=None):
    root = Path(root)
    selected = helper("partial-bundle").selection(os.environ.get("DSX_COMPONENTS", "all"))
    if not selected["build_rms"]:
        return
    paths = sorted(root.glob("dsx-bundle-images-*/bundle-images.json"))
    if len(paths) != 1:
        raise ValueError("RMS publication requires exactly one primary image report")
    original = paths[0].with_name("bundle-images-arm64.json")
    primary = json.loads((original if original.exists() else paths[0]).read_text())
    amd = CORE.single_report(root, "dsx-bundle-rms-amd64-*/bundle-images.json")
    expected = {"publisher_commit": commit, "repository": repository, "tag": tag}
    for report in (primary, amd):
        CORE.validate_component(report, expected)
        if report.get("workflow") != "images-publish-all":
            raise ValueError("RMS publication has the wrong source workflow")
    arm_entries = entries(primary, "arm64", repository, tag)
    amd_entries = entries(amd, "amd64", repository, tag)
    if not arm_entries or arm_entries.keys() != amd_entries.keys():
        raise ValueError("RMS publication requires matching complete profiles for both architectures")
    # Validate all pair identities before any registry write. Verify the image
    # configs too; runner labels and report platform strings are not evidence.
    registry = registry or Registry(authfile)
    pairs = {}
    for key, (arm_image, canonical) in arm_entries.items():
        amd_image, amd_canonical = amd_entries[key]
        if (canonical != amd_canonical or arm_image.get("source") != amd_image.get("source")
                or arm_image["group"] != amd_image["group"]):
            raise ValueError("RMS architectures select different source inputs")
        descriptors = [registry.leaf(image["reference"], image["digest"], architecture)
                       for image, architecture in ((amd_image, "amd64"), (arm_image, "arm64"))]
        if canonical in pairs and pairs[canonical] != descriptors:
            raise ValueError("RMS profiles disagree on shared image content")
        pairs[canonical] = descriptors
    published = {}
    for canonical, descriptors in pairs.items():
        # Publish only the bundle alias. Leave existing canonical tags untouched.
        reference = BUNDLE.suffixed_reference(canonical, tag)
        digest = registry.publish_index(reference, descriptors)
        published[canonical] = (reference, digest)
    for profile in primary["profiles"]:
        for image in profile["images"]:
            key = (profile["name"], image["key"])
            if key not in arm_entries:
                continue
            _, canonical = arm_entries[key]
            reference, digest = published[canonical]
            image.update(reference=reference, publication_reference=reference, digest=digest,
                         canonical_reference=reference, source_reference=reference, original_reference=reference,
                         platform="linux/amd64,linux/arm64",
                         registry_source=reference.rsplit(":", 1)[0] + "@" + digest,
                         architecture_sources={arch: table[key][0]["reference"].rsplit(":", 1)[0] + "@" + table[key][0]["digest"]
                                               for arch, table in (("amd64", amd_entries), ("arm64", arm_entries))})
            prefix, version = reference.rsplit(":", 1)
            profile["image_registry"]["images"][image["key"]] = {
                "repository": repository, "path": prefix.removeprefix(repository + "/"), "tag": version}
    primary["images"] = list({image["reference"]: image for profile in primary["profiles"]
                              for image in profile["images"]}.values())
    # Preserve the original leaf evidence; finalizers consume the joined report.
    if not original.exists():
        original.write_text(paths[0].read_text())
    CORE.write_json(paths[0], primary)


if __name__ == "__main__":
    if len(sys.argv) == 5 and sys.argv[1] == "prepare":
        prepare(*sys.argv[2:])
    elif len(sys.argv) == 7 and sys.argv[1] == "merge":
        merge(*sys.argv[2:])
    else:
        raise SystemExit("Usage: rms-images.py prepare ROOT WORKFLOW TAG | merge ROOT REPOSITORY TAG COMMIT AUTHFILE")
