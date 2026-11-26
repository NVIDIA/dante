#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Shared, private Helm chart cache adapter; stdout belongs to Helm or JSON."""

import base64
import fnmatch
import hashlib
import io
import json
import os
from pathlib import Path, PurePosixPath
import re
import shlex
import shutil
import subprocess
import sys
import tarfile
import tempfile
import urllib.error
import urllib.parse
import urllib.request

try:
    import yaml
except ImportError:
    sys.exit("Dante chart caching requires Python 3 with PyYAML on the chart host")


SEMVER = re.compile(r"^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$")
NAME = re.compile(r"^[a-z0-9]+(?:[._-]+[a-z0-9]+)*$")
SOURCE_DIGEST = "dante.nvidia.com/source-sha256"
SOURCE_VERSION = "dante.nvidia.com/source-version"
MAX_ARCHIVE = 512 * 1024 * 1024


def cache_event(event, reference="", version="", reason="", result=None, archive=None):
    """Only bounded artifact identity goes to stderr; stdout remains machine-readable."""
    record = {"event": event}
    if reference:
        # Direct native fetches can name an upstream source, outside selection's
        # validation. Never turn a credential-bearing URL or arbitrary version
        # into an observation on the streaming SSH path.
        if not re.fullmatch(r"oci://[a-z0-9][a-z0-9.-]*(?::[0-9]+)?(?:/[a-z0-9]+(?:[._-]+[a-z0-9]+)*)+", reference) or not SEMVER.fullmatch(version):
            return
        record.update(reference=reference + ":" + version.replace("+", "_"), version=version)
    if reason:
        record["reason"] = reason
    if result is not None:
        digests = re.findall(rb"(?m)^Digest:\s*(sha256:[0-9a-f]{64})\s*$", result.stdout + b"\n" + result.stderr)
        if digests:
            record["manifest_digest"] = digests[-1].decode("ascii")
    if archive is not None:
        digest = hashlib.sha256()
        with Path(archive).open("rb") as stream:
            for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                digest.update(chunk)
        record["package_sha256"] = digest.hexdigest()
    print("DANTE_CHART_CACHE " + json.dumps(record, sort_keys=True), file=sys.stderr, flush=True)


class ChartError(Exception):
    pass


class UpstreamHTTPError(ChartError):
    def __init__(self, status, host):
        super().__init__(f"Upstream chart download failed with HTTP {status} from {host}")
        self.status, self.host = status, host


def config():
    return json.loads(os.environ.get("DANTE_CHART_CONFIG", "{}"))


def enabled(cfg):
    return cfg.get("enabled") is not False and bool(cfg.get("repository") or cfg.get("charts"))


def real_helm():
    # MicroK8s callers explicitly provide its two-word command, without shell
    # evaluation. Normal callers supply an absolute executable path.
    if os.environ.get("DANTE_CHART_REAL_HELM_JSON"):
        return json.loads(os.environ["DANTE_CHART_REAL_HELM_JSON"])
    return [os.environ.get("DANTE_CHART_REAL_HELM", "helm")]


def child_environment():
    env = dict(os.environ)
    for name in ("DANTE_CHART_NGC_KEY", "DANTE_CHART_SOURCE_KEYS", "NGC_LAUNCHLAYER_API_KEY", "NGC_EXCHANGE_API_KEY",
                 "DSX_NVCR_KEY", "NGC_CLI_API_KEY", "NGC_PERSONAL_API_KEY", "DANTE_NGC_API_KEY", "DANTE_DSX_NGC_KEY"):
        env.pop(name, None)
    return env


def helm(args, check=True, input_data=None, environment=None):
    try:
        result = subprocess.run(real_helm() + list(args), input=input_data, stdout=subprocess.PIPE,
                                stderr=subprocess.PIPE, env=environment or child_environment(), timeout=300)
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise ChartError("Helm invocation failed or timed out") from exc
    if check and result.returncode:
        raise ChartError("Helm chart operation failed: " + diagnostic(result.stderr))
    return result


def upstream_helm(args, source, check=True):
    result = helm(args, check=False)
    # The DSX organization credential can block anonymous access to public
    # NVIDIA DOCA artifacts. Retry only upstream read-only pulls, scoped to
    # that public namespace; destination errors never reach this path.
    if (result.returncode and args[0] == "pull" and source.startswith("oci://nvcr.io/nvidia/doca/")
            and re.search(rb"403|forbidden|unauthorized|401", result.stderr, re.I)):
        with tempfile.TemporaryDirectory(prefix="dante-public-chart-") as temporary:
            registry = Path(temporary) / "registry.json"
            # Helm also falls back to Docker's store and can auto-detect the
            # platform keychain when a config has no auth entries. An explicit
            # empty entry disables detection while retaining anonymous auth.
            anonymous = '{"auths":{"nvcr.io":{}}}'
            registry.write_text(anonymous)
            registry.chmod(0o600)
            docker = Path(temporary) / "docker"
            docker.mkdir(mode=0o700)
            (docker / "config.json").write_text(anonymous)
            (docker / "config.json").chmod(0o600)
            env = child_environment()
            env["HELM_REGISTRY_CONFIG"] = str(registry)
            env["DOCKER_CONFIG"] = str(docker)
            result = helm(args, check=False, environment=env)
    if check and result.returncode:
        raise ChartError("Upstream Helm chart operation failed: " + diagnostic(result.stderr))
    return result


def diagnostic(raw):
    text = raw.decode("utf-8", "replace")[-6000:]
    for key in (os.environ.get("DANTE_CHART_NGC_KEY"), stored_ngc_key(), *source_credentials().values()):
        if key:
            text = text.replace(key, "[REDACTED]")
    return text.strip()


def helm_environment():
    output = helm(["env"]).stdout.decode()
    result = {}
    for line in output.splitlines():
        if "=" in line:
            key, value = line.split("=", 1)
            values = shlex.split(value)
            if values:
                result[key] = values[0]
    return result


def stored_ngc_key(path=None):
    path = path or os.environ.get("HELM_REGISTRY_CONFIG")
    if not path:
        return ""
    try:
        entry = json.loads(Path(path).read_text()).get("auths", {}).get("nvcr.io", {})
        auth = base64.b64decode(entry.get("auth", "")).decode()
        user, sep, key = auth.partition(":")
        return key if sep and user == "$oauthtoken" else ""
    except (OSError, ValueError, UnicodeError):
        return ""


def login():
    key = os.environ.get("DANTE_CHART_NGC_KEY", "")
    if not key:
        return
    if any(c in key for c in "\r\n\0"):
        raise ChartError("ngc.api_key must be a single-line key")
    target = Path(os.environ["DANTE_CHART_WORK"]) / "registry.json"
    old = os.environ.get("HELM_REGISTRY_CONFIG") or helm_environment().get("HELM_REGISTRY_CONFIG")
    data = json.loads(Path(old).read_text()) if old and Path(old).is_file() else {}
    # Helm reads this standard auth config on its first registry operation.
    # Preparing it offline means explicit source opt-outs never need NGC
    # access. The key is absent from argv, logs and child-process environment.
    data.setdefault("auths", {})["nvcr.io"] = {
        "auth": base64.b64encode(("$oauthtoken:" + key).encode()).decode()
    }
    # A global credsStore takes precedence over file auths. Override only
    # NVCR with a private read-only helper, preserving other registry stores.
    data.setdefault("credHelpers", {})["nvcr.io"] = "dante-chart"
    target.write_text(json.dumps(data))
    target.chmod(0o600)
    directory = target.parent / "bin"
    directory.mkdir(mode=0o700, exist_ok=True)
    helper = directory / "docker-credential-dante-chart"
    helper.write_text('#!/bin/sh\nexec python3 "$DANTE_CHART_HELPER" credential "$@"\n')
    helper.chmod(0o700)


def credential(args):
    if args != ["get"]:
        raise ChartError("Dante chart credentials support read operations only")
    if sys.stdin.read().strip() != "nvcr.io":
        raise ChartError("Dante chart credentials are scoped to nvcr.io")
    key = stored_ngc_key(Path(os.environ["DANTE_CHART_WORK"]) / "registry.json")
    if not key:
        raise ChartError("Dante chart NVCR credentials are unavailable")
    print(json.dumps({"Username": "$oauthtoken", "Secret": key}))


def source_credentials():
    path = Path(os.environ.get("DANTE_CHART_WORK", "/nonexistent")) / "source-credentials.json"
    try:
        return json.loads(path.read_text())
    except (OSError, ValueError):
        return {}


def prepare_source_credentials():
    data = json.loads(os.environ.get("DANTE_CHART_SOURCE_KEYS", "{}"))
    if not isinstance(data, dict):
        raise ChartError("Invalid upstream chart credentials")
    for prefix, key in data.items():
        if not re.fullmatch(r"https://helm\.ngc\.nvidia\.com/[a-z0-9._-]+/[a-z0-9._-]+/?", prefix) or not isinstance(key, str) or any(c in key for c in "\r\n\0"):
            raise ChartError("Invalid upstream NGC repository credentials")
    path = Path(os.environ["DANTE_CHART_WORK"]) / "source-credentials.json"
    path.write_text(json.dumps(data))
    path.chmod(0o600)


def selection(name, version):
    cfg = config()
    ref = cfg.get("charts", {}).get(name, {})
    if not enabled(cfg) or ref.get("enabled") is False:
        cache_event("bypass", reason="chart_disabled" if ref.get("enabled") is False else "registry_disabled")
        return None
    repository = ref.get("repository") or cfg.get("repository", "")
    if not repository:
        cache_event("bypass", reason="no_repository")
        return None
    path = ref.get("path") or name
    version = ref.get("version") or cfg.get("version") or version or "0.0.1"
    repository = repository.removeprefix("oci://").rstrip("/")
    if not re.fullmatch(r"[a-z0-9][a-z0-9.-]*(?::[0-9]+)?(?:/[a-z0-9]+(?:[._-]+[a-z0-9]+)*)+", repository):
        raise ChartError("Chart registry must be an OCI registry/namespace without credentials")
    if not all(NAME.fullmatch(p) for p in path.split("/")) or not SEMVER.fullmatch(version):
        raise ChartError("Chart path and version must be a valid name and semantic version")
    if repository.startswith("nvcr.io/") and (repository + "/" + path).count("/") > 3:
        raise ChartError("NGC charts require flat org/team/chart names")
    return "oci://" + repository + "/" + path, version


def genuinely_missing(stderr, reference, version):
    text = stderr.decode("utf-8", "replace").lower()
    if re.search(r"unauthorized|authentication|access.denied|forbidden|too many requests|timeout|timed out|connection|certificate|no such host|no such file|unsupported.media|invalid.media", text):
        return False
    statuses = re.findall(r"(?:http(?:/\d(?:\.\d)?)?\s+|status(?: code)?[ :=]+|status from (?:head|get) request to \S+:\s*)([1-5]\d\d)\b", text)
    if any(status != "404" for status in statuses):
        return False
    if re.search(r"manifest[_ ]unknown|no such manifest", text):
        return True
    target = reference.removeprefix("oci://").lower() + ":" + version.replace("+", "_").lower()
    return target in text and bool(re.search(r"\b404\b.*\bnot found\b|: not found\b", text))


def checked_members(path_or_bytes):
    source = io.BytesIO(path_or_bytes) if isinstance(path_or_bytes, bytes) else path_or_bytes
    archive = tarfile.open(fileobj=source, mode="r:gz") if isinstance(source, io.BytesIO) else tarfile.open(source, "r:gz")
    files = {}
    total = 0
    with archive:
        for member in archive:
            path = PurePosixPath(member.name)
            if path.is_absolute() or ".." in path.parts or not path.parts:
                raise ChartError("Chart archive contains an unsafe path")
            if member.isdir():
                continue
            if not member.isfile():
                raise ChartError("Chart archive contains a link or special file")
            total += member.size
            if total > MAX_ARCHIVE:
                raise ChartError("Chart archive exceeds the extraction limit")
            stream = archive.extractfile(member)
            raw = stream.read()
            name = path.as_posix()
            if name in files and files[name] != raw:
                raise ChartError("Chart archive contains conflicting duplicate paths")
            files[name] = raw
    roots = {PurePosixPath(name).parts[0] for name in files}
    if len(roots) != 1:
        raise ChartError("Chart archive must contain exactly one chart root")
    root = next(iter(roots))
    if root + "/Chart.yaml" not in files:
        raise ChartError("Chart archive is missing Chart.yaml")
    return root, files


def chart_metadata(path):
    path = Path(path)
    if path.is_dir():
        data = yaml.safe_load((path / "Chart.yaml").read_bytes())
    else:
        root, files = checked_members(path)
        data = yaml.safe_load(files[root + "/Chart.yaml"])
    if not isinstance(data, dict) or not NAME.fullmatch(str(data.get("name", ""))):
        raise ChartError("Chart.yaml has no valid chart name")
    return data


def source_files(path):
    """Walk the chart payload, pruning Helm-ignored build/source directories."""
    path = Path(path)
    ignore = path / ".helmignore"
    rules = ignore.read_text(encoding="utf-8-sig").splitlines() if ignore.is_file() else []
    rules = [line.strip() for line in rules if line.strip() and not line.strip().startswith("#")]
    rules += ["templates/.?*"]

    def ignored(relative, is_directory):
        if ".git" in relative.parts or any(p.startswith(".dante-chart-") for p in relative.parts):
            return True
        for raw in rules:
            if "**" in raw or "\\" in raw or raw.startswith("!"):
                raise ChartError("Unsupported .helmignore rule for source chart identity: " + raw)
            if raw.endswith("/") and not is_directory:
                continue
            pattern = raw.rstrip("/")
            candidate = relative.as_posix() if "/" in pattern else relative.name
            pattern = pattern.lstrip("/")
            parts, actual = pattern.split("/"), candidate.split("/")
            if len(parts) == len(actual) and all(fnmatch.fnmatchcase(a, p) for a, p in zip(actual, parts)):
                return True
        return False

    for directory, dirs, files in os.walk(path, followlinks=False):
        base = Path(directory)
        dirs[:] = sorted(name for name in dirs if not ignored((base / name).relative_to(path), True))
        for name in dirs:
            if (base / name).is_symlink():
                raise ChartError("Source chart contains a directory symlink")
        for name in sorted(files):
            entry = base / name
            if not ignored(entry.relative_to(path), False):
                yield entry


def tree_digest(path, visiting=None):
    path = Path(path).resolve()
    visiting = set() if visiting is None else set(visiting)
    if path in visiting or len(visiting) > 32:
        raise ChartError("Local chart dependencies contain a cycle")
    visiting.add(path)
    digest = hashlib.sha256()
    for entry in sorted(source_files(path)):
        relative = entry.relative_to(path)
        if entry.is_symlink():
            if not entry.resolve().is_relative_to(path):
                raise ChartError("Source chart contains an external symlink")
        if entry.is_file():
            data = entry.read_bytes()
            digest.update(relative.as_posix().encode() + b"\0" + hashlib.sha256(data).digest())
    for dep in (chart_metadata(path).get("dependencies") or []):
        repo = dep.get("repository", "")
        if repo.startswith("file://"):
            target = (path / urllib.parse.unquote(repo[7:])).resolve()
            if target.is_dir() and not target.is_relative_to(path):
                digest.update(repo.encode() + b"\0" + tree_digest(target, visiting).encode())
    return digest.hexdigest()


def metadata(path):
    data = chart_metadata(path)
    version = str(data.get("version", "") or "0.0.1")
    if not Path(path).is_dir():
        result = {"name": data["name"], "version": version}
        annotations = data.get("annotations") or {}
        if not isinstance(annotations, dict):
            raise ChartError("Chart annotations must be a mapping")
        for field, annotation in (("source_version", SOURCE_VERSION), ("source_digest", SOURCE_DIGEST)):
            value = annotations.get(annotation)
            if value:
                if not isinstance(value, str):
                    raise ChartError("Chart source provenance annotations must be strings")
                result[field] = value
        return result
    digest = tree_digest(path)
    base = version if SEMVER.fullmatch(version) else "0.0.1"
    variant = base + ("." if "+" in base else "+") + "source." + digest[:16]
    return {"name": data["name"], "version": variant, "source_version": version, "source_digest": digest}


def archive_identity(path, depth=0):
    if depth > 32:
        raise ChartError("Chart dependency nesting is too deep")
    _, files = checked_members(path)
    digest = hashlib.sha256()
    for name, content in sorted(files.items()):
        if "/charts/" in name and name.endswith(".tgz"):
            value = archive_identity(content, depth + 1).encode()
        else:
            value = hashlib.sha256(content).digest()
        digest.update(name.encode() + b"\0" + value)
    return digest.hexdigest()


def pull_reference(reference, version, destination):
    destination = Path(destination)
    destination.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=".chart-pull-", dir=destination) as temporary:
        result = helm(["pull", reference, "--version", version, "--destination", temporary], check=False)
        if result.returncode:
            if genuinely_missing(result.stderr, reference, version):
                cache_event("miss", reference, version)
                return None
            raise ChartError("Cannot pull registry chart " + reference + ": " + diagnostic(result.stderr))
        archives = list(Path(temporary).glob("*.tgz"))
        if len(archives) != 1:
            raise ChartError("Registry chart pull did not produce one archive")
        data = chart_metadata(archives[0])
        if data["name"] != reference.rsplit("/", 1)[-1] or str(data.get("version")) != version:
            raise ChartError("Registry chart name/version differs from the requested reference")
        output = destination / archives[0].name
        os.replace(archives[0], output)
        cache_event("hit", reference, version, result=result, archive=output)
        return output


def pull(name, version, destination):
    selected = selection(name, version)
    if not selected:
        return {"found": False}
    path = pull_reference(*selected, destination)
    return {"found": path is not None, "path": str(path) if path else ""}


class SafeRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        old, new = urllib.parse.urlsplit(req.full_url), urllib.parse.urlsplit(newurl)
        if old.scheme == "https" and new.scheme != "https":
            raise ChartError("Refusing an insecure chart download redirect")
        result = super().redirect_request(req, fp, code, msg, headers, newurl)
        different_ngc_team = old.hostname == "helm.ngc.nvidia.com" and old.path.split("/")[:3] != new.path.split("/")[:3]
        if (old.hostname, old.port) != (new.hostname, new.port) or different_ngc_team:
            result.remove_header("Authorization")
        return result


def download(url, username="", password=""):
    parsed = urllib.parse.urlsplit(url)
    if parsed.scheme not in ("https", "http") or parsed.username or parsed.password:
        raise ChartError("Chart download requires an HTTP URL without embedded credentials")
    headers = {}
    if not password:
        for prefix, key in source_credentials().items():
            if url.startswith(prefix.rstrip("/") + "/"):
                username, password = "$oauthtoken", key
                break
    if parsed.hostname == "helm.ngc.nvidia.com" and not parsed.path.startswith("/nvidia/") and not password:
        username, password = "$oauthtoken", stored_ngc_key()
    if password:
        headers["Authorization"] = "Basic " + base64.b64encode((username + ":" + password).encode()).decode()
    request = urllib.request.Request(url, headers=headers)
    try:
        with urllib.request.build_opener(SafeRedirect()).open(request, timeout=60) as response:
            data = response.read(MAX_ARCHIVE + 1)
    except urllib.error.HTTPError as exc:
        raise UpstreamHTTPError(exc.code, parsed.hostname) from exc
    except (OSError, urllib.error.URLError) as exc:
        raise ChartError("Upstream chart download failed from " + str(parsed.hostname)) from exc
    if len(data) > MAX_ARCHIVE:
        raise ChartError("Chart download exceeds the size limit")
    return data


def fetch(source, version, destination):
    destination = Path(destination)
    destination.mkdir(parents=True, exist_ok=True)
    if source.startswith(("https://", "http://")):
        repository, marker, name = source.partition("#")
        if marker:
            index_url = repository.rstrip("/") + "/index.yaml"
            index = yaml.safe_load(download(index_url)) or {}
            candidates = index.get("entries", {}).get(name, [])
            candidates = [entry for entry in candidates if str(entry.get("version")) == version or str(entry.get("version")).lstrip("v") == version.lstrip("v")]
            if len(candidates) != 1 or not candidates[0].get("urls"):
                raise ChartError("Upstream chart index does not identify the requested pinned version: " + name + "@" + version)
            url = urllib.parse.urljoin(index_url, candidates[0]["urls"][0])
        else:
            url = repository
        raw = download(url)
        root, files = checked_members(raw)
        data = yaml.safe_load(files[root + "/Chart.yaml"])
        if marker and data.get("name") != name:
            raise ChartError("Upstream archive chart name differs from its index")
        if version and str(data.get("version")).lstrip("v") != version.lstrip("v"):
            raise ChartError("Upstream archive chart version differs from the selected version")
        path = destination / (str(data["name"]) + "-" + str(data["version"]) + ".tgz")
        path.write_bytes(raw)
        return path
    with tempfile.TemporaryDirectory(prefix=".chart-source-", dir=destination) as temporary:
        args = ["pull", source, "--destination", temporary]
        if version:
            args += ["--version", version]
        ensure_source_repository(source)
        upstream_helm(args, source)
        archives = list(Path(temporary).glob("*.tgz"))
        if len(archives) != 1:
            raise ChartError("Upstream chart pull did not produce one archive")
        chart_metadata(archives[0])
        target = destination / archives[0].name
        os.replace(archives[0], target)
        return target


def dependencies(directory, original=None, depth=0):
    if depth > 32:
        raise ChartError("Chart dependency nesting is too deep")
    directory = Path(directory)
    original = Path(original or directory)
    data = chart_metadata(directory)
    lock = yaml.safe_load((directory / "Chart.lock").read_bytes()) if (directory / "Chart.lock").is_file() else {}
    locked = {(d["name"], d.get("repository", "")): str(d["version"]) for d in ((lock or {}).get("dependencies") or [])}
    for dep in (data.get("dependencies") or []):
        name = dep["name"]
        repo = dep.get("repository", "")
        version = locked.get((name, repo), str(dep.get("version", "")))
        charts = directory / "charts"
        charts.mkdir(exist_ok=True)
        bundled = next((p.parent for p in charts.glob("*/Chart.yaml") if chart_metadata(p.parent)["name"] == name), None)
        if bundled:
            relative = bundled.relative_to(directory)
            dependencies(bundled, original / relative, depth + 1)
            continue
        existing = []
        for archive in charts.glob("*.tgz"):
            meta = chart_metadata(archive)
            if meta["name"] == name and (not SEMVER.fullmatch(version) or str(meta["version"]).lstrip("v") == version.lstrip("v")):
                existing.append(archive)
        if existing:
            continue
        if repo.startswith("file://"):
            source = (original / urllib.parse.unquote(repo[7:])).resolve()
            child = charts / name
            shutil.copytree(source, child)
            dependencies(child, source, depth + 1)
            continue
        if not SEMVER.fullmatch(version):
            # Helm is the authority for unpinned version constraints. Keep its
            # dependency resolution rather than implementing SemVer ordering.
            helm(["dependency", "build", str(directory)])
            return
        cached = pull(name, version, str(charts))
        if not cached["found"]:
            if repo.startswith("oci://"):
                source = repo.rstrip("/") + "/" + name
            elif repo.startswith(("https://", "http://")):
                source = repo + "#" + name
            elif repo.startswith(("@", "alias:")):
                source = repo.removeprefix("@").removeprefix("alias:") + "/" + name
            else:
                raise ChartError("Dependency is neither bundled nor resolvable: " + name)
            fetch(source, version, charts)


def package(source, destination, release_version=None, repository="", revision=""):
    source = Path(source).resolve()
    chart = metadata(source)
    if release_version:
        if not SEMVER.fullmatch(release_version):
            raise ChartError("Source release version must be semantic")
        chart["version"] = release_version
    destination = Path(destination).resolve()
    destination.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="dante-chart-package-") as temporary:
        staged = Path(temporary) / chart["name"]
        staged.mkdir()
        for entry in source_files(source):
            target = staged / entry.relative_to(source)
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(entry, target)
        data = chart_metadata(staged)
        data["version"] = chart["version"]
        annotations = data.get("annotations") or {}
        if not isinstance(annotations, dict):
            raise ChartError("Chart annotations must be a mapping")
        data["annotations"] = annotations
        annotations.update({SOURCE_DIGEST: chart["source_digest"], SOURCE_VERSION: chart["source_version"]})
        if repository:
            data["annotations"]["org.opencontainers.image.source"] = repository
        if revision:
            data["annotations"]["org.opencontainers.image.revision"] = revision
        (staged / "Chart.yaml").write_text(yaml.safe_dump(data, sort_keys=False))
        dependencies(staged, source)
        helm(["package", str(staged), "--destination", str(destination)])
    result = destination / (chart["name"] + "-" + chart["version"] + ".tgz")
    if not result.is_file():
        raise ChartError("Helm did not produce the expected source chart package")
    return dict(chart, path=str(result))


def publish(archive):
    data = chart_metadata(archive)
    selected = selection(data["name"], str(data["version"]))
    if not selected:
        raise ChartError("Chart publication requires an enabled chart registry")
    reference, version = selected
    if reference.rsplit("/", 1)[-1] != data["name"] or version != str(data["version"]):
        raise ChartError("Publication overrides must match the package's original chart name and version")
    with tempfile.TemporaryDirectory(prefix="dante-chart-existing-") as temporary:
        existing = pull_reference(reference, version, temporary)
        if existing:
            if archive_identity(existing) != archive_identity(archive):
                raise ChartError("Chart version collision; retaining existing " + reference + ":" + version)
        else:
            helm(["push", str(archive), reference.rsplit("/", 1)[0]])
            verified = pull_reference(reference, version, temporary)
            if not verified or archive_identity(verified) != archive_identity(archive):
                raise ChartError("Published chart did not round-trip with identical contents")
    return {"reference": reference + ":" + version}


def hydrate(root):
    root = Path(root).resolve()
    paths = sorted((p.parent for p in root.rglob("Chart.yaml") if ".git" not in p.parts), key=lambda p: (len(p.parts), str(p)))
    if (root / "Chart.yaml").is_file() and root not in paths:
        paths.insert(0, root)
    # Freeze identities before replacing any parent or adding dependencies.
    plans = [(path, metadata(path)) for path in paths]
    configured = config().get("charts", {})

    def explicitly_selected(chart):
        ref = configured.get(chart["name"], {})
        return "enabled" in ref or any(ref.get(key) for key in ("repository", "path", "version"))

    restored = set()
    for path, chart in plans:
        if path in restored:
            continue
        selected = selection(chart["name"], chart["version"])
        if not selected:
            continue
        changed_version = selected[1] != chart["version"]
        # An explicitly selected descendant has its own policy and pristine
        # identity. Do not let a parent package replace it before that policy
        # can be applied (including an explicit child opt-out).
        protected = [candidate.relative_to(path) for candidate, child in plans
                     if candidate != path and candidate.is_relative_to(path) and explicitly_selected(child)]

        def protected_path(relative):
            return any(relative.is_relative_to(child) for child in protected)

        with tempfile.TemporaryDirectory(prefix="dante-chart-hydrate-") as temporary:
            result = pull(chart["name"], chart["version"], temporary)
            if not result["found"]:
                continue
            archive_root, files = checked_members(result["path"])
            info = yaml.safe_load(files[archive_root + "/Chart.yaml"])
            if not changed_version and info.get("annotations", {}).get(SOURCE_DIGEST) != chart["source_digest"]:
                raise ChartError("Cached source chart provenance does not match the pristine input: " + chart["name"])
            originals = {p.relative_to(path): p.read_bytes() for p in path.rglob("Chart.yaml")}
            old_payload = {entry.relative_to(path) for entry in source_files(path)} if changed_version else set()
            if changed_version:
                incoming = {Path(*PurePosixPath(name).parts[1:]) for name in files}
                emptied = set()
                for relative in old_payload - incoming:
                    if protected_path(relative):
                        continue
                    target = path / relative
                    target.unlink()
                    emptied.update(parent for parent in target.parents if parent != path and parent.is_relative_to(path))
                # Only remove directories emptied by payload pruning. Ignored
                # build trees and explicitly managed child charts stay intact.
                for directory in sorted(emptied, key=lambda item: len(item.parts), reverse=True):
                    try:
                        directory.rmdir()
                    except OSError:
                        pass
            for name, raw in files.items():
                relative = Path(*PurePosixPath(name).parts[1:])
                if protected_path(relative):
                    continue
                target = path / relative
                if target.is_symlink() or any(parent.is_symlink() for parent in target.parents if parent.is_relative_to(path)):
                    raise ChartError("Cannot hydrate through a chart symlink")
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_bytes(raw)
            # Default cache selections retain source metadata and dependency
            # constraints. An explicit version instead selects that package's
            # metadata; Helm remains the authority for parent compatibility.
            if not changed_version:
                for relative, raw in originals.items():
                    if not protected_path(relative):
                        (path / relative).write_bytes(raw)
            # A parent may intentionally exclude another standalone chart
            # (NICo excludes helm/rest/). Only skip children actually supplied
            # by its package, not every descendant of the source directory.
            for candidate, _ in plans:
                if candidate.is_relative_to(path):
                    relative = candidate.relative_to(path) / "Chart.yaml"
                    supplied = archive_root + "/" + relative.as_posix() in files
                    removed_by_override = changed_version and relative in old_payload
                    if not protected_path(relative) and (supplied or removed_by_override):
                        restored.add(candidate)
            print("Using published source chart " + chart["name"] + "@" + selected[1], file=sys.stderr)


def option(args, name, default=""):
    for index, value in enumerate(args):
        if value.startswith(name + "="):
            return value.split("=", 1)[1]
        if value == name and index + 1 < len(args):
            return args[index + 1]
    return default


def repository_file(args=()):
    env = helm_environment()
    return (Path(option(args, "--repository-config", env["HELM_REPOSITORY_CONFIG"])),
            Path(option(args, "--repository-cache", env["HELM_REPOSITORY_CACHE"])))


def defer_repository(args):
    # Helm's repo add normally downloads an index immediately. Persist the
    # same registration, but obtain the upstream index only on source fallback.
    indexes = operands(args, 0)
    if len(indexes) != 4 or [args[index] for index in indexes[:2]] != ["repo", "add"]:
        return False
    name, url = (args[index] for index in indexes[2:])
    if not NAME.fullmatch(name) or not url.startswith(("http://", "https://")):
        return False
    path, cache = repository_file(args)
    path.parent.mkdir(parents=True, exist_ok=True)
    cache.mkdir(parents=True, exist_ok=True)
    entries = yaml.safe_load(path.read_bytes()) if path.is_file() else {}
    entries = entries or {}
    entries.setdefault("apiVersion", "v1")
    password = option(args, "--password")
    if flag_enabled(args, "--password-stdin"):
        password = sys.stdin.read().rstrip("\r\n")
    entry = {"name": name, "url": url, "username": option(args, "--username"), "password": password,
             "pass_credentials_all": flag_enabled(args, "--pass-credentials"),
             "insecure_skip_tls_verify": flag_enabled(args, "--insecure-skip-tls-verify"),
             "caFile": option(args, "--ca-file"), "certFile": option(args, "--cert-file"), "keyFile": option(args, "--key-file")}
    repos = entries.get("repositories", []) or []
    existing = next((item for item in repos if item.get("name") == name), None)
    if existing and not flag_enabled(args, "--force-update"):
        if all(existing.get(key, False if isinstance(value, bool) else "") == value for key, value in entry.items()):
            return True
        raise ChartError("Chart repository name already exists; use --force-update to replace it: " + name)
    repos = [item for item in repos if item.get("name") != name]
    repos.append(entry)
    entries["repositories"] = repos
    fd, temporary = tempfile.mkstemp(prefix=".dante-chart-repositories-", dir=path.parent)
    try:
        with os.fdopen(fd, "w") as stream:
            yaml.safe_dump(entries, stream, sort_keys=False)
        os.chmod(temporary, 0o600)
        os.replace(temporary, path)
    finally:
        if Path(temporary).exists():
            Path(temporary).unlink()
    index = cache / (name + "-index.yaml")
    if not index.exists():
        index.write_text("apiVersion: v1\nentries: {}\n")
    return True


def ensure_source_repository(source, args=()):
    if "://" in source or source.startswith(("/", ".")) or "/" not in source:
        return
    name = source.split("/", 1)[0]
    update = ["repo", "update", name]
    for flag in ("--repository-config", "--repository-cache"):
        value = option(args, flag)
        if value:
            update.extend([flag, value])
    helm(update)


# Flags whose arguments must not be mistaken for release/chart operands. All
# other flags are booleans; unknown command forms retain Helm's own parsing.
VALUE_FLAGS = {"--namespace", "-n", "--kubeconfig", "--kube-context", "--kube-apiserver", "--kube-token", "--kube-tls-server-name",
               "--kube-ca-file", "--kube-as-user", "--kube-as-group", "--registry-config", "--repository-config",
               "--repository-cache", "--timeout", "--version", "--values", "-f", "--set", "--set-string", "--set-json",
               "--set-file", "--set-literal", "--description", "--labels", "-l", "--output", "-o", "--output-dir", "--show-only", "-s",
               "--post-renderer", "--post-renderer-args", "--history-max", "--name-template", "--release-name",
               "--destination", "-d", "--untardir", "--repo", "--username", "--password", "--ca-file", "--cert-file",
               "--key-file", "--api-versions", "--kube-version", "--keyring", "--burst-limit", "--qps"}


def flag_enabled(args, name):
    result = False
    for value in args:
        if value == name or value == name + "=true":
            result = True
        elif value == name + "=false":
            result = False
    return result


def operands(args, start=1):
    result = []
    index = start
    while index < len(args):
        value = args[index]
        if value == "--":
            result.extend(range(index + 1, len(args)))
            break
        elif value in VALUE_FLAGS:
            index += 2
        elif value.startswith("-"):
            index += 1
        else:
            result.append(index)
            index += 1
    return result


def cached_command(args):
    cfg = config()
    if not enabled(cfg) or not args:
        return args
    indexes = operands(args, 0)
    if not indexes or any(flag_enabled(args, flag) for flag in ("--help", "-h")):
        return args
    operation = args[indexes[0]]
    # Helmfile can use Helm's historical fetch alias for OCI chart downloads.
    # Keep the original argv intact for a genuine cache-miss fallback.
    if operation == "fetch":
        operation = "pull"
    indexes = indexes[1:]
    if operation == "repo" and defer_repository(args):
        return None
    if operation == "repo" and indexes and args[indexes[0]] == "update":
        return None
    if operation == "dependency" and 1 <= len(indexes) <= 2 and args[indexes[0]] in ("build", "update"):
        path = args[indexes[1]] if len(indexes) == 2 else "."
        dependencies(Path(path))
        return None
    if operation not in ("install", "upgrade", "template", "pull", "show"):
        return args
    if operation == "show":
        if len(indexes) < 2:
            return args
        index = indexes[1]
    elif operation == "pull":
        if len(indexes) != 1:
            return args
        index = indexes[0]
    elif operation == "install" and ("--generate-name" in args or option(args, "--name-template")):
        if len(indexes) != 1:
            return args
        index = indexes[0]
    elif operation == "template" and len(indexes) == 1:
        index = indexes[0]
    else:
        if len(indexes) != 2:
            return args
        index = indexes[1]
    source = args[index]
    # Local charts were hydrated before site-specific mutation. A later pull
    # here would discard private values and the caller's audited chart patches.
    if Path(source).exists() or source.startswith(("/", ".")):
        cache_event("bypass", reason="local_chart")
        return args
    if source in cfg.get("skip_references", []):
        cache_event("bypass", reason="explicit_source")
        ensure_source_repository(source, args)
        return args
    name = source.rstrip("/").rsplit("/", 1)[-1]
    version = option(args, "--version")
    if name.endswith(".tgz"):
        match = re.fullmatch(r"(.+)-(v?\d+\.\d+\.\d+(?:[-+].+)?)\.tgz", name)
        if not match:
            return args
        name, embedded_version = match.groups()
        version = version or embedded_version
    if not NAME.fullmatch(name):
        return args
    selected = selection(name, version)
    if not selected:
        ensure_source_repository(source, args)
        return args
    cache = Path(os.environ["DANTE_CHART_WORK"]) / "downloads"
    path = pull_reference(*selected, cache)
    if path is None:
        if source.startswith("oci://nvcr.io/nvidia/doca/"):
            # Retry only the public vendor download through its scoped auth
            # adapter. The eventual cluster install/upgrade executes once.
            path = fetch(source, version, cache / "upstream")
        else:
            ensure_source_repository(source, args)
            return args
    else:
        print("Using published chart " + name + "@" + selected[1], file=sys.stderr)
    if operation == "pull":
        destination = Path(option(args, "--destination", option(args, "-d", ".")))
        destination.mkdir(parents=True, exist_ok=True)
        if flag_enabled(args, "--untar"):
            root, files = checked_members(path)
            unpack = destination / option(args, "--untardir", ".")
            for member, raw in files.items():
                target = unpack / member
                if target.is_symlink() or any(p.is_symlink() for p in target.parents):
                    raise ChartError("Cannot unpack a chart through a symlink")
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_bytes(raw)
        else:
            shutil.copyfile(path, destination / path.name)
        return None
    args = list(args)
    args[index] = str(path)
    # A cached local archive must not retain an upstream --repo flag.
    for flag in ("--repo", "--username", "--password"):
        while flag in args:
            index = args.index(flag)
            del args[index:index + 2]
        args = [arg for arg in args if not arg.startswith(flag + "=")]
    return args


def main():
    op, args = sys.argv[1], sys.argv[2:]
    if op == "login":
        login()
        return
    if op == "credential":
        credential(args)
        return
    if op == "source-credentials":
        prepare_source_credentials()
        return
    if op == "helm":
        selected = cached_command(args)
        if selected is not None:
            os.execvpe(real_helm()[0], real_helm() + selected, child_environment())
        return
    if op == "hydrate":
        hydrate(args[0])
        return
    if op == "metadata":
        result = metadata(args[0])
    elif op == "pull":
        result = pull(*args)
    elif op == "fetch":
        result = {"path": str(fetch(*args))}
    elif op == "package":
        result = package(*args)
    elif op == "package-release":
        result = package(*args)
    elif op == "publish":
        result = publish(args[0])
    else:
        raise ChartError("Unknown chart operation")
    print(json.dumps(result, sort_keys=True))


if __name__ == "__main__":
    try:
        main()
    except (ChartError, OSError, ValueError, yaml.YAMLError, tarfile.TarError) as error:
        if isinstance(error, UpstreamHTTPError) and len(sys.argv) > 1 and sys.argv[1] == "fetch":
            print(json.dumps({"upstream_http_status": error.status, "upstream_host": error.host}))
        print("DANTE chart cache: " + diagnostic(str(error).encode()), file=sys.stderr)
        sys.exit(1)
