#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Publish deterministic, suffixed Helm packages from a complete chart inventory."""

import argparse
from concurrent.futures import ThreadPoolExecutor, as_completed
import gzip
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path, PurePosixPath
import re
import subprocess
import sys
import tarfile

import yaml


_tag_spec = importlib.util.spec_from_file_location("bundle_tags", Path(__file__).with_name("bundle-tags.py"))
TAGS = importlib.util.module_from_spec(_tag_spec)
_tag_spec.loader.exec_module(TAGS)
_retry_spec = importlib.util.spec_from_file_location("registry_retry", Path(__file__).with_name("registry-retry.py"))
RETRY = importlib.util.module_from_spec(_retry_spec)
_retry_spec.loader.exec_module(RETRY)
REPOSITORY = re.compile(r"nvcr\.io/[a-z0-9][a-z0-9_.-]*/[a-z0-9][a-z0-9_.-]*\Z")
NAME = re.compile(r"[a-z0-9][a-z0-9_.-]*\Z")
DIGEST = re.compile(r"sha256:[0-9a-f]{64}\Z")
SEMVER = re.compile(
    r"v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)"
    r"(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?"
    r"(?:\+([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?\Z")
CHART_MEDIA_TYPE = "application/vnd.cncf.helm.chart.content.v1.tar+gzip"
CONFIG_MEDIA_TYPE = "application/vnd.cncf.helm.config.v1+json"
MAX_WORKERS = 4


def semver(version):
    match = SEMVER.fullmatch(version) if isinstance(version, str) else None
    if not match or any(part.isdigit() and len(part) > 1 and part.startswith("0")
                        for part in (match[4] or "").split(".")):
        return None
    return match


def suffixed_version(version, tag):
    TAGS.validate_tag(tag)
    match = semver(version)
    if not match:
        raise ValueError(f"Chart version is not SemVer: {version}")
    base, separator, metadata = version.partition("+")
    result = base + "-" + tag + (separator + metadata if separator else "")
    if semver(result) and len(result) <= 128:
        return result
    # OCI permits user tags that cannot be SemVer prerelease identifiers. Keep
    # the readable version core and bind its complete original identity in the
    # digest, including prerelease and build metadata discarded by this fallback.
    core = ("v" if version.startswith("v") else "") + ".".join(match.group(1, 2, 3))
    suffix = "-b" + TAGS.component_digest(version, tag)
    if len(core) + len(suffix) > 128:
        core = "0.0.0"
    return core + suffix


def rewrite_metadata(content, name, original_version, version):
    """Replace only the root version scalar, preserving every other YAML byte."""
    text = content.decode("utf-8")
    root = yaml.compose(text, Loader=yaml.SafeLoader)
    if not isinstance(root, yaml.MappingNode):
        raise ValueError("Chart.yaml must contain a mapping")
    fields = {}
    for key, value in root.value:
        if not isinstance(key, yaml.ScalarNode) or key.value in fields:
            raise ValueError("Chart.yaml has duplicate or invalid keys")
        fields[key.value] = (key, value)
    for field, expected in (("name", name), ("version", original_version)):
        if field not in fields:
            raise ValueError(f"Chart.yaml is missing {field}")
        key, value = fields[field]
        if (not isinstance(value, yaml.ScalarNode) or value.tag != "tag:yaml.org,2002:str"
                or value.value != expected or value.start_mark.index < key.end_mark.index):
            raise ValueError(f"Chart.yaml {field} does not match the inventory or uses an alias")
    value = fields["version"][1]
    if text[value.start_mark.index:value.end_mark.index].lstrip().startswith(("&", "*")):
        raise ValueError("Chart.yaml version must not use an anchor or alias")
    return (text[:value.start_mark.index] + json.dumps(version) + text[value.end_mark.index:]).encode()


def repack(archive, destination, name, original_version, version):
    """Read members without extracting and discard variable tar/gzip metadata."""
    entries = {}
    with tarfile.open(archive, "r:gz") as source:
        for member in source:
            path = PurePosixPath(member.name)
            parts = member.name.rstrip("/").split("/")
            if (path.is_absolute() or any(part in ("", ".", "..") for part in parts)
                    or "\\" in member.name or any(ord(char) < 32 for char in member.name)
                    or parts[0] != name or not (member.isfile() or member.isdir())
                    or (member.isfile() and len(parts) < 2)):
                raise ValueError(f"Unsafe chart archive member: {member.name}")
            normalized = "/".join(parts)
            data = source.extractfile(member).read() if member.isfile() else b""
            mode = 0o755 if member.isdir() or member.mode & 0o111 else 0o644
            entry = (member.isdir(), mode, data)
            # Some upstream Helm packages repeat identical vendored files.
            # Deduplicate their normalized representation without choosing
            # between conflicting content, file types or executable modes.
            if normalized in entries and entries[normalized] != entry:
                raise ValueError(f"Conflicting duplicate chart archive member: {member.name}")
            entries[normalized] = entry
    metadata = name + "/Chart.yaml"
    if metadata not in entries or entries[metadata][0]:
        raise ValueError("Chart archive is missing root Chart.yaml")
    directory, mode, data = entries[metadata]
    entries[metadata] = (directory, mode, rewrite_metadata(data, name, original_version, version))
    destination = Path(destination)
    destination.parent.mkdir(parents=True, exist_ok=True)
    with destination.open("wb") as output:
        with gzip.GzipFile(filename="", mode="wb", fileobj=output, mtime=0) as compressed:
            with tarfile.open(fileobj=compressed, mode="w", format=tarfile.PAX_FORMAT) as result:
                for path, (directory, mode, data) in sorted(entries.items()):
                    member = tarfile.TarInfo(path)
                    member.mode = mode
                    member.type = tarfile.DIRTYPE if directory else tarfile.REGTYPE
                    member.size = 0 if directory else len(data)
                    result.addfile(member, None if directory else io.BytesIO(data))
    return "sha256:" + hashlib.sha256(destination.read_bytes()).hexdigest()


def confirmed_missing(message, reference):
    if RETRY.transient(message) or RETRY.PERMANENT.search(message):
        return False
    if re.search(r"unauthorized|authentication|access.*denied|forbidden|too many requests|"
                 r"timeout|timed out|connection|certificate|no such host|TLS|unexpected EOF",
                 message, re.I):
        return False
    statuses = re.findall(r"(?:HTTP(?:/[0-9.]+)?\s+(?:status(?:\s+code)?[\s:=]*)?|"
                          r"status(?:\s+code)?[\s:=]+|"
                          r"status from (?:HEAD|GET) request to \S+:\s+)([1-5][0-9]{2})\b",
                          message, re.I)
    return all(status == "404" for status in statuses) and bool(
        re.search(r"manifest unknown|manifest_unknown|name unknown|name_unknown", message, re.I)
        or re.search(re.escape(reference) + r": not found\s*$", message))


class Registry:
    def __init__(self, authfile):
        if not authfile or not Path(authfile).is_file():
            raise ValueError("HELM_REGISTRY_CONFIG must identify the scoped registry authentication file")
        self.authfile = str(Path(authfile).resolve())

    def inspect(self, reference):
        # Hash the exact fetched bytes rather than resolving the mutable tag in
        # a separate request. No chart layers are downloaded for this check.
        result = RETRY.run(["oras", "manifest", "fetch", "--registry-config", self.authfile,
                           "--output", "-", reference], capture_output=True, check=False)
        if result.returncode:
            message = result.stderr.decode(errors="replace")
            if 0 < result.returncode < 128 and confirmed_missing(message, reference):
                return None
            raise RuntimeError(f"Cannot fetch {reference}: {message.strip()}")
        digest = "sha256:" + hashlib.sha256(result.stdout).hexdigest()
        if "@" in reference and reference.rsplit("@", 1)[1] != digest:
            raise RuntimeError(f"Registry manifest digest verification failed: {reference}")
        manifest = json.loads(result.stdout)
        layers = [layer for layer in manifest.get("layers", [])
                  if layer.get("mediaType") == CHART_MEDIA_TYPE]
        if (manifest.get("schemaVersion") != 2 or
                manifest.get("config", {}).get("mediaType") != CONFIG_MEDIA_TYPE or
                len(layers) != 1 or not DIGEST.fullmatch(layers[0].get("digest", ""))):
            raise RuntimeError(f"Existing reference is not a Helm chart: {reference}")
        return {"digest": digest, "package_digest": layers[0]["digest"], "size": layers[0].get("size")}

    def publish(self, package, repository, reference, package_digest):
        existing = self.inspect(reference)
        status = "existing"
        if existing is None:
            RETRY.run(["helm", "push", str(package), "oci://" + repository,
                            "--registry-config", self.authfile], check=True)
            existing = self.inspect(reference)
            status = "published"
        if (existing is None or existing["package_digest"] != package_digest
                or existing["size"] != Path(package).stat().st_size):
            raise RuntimeError(f"Chart tag collision or digest verification failed: {reference}")
        return existing["digest"], status


def write_report(path, report):
    temporary = path.with_suffix(".tmp")
    temporary.write_text(json.dumps(report, indent=2) + "\n")
    temporary.replace(path)


def publish(run_dir, repository, bundle_tag):
    root = Path(run_dir).resolve()
    report_path = root / "reports/bundle-charts.json"
    report_path.parent.mkdir(parents=True, exist_ok=True)
    report = {"schema_version": 1, "complete": False, "publisher_commit": "",
              "tag": bundle_tag, "repository": repository, "charts": [], "failures": {}}
    write_report(report_path, report)
    active = "inventory"
    try:
        if not REPOSITORY.fullmatch(repository):
            raise ValueError("Charts require an NGC organization/team repository")
        suffixed_version("0.0.0", bundle_tag)
        source = json.loads((root / "reports/source.json").read_text())
        publisher = source.get("publisher_commit", "")
        if not re.fullmatch(r"[0-9a-f]{40}", publisher):
            raise ValueError("Source report must contain the exact publisher commit")
        report["publisher_commit"] = publisher
        inventory = json.loads((root / "reports/chart-publication.json").read_text())
        if (inventory.get("planned") is not True or inventory.get("failures")
                or inventory.get("excluded") or not inventory.get("charts")):
            raise ValueError("Chart inventory is incomplete or excludes charts")
        prepared = []
        references = set()
        for chart in inventory["charts"]:
            name, original = chart["name"], chart["version"]
            if not NAME.fullmatch(name) or chart.get("status") != "planned":
                raise ValueError("Chart inventory has an invalid name or status")
            version = suffixed_version(original, bundle_tag)
            expected = "oci://" + repository + "/" + name + ":" + original.replace("+", "_")
            if chart.get("reference") != expected:
                raise ValueError(f"Chart inventory reference disagrees with selected repository: {name}")
            reference = repository + "/" + name + ":" + version.replace("+", "_")
            if reference in references:
                raise ValueError(f"Duplicate chart inventory reference: {reference}")
            references.add(reference)
            archive = Path(chart["archive"])
            archive = archive if archive.is_absolute() else root / archive
            package = root / "build/bundle-charts" / (name + "-" + version + ".tgz")
            package_digest = repack(archive, package, name, original, version)
            item = {key: chart[key] for key in ("origins", "groups", "dependency", "source_version", "source_digest")
                    if key in chart}
            item.update(name=name, original_version=original, version=version, reference=reference,
                        package_digest=package_digest, dependency=chart.get("dependency", False))
            prepared.append((package, item))
        registry = Registry(os.environ.get("HELM_REGISTRY_CONFIG"))
        results, errors = {}, {}
        with ThreadPoolExecutor(max_workers=MAX_WORKERS) as executor:
            pending = {executor.submit(registry.publish, package, repository, item["reference"],
                                       item["package_digest"]): index
                       for index, (package, item) in enumerate(prepared)}
            for future in as_completed(pending):
                index = pending[future]
                item = prepared[index][1]
                try:
                    digest, status = future.result()
                    results[index] = dict(item, digest=digest, status=status)
                except Exception as error:
                    errors[index] = error
                # Only this thread writes reports; completion order must not
                # change catalog order or hide an independent failed chart.
                report["charts"] = [results[key] for key in sorted(results)]
                report["failures"] = {prepared[key][1]["reference"]: str(errors[key]) for key in sorted(errors)}
                write_report(report_path, report)
        if errors:
            raise errors[min(errors)]
        report["complete"] = True
        write_report(report_path, report)
        return report
    except Exception as error:
        if not report["failures"]:
            report["failures"][active] = str(error)
        write_report(report_path, report)
        raise


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("run_dir")
    parser.add_argument("repository")
    parser.add_argument("bundle_tag")
    try:
        publish(**vars(parser.parse_args()))
    except (ValueError, RuntimeError, KeyError, OSError, tarfile.TarError, yaml.YAMLError,
            subprocess.CalledProcessError) as error:
        print(f"Bundle charts: {error}", file=sys.stderr)
        sys.exit(1)
