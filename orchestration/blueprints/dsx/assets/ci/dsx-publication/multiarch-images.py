#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Build isolated native leaves and publish verified multi-architecture images."""

import copy
from concurrent.futures import ThreadPoolExecutor
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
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
GROUPS = {"launch-layer", "exchange", "simulators", "rms-tests", "nico", "vm-support"}
ARCHITECTURES = ("amd64", "arm64")
GUEST_PAYLOADS = {"nico-dpf-build-artifacts", "nico-vm-arm64-binaries"}
ADAPTED = BUNDLE.DPF_SERVICE_KEYS | {"nico-dpf-ovs-cni"}
INDEX_TYPE = "application/vnd.oci.image.index.v1+json"
INDEX_TYPES = {INDEX_TYPE, "application/vnd.docker.distribution.manifest.list.v2+json"}
MANIFEST_TYPES = {"application/vnd.oci.image.manifest.v1+json",
                  "application/vnd.docker.distribution.manifest.v2+json"}


def logical_key(key, architecture):
    for stem in ("nico-buildcontainer", "nico-runtime-container"):
        if key == stem + "-" + architecture:
            return stem
    return key


def identity(image, profile, commit, architecture):
    """Keep the common input identity separate from architecture-derived tags."""
    key = logical_key(image["key"], architecture)
    inputs = {"version": 2, "key": key, "group": image["group"], "publisher_commit": commit,
              "source": image["source"], "source_revisions": profile.get("source_revisions", {})}
    if key in BUNDLE.PRIVATE.PRIVATE_KEYS:
        # Manual source publications have their own immutable cache namespace;
        # never collide with earlier source-built leaves or another contract.
        inputs["private_image_contract"] = BUNDLE.PRIVATE.CONTRACT_VERSION
    digest = hashlib.sha256(json.dumps(inputs, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
    return {"inputs": inputs, "digest": digest,
            "kind": "guest-build-payload" if key in GUEST_PAYLOADS else "container"}


def base_tag(metadata):
    # Leave space for the resolver's 64-character DPF/CNI input hash.
    return "ma2-" + metadata["digest"][:32]


def prepare(root, workflow, tag):
    root = Path(root)
    path = root / "dante.yaml"
    config = yaml.safe_load(path.read_text())
    config.setdefault("global", {}).setdefault("image_registry", {})["dpf_cni_source"] = "public-v26.4.0"
    path.write_text(yaml.safe_dump(config, sort_keys=False))
    BUNDLE.validate(root, workflow, tag)
    plan = BUNDLE.inventory(root, workflow, tag, "bundle-image-inventory.json", planned=True, suffix=False)
    CORE.write_json(root / "reports/private-image-requirements.json", helper("private-images").requirements(plan))
    steps = config["workflows"][workflow]
    if len(steps) != len(plan["profiles"]):
        raise ValueError("Native publication inventory changed the selected profiles")
    prepared = {field: plan[field] for field in ("publisher_commit", "repository", "bundle_tag", "workflow")}
    prepared["profiles"] = []
    for index, profile in enumerate(plan["profiles"]):
        entry = steps[index]
        step = {"name": entry} if isinstance(entry, str) else copy.deepcopy(entry)
        registry = step.setdefault("config", {}).setdefault("image_registry", {})
        registry["dpf_cni_source"] = "public-v26.4.0"
        overrides = registry.setdefault("images", {})
        records = {}
        for image in profile["images"]:
            architecture = image["platform"].removeprefix("linux/")
            if image["group"] not in GROUPS or architecture not in ARCHITECTURES:
                raise ValueError("Bundle images require a supported group and one native platform")
            metadata = identity(image, profile, plan["publisher_commit"], architecture)
            if metadata["kind"] == "guest-build-payload" and architecture != "arm64":
                raise ValueError("ARM guest payload cannot be published as an AMD64 executable")
            key = image["key"]
            if key in records:
                raise ValueError("Native publication repeats an image key")
            records[key] = metadata
            overrides[key] = {"repository": plan["repository"], "path": metadata["inputs"]["key"],
                              "tag": base_tag(metadata) + "-" + architecture}
        prepared["profiles"].append({"images": records})
        steps[index] = step
    path.write_text(yaml.safe_dump(config, sort_keys=False))
    CORE.write_json(root / "reports/multiarch-image-plan.json", prepared)


class Registry(CORE.Registry):
    def content(self, kind, reference):
        return CORE.VMCTL.RETRY.run(
            ["oras", kind, "fetch", "--output", "-", "--registry-config", self.authfile, reference],
            check=True, capture_output=True).stdout

    def leaf(self, reference, digest, architecture):
        if not CORE.DIGEST.fullmatch(digest):
            raise ValueError("Image leaf has an invalid digest")
        repository = reference.rsplit(":", 1)[0]
        raw = self.content("manifest", repository + "@" + digest)
        if "sha256:" + hashlib.sha256(raw).hexdigest() != digest or self.resolve(reference) != digest:
            raise ValueError("Image leaf differs from its publication report")
        manifest = json.loads(raw)
        # Native exporters can wrap a single image in an OCI index. Verify the
        # published root and its sole child, then join the actual image manifests.
        if manifest.get("schemaVersion") == 2 and manifest.get("mediaType") in INDEX_TYPES:
            children = manifest.get("manifests")
            if not isinstance(children, list) or len(children) != 1:
                raise ValueError("Native build index must contain exactly one image manifest")
            child = children[0]
            if (not isinstance(child, dict) or child.get("mediaType") not in MANIFEST_TYPES
                    or not isinstance(child.get("digest"), str) or not CORE.DIGEST.fullmatch(child["digest"])
                    or type(child.get("size")) is not int or child["size"] <= 0
                    or not isinstance(child.get("platform"), dict)
                    or (child["platform"].get("os"), child["platform"].get("architecture")) != ("linux", architecture)):
                raise ValueError("Native build index has an invalid image descriptor or architecture")
            raw = self.content("manifest", repository + "@" + child["digest"])
            if "sha256:" + hashlib.sha256(raw).hexdigest() != child["digest"] or len(raw) != child["size"]:
                raise ValueError("Native image manifest digest or size mismatch")
            manifest = json.loads(raw)
            if manifest.get("mediaType") != child["mediaType"]:
                raise ValueError("Native image manifest media type differs from its descriptor")
            digest = child["digest"]
        if manifest.get("schemaVersion") != 2 or manifest.get("mediaType") not in MANIFEST_TYPES:
            raise ValueError("Native build must publish a single image manifest")
        descriptor = manifest["config"]
        if not CORE.DIGEST.fullmatch(descriptor["digest"]):
            raise ValueError("Image has an invalid config digest")
        config_raw = self.content("blob", repository + "@" + descriptor["digest"])
        if ("sha256:" + hashlib.sha256(config_raw).hexdigest() != descriptor["digest"]
                or len(config_raw) != descriptor["size"]):
            raise ValueError("Image config digest or size mismatch")
        config = json.loads(config_raw)
        if (config.get("os"), config.get("architecture")) != ("linux", architecture):
            raise ValueError("Image config has the wrong architecture")
        return {"mediaType": manifest["mediaType"], "digest": digest, "size": len(raw),
                "platform": {"os": "linux", "architecture": architecture}}

    def publish_index(self, reference, descriptors):
        raw = json.dumps({"schemaVersion": 2, "mediaType": INDEX_TYPE, "manifests": descriptors},
                         sort_keys=True, separators=(",", ":")).encode()
        digest = "sha256:" + hashlib.sha256(raw).hexdigest()
        existing = self.resolve(reference)
        if existing is not None and existing != digest:
            raise ValueError("Multi-platform tag already contains different content: " + reference)
        if existing is None:
            with tempfile.TemporaryDirectory() as directory:
                path = Path(directory) / "index.json"
                path.write_bytes(raw)
                CORE.VMCTL.RETRY.run(["oras", "manifest", "push", "--registry-config", self.authfile,
                                     "--media-type", INDEX_TYPE, reference, str(path)], check=True)
        if self.resolve(reference) != digest:
            raise ValueError("Multi-platform index failed digest verification")
        return digest


def entries(report, architecture, repository, tag):
    result, profiles = {}, set()
    for profile in report["profiles"]:
        name = profile.get("name")
        if not name or name in profiles:
            raise ValueError("Native publication requires unique stable profile names")
        profiles.add(name)
        for image in profile["images"]:
            CORE.reference_identity(repository, image)
            metadata = identity(image, profile, report["publisher_commit"], architecture)
            key = (name, metadata["inputs"]["key"])
            canonical = image.get("canonical_reference", "")
            prefix = repository + "/" + key[1] + ":" + base_tag(metadata) + "-" + architecture
            tail = canonical.removeprefix(prefix) if canonical.startswith(prefix) else None
            derived = bool(tail and image["key"] in ADAPTED and re.fullmatch(r"(?:-dpf-|-inputs)[0-9a-f]{64}", tail))
            publication = BUNDLE.suffixed_reference(canonical, tag) if tail is not None else ""
            if derived:
                limit = 57 if image["key"] == "nico-dpf-ovs-cni" else 52
                raw = BUNDLE.TAGS.image_tag(base_tag(metadata) + "-" + architecture, tag, limit=limit)
                publication = repository + "/" + key[1] + ":" + raw + tail
            if (key in result or image["group"] not in GROUPS
                    or image.get("platform") != "linux/" + architecture or image.get("status") != "available"
                    or image.get("multiarch") != metadata or (tail != "" and not derived)
                    or image["reference"] != BUNDLE.suffixed_reference(canonical, tag)
                    or image.get("publication_reference") != publication):
                raise ValueError("Native leaf report has an invalid identity, platform, or alias")
            if metadata["kind"] == "guest-build-payload" and architecture != "arm64":
                raise ValueError("ARM guest payload cannot be published as an AMD64 executable")
            result[key] = image
    return result


def merge(root, repository, tag, commit, authfile, registry=None):
    root = Path(root)
    if not helper("partial-bundle").selection(os.environ.get("DSX_COMPONENTS", "all"))["build_images"]:
        return
    reports, paths, tables = {}, {}, {}
    expected = {"publisher_commit": commit, "repository": repository, "tag": tag}
    for arch in ARCHITECTURES:
        matches = sorted(root.glob(f"dsx-bundle-images-{arch}-*/bundle-images.json"))
        if len(matches) != 1:
            raise ValueError("Image publication requires exactly one report for each architecture")
        paths[arch] = matches[0]
        reports[arch] = json.loads(matches[0].read_text())
        CORE.validate_component(reports[arch], expected)
        if reports[arch].get("workflow") != "images-publish-all":
            raise ValueError("Image publication has the wrong source workflow")
        tables[arch] = entries(reports[arch], arch, repository, tag)
    run_ids = {path.parent.name.removeprefix(f"dsx-bundle-images-{arch}-") for arch, path in paths.items()}
    if len(run_ids) != 1:
        raise ValueError("Native image reports belong to different publication runs")
    arm, amd = tables["arm64"], tables["amd64"]
    guests = {key for key, image in arm.items() if image["multiarch"]["kind"] == "guest-build-payload"}
    if not amd or arm.keys() - guests != amd.keys():
        raise ValueError("Publication requires matching complete profiles for both architectures")
    # Imported private images are shared immutable inputs. Compare the complete
    # verified lock, not just its label, before publishing any joined indexes.
    private_inputs = {arch: BUNDLE.PRIVATE.validate_imports(reports[arch].get("private_image_imports"), reports[arch])
                      for arch in ARCHITECTURES}
    if private_inputs["amd64"] != private_inputs["arm64"]:
        raise ValueError("Native image workers imported different private source images")
    registry = registry or Registry(authfile)
    pairs, selections, leaves = {}, {}, {}
    # Check every pair and every actual OCI config before publishing any indexes.
    for key, arm_image in arm.items():
        if key in guests:
            leaves[(arm_image["reference"], arm_image["digest"], "arm64")] = None
            continue
        amd_image = amd[key]
        if arm_image["multiarch"] != amd_image["multiarch"]:
            raise ValueError("Image architectures select different source inputs")
        metadata = arm_image["multiarch"]
        raw_tag = BUNDLE.TAGS.image_tag(base_tag(metadata), tag, limit=52)
        canonical = repository + "/" + key[1] + ":" + raw_tag
        descriptors = [(tables[arch][key]["reference"], tables[arch][key]["digest"], arch)
                       for arch in ARCHITECTURES]
        leaves.update(dict.fromkeys(descriptors))
        aliases = {}
        for arch in ARCHITECTURES:
            leaf = tables[arch][key]["canonical_reference"]
            suffix = leaf.split(":" + base_tag(metadata) + "-" + arch, 1)[1]
            aliases[arch] = canonical + suffix
        for reference in {canonical, *aliases.values()}:
            if reference in pairs and pairs[reference] != descriptors:
                raise ValueError("Profiles disagree on shared image content")
            pairs[reference] = descriptors
        selections[key] = (canonical, aliases)
    # Keep registry work bounded while sharing repeated leaves across profiles.
    # Complete all config verification before the first registry mutation.
    with ThreadPoolExecutor(max_workers=CORE.REGISTRY_WORKERS) as executor:
        verified = dict(zip(leaves, executor.map(lambda args: registry.leaf(*args), leaves)))
    with ThreadPoolExecutor(max_workers=CORE.REGISTRY_WORKERS) as executor:
        values = executor.map(lambda ref: registry.publish_index(ref, [verified[leaf] for leaf in pairs[ref]]), pairs)
        digests = dict(zip(pairs, values))
    primary = copy.deepcopy(reports["arm64"])
    if private_inputs["arm64"] is not None:
        imported = {image["identity"]: image for image in primary["private_image_imports"]["images"]}
        for image in reports["amd64"]["private_image_imports"]["images"]:
            imported[image["identity"]]["destinations"].extend(copy.deepcopy(image["destinations"]))
        for image in imported.values():
            image["destinations"].sort(key=lambda destination: (destination["profile"], destination["platform"], destination["reference"]))
    for profile in primary["profiles"]:
        images = []
        overrides = {}
        for image in profile["images"]:
            key = (profile["name"], image["multiarch"]["inputs"]["key"])
            if key in guests:
                image.update(artifact_kind="guest-build-payload", target_platform="linux/arm64")
                images.append(image)
                overrides[image["key"]] = profile["image_registry"]["images"][image["key"]]
                continue
            reference, aliases = selections[key]
            digest = digests[reference]
            if any(digests[alias] != digest for alias in aliases.values()):
                raise ValueError("Runtime aliases differ from the multi-platform image")
            image.update(reference=reference, publication_reference=reference, digest=digest,
                         canonical_reference=reference, source_reference=reference, original_reference=reference,
                         platform="linux/amd64,linux/arm64", registry_source=reference.rsplit(":", 1)[0] + "@" + digest,
                         architecture_publication_references=aliases,
                         architecture_sources={arch: tables[arch][key]["reference"].rsplit(":", 1)[0] + "@"
                                               + verified[(tables[arch][key]["reference"], tables[arch][key]["digest"], arch)]["digest"]
                                               for arch in ARCHITECTURES},
                         architecture_build_sources={arch: tables[arch][key]["reference"].rsplit(":", 1)[0]
                                                     + "@" + tables[arch][key]["digest"] for arch in ARCHITECTURES})
            prefix, version = reference.rsplit(":", 1)
            for exact_key in sorted({tables[arch][key]["key"] for arch in ARCHITECTURES}):
                images.append(dict(image, key=exact_key))
                overrides[exact_key] = {"repository": repository, "path": prefix.removeprefix(repository + "/"), "tag": version}
        profile["images"] = images
        profile["image_registry"] = {"repository": repository, "images": overrides, "dpf_cni_source": "public-v26.4.0"}
    primary["images"] = list({image["reference"]: image for profile in primary["profiles"] for image in profile["images"]}.values())
    output = root / ("dsx-bundle-images-joined-" + run_ids.pop()) / "bundle-images.json"
    output.parent.mkdir(parents=True, exist_ok=True)
    CORE.write_json(output, primary)


if __name__ == "__main__":
    if len(sys.argv) == 5 and sys.argv[1] == "prepare":
        prepare(*sys.argv[2:])
    elif len(sys.argv) == 7 and sys.argv[1] == "merge":
        merge(*sys.argv[2:])
    else:
        raise SystemExit("Usage: multiarch-images.py prepare ROOT WORKFLOW TAG | merge ROOT REPOSITORY TAG COMMIT AUTHFILE")
