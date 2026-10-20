#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Reuse an input-verified complete VM component using registry manifests only.

Exit 3 means a confirmed cache miss. Invalid metadata and registry failures are
fatal, so authentication or transient errors can never start an expensive build.
"""
import argparse
import copy
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import urllib.parse
import urllib.request

import yaml


def module(name, filename):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(filename))
    result = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


R = module("component_runtime", "publish-vm-runtime.py")
B = module("component_bundle", "bundle.py")
P = module("component_prepare", "prepare-bundle.py")
MEDIA = "application/vnd.nvidia.dante.vm-component.v1+json"
SCHEMA = "dante.vm-component-cache/v1"
FIELDS = ("vm_images", "vm_runtime", "vm_image_cache")
MAX_JSON = 16 * 1024 * 1024


def encoded(value):
    return (json.dumps(value, sort_keys=True, separators=(",", ":")) + "\n").encode()


def sha(value):
    return hashlib.sha256(value).hexdigest()


def pinned(reference, digest):
    return reference.split("@", 1)[0].rsplit(":", 1)[0] + "@" + digest


def command(*args, cwd=None, timeout=30):
    return subprocess.run(args, cwd=cwd, check=True, capture_output=True, text=True, timeout=timeout).stdout.strip()


def tree_digest(root):
    return sha(encoded({str(path.relative_to(root)): R.VMCTL.file_digest(path)
                        for path in sorted(root.rglob("*")) if path.is_file()}))


def go_fingerprint(directory, selectors, cache):
    # Query the module exactly as its build does. In particular, helper modules
    # inherit GOTOOLCHAIN; a nested go directive may select another compiler.
    env = json.loads(command("env", "GOWORK=off", *selectors, "go", "env", "-json",
                             "GOROOT", "GOTOOLDIR", "GOVERSION", "GOTOOLCHAIN", "GOAMD64", "GOARM64",
                             "GOEXPERIMENT", "GOFLAGS", "CGO_ENABLED", "CGO_CFLAGS", "CGO_CPPFLAGS",
                             "CGO_CXXFLAGS", "CGO_LDFLAGS", cwd=directory, timeout=300))
    goroot, tools = Path(env.pop("GOROOT")), Path(env.pop("GOTOOLDIR"))
    key = (goroot, tools)
    if key not in cache:
        cache[key] = {"stdlib": tree_digest(goroot / "src"),
                      "tools": {name: R.VMCTL.file_digest(path) for name, path in
                                (("go", goroot / "bin/go"), ("compile", tools / "compile"), ("link", tools / "link"))}}
    return {"environment": {name: sha(value.encode()) for name, value in env.items()}, **cache[key]}


def helper_go_fingerprints(source, cache, architecture="arm64"):
    reference = source / "src/dante/pkg/dsx/nico_vm/assets/reference"
    manifest = json.loads((reference / "manifest.json").read_text())
    modules = {}
    with tempfile.TemporaryDirectory(prefix="dante-helper-toolchains-") as temporary:
        root = Path(temporary)
        for entry in manifest["files"]:
            path, storage = Path(entry["path"]), Path(entry["storage"])
            if path.name not in ("go.mod", "go.sum"):
                continue
            if (path.is_absolute() or storage.is_absolute() or ".." in path.parts or ".." in storage.parts
                    or not (reference / storage).resolve().is_relative_to(reference.resolve())):
                raise ValueError("Helper module inventory escapes its verified source")
            data = (reference / storage).read_bytes()
            if sha(data) != entry["sha256"]:
                raise ValueError("Helper module differs from its verified source inventory")
            target = root / path
            target.parent.mkdir(parents=True, exist_ok=True)
            if path.name == "go.mod":
                # Match configure_device_modules and prepare-sources.py.
                data = data.replace(b"github.com/nvidia-dev/vmctl", b"github.com/nvidia/dante/src/vm")
                modules[path.parent.as_posix()] = target.parent
            target.write_bytes(data)
        if not {".", "devices/mlx5"}.issubset(modules):
            raise ValueError("Required helper Go module identities are missing")
        # Only go env runs here: no dependency listing/build and no writes to
        # the selected checkout. Go may fetch the selected toolchain itself.
        return {name: go_fingerprint(directory, ["GOOS=linux", "GOARCH=" + architecture,
                                                 "CGO_ENABLED=" + ("0" if name == "." else "1"),
                                                 "GOFLAGS=-buildvcs=false"], cache)
                for name, directory in sorted(modules.items())}


def toolchain(source, architecture="arm64"):
    actual = {"aarch64":"arm64", "arm64":"arm64", "x86_64":"amd64", "amd64":"amd64"}.get(command("uname", "-m"))
    if command("uname", "-s") != "Linux" or actual != architecture:
        raise ValueError("VM component reuse requires the matching native Linux publication host")
    result = {}
    for name, args in (("packer", ("version",)), ("qemu-img", ("--version",)),
                       ("qemu-system-aarch64", ("--version",)), ("aarch64-linux-gnu-gcc", ("--version",))):
        path = Path(shutil.which(name) or name).resolve(strict=True)
        result[name] = {"version": command(str(path), *args), "sha256": R.VMCTL.file_digest(path)}
    # vmctl's bootstrap explicitly pins its compiler. Dante and the embedded
    # helper modules inherit the real ambient selection used by their builds.
    result["go"] = {}
    go_cache = {}
    for name in ("vm", "dante"):
        directory = source / "src" / name
        versions = re.findall(r"(?m)^toolchain (go[0-9.]+)$", (directory / "go.mod").read_text())
        if len(versions) != 1:
            raise ValueError("VM component requires explicit source Go toolchain pins")
        selectors = ["GOTOOLCHAIN=" + versions[0], "CGO_ENABLED=1", "GOOS=linux", "GOARCH=" + architecture] if name == "vm" else []
        result["go"][name] = go_fingerprint(directory, selectors, go_cache)
    result["helper_go"] = helper_go_fingerprints(source, go_cache, architecture)
    if architecture == "amd64":
        result["helper_go_arm64"] = helper_go_fingerprints(source, go_cache, "arm64")
        for name in ("qemu-system-x86_64", "x86_64-linux-gnu-gcc"):
            path = Path(shutil.which(name) or name).resolve(strict=True)
            result[name] = {"version": command(str(path), "--version"), "sha256": R.VMCTL.file_digest(path)}
    libc = Path(command("aarch64-linux-gnu-gcc", "-print-file-name=libc.so.6"))
    result["target_libc"] = R.VMCTL.file_digest(libc.resolve(strict=True))
    firmware = ["/usr/share/qemu-efi-aarch64/QEMU_EFI.fd", "/usr/share/AAVMF/AAVMF_CODE.fd", "/usr/share/AAVMF/AAVMF_VARS.fd"]
    if architecture == "amd64": firmware.append("/usr/share/ovmf/OVMF.fd")
    result["firmware"] = {name: R.VMCTL.file_digest(Path(name)) for name in firmware}
    # No caller-provided Packer variables are part of this closed publication
    # profile. Reject overrides rather than silently omit a relevant input.
    if any(name.startswith("PKR_VAR_") for name in os.environ):
        raise ValueError("Whole VM component reuse does not accept ambient PKR_VAR overrides")
    if os.environ.get("DANTE_VM_HELPER_CGO", "0") != "0":
        raise ValueError("Whole VM component reuse requires the standard CGO-disabled helper profile")
    result["selectors"] = {name: os.environ.get(name, "") for name in
                           ("GOARM64", "GOAMD64", "GOEXPERIMENT", "DPU_CC", "DANTE_VM_HELPER_CGO")}
    if result["selectors"]["DPU_CC"] not in ("", "aarch64-linux-gnu-gcc"):
        raise ValueError("Whole VM component reuse requires the standard ARM64 backend compiler")
    return result


def checksum_body(url):
    parsed = urllib.parse.urlsplit(url)
    if (parsed.scheme != "https" or parsed.hostname != "cloud-images.ubuntu.com" or parsed.port
            or parsed.username or parsed.password or parsed.query or parsed.fragment):
        raise ValueError("Cloud checksum must be an HTTPS Ubuntu checksum manifest")
    with urllib.request.urlopen(url, timeout=30) as response:
        if response.url != url:
            raise ValueError("Cloud checksum redirects are not accepted for component reuse")
        value = response.read(1024 * 1024 + 1)
    if not value or len(value) > 1024 * 1024:
        raise ValueError("Cloud checksum manifest is empty or oversized")
    return value


def cloud_inputs(source, architecture="arm64", snapshot=None):
    result = {}
    root = source / "src/dante/pkg/dsx/nico_vm/assets/reference/library/roots"
    versions = ("24.04", "26.04") if architecture == "arm64" else ("26.04",)
    if snapshot is not None and (not isinstance(snapshot, dict) or set(snapshot) != set(versions)):
        raise ValueError("Saved VM cloud inputs do not match the selected recipes")
    for version in versions:
        text = (root / f"ubuntu-{version}-{architecture}/build/Image.pkr.hcl").read_text()
        values = {}
        for name in ("ubuntu_image_url", "ubuntu_image_checksum"):
            matches = re.findall(r'variable\s+"' + name + r'"\s*\{[^}]*?default\s*=\s*"([^"\n]+)"', text)
            if len(matches) != 1:
                raise ValueError("Cloud recipe must retain one reviewed explicit default: " + name)
            values[name] = matches[0]
        checksum = values["ubuntu_image_checksum"]
        if not checksum.startswith("file:"):
            raise ValueError("Cloud recipe must use its reviewed checksum manifest")
        if snapshot is not None:
            entry = snapshot[version]
            if (not isinstance(entry, dict) or set(entry) != set(values) | {"manifest_sha256", "image_sha256"}
                    or any(entry.get(name) != value for name, value in values.items())
                    or any(not isinstance(entry.get(name), str) or not re.fullmatch(r"[0-9a-f]{64}", entry[name])
                           for name in ("manifest_sha256", "image_sha256"))):
                raise ValueError("Saved VM cloud inputs are malformed or differ from the selected recipes")
            result[version] = copy.deepcopy(entry)
            continue
        body = checksum_body(checksum[5:])
        filename = urllib.parse.urlsplit(values["ubuntu_image_url"]).path.rsplit("/", 1)[-1]
        matches = re.findall(rb"(?m)^([0-9a-fA-F]{64})\s+\*?" + re.escape(filename.encode()) + rb"\s*$", body)
        if len(matches) != 1:
            raise ValueError("Cloud checksum manifest must identify exactly one selected disk")
        result[version] = {**values, "manifest_sha256": sha(body), "image_sha256": matches[0].decode().lower()}
    return result


def input_identity(source, root, repository, tag, cloud_snapshot=None):
    source, root = Path(source).resolve(), Path(root).resolve()
    R.VMCTL.validate(repository, tag)
    metadata = json.loads((root / "reports/source.json").read_text())
    commit = command("git", "rev-parse", "HEAD", cwd=source)
    if (metadata.get("publisher_commit") != commit or metadata.get("bundle_tag") != tag
            or not re.fullmatch(r"[0-9a-f]{40}", commit)
            or command("git", "status", "--porcelain", "--untracked-files=no", cwd=source)):
        raise ValueError("VM component requires the clean exact publisher checkout")
    config = yaml.safe_load((root / "bundle.yaml").read_text())
    tasks = config["tasks"]
    image = tasks["build-nico-vm-images"]
    architecture = image.get("architecture", "arm64")
    R.vm_image_names(architecture)
    if (image.get("image_builder") != "native" or not re.fullmatch(r"[^@]+@sha256:[0-9a-f]{64}", image.get("native_builder_image", ""))
            or config["workflows"]["build-bundle"] != ["build-nico-vm-images", "build-nico-vm-runtime", "publish-nico-vm-images"]):
        raise ValueError("VM component reuse requires the canonical native publication profile")
    revision = image["image_tag"]
    profile = P.published_profile(root, repository, tag, revision)
    selected_entries = {entry["key"]: entry for entry in profile["images"]}
    if len(selected_entries) != len(profile["images"]):
        raise ValueError("VM component container profile has duplicate input keys")
    if architecture == "amd64":
        guest_profile = P.published_profile(root, repository, tag, revision, os.environ["DSX_ARM_IMAGES_REPORT"])
        for key in ("nico-dpf-build-artifacts", "nico-dpf-ovs-cni"):
            entries = [entry for entry in guest_profile["images"] if entry.get("key") == key]
            if len(entries) != 1:
                raise ValueError("AMD64 VM component requires one verified ARM guest input: " + key)
            selected_entries[key] = entries[0]
    bindings = []
    for entry in selected_entries.values():
        R.tagged(entry["canonical_reference"], repository)
        if not R.DIGEST.fullmatch(entry.get("digest", "")):
            raise ValueError("VM component container input lacks an immutable digest")
        bindings.append({key: entry.get(key, "") for key in ("key", "canonical_reference", "digest", "platform")})
    if len({entry["key"] for entry in bindings}) != len(bindings):
        raise ValueError("VM component container profile has duplicate input keys")
    # Execution directories and output tags do not change build contents.
    normalized = json.loads(json.dumps({name: tasks[name] for name in
                                        ("build-nico-vm-images", "build-nico-vm-runtime")}).replace(str(root), "${RUN}"))
    registry = copy.deepcopy(config["global"]["image_registry"])
    registry.pop("images", None)
    registry.pop("artifact_tag", None)
    publication = yaml.safe_load((root / "dante.yaml").read_text())
    nico_source = publication["tasks"]["publish-dsx-images"]["sources"]["nico"]
    scripts = Path(__file__).resolve().parent
    return {"schema": SCHEMA, "publisher_commit": commit, "repository": repository,
            "tooling_commit": command("git", "rev-parse", "HEAD", cwd=scripts),
            "tooling_files": {path.name: R.VMCTL.file_digest(path) for path in sorted(scripts.iterdir())
                              if path.suffix in (".py", ".sh", ".json") and path.is_file()},
            "source": nico_source, "tasks": normalized, "registry": registry,
            "vmctl_binary": R.VMCTL.file_digest(root / "bin/vm"),
            "host_architecture": architecture, "catalog": R.vm_image_names(architecture), "containers": sorted(bindings, key=lambda entry: entry["key"]),
            "toolchain": toolchain(source, architecture), "cloud": cloud_inputs(source, architecture, cloud_snapshot)}


def validate_report(report):
    if report.get("complete") is not True or report.get("version") != 1:
        raise ValueError("VM component report is incomplete or unsupported")
    B.validate_vm_catalog(dict(report, tag=report["bundle_tag"], vm_profile={key: report[key] for key in
                            ("nico_source_revision", "runtime_image_registry")}, host_architecture=report.get("host_architecture", "arm64")))


def canonical_report(report):
    validate_report(report)
    result = {key: copy.deepcopy(report[key]) for key in ("publisher_commit", "repository", "nico_source_revision")}
    result["host_architecture"] = report.get("host_architecture", "arm64")
    result["vm_images"] = [{**{key: entry[key] for key in
                              ("name", "image", "digest", "vm_hash", "architecture", "build_input", "input_key", "cache_digest")},
                             "reference": pinned(entry["reference"], entry["digest"]),
                             "cache_reference": pinned(entry["cache_reference"], entry["cache_digest"])} for entry in report["vm_images"]]
    result["vm_image_cache"] = [{**{key: entry[key] for key in
                                   ("name", "input_key", "vm_hash", "build_input", "digest", "canonical_reference")},
                                  "reference": entry["canonical_reference"], "architecture": entry.get("architecture", "arm64")} for entry in report["vm_image_cache"]]
    for entry in result["vm_image_cache"]:
        if (entry["canonical_reference"] != result["repository"] + "/vmctl-images:inputs-" + entry["input_key"]
                or entry["input_key"] != R.VMCTL.key_hex(entry["build_input"]["hash"])
                or not R.DIGEST.fullmatch(entry["vm_hash"])):
            raise ValueError("VM cache parent does not match its canonical input identity")
    result["vm_runtime"] = []
    for entry in report["vm_runtime"]:
        fields = ("key", "kind", "platform", "input_key", "digest", "canonical_reference")
        value = {key: entry[key] for key in fields}
        value["reference"] = value["canonical_reference"]
        if entry["kind"] == "directory":
            if not re.fullmatch(r"[0-9a-f]{64}", entry["input_key"]):
                raise ValueError("Reusable VM payload must have a canonical content identity")
            value["files"] = entry["files"]
        result["vm_runtime"].append(value)
    for field in FIELDS:
        result[field].sort(key=lambda entry: entry.get("input_key", "") + entry.get("key", entry.get("name", "")))
    return result


def project(canonical, tag):
    result = copy.deepcopy(canonical)
    repository = result["repository"]
    result.update(version=1, complete=True, bundle_tag=tag)
    caches = {}
    for entry in result["vm_image_cache"]:
        entry["reference"] = repository + "/vmctl-images:" + R.TAGS.image_tag("inputs-" + entry["input_key"], tag)
        caches[entry["input_key"]] = entry
    for entry in result["vm_images"]:
        entry["reference"] = R.image_destination(repository, entry["name"], tag, result.get("host_architecture", "arm64"))
        entry["cache_reference"] = caches[entry["input_key"]]["reference"]
    refs = {entry["key"]: entry["canonical_reference"] for entry in result["vm_runtime"] if entry["kind"] == "container"}
    runtime, selections = R.runtime_inventory(refs, repository, tag, result.get("host_architecture", "arm64"))
    by_key = {entry["key"]: entry for entry in runtime}
    for entry in result["vm_runtime"]:
        if entry["kind"] == "container":
            entry.update(by_key[entry["key"]])
        else:
            expected = repository + "/nico-vm-runtime:inputs-" + entry["input_key"]
            if entry["canonical_reference"] != expected:
                raise ValueError("Reusable payload reference differs from its content identity")
            entry["reference"] = repository + "/nico-vm-runtime:" + R.TAGS.image_tag("inputs-" + entry["input_key"], tag)
    result["runtime_image_registry"] = selections
    validate_report(result)
    return result


class Registry(R.Registry):
    def blob_json(self, reference, descriptor, maximum=MAX_JSON):
        if (not R.DIGEST.fullmatch(descriptor.get("digest", "")) or not isinstance(descriptor.get("size"), int)
                or not 0 < descriptor["size"] <= maximum):
            raise ValueError("VM component JSON descriptor is missing or oversized")
        # Check the declared size before download and actual bytes afterwards.
        blob = R.VMCTL.RETRY.run(["oras", "blob", "fetch", "--output", "-", "--registry-config", self.authfile,
                                 reference.split("@", 1)[0] + "@" + descriptor["digest"]], capture_output=True, check=True).stdout
        if len(blob) != descriptor["size"] or "sha256:" + sha(blob) != descriptor["digest"]:
            raise ValueError("VM component JSON blob digest or size mismatch")
        return json.loads(blob)

    def read(self, reference):
        digest = self.resolve(reference)
        if digest is None:
            return None
        manifest = self.manifest(pinned(reference, digest))
        layers = manifest.get("layers", [])
        if len(layers) != 1 or layers[0].get("mediaType") != MEDIA:
            raise ValueError("VM component cache has an unsupported artifact descriptor")
        value = self.blob_json(pinned(reference, digest), layers[0])
        if not isinstance(value, dict) or not value:
            raise ValueError("VM component cache JSON must be a nonempty object")
        return value

    def store(self, reference, value):
        existing = self.read(reference)
        if existing is not None:
            if existing != value:
                raise ValueError("VM component cache already contains different verified content")
            return
        with tempfile.TemporaryDirectory(prefix="dante-vm-component-") as directory:
            path = Path(directory) / "component.json"
            path.write_bytes(encoded(value))
            R.VMCTL.RETRY.run(["oras", "push", "--registry-config", self.authfile, "--image-spec", "v1.0",
                              "--artifact-type", MEDIA, "--annotation", "org.opencontainers.image.created=1970-01-01T00:00:00Z",
                              reference, path.name + ":" + MEDIA], cwd=directory, check=True)
        if self.read(reference) != value:
            raise ValueError("Published VM component cache failed verification")

    def verify_entry(self, entry):
        reference = entry.get("canonical_reference", entry["reference"])
        reference = pinned(reference, entry["digest"])
        digest = self.resolve(reference)
        if digest is None:
            return False
        if digest != entry["digest"]:
            raise ValueError("Cached VM component artifact digest changed")
        manifest = self.manifest(reference)
        if entry.get("kind") == "directory":
            if [(layer.get("mediaType"), layer.get("digest")) for layer in manifest.get("layers", [])] != [(R.MEDIA_TYPE, "sha256:" + entry["input_key"])]:
                raise ValueError("Cached VM runtime payload no longer matches its canonical content")
        elif entry.get("kind") == "container":
            self.verify_platform(reference.split("@", 1)[0] + ":unused", digest, entry["platform"].removeprefix("linux/"))
        else:
            config = self.blob_json(reference, manifest.get("config", {}), 1024 * 1024)
            labels = config.get("config", {}).get("Labels", {})
            # vmctl disk configs retain machine names; publication reports use
            # OCI architecture names. Runnable container checks remain strict.
            architecture = config.get("architecture")
            architecture = {"aarch64": "arm64", "x86_64": "amd64"}.get(architecture, architecture)
            if (architecture != entry.get("architecture", "arm64") or config.get("os") != "linux"
                    or labels.get("io.vm.image.schema") != "vm.image/registry/v3"
                    or labels.get("io.vm.image.hash") != entry["vm_hash"]
                    or json.loads(labels.get("io.vm.image.build-input", "null")) != entry["build_input"]):
                raise ValueError("Cached VM image config differs from its build provenance")
        return True


def cache_value(inputs, report):
    # vmctl hashes each actual cloud checksum body into its build-input
    # arguments before and after provisioning. Bind our cheap lookup to those
    # exact arguments, not merely to a checksum fetched before the long build.
    arguments = {argument["hash"] for entry in report["vm_image_cache"]
                 for argument in entry["build_input"].get("manifest", {}).get("arguments", [])
                 if argument["name"].startswith("vm_cache_remote_input_")}
    for cloud in inputs["cloud"].values():
        value = cloud["ubuntu_image_checksum"].removeprefix("file:") + "\nsha256:" + cloud["manifest_sha256"]
        if "sha256:" + sha(value.encode()) not in arguments:
            raise ValueError("Built VM cache does not prove the selected cloud checksum inputs")
    return {"schema": SCHEMA, "input_key": sha(encoded(inputs)), "inputs": inputs, "component": canonical_report(report)}


def run(action, source, root, repository, tag, authfile):
    root = Path(root).resolve()
    state = root / "reports/vm-component-inputs.json"
    saved = None
    if action == "store":
        try:
            saved = json.loads(state.read_text())
        except (OSError, ValueError) as error:
            raise ValueError("Saved VM component inputs are missing or malformed") from error
        if not isinstance(saved, dict) or not isinstance(saved.get("cloud"), dict) or not saved["cloud"]:
            raise ValueError("Saved VM component inputs are missing or malformed")
        # Release URLs may advance during a long build. Revalidate every stable
        # input, then require cache_value to prove the saved cloud snapshot was
        # actually consumed by the published disks.
        inputs = input_identity(source, root, repository, tag, cloud_snapshot=saved["cloud"])
    else:
        inputs = input_identity(source, root, repository, tag)
    key = sha(encoded(inputs))
    reference = repository + "/dsx-vm-component:inputs-" + key
    registry = Registry(authfile)
    if action == "store":
        if saved != inputs:
            raise ValueError("VM component inputs changed while the build was running")
        report = json.loads((root / "reports/vm-images.json").read_text())
        if (report.get("publisher_commit") != inputs["publisher_commit"] or report.get("repository") != repository
                or report.get("bundle_tag") != tag or report.get("nico_source_revision") != inputs["source"]["revision"]
                or report.get("host_architecture", "arm64") != inputs.get("host_architecture", "arm64")):
            raise ValueError("VM component report belongs to different source inputs")
        registry.store(reference, cache_value(inputs, report))
        return 0
    R.write_json(state, inputs)
    cached = registry.read(reference)
    if cached is None:
        print("No complete VM component cache exists for these exact inputs; building normally.")
        return 3
    if (not isinstance(cached, dict) or cached.get("schema") != SCHEMA or cached.get("input_key") != key
            or cached.get("inputs") != inputs):
        raise ValueError("VM component cache has different or malformed input provenance")
    canonical = cached["component"]
    if (canonical.get("publisher_commit") != inputs["publisher_commit"] or canonical.get("repository") != repository
            or canonical.get("nico_source_revision") != inputs["source"]["revision"]
            or canonical.get("host_architecture", "arm64") != inputs.get("host_architecture", "arm64")):
        raise ValueError("Cached VM component belongs to different publisher inputs")
    report = project(canonical, tag)
    if cache_value(inputs, report)["component"] != canonical:
        raise ValueError("Cached VM component contains unsupported or inconsistent metadata")
    # All source artifacts are verified before any alias is created. No disk or
    # runtime payload layers are downloaded; only manifests and small configs.
    for field in FIELDS:
        for entry in canonical[field]:
            if not registry.verify_entry(entry):
                print("A required VM component artifact is missing; building normally.")
                return 3
    for field in FIELDS:
        sources = {entry.get("key", entry.get("name")) if field != "vm_image_cache" else entry["input_key"]: entry for entry in canonical[field]}
        for entry in report[field]:
            original = sources[entry.get("key", entry.get("name")) if field != "vm_image_cache" else entry["input_key"]]
            args = {"canonical_reference": pinned(original["reference"], original["digest"]),
                    "reference": entry["reference"], "expected_digest": entry["digest"]}
            registry.alias(args)
            if entry.get("publication_reference", entry["reference"]) != entry["reference"]:
                registry.alias(dict(args, reference=entry["publication_reference"]))
    R.write_json(root / "reports/vm-images.json", report)
    print("Reused the complete verified VM component; published bundle aliases without cloning or restoring VM disks.")
    return 0


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("restore", "store"))
    for name in ("source", "root", "repository", "tag", "authfile"):
        parser.add_argument(name)
    raise SystemExit(run(**vars(parser.parse_args())))
