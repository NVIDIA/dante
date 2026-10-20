#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Finalize a completed full bundle run using its original verified reports."""

import argparse
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path, PurePosixPath
import re
import stat
import subprocess
import tempfile
import zipfile


HERE = Path(__file__).resolve().parent
WORKFLOW = ".github/workflows/dante-dsx-bundle.yml"
MAX_ARCHIVE = 64 * 1024 * 1024
MAX_EXPANDED = 256 * 1024 * 1024
REPORTS = {
    "plan": ("prepare", "bundle.json"),
    "native-amd64": ("nico-prerequisites-amd64", "native-images.json"),
    "images-amd64": ("images-amd64", "bundle-images.json"),
    "images-arm64": ("images-arm64", "bundle-images.json"),
    "vm-images-amd64": ("vm-images-amd64", "vm-images.json"),
    "vm-images-arm64": ("vm-images-arm64", "vm-images.json"),
    "charts": ("charts", "bundle-charts.json"),
    "vmctl-amd64": ("vmctl-amd64", "vmctl-amd64.json"),
    "vmctl-arm64": ("vmctl-arm64", "vmctl-arm64.json"),
}


def helper(name):
    spec = importlib.util.spec_from_file_location(name.replace("-", "_"), HERE / (name + ".py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


CORE = helper("bundle")
MULTI = helper("multiarch-images")


class GitHub:
    def __init__(self, repository):
        if not re.fullmatch(r"[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", repository):
            raise ValueError("Recovery requires the current GitHub repository")
        self.repository = repository
        self.prefix = "repos/" + repository + "/actions/"

    def get(self, endpoint):
        result = subprocess.run(["gh", "api", self.prefix + endpoint],
                                check=True, capture_output=True, timeout=120)
        return json.loads(result.stdout)

    def pages(self, endpoint, field):
        result = subprocess.run(["gh", "api", "--paginate", "--slurp",
                                 self.prefix + endpoint + "?per_page=100"],
                                check=True, capture_output=True, timeout=120)
        pages = json.loads(result.stdout)
        return [item for page in pages for item in page[field]]

    def download(self, artifact):
        result = subprocess.run(["gh", "api", self.prefix + "artifacts/" + str(artifact["id"]) + "/zip"],
                                check=True, capture_output=True, timeout=120)
        return result.stdout


def validate_run(run, repository, run_id):
    if (run.get("id") != run_id or run.get("repository", {}).get("full_name") != repository
            or run.get("head_repository", {}).get("full_name") != repository
            or run.get("path") != WORKFLOW or run.get("event") != "workflow_dispatch"
            or run.get("run_attempt") != 1 or run.get("status") != "completed"
            or run.get("conclusion") not in ("success", "failure", "cancelled")
            or not re.fullmatch(r"[0-9a-f]{40}", run.get("head_sha", ""))):
        raise ValueError("Recovery requires a completed first-attempt bundle dispatch in this repository")


def validate_jobs(jobs):
    required = {job for job, _ in REPORTS.values()}
    names = {}
    for job in jobs:
        name = job.get("name")
        if name in names or job.get("status") != "completed":
            raise ValueError("Producer jobs must be unique and terminal")
        names[name] = job
    if any(names.get(name, {}).get("conclusion") != "success" for name in required):
        raise ValueError("Every original component job must have succeeded before recovery")
    if names.get("bundle", {}).get("conclusion") not in ("success", "failure", "cancelled"):
        raise ValueError("The original bundle finalizer must have finished")


def select_artifacts(artifacts, run):
    selected = {}
    for role in REPORTS:
        name = f"dsx-bundle-{role}-{run['id']}"
        matches = [artifact for artifact in artifacts if artifact.get("name") == name]
        if len(matches) != 1:
            raise ValueError("Recovery requires exactly one original report artifact: " + name)
        artifact = matches[0]
        origin = artifact.get("workflow_run", {})
        if (artifact.get("expired") is not False or type(artifact.get("id")) is not int
                or artifact["id"] <= 0 or not CORE.DIGEST.fullmatch(artifact.get("digest", ""))
                or type(artifact.get("size_in_bytes")) is not int
                or not 0 < artifact["size_in_bytes"] <= MAX_ARCHIVE
                or origin.get("id") != run["id"] or origin.get("head_sha") != run["head_sha"]
                or origin.get("repository_id") != run["repository"]["id"]
                or origin.get("head_repository_id") != run["repository"]["id"]):
            raise ValueError("Report artifact provenance is invalid: " + name)
        selected[role] = artifact
    if len({artifact["id"] for artifact in selected.values()}) != len(selected):
        raise ValueError("Original report artifact IDs must be unique")
    return selected


def extract_report(data, artifact, destination):
    if (len(data) > MAX_ARCHIVE
            or "sha256:" + hashlib.sha256(data).hexdigest() != artifact["digest"]):
        raise ValueError("Original report archive digest differs from GitHub metadata")
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        entries = archive.infolist()
        if len(entries) > 2000 or sum(entry.file_size for entry in entries) > MAX_EXPANDED:
            raise ValueError("Report archive exceeds recovery limits")
        names = set()
        for entry in entries:
            path = PurePosixPath(entry.filename)
            mode = entry.external_attr >> 16
            if (not entry.filename or str(path) == "." or "\\" in entry.filename or path.is_absolute()
                    or ".." in path.parts or path.as_posix() != entry.filename.rstrip("/")
                    or str(path) in names or stat.S_ISLNK(mode)
                    or (stat.S_IFMT(mode) not in (0, stat.S_IFREG, stat.S_IFDIR))):
                raise ValueError("Report archive contains an unsafe or duplicate path")
            names.add(str(path))
        destination.mkdir()
        for entry in entries:
            path = destination / entry.filename
            if entry.is_dir():
                path.mkdir(parents=True, exist_ok=True)
            else:
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_bytes(archive.read(entry))


def validate_reports(root, run, repository, tag):
    plan = root / f"dsx-bundle-plan-{run['id']}" / "bundle.json"
    expected = json.loads(plan.read_text())
    identity = CORE.identity(repository, tag, expected.get("publisher_commit", ""), run["head_sha"])
    if expected != identity:
        raise ValueError("Recovery requires the exact original full schema3 reservation; partial bundles are unsupported")
    for role, (_, filename) in REPORTS.items():
        if role == "plan":
            continue
        directory = root / f"dsx-bundle-{role}-{run['id']}"
        report = json.loads((directory / filename).read_text())
        CORE.validate_component(report, expected, "tag" if role == "charts" else "bundle_tag")
        if role.startswith("images-") and report.get("workflow") != "images-publish-all":
            raise ValueError("Recovery requires complete original image profiles")
        if role.startswith("vmctl-") and report.get("architecture") != role.removeprefix("vmctl-"):
            raise ValueError("Recovered vmctl report has the wrong architecture")
        source = directory / "source.json"
        if source.exists() and json.loads(source.read_text()).get("publisher_commit") != expected["publisher_commit"]:
            raise ValueError("Recovered source metadata differs from the reservation")
    CORE.read_vm_profiles(root, expected)
    return expected


def recover(run_id, repository, tag, finalizer_commit, authfile, output, github=None, registry=None):
    output = Path(output)
    if not re.fullmatch(r"[1-9][0-9]*", str(run_id)):
        raise ValueError("Producer run ID must be a positive integer")
    run_id = int(run_id)
    CORE.identity(repository, tag, finalizer_commit, finalizer_commit)
    github = github or GitHub(os.environ.get("GITHUB_REPOSITORY", ""))
    registry = registry or CORE.Registry(authfile)
    run = github.get(f"runs/{run_id}")
    validate_run(run, github.repository, run_id)
    validate_jobs(github.pages(f"runs/{run_id}/attempts/1/jobs", "jobs"))
    selected = select_artifacts(github.pages(f"runs/{run_id}/artifacts", "artifacts"), run)
    output.parent.mkdir(parents=True, exist_ok=True)
    CORE.write_json(output, {"complete": False, "repository": repository, "tag": tag,
                             "finalizer_commit": finalizer_commit})
    with tempfile.TemporaryDirectory(prefix="recovered-components-", dir=output.parent) as temporary:
        root = Path(temporary)
        for role, artifact in selected.items():
            extract_report(github.download(artifact), artifact, root / artifact["name"])
        expected = validate_reports(root, run, repository, tag)
        # A rerun started while reports downloaded must not be mixed into this
        # first-attempt recovery. Every downloaded ZIP is also pinned by digest.
        current = github.get(f"runs/{run_id}")
        validate_run(current, github.repository, run_id)
        if any(current.get(key) != run.get(key) for key in ("head_sha", "repository", "head_repository")):
            raise ValueError("Producer identity changed while downloading reports")
        reservation_ref = repository + "/dsx-bundle-inputs:" + tag
        reservation_digest = registry.resolve(reservation_ref)
        if not isinstance(reservation_digest, str) or not CORE.DIGEST.fullmatch(reservation_digest):
            raise ValueError("The original bundle reservation must already exist")
        reservation = registry.fetch_bundle(reservation_ref.rsplit(":", 1)[0] + "@" + reservation_digest)
        if reservation != expected:
            raise ValueError("Original NGC reservation differs from the producer reports")
        provenance = {
            "finalizer_commit": finalizer_commit,
            "producer_run": {
                "repository": github.repository, "id": run_id, "attempt": 1,
                "workflow": WORKFLOW, "head_sha": run["head_sha"],
                "url": f"https://github.com/{github.repository}/actions/runs/{run_id}",
                "artifacts": [{key: artifact[key] for key in ("id", "name", "digest")}
                              for artifact in sorted(selected.values(), key=lambda item: item["name"])],
            },
            "input_reservation": {"reference": reservation_ref, "digest": reservation_digest},
        }
        complete_ref = repository + "/dsx-bundles:" + tag
        existing = registry.resolve(complete_ref)
        if existing:
            manifest = registry.fetch_bundle(complete_ref.rsplit(":", 1)[0] + "@" + existing)
            if any(manifest.get(key) != value for key, value in {**expected, **provenance}.items()):
                raise ValueError("A completed bundle already exists with different build/finalizer provenance")
            references = [entry for field in CORE.manifest_fields(manifest) for entry in manifest[field]]
            references.extend({"reference": image["cache_reference"], "digest": image["cache_digest"]}
                              for image in manifest.get("vm_images", []))
            CORE.verify_references(registry, repository, references)
        else:
            # No index/alias mutation occurs until all producer checks and the
            # original immutable reservation have passed. Never rewrite it.
            if CORE.PARTIAL.selection(os.environ.get("DSX_COMPONENTS", "all"))["components"] != ["all"]:
                raise ValueError("Recovery supports full bundles only")
            MULTI.merge(root, repository, tag, expected["publisher_commit"], authfile)
            manifest = dict(CORE.assemble(root, expected, registry), **provenance)
            candidate = root / "completed-bundle.json"
            CORE.write_json(candidate, manifest)
            registry.publish_json(complete_ref, candidate)
        CORE.write_json(output, manifest)
    print(f"Published recovered bundle: {complete_ref}")
    return manifest


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for field in ("producer_run", "repository", "tag", "finalizer_commit", "authfile", "output"):
        parser.add_argument(field)
    args = parser.parse_args()
    actual = subprocess.check_output(["git", "-C", str(HERE), "rev-parse", "HEAD"], text=True).strip()
    dirty = subprocess.check_output(["git", "-C", str(HERE), "status", "--porcelain", "--untracked-files=no"],
                                    text=True)
    if actual != args.finalizer_commit or dirty:
        raise ValueError("Finalizer provenance requires the clean exact tooling commit")
    recover(args.producer_run, args.repository, args.tag, args.finalizer_commit, args.authfile, args.output)


if __name__ == "__main__":
    main()
