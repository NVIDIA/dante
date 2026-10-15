#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Reserve immutable DSX bundle identities, verify components and publish a manifest."""

import argparse
from concurrent.futures import ThreadPoolExecutor
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
from types import SimpleNamespace


HERE = Path(__file__).resolve().parent
SPEC = importlib.util.spec_from_file_location("vmctl_artifacts", HERE / "vmctl-artifacts.py")
VMCTL = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(VMCTL)
SPEC = importlib.util.spec_from_file_location("partial_bundle", HERE / "partial-bundle.py")
PARTIAL = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(PARTIAL)
MEDIA_TYPE = "application/vnd.nvidia.dante.bundle.v1+json"
DIGEST = re.compile(r"sha256:[0-9a-f]{64}\Z")
VM_IMAGE_NAMES = {"host-blank", "host-os", "dpu-target", "dpu-os", "fabric", "bmc-arm64"}
RUNTIME_INPUTS = {"nico-dpf-pxe-static": 32, "nico-dpf-pxe-artifacts": 32, "nico-dpf-ovs-cni": 64}
RUNTIME_PAYLOAD = "nico-vm-runtime-payload"
REGISTRY_WORKERS = 4
RUNTIME_FILES = {
    *("bin/" + name for name in ("bmc-proxy", "dhcp-relay", "registry-proxy", "installer-media", "oci-append")),
    *("boot-artifacts/" + name for name in ("firmware-installer", "host-firmware-installer", "nico-local-tftpd", "dpu-installer-template.img")),
    *("install-images/" + name + "/" + field for name in ("dpu", "host") for field in ("top-hash", "layer-sha256")),
    *("cni/" + name for name in ("cni-image.id", "cni-image.ref", "cni-image.tar.gz")),
    "runtime-inputs.json",
}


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
    return {"schema_version": 2, "repository": repository, "tag": tag,
            "publisher_commit": source_sha, "tooling_commit": tooling_sha}


class Registry(VMCTL.Registry):
    def manifest(self, reference):
        raw = VMCTL.RETRY.run(["oras", "manifest", "fetch", "--output", "-", "--registry-config", self.authfile, reference],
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
        VMCTL.RETRY.run(["oras", "push", "--registry-config", self.authfile,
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
        result = VMCTL.RETRY.run(["oras", "blob", "fetch", "--registry-config", self.authfile,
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


def reference_identity(repository, entry):
    if not isinstance(entry.get("reference"), str):
        raise ValueError("Bundle component has no registry reference")
    reference = entry["reference"].removeprefix("oci://")
    suffix = reference.removeprefix(repository + "/")
    if (not reference.startswith(repository + "/") or not re.fullmatch(r"[a-z0-9][a-z0-9_.-]*:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}", suffix)):
        raise ValueError("Bundle reference escaped the selected NGC repository")
    expected_digest = entry.get("digest", "")
    if not isinstance(expected_digest, str) or not DIGEST.fullmatch(expected_digest):
        raise ValueError(f"Bundle component has no verified digest: {reference}")
    return reference, expected_digest


def verify_reference(registry, repository, entry):
    reference, expected_digest = reference_identity(repository, entry)
    digest = registry.resolve(reference)
    if not digest or not DIGEST.fullmatch(digest) or expected_digest != digest:
        raise ValueError(f"Bundle component is missing or its digest changed: {reference}")
    publication = entry.get("publication_reference", reference)
    if publication != reference:
        verify_reference(registry, repository, {"reference": publication, "digest": expected_digest})
    return dict(entry, reference=reference, digest=digest)


def verify_references(registry, repository, entries):
    """Check each distinct manifest once, with bounded registry concurrency."""
    wanted = {}
    for entry in entries:
        reference, digest = reference_identity(repository, entry)
        selected = [(reference, digest)]
        publication = entry.get("publication_reference", reference)
        if publication != reference:
            selected.append(reference_identity(repository, {"reference": publication, "digest": digest}))
        for reference, digest in selected:
            if reference in wanted and wanted[reference] != digest:
                raise ValueError("Bundle reports disagree about an artifact digest")
            wanted[reference] = digest

    def verify(reference):
        digest = registry.resolve(reference)
        if digest != wanted[reference]:
            raise ValueError(f"Bundle component is missing or its digest changed: {reference}")
        return reference, digest

    with ThreadPoolExecutor(max_workers=REGISTRY_WORKERS) as executor:
        return dict(executor.map(verify, sorted(wanted)))


def stable_metadata(value):
    """Keep content provenance independent of runner paths and cache-hit state."""
    if isinstance(value, dict):
        return {key: stable_metadata(item) for key, item in value.items()
                if key not in {"work_dir", "archive", "status"}}
    if isinstance(value, list):
        return [stable_metadata(item) for item in value]
    return value


def validate_vm_catalog(data):
    """Require the whole published disk/runtime catalog, independently of cache hits."""
    images, runtime, cache = (data.get(field, []) for field in ("vm_images", "vm_runtime", "vm_image_cache"))
    for entry in [*images, *runtime, *cache]:
        reference_identity(data["repository"], entry)
    if len(images) != len(VM_IMAGE_NAMES) or {entry.get("name") for entry in images} != VM_IMAGE_NAMES:
        raise ValueError("Bundle requires all six unique provisioned VM images")
    for entry in images:
        if (entry.get("architecture") != "arm64" or not DIGEST.fullmatch(entry.get("vm_hash", ""))
                or not DIGEST.fullmatch(entry.get("build_input", {}).get("hash", ""))):
            raise ValueError("VM image has invalid architecture or build provenance")
        if entry.get("input_key") != VMCTL.key_hex(entry["build_input"]["hash"]):
            raise ValueError("VM image input key differs from its build provenance")
        expected = data["repository"] + "/nico-vm-" + entry["name"] + ":" + VMCTL.TAGS.image_tag("v1", data["tag"])
        if entry.get("reference") != expected:
            raise ValueError("VM image reference does not match its bundle catalog identity")
        reference_identity(data["repository"], {"reference": entry.get("cache_reference"), "digest": entry.get("cache_digest")})
    expected_runtime = set(RUNTIME_INPUTS) | {RUNTIME_PAYLOAD}
    if len(runtime) != len(expected_runtime) or {entry.get("key") for entry in runtime} != expected_runtime:
        raise ValueError("Bundle requires the complete PXE, CNI and runtime payload catalog")
    profile = data.get("vm_profile", {})
    if not re.fullmatch(r"[0-9a-f]{40}", profile.get("nico_source_revision", "")):
        raise ValueError("VM runtime requires an immutable NICo source revision")
    selections = profile.get("runtime_image_registry", {})
    if set(selections) != set(RUNTIME_INPUTS):
        raise ValueError("VM runtime requires exact raw PXE and CNI registry selections")
    for entry in runtime:
        key = entry["key"]
        if key == RUNTIME_PAYLOAD:
            files = entry.get("files", {})
            if (entry.get("kind") != "directory" or not isinstance(files, dict) or not RUNTIME_FILES.issubset(files)
                    or any(not re.fullmatch(r"[0-9a-f]{64}", digest) for digest in files.values())
                    or any(name not in RUNTIME_FILES and (not name.startswith("boot-artifacts/")
                           or not re.fullmatch(r"[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*", name)
                           or any(part in (".", "..") for part in name.split("/"))) for name in files)):
                raise ValueError("VM runtime payload has no verified files")
            continue
        selection = selections[key]
        if (entry.get("kind") != "container" or entry.get("platform") != "linux/arm64"
                or not re.fullmatch(r"[0-9a-f]{%d}" % RUNTIME_INPUTS[key], entry.get("input_key", ""))
                or selection.get("repository") != data["repository"]
                or not re.fullmatch(r"[a-z0-9][a-z0-9_.-]*", selection.get("path", ""))
                or not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.-]*", selection.get("tag", ""))):
            raise ValueError("VM runtime cache selection has invalid input provenance")
        expected = selection["repository"] + "/" + selection["path"] + ":" + selection["tag"] + "-inputs" + entry["input_key"]
        if entry.get("reference") != expected or len(expected.rsplit(":", 1)[1]) > 128:
            raise ValueError("VM runtime raw selection does not resolve to its recorded artifact")
    if not cache:
        raise ValueError("Bundle requires the provisioned VM image cache catalog")
    for entry in cache:
        key = VMCTL.key_hex(entry.get("input_key", ""))
        expected = data["repository"] + "/vmctl-images:" + VMCTL.TAGS.image_tag("inputs-" + key, data["tag"])
        if entry.get("reference") != expected:
            raise ValueError("VM image cache alias does not match its input identity")
    indexed = {VMCTL.key_hex(entry["input_key"]): entry for entry in cache}
    if len(indexed) != len(cache):
        raise ValueError("VM image cache has duplicate input identities")
    for image in images:
        cached = indexed.get(image["input_key"], {})
        if (cached.get("reference") != image["cache_reference"] or cached.get("digest") != image["cache_digest"]
                or cached.get("vm_hash") != image["vm_hash"]):
            raise ValueError("VM image is missing its verified input-addressed cache artifact")


def manifest_fields(data):
    if data.get("schema_version") not in (1, 2) or data.get("complete") is not True:
        raise ValueError("Bundle is incomplete or has an unsupported schema")
    fields = ["images", "charts", "vmctl"]
    if data["schema_version"] == 2:
        validate_vm_catalog(data)
        fields.extend(("vm_images", "vm_runtime", "vm_image_cache"))
    for field in fields:
        if not data.get(field):
            raise ValueError(f"Bundle has no {field}")
    return fields


def verify_vm_image_cache(registry, repository, entry):
    if "cache_reference" in entry:
        verify_reference(registry, repository, {"reference": entry["cache_reference"], "digest": entry["cache_digest"]})


def validate_publisher(source):
    required = ("src/dante/scripts/publish_dsx_images/main.go", "src/dante/scripts/publish_dsx_charts/main.go",
                "src/dante/scripts/build_dsx_bundle/main.go", "ci/vmctl-artifacts/build-arm64.sh",
                "ci/vmctl-artifacts/prepare-sources.py", "ci/dsx-publication/publisher-capabilities.json")
    for file in required:
        if not (source / file).is_file():
            raise ValueError(f"Selected publisher source does not support the full schema2 bundle: missing {file}")
    capability = json.loads((source / required[-1]).read_text())
    if (capability.get("schema_version") != 1 or 2 not in capability.get("bundle_schema_versions", [])
            or set(capability.get("vm_image_catalog", [])) != VM_IMAGE_NAMES
            or capability.get("runtime_cache_publication") is not True):
        raise ValueError("Selected publisher source does not support the full schema2 VM/runtime bundle")
    if capability.get("native_vm_provisioning") != 1:
        raise ValueError("Selected publisher source lacks native ARM64 VM provisioning; select a newer source_ref")
    for name in ("native-image-recipes.py", "native-image-builder.py", "native-image-container.sh", "native-image.Dockerfile"):
        if not (source / "src/dante/pkg/dsx/nico_vm/assets/adapter" / name).is_file():
            raise ValueError("Selected publisher source lacks native ARM64 VM provisioning: " + name)
    for file, fields in (("src/dante/pkg/dsx/nico_vm/types/image_build.go", ("accelerator", "artifact_cache", "image_builder", "native_builder_image")),
                         ("src/dante/pkg/dsx/imagecache/types/config.go", ("vm_images",))):
        path = source / file
        if not path.is_file() or any('yaml:"' + field not in path.read_text() for field in fields):
            raise ValueError(f"Selected publisher source lacks full bundle build/consumption capabilities: {file}")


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
    vm = single_report(root, "dsx-bundle-images-*/vm-images.json")
    validate_component(vm, expected)
    vm_profile = {"nico_source_revision": vm.get("nico_source_revision", ""),
                  "runtime_image_registry": vm.get("runtime_image_registry", {})}
    vm_data = dict(expected, vm_profile=vm_profile, **{field: vm.get(field, []) for field in ("vm_images", "vm_runtime", "vm_image_cache")})
    validate_vm_catalog(vm_data)
    base_profiles = [profile for profile in images["profiles"] if profile.get("name", profile.get("id")) in ("base", "publication-01")]
    if len(base_profiles) != 1 or base_profiles[0].get("source_revisions", {}).get("nico") != vm_profile["nico_source_revision"]:
        raise ValueError("VM runtime source does not match the base publication profile")
    result = dict(expected, complete=True, images=[], charts=[], vmctl=[], profiles=stable_metadata(images["profiles"]),
                  vm_profile=stable_metadata(vm_profile), vm_images=[], vm_runtime=[], vm_image_cache=[],
                  excluded={"vmctl": [json.loads(item) for item in sorted({json.dumps(item, sort_keys=True)
                                        for report in vmctl_reports for item in report.get("excluded", [])
                                        if not isinstance(item, dict) or item.get("kind") != "provisioned-vm-disks"})],
                            "images": ["generated-pxe"]})
    artifacts = [entry for report in vmctl_reports for entry in report["artifacts"]]
    groups = [("images", images["images"]), ("charts", charts["charts"]), ("vmctl", artifacts),
              *((field, vm_data[field]) for field in ("vm_images", "vm_runtime", "vm_image_cache"))]
    for name, entries in groups:
        if not entries:
            raise ValueError(f"Bundle component has no {name}")
    references = [entry for _, entries in groups for entry in entries]
    references.extend({"reference": image["cache_reference"], "digest": image["cache_digest"]}
                      for image in vm_data["vm_images"])
    resolved = verify_references(registry, expected["repository"], references)
    for name, entries in groups:
        verified = {}
        for item in entries:
            reference, _ = reference_identity(expected["repository"], item)
            entry = stable_metadata(dict(item, reference=reference, digest=resolved[reference]))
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
        if data.get("repository") != args.repository or data.get("tag") != args.tag:
            raise ValueError("Bundle is incomplete or does not match the requested identity")
        references = [entry for field in manifest_fields(data) for entry in data[field]]
        references.extend({"reference": image["cache_reference"], "digest": image["cache_digest"]}
                          for image in data.get("vm_images", []))
        verify_references(registry, args.repository, references)
        write_json(args.output, data)
        return
    expected = identity(args.repository, args.tag, args.source_sha, args.tooling_sha)
    selected = PARTIAL.selection(os.environ.get("DSX_COMPONENTS", "all"))
    partial = selected["components"] != ["all"]
    core = SimpleNamespace(**globals())
    output = Path(args.output)
    if args.command == "reserve":
        source = Path(args.source)
        validate_publisher(source)
        timeout = os.environ.get("DSX_TIMEOUT", "120")
        if not re.fullmatch(r"[1-9][0-9]{0,2}", timeout) or not 1 <= int(timeout) <= 120:
            raise ValueError("timeout_minutes must be an integer from 1 to 120")
        if partial:
            expected = PARTIAL.reserve(core, expected, source, registry, selected,
                                       os.environ.get("DSX_BASE_BUNDLE", "latest"), output)
        write_json(output, expected)
        registry.publish_json(args.repository + "/dsx-bundle-inputs:" + args.tag, output)
        PARTIAL.emit_outputs(selected)
    else:
        # An old successful output must not survive a failed retry.
        write_json(output, dict(expected, complete=False))
        if partial:
            expected = PARTIAL.finalize_identity(core, args.source, expected, selected)
        # Confirm the reservation before advertising a complete bundle.
        with tempfile.TemporaryDirectory() as temporary:
            reservation = Path(temporary) / "inputs.json"
            write_json(reservation, expected)
            registry.publish_json(args.repository + "/dsx-bundle-inputs:" + args.tag, reservation)
            manifest = (PARTIAL.assemble(core, args.source, expected, registry, selected) if partial
                        else assemble(args.source, expected, registry))
            candidate = Path(temporary) / "bundle.json"
            write_json(candidate, manifest)
            digest = registry.publish_json(args.repository + "/dsx-bundles:" + args.tag, candidate)
        write_json(output, manifest)
        print(f"Published complete bundle: {args.repository}/dsx-bundles:{args.tag}@{digest}")


if __name__ == "__main__":
    main()
