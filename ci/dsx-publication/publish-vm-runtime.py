#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify and publish the complete NICo VM disk/runtime portion of an NGC bundle."""
import argparse
import gzip
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import struct
import subprocess
import tarfile

import yaml

SPEC = importlib.util.spec_from_file_location("vm_artifacts", Path(__file__).with_name("vmctl-artifacts.py"))
VMCTL = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(VMCTL)
TAGS = VMCTL.TAGS
DIGEST = VMCTL.DIGEST
VM_IMAGES = {
    "host-blank": "nico-local-dpf/host", "host-os": "nico-local-dpf/host-os",
    "dpu-target": "nico-local-dpf/dpu-target", "dpu-os": "nico-local-dpf/dpu-os",
    "fabric": "nico-local-dpf/fabric:latest", "bmc-arm64": "nico-local/bmc-aarch64",
}
RUNTIME_INPUTS = {"nico-dpf-pxe-static": 32, "nico-dpf-pxe-artifacts": 32, "nico-dpf-ovs-cni": 64}
PAYLOAD_FILES = {
    *("bin/" + name for name in ("bmc-proxy", "dhcp-relay", "registry-proxy", "installer-media", "oci-append")),
    *("boot-artifacts/" + name for name in ("firmware-installer", "host-firmware-installer", "nico-local-tftpd", "dpu-installer-template.img")),
    *("install-images/" + name + "/" + field for name in ("dpu", "host") for field in ("top-hash", "layer-sha256")),
    *("cni/" + name for name in ("cni-image.id", "cni-image.ref", "cni-image.tar.gz")),
}
MEDIA_TYPE = "application/vnd.nvidia.dante.vm-runtime.v1.tar+gzip"


def vm_image_names(architecture="arm64"):
    if architecture not in ("amd64", "arm64"):
        raise ValueError("VM host architecture must be amd64 or arm64")
    names = dict(VM_IMAGES)
    if architecture == "amd64":
        names.pop("bmc-arm64")
        names["bmc-amd64"] = "nico-local/bmc-x86_64"
    return names


def image_architecture(name, host_architecture="arm64"):
    return "arm64" if name in ("dpu-os", "dpu-target") else host_architecture


def image_destination(repository, name, tag, host_architecture="arm64"):
    vm_image_names(host_architecture)
    return repository + "/nico-vm-" + name + ":" + TAGS.image_tag("v2-" + host_architecture, tag)


def write_json(path, value):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, sort_keys=True, indent=2) + "\n")


def tagged(reference, repository):
    pattern = re.escape(repository) + r"/[a-z0-9][a-z0-9_.-]*:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}"
    if not isinstance(reference, str) or not re.fullmatch(pattern, reference):
        raise ValueError("VM publication requires a tagged reference in the selected repository")
    return reference.rsplit(":", 1)


def pinned(reference, digest):
    if not DIGEST.fullmatch(digest):
        raise ValueError("VM publication requires an immutable manifest digest")
    return reference.rsplit(":", 1)[0] + "@" + digest


def inspect_vm(binary, state, reference):
    output = subprocess.run([str(binary), "--state-dir", str(state), "image", "inspect", reference],
                            capture_output=True, check=True).stdout
    return json.loads(output)


def verify_vm(metadata, image):
    if (metadata.get("manifest_digest") != image["digest"] or metadata.get("vm_hash") != image["vm_hash"]
            or {"arm64":"arm64", "aarch64":"arm64", "amd64":"amd64", "x86_64":"amd64"}.get(metadata.get("arch")) != image.get("architecture", "arm64")
            or metadata.get("build_input") != image.get("build_input")):
        raise ValueError("Published VM disk differs from its verified build identity")


class Registry(VMCTL.Registry):
    def manifest(self, reference):
        raw = VMCTL.RETRY.run(["oras", "manifest", "fetch", "--output", "-", "--registry-config", self.authfile, reference],
                             capture_output=True, check=True).stdout
        if "sha256:" + hashlib.sha256(raw).hexdigest() != reference.rsplit("@", 1)[1]:
            raise ValueError("Runtime registry manifest digest mismatch")
        return json.loads(raw)

    def verify_arm64(self, reference, digest):
        return self.verify_platform(reference, digest, "arm64")

    def verify_platform(self, reference, digest, architecture):
        config = json.loads(VMCTL.RETRY.run(["skopeo", "inspect", "--authfile", self.authfile,
                            "--override-os", "linux", "--override-arch", architecture, "--config",
                            "docker://" + pinned(reference, digest)], capture_output=True, check=True).stdout)
        if config.get("os") != "linux" or config.get("architecture") != architecture:
            raise ValueError("VM runtime container does not match its declared platform")

    def publish_payload(self, reference, archive):
        content_digest = "sha256:" + VMCTL.file_digest(archive)
        digest = self.resolve(reference)
        if digest is None:
            VMCTL.RETRY.run(["oras", "push", "--registry-config", self.authfile, "--image-spec", "v1.0",
                            "--artifact-type", MEDIA_TYPE, "--annotation", "org.opencontainers.image.created=1970-01-01T00:00:00Z",
                            reference, archive.name + ":" + MEDIA_TYPE], cwd=archive.parent, check=True)
            digest = self.resolve(reference)
        if digest is None:
            raise ValueError("Runtime payload publication is missing")
        manifest = self.manifest(pinned(reference, digest))
        if [(layer.get("mediaType"), layer.get("digest")) for layer in manifest.get("layers", [])] != [(MEDIA_TYPE, content_digest)]:
            raise ValueError("Runtime payload destination contains different content")
        return digest


def vm_inventory(report, config, repository, tag):
    architecture = config["tasks"].get("build-nico-vm-images", {}).get("architecture", "arm64")
    names = vm_image_names(architecture)
    expected = config["tasks"]["publish-nico-vm-images"]["images"]
    wanted = {item["image"]: item["destination"] for item in expected}
    if len(expected) != 6 or set(wanted) != set(names.values()):
        raise ValueError("VM publication config must select all six exact local image names")
    images = report.get("vm_images", [])
    if len(images) != 6 or {image.get("image") for image in images} != set(wanted):
        raise ValueError("VM publication report must contain all six image outputs")
    by_image = {image["image"]: image for image in images}
    result = []
    for name, local in names.items():
        image = by_image[local]
        destination = image_destination(repository, name, tag, architecture)
        if (image.get("reference") != destination or wanted[local] != destination or image.get("architecture") != image_architecture(name, architecture)
                or not DIGEST.fullmatch(image.get("vm_hash", "")) or not DIGEST.fullmatch(image.get("digest", ""))
                or not DIGEST.fullmatch((image.get("build_input") or {}).get("hash", ""))):
            raise ValueError("VM publication output does not match the selected catalog and bundle")
        result.append({"name": name, **{key: image[key] for key in ("image", "reference", "digest", "vm_hash", "architecture", "build_input")},
                       "input_key": VMCTL.key_hex(image["build_input"]["hash"])})
    return result


def cache_inventory(local_images, images, repository, tag):
    entries = {}
    for image in local_images:
        if not image.get("current") or not image.get("build_input"):
            continue
        key = VMCTL.key_hex(image["build_input"]["hash"])
        if image.get("arch") not in ("aarch64", "arm64", "x86_64", "amd64") or not DIGEST.fullmatch(image.get("hash", "")):
            raise ValueError("Unexpected architecture or identity in the VM build cache")
        entry = {"name": image["tag"], "input_key": key, "vm_hash": image["hash"],
                 "architecture": {"aarch64":"arm64", "arm64":"arm64", "x86_64":"amd64", "amd64":"amd64"}[image["arch"]],
                 "build_input": image["build_input"], "canonical_reference": repository + "/vmctl-images:inputs-" + key,
                 "reference": repository + "/vmctl-images:" + TAGS.image_tag("inputs-" + key, tag)}
        if key in entries and entries[key]["vm_hash"] != entry["vm_hash"]:
            raise ValueError("VM build input identifies multiple local disk outputs")
        entries[key] = entry
    if not entries or any(image["input_key"] not in entries or entries[image["input_key"]]["vm_hash"] != image["vm_hash"] for image in images):
        raise ValueError("Published VM images are missing their complete local build cache identities")
    return sorted(entries.values(), key=lambda entry: entry["input_key"])


def runtime_inventory(refs, repository, tag, architecture="arm64"):
    vm_image_names(architecture)
    if set(refs or {}) != set(RUNTIME_INPUTS):
        raise ValueError("Runtime build must report both PXE outputs and the CNI image")
    result, selections = [], {}
    for key, width in RUNTIME_INPUTS.items():
        reference = refs[key]
        path, original = tagged(reference, repository)
        match = re.fullmatch(r"(.+)-inputs([0-9a-f]{%d})" % width, original)
        if not match:
            raise ValueError("Runtime image does not retain its source input digest")
        raw, input_key = match.groups()
        raw_alias = TAGS.image_tag(raw, tag, limit=128 - 7 - width)
        selections[key] = {"repository": repository, "path": path.removeprefix(repository + "/"), "tag": raw_alias}
        result.append({"key": key, "kind": "container", "platform": "linux/" + ("arm64" if key == "nico-dpf-ovs-cni" else architecture), "input_key": input_key,
                       "canonical_reference": reference, "reference": path + ":" + raw_alias + "-inputs" + input_key,
                       "publication_reference": path + ":" + TAGS.image_tag(original, tag)})
    return result, selections


def owned_runtime(working, receipt, run_dir):
    working, run_dir = Path(working), Path(run_dir).resolve()
    if not working.is_absolute() or working.is_symlink() or not working.resolve().is_relative_to(run_dir):
        raise ValueError("Runtime build must belong to this publication workspace")
    runtime, cache = working / "dpf/runtime", working / "dpf/cache"
    for directory in (working / "dpf", runtime, cache):
        if directory.is_symlink() or not directory.is_dir():
            raise ValueError("Runtime ownership directories must be real directories")
    for directory in (runtime, cache):
        marker = directory / ".dante-owned"
        if marker.is_symlink() or not marker.is_file() or marker.read_text().strip() != str(directory):
            raise ValueError("Runtime build ownership marker is invalid")
    if Path(receipt) != runtime / "runtime-artifacts.json" or Path(receipt).is_symlink():
        raise ValueError("Runtime receipt is not the expected owned build receipt")
    return runtime, cache


def payload_sources(runtime, cache):
    receipt = json.loads((runtime / "runtime-artifacts.json").read_text())
    if receipt.get("version") != "v1" or not isinstance(receipt.get("sha256"), dict):
        raise ValueError("Runtime build receipt is incomplete")
    names = set(PAYLOAD_FILES)
    names.update(name for name in receipt["sha256"] if name.startswith("boot-artifacts/"))
    names.update(str(path.relative_to(runtime)) for path in (runtime / "boot-artifacts").rglob("*") if path.is_file())
    sources = {}
    for name in sorted(names):
        if not re.fullmatch(r"[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*", name) or any(part in (".", "..") for part in name.split("/")):
            raise ValueError("Unexpected runtime payload name")
        category, relative = name.split("/", 1)
        link = runtime / category
        target = link.resolve()
        expected_parent = cache / "artifacts"
        if (not link.is_symlink() or target.parent.parent != expected_parent
                or target.name != category or not VMCTL.HEX.fullmatch(target.parent.name)):
            raise ValueError("Runtime payload does not use the owned artifact cache")
        for path in (expected_parent, target.parent, target, *(target / Path(*Path(relative).parts[:i]) for i in range(1, len(Path(relative).parts) + 1))):
            if path.is_symlink():
                raise ValueError("Runtime payload contains an unexpected symlink")
        path = target / relative
        if not path.is_file() or path.stat().st_size == 0:
            raise ValueError("Runtime payload is missing a required file: " + name)
        digest = VMCTL.file_digest(path)
        if receipt["sha256"].get(name) != digest:
            raise ValueError("Runtime payload changed after build verification: " + name)
        sources[name] = path
    return sources


def package_payload(sources, metadata, directory):
    directory.mkdir(parents=True, exist_ok=True)
    description = directory / "runtime-inputs.json"
    write_json(description, metadata)
    sources = dict(sources, **{"runtime-inputs.json": description})
    files = {name: VMCTL.file_digest(path) for name, path in sorted(sources.items())}
    archive = directory / "runtime.tar.gz"
    with archive.open("wb") as output, gzip.GzipFile(filename="", mode="wb", fileobj=output, mtime=0, compresslevel=1) as zipped, tarfile.open(fileobj=zipped, mode="w|") as tar:
        for name, path in sorted(sources.items()):
            info = tar.gettarinfo(str(path), arcname=name)
            info.uid = info.gid = info.mtime = 0
            info.uname = info.gname = ""
            info.pax_headers = {}
            info.mode = 0o755 if path.stat().st_mode & 0o111 else 0o644
            with path.open("rb") as stream:
                tar.addfile(info, stream)
    return archive, files


def verify_payload_architecture(sources, architecture):
    """Check executable contents before assigning the runtime's host platform."""
    vm_image_names(architecture)
    host = {name for name in PAYLOAD_FILES if name.startswith("bin/")} | {"boot-artifacts/nico-local-tftpd"}
    guest = {"boot-artifacts/firmware-installer", "boot-artifacts/host-firmware-installer"}
    for name in sorted(host | guest):
        expected = 183 if name in guest or architecture == "arm64" else 62
        with sources[name].open("rb") as stream:
            header = stream.read(20)
        if len(header) != 20 or header[:6] != b"\x7fELF\x02\x01" or struct.unpack_from("<H", header, 18)[0] != expected:
            raise ValueError("Runtime executable has the wrong host or DPU architecture: " + name)


def canonical_payload_metadata(source, revision, images, runtime, architecture="arm64"):
    """Portable bytes describe immutable inputs, independently of bundle tags."""
    disks = []
    for entry in images:
        disks.append({key: entry[key] for key in ("name", "image", "vm_hash", "architecture", "build_input", "input_key")}
                     | {"reference": pinned(entry["reference"], entry["digest"]),
                        "cache_reference": pinned(entry["cache_reference"], entry["cache_digest"])})
    containers = [{key: entry[key] for key in ("key", "kind", "platform", "input_key")}
                  | {"reference": pinned(entry["canonical_reference"], entry["digest"])} for entry in runtime]
    return {"schema_version": 3, "host_architecture": architecture, "publisher_commit": source["publisher_commit"], "nico_source_revision": revision,
            "vm_images": disks, "vm_runtime": containers}


def publish(root, repository, tag, authfile):
    root = Path(root).resolve()
    VMCTL.validate(repository, tag)
    source = json.loads((root / "reports/source.json").read_text())
    report = json.loads((root / "reports/build-bundle.json").read_text())
    config = yaml.safe_load((root / "bundle.yaml").read_text())
    if (source.get("bundle_tag") != tag or not re.fullmatch(r"[0-9a-f]{40}", source.get("publisher_commit", ""))
            or report.get("report_version") != 2 or report.get("complete") is not True or report.get("planned") is not False or report.get("error")
            or config["global"]["image_registry"].get("repository") != repository
            or config["global"]["image_registry"].get("artifact_publish") is not True
            or config["global"]["image_registry"].get("artifact_tag")
            or report.get("nico_source_revision") != config["tasks"]["build-nico-vm-images"]["image_tag"]
            or not re.fullmatch(r"[0-9a-f]{40}", report.get("nico_source_revision", ""))):
        raise ValueError("VM runtime publication requires a completed build for this exact source and bundle")
    architecture = config["tasks"]["build-nico-vm-images"].get("architecture", "arm64")
    images = vm_inventory(report, config, repository, tag)
    runtime_report = report.get("runtime", {})
    if runtime_report.get("complete") is not True:
        raise ValueError("VM runtime build is incomplete")
    runtime_entries, selections = runtime_inventory(runtime_report.get("cache_images"), repository, tag, architecture)
    runtime, cache = owned_runtime(runtime_report["working_directory"], runtime_report["receipt_path"], root)
    sources = payload_sources(runtime, cache)
    verify_payload_architecture(sources, architecture)
    binary, state = root / "bin/vm", Path(report["image_state_directory"])
    if not state.is_absolute() or state.is_symlink() or not state.resolve().is_relative_to(root):
        raise ValueError("VM state must belong to this publication workspace")
    local = json.loads(subprocess.run([str(binary), "--state-dir", str(state), "image", "list", "--json"], capture_output=True, check=True).stdout)
    cache_entries = cache_inventory(local, images, repository, tag)
    registry = Registry(authfile)
    for image in images:
        if registry.resolve(image["reference"]) != image["digest"]:
            raise ValueError("Published VM image changed after its build report")
        verify_vm(inspect_vm(binary, state, pinned(image["reference"], image["digest"])), image)
    for entry in cache_entries:
        digest = registry.resolve(entry["canonical_reference"])
        if not digest:
            raise ValueError("VM builder did not publish a required image cache parent")
        verify_vm(inspect_vm(binary, state, pinned(entry["canonical_reference"], digest)), dict(entry, digest=digest))
        entry.update(registry.alias(dict(entry, expected_digest=digest)))
    cache_by_key = {entry["input_key"]: entry for entry in cache_entries}
    for image in images:
        entry = cache_by_key[image["input_key"]]
        image.update(cache_reference=entry["reference"], cache_digest=entry["digest"])
    for entry in runtime_entries:
        digest = registry.resolve(entry["canonical_reference"])
        if not digest:
            raise ValueError("VM builder did not publish a required runtime container")
        if entry["platform"] == "linux/arm64":
            registry.verify_arm64(entry["canonical_reference"], digest)
        else:
            registry.verify_platform(entry["canonical_reference"], digest, "amd64")
        result = registry.alias(dict(entry, expected_digest=digest))
        if entry["publication_reference"] != entry["reference"]:
            registry.alias(dict(entry, reference=entry["publication_reference"], expected_digest=result["digest"]))
        entry.update(result)
    metadata = canonical_payload_metadata(source, report["nico_source_revision"], images, runtime_entries, architecture)
    archive, files = package_payload(sources, metadata, root / "build/runtime-payload")
    content_key = VMCTL.file_digest(archive)
    canonical = repository + "/nico-vm-runtime:inputs-" + content_key
    reference = repository + "/nico-vm-runtime:" + TAGS.image_tag("inputs-" + content_key, tag)
    payload_digest = registry.publish_payload(canonical, archive)
    registry.alias({"canonical_reference": canonical, "reference": reference, "expected_digest": payload_digest})
    runtime_entries.append({"key": "nico-vm-runtime-payload", "kind": "directory", "platform": "linux/" + architecture, "reference": reference,
                            "canonical_reference": canonical, "input_key": content_key,
                            "digest": payload_digest, "files": files})
    result = {"version": 1, "complete": True, "host_architecture": architecture, "publisher_commit": source["publisher_commit"], "repository": repository,
              "bundle_tag": tag, "nico_source_revision": report["nico_source_revision"], "runtime_image_registry": selections,
              "vm_images": images, "vm_runtime": runtime_entries, "vm_image_cache": cache_entries}
    write_json(root / "reports/vm-images.json", result)
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for field in ("root", "repository", "tag", "authfile"):
        parser.add_argument(field)
    publish(**vars(parser.parse_args()))
