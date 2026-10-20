#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Finalize a completed full bundle run using its original verified reports."""

import argparse
from concurrent.futures import ThreadPoolExecutor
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
COMPONENT = helper("vm-component-cache")
CACHE_FAILURE = "VM component inputs changed while the build was running"
VM_TASKS = ["build-nico-vm-images", "build-nico-vm-runtime", "publish-nico-vm-images"]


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

    def job_log(self, run_id, job_id):
        result = subprocess.run(["gh", "run", "view", str(run_id), "--repo", self.repository,
                                 "--job", str(job_id), "--log"],
                                check=True, capture_output=True, timeout=120)
        if not result.stdout or len(result.stdout) > MAX_ARCHIVE:
            raise ValueError("Producer job log is empty or exceeds recovery limits")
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
    failed = [names.get(name, {}) for name in required if names.get(name, {}).get("conclusion") != "success"]
    if failed:
        if (len(failed) != 1 or failed[0].get("name") not in ("vm-images-amd64", "vm-images-arm64")
                or failed[0].get("conclusion") != "failure"):
            raise ValueError("Every original component job must succeed except one proven VM cache failure")
        validate_vm_job(failed[0])
    if any(job.get("conclusion") != "success"
           and not (name == "recover" and job.get("conclusion") == "skipped" and not job.get("steps"))
           for name, job in names.items()
           if name not in required and name != "bundle"):
        raise ValueError("Every original component job must have succeeded before recovery")
    allowed = ("success", "failure", "cancelled", "skipped") if failed else ("success", "failure", "cancelled")
    if names.get("bundle", {}).get("conclusion") not in allowed:
        raise ValueError("The original bundle finalizer must have finished")
    return failed


def validate_vm_job(job):
    architecture = job["name"].removeprefix("vm-images-")
    steps = job.get("steps", [])
    publish = "Publish " + architecture + " VM host profile"
    upload = "Upload VM host profile reports"
    if (type(job.get("id")) is not int or job["id"] <= 0 or not steps
            or any(step.get("status") != "completed" or type(step.get("number")) is not int for step in steps)
            or len({step["number"] for step in steps}) != len(steps)):
        raise ValueError("Failed VM job requires authenticated terminal step evidence")
    failures = [step for step in steps if step.get("conclusion") == "failure"]
    uploads = [step for step in steps if step.get("name") == upload]
    publishes = [step for step in steps if step.get("name") == publish]
    if (len(failures) != 1 or len(publishes) != 1 or failures[0] != publishes[0]
            or len(uploads) != 1 or uploads[0].get("conclusion") != "success"
            or uploads[0]["number"] <= failures[0]["number"]):
        raise ValueError("Only a VM publication failure followed by a successful report upload is eligible")
    failed = failures[0]
    if not any(step["number"] < failed["number"] for step in steps):
        raise ValueError("VM job lacks successful prerequisite steps")
    for step in steps:
        if step == failed:
            continue
        if step.get("conclusion") == "success":
            continue
        if (step["number"] > uploads[0]["number"] and step.get("conclusion") == "skipped"
                and step.get("name", "").startswith(("Post Run actions/setup-python@", "Post Run actions/setup-go@"))):
            continue
        raise ValueError("VM recovery rejects failed, cancelled or skipped prerequisite/cleanup steps")
    return {"number": failed["number"], "name": failed["name"]}


def validate_cache_log(raw, job):
    failed = validate_vm_job(job)
    if not isinstance(raw, bytes) or not raw or len(raw) > MAX_ARCHIVE:
        raise ValueError("Producer job log is empty or exceeds recovery limits")
    lines = []
    for line in raw.decode("utf-8", errors="replace").splitlines():
        fields = line.split("\t", 2)
        if len(fields) == 3 and fields[:2] == [job["name"], failed["name"]]:
            lines.append(re.sub(r"^\d{4}-\d\d-\d\dT[0-9:.]+Z ", "", fields[2]))
    starts = [index for index, line in enumerate(lines) if line == "Traceback (most recent call last):"]
    ends = [index for index, line in enumerate(lines) if line == "ValueError: " + CACHE_FAILURE]
    exits = [index for index, line in enumerate(lines) if line.startswith("##[error]Process completed with exit code ")]
    if (len(starts) != 1 or len(ends) != 1 or len(exits) != 1
            or not starts[0] < ends[0] < exits[0] or lines[exits[0]] != "##[error]Process completed with exit code 1."):
        raise ValueError("Failed VM job lacks the exact terminal component-cache traceback")
    trace = lines[starts[0] + 1:ends[0]]
    frames = [re.fullmatch(r'  File "([^"]+)", line [0-9]+, in (.+)', line) for line in trace]
    frames = [frame for frame in frames if frame]
    if (len(frames) != 2 or [frame[2] for frame in frames] != ["<module>", "run"]
            or any(PurePosixPath(frame[1]).name != "vm-component-cache.py" for frame in frames)
            or [line.strip() for line in trace if line.strip().startswith("raise ValueError(")]
               != ['raise ValueError("' + CACHE_FAILURE + '")']
            or any(re.match(r"^[A-Za-z_][A-Za-z_0-9]*(?:Error|Exception):", line) for line in lines[ends[0] + 1:])):
        raise ValueError("Failed VM job traceback is not the component-cache input check")
    return {"kind": "vm-component-cache-input-drift", "job_id": job["id"], "job_name": job["name"],
            "failed_step": failed, "log_digest": "sha256:" + hashlib.sha256(raw).hexdigest()}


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


def validate_vm_recovery_reports(root, run, expected, evidence):
    directory = root / f"dsx-bundle-{evidence['job_name']}-{run['id']}"
    filenames = ("build-bundle.json", "vm-images.json", "vm-component-inputs.json")
    raw = {name: (directory / name).read_bytes() for name in filenames}
    build, report, inputs = (json.loads(raw[name]) for name in filenames)
    architecture = evidence["job_name"].removeprefix("vm-images-")
    revision = report["nico_source_revision"]
    if (build.get("report_version") != 2 or build.get("complete") is not True
            or build.get("planned") is not False or build.get("error") != ""
            or build.get("completed_tasks") != VM_TASKS or build.get("nico_source_revision") != revision
            or build.get("runtime", {}).get("complete") is not True):
        raise ValueError("VM recovery requires every build and publication task to have completed")
    fields = ("image", "reference", "digest", "vm_hash", "architecture", "build_input")
    def disks(entries):
        if not isinstance(entries, list) or any(not isinstance(entry, dict) or not set(fields).issubset(entry) for entry in entries):
            raise ValueError("Completed VM disk report lacks build provenance")
        return sorted([{key: entry[key] for key in fields} for entry in entries],
                      key=lambda entry: entry["reference"])
    if len(build.get("vm_images", [])) != 6 or disks(build["vm_images"]) != disks(report["vm_images"]):
        raise ValueError("Completed VM build and publication reports disagree about disks")
    runtime = {entry["key"]: entry.get("canonical_reference") for entry in report["vm_runtime"]
               if entry.get("kind") == "container"}
    if build["runtime"].get("cache_images") != runtime:
        raise ValueError("Completed VM build and publication reports disagree about runtime containers")
    if (inputs.get("schema") != COMPONENT.SCHEMA or inputs.get("repository") != expected["repository"]
            or inputs.get("publisher_commit") != expected["publisher_commit"]
            or inputs.get("tooling_commit") != expected["tooling_commit"]
            or inputs.get("host_architecture") != architecture or report.get("host_architecture") != architecture
            or inputs.get("source", {}).get("revision") != revision
            or not inputs.get("source", {}).get("repository")
            or inputs.get("catalog") != COMPONENT.R.vm_image_names(architecture)):
        raise ValueError("Saved VM component inputs differ from the producer identity")
    task = inputs.get("tasks", {}).get("build-nico-vm-images", {})
    if (task.get("architecture") != architecture or task.get("image_tag") != revision
            or task.get("image_builder") != "native"):
        raise ValueError("Saved VM task does not identify the native build")
    cloud = inputs.get("cloud")
    versions = {"24.04", "26.04"} if architecture == "arm64" else {"26.04"}
    if not isinstance(cloud, dict) or set(cloud) != versions:
        raise ValueError("Saved VM cloud snapshot is incomplete")
    for value in cloud.values():
        if (not isinstance(value, dict)
                or set(value) != {"ubuntu_image_checksum", "ubuntu_image_url", "manifest_sha256", "image_sha256"}
                or any(not isinstance(item, str) for item in value.values())
                or not re.fullmatch(r"file:https://cloud-images\.ubuntu\.com/[A-Za-z0-9./_-]+/SHA256SUMS", value.get("ubuntu_image_checksum", ""))
                or not re.fullmatch(r"https://cloud-images\.ubuntu\.com/[A-Za-z0-9./_-]+\.img", value.get("ubuntu_image_url", ""))
                or any(not re.fullmatch(r"[0-9a-f]{64}", value.get(key, "")) for key in ("manifest_sha256", "image_sha256"))):
            raise ValueError("Saved VM cloud snapshot is malformed")
    # This proves the saved checksum manifest was actually hashed into the
    # built disk inputs; recovery never substitutes today's mutable checksum.
    value = COMPONENT.cache_value(inputs, report)
    return dict(evidence, reports={name: "sha256:" + hashlib.sha256(raw[name]).hexdigest() for name in filenames},
                cache_input_key=value["input_key"])


class VMRegistry(COMPONENT.Registry):
    def verify_entry(self, entry):
        # Recovery already installs ORAS. Use the same byte/config verification
        # as native image merging, without requiring an additional skopeo CLI.
        if entry.get("kind") == "container":
            MULTI.Registry(self.authfile).leaf(entry.get("canonical_reference", entry["reference"]),
                                              entry["digest"], entry["platform"].removeprefix("linux/"))
            return True
        return super().verify_entry(entry)


def verify_vm_recovery_artifacts(root, run, expected, authfile, registry=None):
    registry = registry or VMRegistry(authfile)
    entries = []
    for architecture in ("amd64", "arm64"):
        directory = root / f"dsx-bundle-vm-images-{architecture}-{run['id']}"
        report = json.loads((directory / "vm-images.json").read_text())
        COMPONENT.validate_report(report)
        COMPONENT.canonical_report(report)
        entries.extend(entry for field in COMPONENT.FIELDS for entry in report[field])
    aliases = list(entries)
    for entry in entries:
        if "canonical_reference" in entry:
            aliases.append({"reference": entry["canonical_reference"], "digest": entry["digest"]})
        if "cache_reference" in entry:
            aliases.append({"reference": entry["cache_reference"], "digest": entry["cache_digest"]})
    CORE.verify_references(registry, expected["repository"], aliases)
    with ThreadPoolExecutor(max_workers=4) as executor:
        if not all(executor.map(registry.verify_entry, entries)):
            raise ValueError("Recovered VM disk/cache/runtime artifact is missing")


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
    failed = validate_jobs(github.pages(f"runs/{run_id}/attempts/1/jobs", "jobs"))
    recoveries = [validate_cache_log(github.job_log(run_id, job["id"]), job) for job in failed]
    selected = select_artifacts(github.pages(f"runs/{run_id}/artifacts", "artifacts"), run)
    output.parent.mkdir(parents=True, exist_ok=True)
    CORE.write_json(output, {"complete": False, "repository": repository, "tag": tag,
                             "finalizer_commit": finalizer_commit})
    with tempfile.TemporaryDirectory(prefix="recovered-components-", dir=output.parent) as temporary:
        root = Path(temporary)
        for role, artifact in selected.items():
            extract_report(github.download(artifact), artifact, root / artifact["name"])
        expected = validate_reports(root, run, repository, tag)
        recoveries = [validate_vm_recovery_reports(root, run, expected, item) for item in recoveries]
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
        if recoveries:
            # A cache-store failure is eligible only after both host profiles'
            # actual disk/config/content identities pass, before any mutation.
            verify_vm_recovery_artifacts(root, run, expected, authfile)
            provenance["component_recoveries"] = recoveries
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
