#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Reserve immutable DSX bundle identities, verify components and publish a manifest."""

import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile


HERE = Path(__file__).resolve().parent
SPEC = importlib.util.spec_from_file_location("vmctl_artifacts", HERE / "vmctl-artifacts.py")
VMCTL = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(VMCTL)
MEDIA_TYPE = "application/vnd.nvidia.dante.bundle.v1+json"
DIGEST = re.compile(r"sha256:[0-9a-f]{64}\Z")


def write_json(path, value):
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, sort_keys=True, indent=2) + "\n")


def identity(repository, tag, source_sha, tooling_sha):
    VMCTL.validate(repository, tag)
    if not re.fullmatch(r"nvcr\.io/[a-z0-9][a-z0-9_.-]*/[a-z0-9][a-z0-9_.-]*", repository):
        raise ValueError("Bundle publication requires an NGC organization/team repository")
    for commit in (source_sha, tooling_sha):
        if not re.fullmatch(r"[0-9a-f]{40}", commit):
            raise ValueError("Source and workflow tooling must be pinned to full commit IDs")
    return {"schema_version": 1, "repository": repository, "tag": tag,
            "publisher_commit": source_sha, "tooling_commit": tooling_sha}


class Registry(VMCTL.Registry):
    def manifest(self, reference):
        raw = subprocess.run(["oras", "manifest", "fetch", "--output", "-", "--registry-config", self.authfile, reference],
                             capture_output=True, check=True).stdout
        expected = reference.rpartition("@")[2]
        if not DIGEST.fullmatch(expected) or "sha256:" + hashlib.sha256(raw).hexdigest() != expected:
            raise ValueError("Bundle registry manifest digest mismatch")
        return json.loads(raw)

    def publish_json(self, reference, path):
        """Retain an identical existing artifact; never overwrite differing data."""
        path = Path(path).resolve()
        digest = "sha256:" + hashlib.sha256(path.read_bytes()).hexdigest()
        existing = self.resolve(reference)
        if existing is not None:
            manifest = self.manifest(reference.rsplit(":", 1)[0] + "@" + existing)
            if [(x.get("mediaType"), x.get("digest")) for x in manifest.get("layers", [])] != [(MEDIA_TYPE, digest)]:
                raise ValueError(f"Bundle tag is already reserved for different inputs/content: {reference}")
            return existing
        subprocess.run(["oras", "push", "--registry-config", self.authfile,
                        "--image-spec", "v1.0", "--artifact-type", MEDIA_TYPE,
                        "--annotation", "org.opencontainers.image.created=1970-01-01T00:00:00Z",
                        reference, path.name + ":" + MEDIA_TYPE], cwd=path.parent, check=True)
        result = self.resolve(reference)
        if not result:
            raise ValueError("Published bundle cannot be resolved")
        manifest = self.manifest(reference.rsplit(":", 1)[0] + "@" + result)
        if [(x.get("mediaType"), x.get("digest")) for x in manifest.get("layers", [])] != [(MEDIA_TYPE, digest)]:
            raise ValueError("Published bundle failed content verification")
        return result

    def fetch_bundle(self, reference):
        digest = self.resolve(reference)
        if not digest:
            raise ValueError(f"Bundle does not exist: {reference}")
        repository = reference.split("@", 1)[0] if "@" in reference else reference.rsplit(":", 1)[0]
        manifest = self.manifest(repository + "@" + digest)
        layers = manifest.get("layers", [])
        if len(layers) != 1 or layers[0].get("mediaType") != MEDIA_TYPE or not DIGEST.fullmatch(layers[0].get("digest", "")):
            raise ValueError("Unsupported bundle manifest")
        result = subprocess.run(["oras", "blob", "fetch", "--registry-config", self.authfile,
                                 "--output", "-", repository + "@" + layers[0]["digest"]],
                                capture_output=True, check=True)
        if "sha256:" + hashlib.sha256(result.stdout).hexdigest() != layers[0]["digest"]:
            raise ValueError("Bundle payload digest mismatch")
        return json.loads(result.stdout)


def single_report(root, pattern):
    paths = sorted(Path(root).glob(pattern))
    if len(paths) != 1:
        raise ValueError(f"Expected exactly one report matching {pattern}, got {len(paths)}")
    return json.loads(paths[0].read_text())


def validate_component(data, expected, tag_field="bundle_tag"):
    if (data.get("complete") is not True or data.get("failures") or
            data.get("publisher_commit") != expected["publisher_commit"] or
            data.get("repository") != expected["repository"] or data.get(tag_field) != expected["tag"]):
        raise ValueError("Component is incomplete or belongs to different bundle inputs")


def verify_reference(registry, repository, entry):
    reference = entry["reference"].removeprefix("oci://")
    suffix = reference.removeprefix(repository + "/")
    if (not reference.startswith(repository + "/") or not re.fullmatch(r"[a-z0-9][a-z0-9_.-]*:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}", suffix)):
        raise ValueError("Bundle reference escaped the selected NGC repository")
    expected_digest = entry.get("digest", "")
    if not DIGEST.fullmatch(expected_digest):
        raise ValueError(f"Bundle component has no verified digest: {reference}")
    digest = registry.resolve(reference)
    if not digest or not DIGEST.fullmatch(digest) or expected_digest != digest:
        raise ValueError(f"Bundle component is missing or its digest changed: {reference}")
    publication = entry.get("publication_reference", reference)
    if publication != reference:
        verify_reference(registry, repository, {"reference": publication, "digest": expected_digest})
    return dict(entry, reference=reference, digest=digest)


def stable_metadata(value):
    """Keep content provenance independent of runner paths and cache-hit state."""
    if isinstance(value, dict):
        return {key: stable_metadata(item) for key, item in value.items()
                if key not in {"work_dir", "archive", "status"}}
    if isinstance(value, list):
        return [stable_metadata(item) for item in value]
    return value


def assemble(root, expected, registry):
    images = single_report(root, "dsx-bundle-images-*/bundle-images.json")
    charts = single_report(root, "dsx-bundle-charts-*/bundle-charts.json")
    vmctl_reports = []
    for architecture in ("amd64", "arm64"):
        component = single_report(root, f"dsx-bundle-vmctl-{architecture}-*/vmctl-{architecture}.json")
        validate_component(component, expected)
        if component.get("architecture") != architecture or not component.get("artifacts"):
            raise ValueError(f"vmctl report must contain artifacts built for {architecture}")
        vmctl_reports.append(component)
    for component, tag_field in ((images, "bundle_tag"), (charts, "tag")):
        validate_component(component, expected, tag_field)
    runtime = single_report(root, "dsx-bundle-images-*/build-bundle.json")
    validate_component(runtime, expected)
    if runtime.get("planned") is not False or runtime.get("error") or runtime.get("completed_tasks") != [
            "build-dpf", "build-nico-vm-images", "build-nico-vm-runtime", "publish-nico-vm-images"]:
        raise ValueError("Full VM runtime build and publication must finish before completing a bundle")
    publication = runtime.get("vm_publication") or {}
    runtime_artifacts = publication.get("artifacts", [])
    required = {
        ("images", "nico-local-dpf/host"), ("images", "nico-local-dpf/host-os"),
        ("images", "nico-local-dpf/dpu-os"), ("images", "nico-local-dpf/dpu-target"),
        ("images", "nico-local-dpf/fabric:latest"), ("images", "nico-local/bmc-aarch64"),
        ("runtime", "nico-dpf"), ("charts", "nico-local-dpu-hardware"), ("containers", "pxe"), ("containers", "pxe-static"), ("containers", "cni"),
    }
    required.update(("devices", f"{kind}-{number}") for kind in ("mlx5nic", "board-power") for number in (1, 2, 3))
    present = {(item.get("kind"), item.get("name")) for item in runtime_artifacts}
    if publication.get("complete") is not True or not required.issubset(present):
        raise ValueError("VM runtime publication is incomplete: " + repr(sorted(required - present)))
    if len(present) != len(runtime_artifacts):
        raise ValueError("VM runtime publication contains duplicate logical artifacts")
    result = dict(expected, complete=True, images=[], charts=[], vmctl=[], profiles=stable_metadata(images["profiles"]),
                  excluded={"vmctl": [json.loads(item) for item in sorted({json.dumps(item, sort_keys=True)
                                        for report in vmctl_reports for item in report.get("excluded", [])})],
                            "images": ["generated-pxe"]})
    artifacts = [entry for report in vmctl_reports for entry in report["artifacts"]]
    for name, entries in (("images", images["images"]), ("charts", charts["charts"]), ("vmctl", artifacts), ("vm_runtime", runtime_artifacts)):
        if not entries:
            raise ValueError(f"Bundle component has no {name}")
        verified = {}
        for item in entries:
            entry = stable_metadata(verify_reference(registry, expected["repository"], item))
            previous = verified.get(entry["reference"])
            if previous and previous["digest"] != entry["digest"]:
                raise ValueError("Bundle reports disagree about an artifact digest")
            verified.setdefault(entry["reference"], entry)
        result[name] = [verified[reference] for reference in sorted(verified)]
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    for name in ("reserve", "finalize"):
        command = commands.add_parser(name)
        for field in ("source", "repository", "tag", "source_sha", "tooling_sha", "authfile", "output"):
            command.add_argument(field)
    fetch = commands.add_parser("fetch", help="Fetch and verify one completed bundle by its NGC tag")
    fetch.add_argument("repository")
    fetch.add_argument("tag")
    fetch.add_argument("output")
    fetch.add_argument("--authfile", default=str(Path(os.environ.get("DOCKER_CONFIG", str(Path.home() / ".docker"))) / "config.json"))
    args = parser.parse_args()
    registry = Registry(args.authfile)
    if args.command == "fetch":
        VMCTL.validate(args.repository, args.tag)
        data = registry.fetch_bundle(args.repository + "/dsx-bundles:" + args.tag)
        if data.get("schema_version") != 1 or data.get("complete") is not True or data.get("repository") != args.repository or data.get("tag") != args.tag:
            raise ValueError("Bundle is incomplete or does not match the requested identity")
        for field in ("images", "charts", "vmctl", *(["vm_runtime"] if "vm_runtime" in data else [])):
            if not data.get(field):
                raise ValueError(f"Bundle has no {field}")
            for entry in data[field]:
                verify_reference(registry, args.repository, entry)
        write_json(args.output, data)
        return
    expected = identity(args.repository, args.tag, args.source_sha, args.tooling_sha)
    output = Path(args.output)
    if args.command == "reserve":
        source = Path(args.source)
        for file in ("src/dante/scripts/publish_dsx_images/main.go", "src/dante/scripts/publish_dsx_charts/main.go",
                     "ci/vmctl-artifacts/build-arm64.sh", "ci/vmctl-artifacts/prepare-sources.py"):
            if not (source / file).is_file():
                raise ValueError(f"Selected publisher source does not support this bundle: missing {file}")
        timeout = os.environ.get("DSX_TIMEOUT", "600")
        if not re.fullmatch(r"[1-9][0-9]{0,3}", timeout) or not 1 <= int(timeout) <= 1440:
            raise ValueError("timeout_minutes must be an integer from 1 to 1440")
        write_json(output, expected)
        registry.publish_json(args.repository + "/dsx-bundle-inputs:" + args.tag, output)
    else:
        # An old successful output must not survive a failed retry.
        write_json(output, dict(expected, complete=False))
        # Confirm the reservation before advertising a complete bundle.
        with tempfile.TemporaryDirectory() as temporary:
            reservation = Path(temporary) / "inputs.json"
            write_json(reservation, expected)
            registry.publish_json(args.repository + "/dsx-bundle-inputs:" + args.tag, reservation)
            manifest = assemble(args.source, expected, registry)
            candidate = Path(temporary) / "bundle.json"
            write_json(candidate, manifest)
            digest = registry.publish_json(args.repository + "/dsx-bundles:" + args.tag, candidate)
        write_json(output, manifest)
        print(f"Published complete bundle: {args.repository}/dsx-bundles:{args.tag}@{digest}")


if __name__ == "__main__":
    main()
