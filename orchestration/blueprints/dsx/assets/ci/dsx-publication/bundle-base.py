#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Find an eligible successful bundle run without publishing a mutable latest tag."""

import argparse
import http.client
import importlib.util
import io
import json
import os
from pathlib import Path, PurePosixPath
import re
import stat
import urllib.error
import urllib.parse
import urllib.request
import zipfile


SPEC = importlib.util.spec_from_file_location("bundle", Path(__file__).with_name("bundle.py"))
BUNDLE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(BUNDLE)
PAGE_SIZE = 100
MAX_RUN_PAGES = 10
MAX_ARTIFACT_PAGES = 10
MAX_REQUESTS = 256
MAX_DOWNLOADS = 25
MAX_JSON = 8 << 20
MAX_ARCHIVE = 32 << 20
MAX_MANIFEST = 16 << 20
MAX_UNCOMPRESSED = 64 << 20
MAX_MEMBERS = 128
WORKFLOW = "dante-dsx-bundle.yml"


class MissingArtifact(Exception):
    """An artifact disappeared or expired after its run was listed."""


def https_url(value):
    parsed = urllib.parse.urlsplit(value)
    if parsed.scheme != "https" or not parsed.hostname or parsed.username or parsed.password or parsed.fragment:
        raise ValueError("GitHub requests require an HTTPS URL without credentials or fragments")
    return parsed


class SafeRedirect(urllib.request.HTTPRedirectHandler):
    max_redirections = 3

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        target, original = https_url(newurl), https_url(req.full_url)
        redirected = super().redirect_request(req, fp, code, msg, headers, newurl)
        if redirected is not None and (target.hostname, target.port) != (original.hostname, original.port):
            # GitHub downloads redirect to signed object-storage URLs. The
            # repository credential must never accompany that second request.
            redirected.remove_header("Authorization")
            redirected.remove_header("X-github-api-version")
        return redirected


def request_bytes(url, headers, limit):
    """Fetch bounded bytes; errors intentionally omit URLs and response bodies."""
    https_url(url)
    opener = urllib.request.build_opener(SafeRedirect())
    try:
        with opener.open(urllib.request.Request(url, headers=headers), timeout=30) as response:
            data = response.read(limit + 1)
    except urllib.error.HTTPError as error:
        if error.code in (404, 410) and urllib.parse.urlsplit(url).path.endswith("/zip"):
            raise MissingArtifact("Bundle run artifact is no longer available") from None
        raise ValueError(f"GitHub bundle lookup failed with HTTP {error.code}") from None
    except (urllib.error.URLError, TimeoutError, OSError, http.client.HTTPException):
        raise ValueError("GitHub bundle lookup failed due to a network or TLS error") from None
    if len(data) > limit:
        raise ValueError("GitHub bundle lookup response exceeds its size limit")
    return data


def json_object(data, label):
    def unique(pairs):
        result = {}
        for key, value in pairs:
            if key in result:
                raise ValueError(f"{label} contains duplicate JSON keys")
            result[key] = value
        return result

    try:
        value = json.loads(data, object_pairs_hook=unique)
    except (UnicodeDecodeError, json.JSONDecodeError, RecursionError):
        raise ValueError(f"{label} is not valid JSON") from None
    if not isinstance(value, dict):
        raise ValueError(f"{label} must be a JSON object")
    return value


def archive_manifest(data):
    """Read the unique bundle.json in memory, without extracting any ZIP paths."""
    if len(data) > MAX_ARCHIVE:
        raise ValueError("Bundle run artifact exceeds its archive size limit")
    try:
        with zipfile.ZipFile(io.BytesIO(data)) as archive:
            members = archive.infolist()
            if len(members) > MAX_MEMBERS or sum(item.file_size for item in members) > MAX_UNCOMPRESSED:
                raise ValueError("Bundle run artifact exceeds its expanded size limit")
            names, candidates = set(), []
            for item in members:
                path = PurePosixPath(item.filename)
                if (path.is_absolute() or "\\" in item.filename or any(part in ("", ".", "..") for part in item.filename.rstrip("/").split("/"))
                        or any(ord(char) < 32 for char in item.filename) or item.filename in names):
                    raise ValueError("Bundle run artifact contains invalid or duplicate ZIP paths")
                names.add(item.filename)
                if path.name == "bundle.json" and not item.is_dir():
                    if item.flag_bits & 1 or stat.S_ISLNK(item.external_attr >> 16) or item.file_size > MAX_MANIFEST:
                        raise ValueError("Bundle manifest is encrypted, linked or exceeds its size limit")
                    candidates.append(item)
            if len(candidates) != 1:
                raise ValueError("Bundle run artifact must contain exactly one bundle.json")
            with archive.open(candidates[0]) as stream:
                content = stream.read(MAX_MANIFEST + 1)
            if len(content) > MAX_MANIFEST:
                raise ValueError("Bundle manifest exceeds its size limit")
    except (zipfile.BadZipFile, NotImplementedError, RuntimeError, EOFError, OSError):
        raise ValueError("Bundle run artifact is not a valid readable ZIP archive") from None
    return json_object(content, "Bundle manifest")


def eligible_manifest(manifest, repository):
    if not isinstance(manifest.get("repository"), str):
        raise ValueError("Bundle manifest has no repository identity")
    if type(manifest.get("schema_version")) is not int or type(manifest.get("complete")) is not bool:
        raise ValueError("Bundle manifest has invalid schema or completion fields")
    if manifest["schema_version"] == 1 or manifest["complete"] is False:
        return False
    if manifest["schema_version"] not in (2, 3):
        raise ValueError("Bundle manifest has an unsupported schema")
    actual_repository = manifest["repository"]
    if not isinstance(manifest.get("tag"), str):
        raise ValueError("Bundle manifest has no valid tag")
    BUNDLE.VMCTL.validate(actual_repository, manifest["tag"])
    if any(not isinstance(manifest.get(field), str) or not re.fullmatch(r"[0-9a-f]{40}", manifest[field])
           for field in ("publisher_commit", "tooling_commit")):
        raise ValueError("Bundle manifest must identify immutable source and tooling commits")
    try:
        for field in BUNDLE.manifest_fields(manifest):
            if not isinstance(manifest[field], list):
                raise ValueError("Bundle manifest catalogs must be lists")
            for entry in manifest[field]:
                BUNDLE.reference_identity(actual_repository, entry)
    except (KeyError, TypeError, AttributeError):
        raise ValueError("Bundle manifest has a malformed component catalog") from None
    return actual_repository == repository


def resolve_latest(repository, github_repository, token, api_url="https://api.github.com", *, request=None):
    """Return tag/run provenance for the newest eligible successful workflow run.

    The caller must subsequently fetch that registry tag once, pin its digest,
    and verify the complete bundle. A GitHub artifact is discovery metadata,
    never a replacement for registry verification. Injected request functions
    receive (url, headers, maximum_bytes) and return bytes.
    """
    if not re.fullmatch(r"nvcr\.io/[a-z0-9][a-z0-9_.-]*/[a-z0-9][a-z0-9_.-]*", repository):
        raise ValueError("Select an NGC organization/team repository")
    if (not re.fullmatch(r"[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", github_repository)
            or any(part in (".", "..") for part in github_repository.split("/"))):
        raise ValueError("GitHub repository must be OWNER/REPO")
    parsed = https_url(api_url)
    if parsed.query:
        raise ValueError("GitHub API base URL cannot contain a query")
    if not isinstance(token, str) or any(char in token for char in "\r\n\x00"):
        raise ValueError("GitHub token must be a single-line string")
    headers = {"Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28",
               "User-Agent": "dante-dsx-bundle-base"}
    if token:
        headers["Authorization"] = "Bearer " + token
    fetch = request or request_bytes
    root = api_url.rstrip("/") + "/repos/" + github_repository
    calls = downloads = 0

    def get(path, limit=MAX_JSON):
        nonlocal calls
        calls += 1
        if calls > MAX_REQUESTS:
            raise ValueError("Latest bundle lookup exceeded its request limit; select an exact base bundle")
        data = fetch(root + path, headers, limit)
        if not isinstance(data, bytes) or len(data) > limit:
            raise ValueError("GitHub bundle lookup returned invalid or oversized bytes")
        return data

    def pages(path, field, maximum):
        for page in range(1, maximum + 1):
            separator = "&" if "?" in path else "?"
            data = json_object(get(path + f"{separator}per_page={PAGE_SIZE}&page={page}"), "GitHub response")
            values = data.get(field)
            if not isinstance(values, list) or len(values) > PAGE_SIZE or any(not isinstance(item, dict) for item in values):
                raise ValueError(f"GitHub response has an invalid {field} list")
            yield values
            if len(values) < PAGE_SIZE:
                return
        raise ValueError("Latest bundle lookup exceeded its page limit; select an exact base bundle")

    seen_runs = set()
    for runs in pages(f"/actions/workflows/{WORKFLOW}/runs?status=success", "workflow_runs", MAX_RUN_PAGES):
        for run in runs:
            if type(run.get("id")) is not int or run["id"] < 1 or not isinstance(run.get("created_at"), str):
                raise ValueError("GitHub response has an invalid workflow run identity")
        # GitHub lists runs newest first; sort each page by creation time/id so
        # reordering within an API response cannot select an older candidate.
        for run in sorted(runs, key=lambda item: (item["created_at"], item["id"]), reverse=True):
            run_id = run.get("id")
            if type(run_id) is not int or run_id < 1 or run_id in seen_runs:
                raise ValueError("GitHub response has an invalid or duplicate workflow run ID")
            seen_runs.add(run_id)
            if run.get("status") != "completed" or run.get("conclusion") != "success":
                raise ValueError("GitHub returned a run outside the successful workflow selection")
            matching = []
            for artifacts in pages(f"/actions/runs/{run_id}/artifacts", "artifacts", MAX_ARTIFACT_PAGES):
                matching.extend(item for item in artifacts if item.get("name") == f"dsx-bundle-manifest-{run_id}")
            if len(matching) > 1:
                raise ValueError("Successful bundle run has duplicate manifest artifacts")
            if not matching:
                continue
            artifact = matching[0]
            if type(artifact.get("expired")) is not bool:
                raise ValueError("Bundle run artifact has invalid expiration metadata")
            if artifact["expired"]:
                continue
            artifact_id, size = artifact.get("id"), artifact.get("size_in_bytes")
            if type(artifact_id) is not int or artifact_id < 1 or type(size) is not int or size < 0 or size > MAX_ARCHIVE:
                raise ValueError("Bundle run artifact has invalid ID or archive size")
            downloads += 1
            if downloads > MAX_DOWNLOADS:
                raise ValueError("Latest bundle lookup exceeded its download limit; select an exact base bundle")
            try:
                manifest = archive_manifest(get(f"/actions/artifacts/{artifact_id}/zip", MAX_ARCHIVE))
            except MissingArtifact:
                continue
            if eligible_manifest(manifest, repository):
                return {"tag": manifest["tag"], "run_id": run_id, "artifact_id": artifact_id,
                        "source": "latest-successful"}
    raise ValueError("No eligible successful schema-2 bundle was found; select an exact base bundle")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("repository")
    parser.add_argument("--github-repository", default=os.environ.get("GITHUB_REPOSITORY", "NVIDIA/dante"))
    parser.add_argument("--api-url", default=os.environ.get("GITHUB_API_URL", "https://api.github.com"))
    arguments = parser.parse_args()
    print(json.dumps(resolve_latest(arguments.repository, arguments.github_repository,
                                    os.environ.get("GH_TOKEN") or os.environ.get("GITHUB_TOKEN", ""), arguments.api_url), indent=2))
