# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Chart integrity and fallback checks without registry or cluster mutations."""

import importlib.util
import contextlib
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile
import unittest
import urllib.request
from unittest.mock import patch

import yaml

spec = importlib.util.spec_from_file_location("chart_cache", Path(__file__).with_name("chart-cache.py"))
cache = importlib.util.module_from_spec(spec)
spec.loader.exec_module(cache)


def archive(path, files, mtime=0):
    with tarfile.open(path, "w:gz") as output:
        for name, content in files.items():
            raw = content.encode() if isinstance(content, str) else content
            entry = tarfile.TarInfo(name)
            entry.size, entry.mtime = len(raw), mtime
            output.addfile(entry, io.BytesIO(raw))
    return path


class ChartCache(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        environment = patch.dict(os.environ, {"DANTE_CHART_CONFIG": json.dumps({"repository": "nvcr.io/org/team"}),
                                              "DANTE_CHART_WORK": str(self.root)})
        environment.start()
        self.addCleanup(environment.stop)

    def source(self, name="sample", version="1.2.3"):
        directory = self.root / name
        directory.mkdir()
        (directory / "Chart.yaml").write_text(f"apiVersion: v2\nname: {name}\nversion: {version}\ndependencies:\n  # None\n")
        (directory / "values.yaml").write_text("replicas: 1\n")
        return directory

    def test_only_manifest_absence_is_a_cache_miss(self):
        ref, version = "oci://nvcr.io/org/team/chart", "1.2.3+source.abcd"
        for diagnostic in (b"Error: nvcr.io/org/team/chart:1.2.3_source.abcd: not found",
                           b"Error: manifest_unknown: no such manifest"):
            self.assertTrue(cache.genuinely_missing(diagnostic, ref, version))
        for diagnostic in (b"401 unauthorized: manifest unknown", b"403 Forbidden: not found", b"502 Bad Gateway",
                           b"connection timeout", b"certificate verify failed", b"unsupported media type",
                           b"Error: nvcr.io/other/chart:1.2.3_source.abcd: not found",
                           b"open registry.json: no such file or directory", b"status code 500: manifest unknown"):
            with self.subTest(diagnostic=diagnostic):
                self.assertFalse(cache.genuinely_missing(diagnostic, ref, version))

    def test_pull_rejects_wrong_chart_or_version(self):
        def fake_helm(args, **kwargs):
            target = Path(args[args.index("--destination") + 1]) / "chart.tgz"
            archive(target, {"wrong/Chart.yaml": "apiVersion: v2\nname: wrong\nversion: 1.0.0\n"})
            return subprocess.CompletedProcess(args, 0, b"", b"")
        with patch.object(cache, "helm", side_effect=fake_helm):
            with self.assertRaisesRegex(cache.ChartError, "differs"):
                cache.pull_reference("oci://nvcr.io/org/team/chart", "1.0.0", self.root / "downloads")

    def test_pull_identity_events_preserve_stdout_and_hide_private_output(self):
        reference, version = "oci://nvcr.io/org/team/chart", "1.0.0+source.abcd"
        digest = "a" * 64
        def fake_helm(args, **kwargs):
            target = Path(args[args.index("--destination") + 1]) / "chart.tgz"
            archive(target, {"chart/Chart.yaml": f"apiVersion: v2\nname: chart\nversion: {version}\n",
                             "chart/values.yaml": "password: private-values-must-not-log\n"})
            return subprocess.CompletedProcess([], 0, b"private-helm-output\n", ("private-helm-error\nDigest: sha256:" + digest + "\n").encode())
        stdout, stderr = io.StringIO(), io.StringIO()
        with patch.object(cache, "helm", side_effect=fake_helm), contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
            path = cache.pull_reference(reference, version, self.root / "downloads")
        self.assertEqual(stdout.getvalue(), "")
        line = stderr.getvalue().strip()
        self.assertTrue(line.startswith("DANTE_CHART_CACHE "))
        event = json.loads(line.removeprefix("DANTE_CHART_CACHE "))
        self.assertEqual(event, {"event": "hit", "reference": reference + ":1.0.0_source.abcd", "version": version,
                                 "manifest_digest": "sha256:" + digest,
                                 "package_sha256": hashlib.sha256(path.read_bytes()).hexdigest()})
        self.assertNotIn("private-", line)
        stderr = io.StringIO()
        with contextlib.redirect_stderr(stderr):
            cache.cache_event("hit", "oci://user:private-password@registry.example/chart", version)
            cache.cache_event("miss", reference, "private-version-credential")
        self.assertEqual(stderr.getvalue(), "")

    def test_only_genuine_miss_emits_miss_and_disabled_selection_emits_bypass(self):
        reference, version = "oci://nvcr.io/org/team/chart", "1.0.0"
        stderr = io.StringIO()
        with patch.object(cache, "helm", return_value=subprocess.CompletedProcess([], 1, b"", b"manifest_unknown: no such manifest")), contextlib.redirect_stderr(stderr):
            self.assertIsNone(cache.pull_reference(reference, version, self.root / "downloads"))
        self.assertEqual(json.loads(stderr.getvalue().removeprefix("DANTE_CHART_CACHE ")),
                         {"event": "miss", "reference": reference + ":" + version, "version": version})
        stderr = io.StringIO()
        with patch.object(cache, "helm", return_value=subprocess.CompletedProcess([], 1, b"", b"403 Forbidden")), contextlib.redirect_stderr(stderr):
            with self.assertRaises(cache.ChartError):
                cache.pull_reference(reference, version, self.root / "downloads")
        self.assertEqual(stderr.getvalue(), "")
        with patch.object(cache, "config", return_value={"enabled": False}), patch.object(cache, "helm") as helm, contextlib.redirect_stderr(stderr):
            self.assertEqual(cache.pull("chart", version, self.root / "downloads"), {"found": False})
        helm.assert_not_called()
        self.assertEqual(json.loads(stderr.getvalue().removeprefix("DANTE_CHART_CACHE ")),
                         {"event": "bypass", "reason": "registry_disabled"})

    def test_source_version_tracks_only_chart_payload(self):
        source = self.source()
        (source / ".helmignore").write_text(".dpf-src/\n.git/\n*.bak\n")
        before = cache.metadata(source)
        self.assertTrue(before["version"].startswith("1.2.3+source."))
        (source / ".dpf-src").mkdir()
        (source / ".dpf-src" / "generated").write_text("build checkout")
        (source / "values.bak").write_text("old config")
        self.assertEqual(before, cache.metadata(source))
        (source / "values.yaml").write_text("replicas: 2\n")
        self.assertNotEqual(before["source_digest"], cache.metadata(source)["source_digest"])
        unknown = self.source("unknown", "HEAD")
        self.assertTrue(cache.metadata(unknown)["version"].startswith("0.0.1+source."))

    def test_external_file_dependencies_participate_in_identity(self):
        parent, child = self.source("parent"), self.source("child")
        with (parent / "Chart.yaml").open("a") as stream:
            stream.write("- name: child\n  version: 1.2.3\n  repository: file://../child\n")
        before = cache.metadata(parent)
        (child / "values.yaml").write_text("replicas: 2\n")
        self.assertNotEqual(before["source_digest"], cache.metadata(parent)["source_digest"])

    def test_hydration_preserves_metadata_and_ignored_worktrees(self):
        source = self.source()
        (source / ".helmignore").write_text(".dpf-src/\n")
        (source / ".dpf-src").mkdir()
        (source / ".dpf-src" / "keep").write_text("existing checkout")
        original = (source / "Chart.yaml").read_bytes()
        meta = cache.metadata(source)
        chart = yaml.safe_load(original)
        chart["version"] = meta["version"]
        chart["annotations"] = {cache.SOURCE_DIGEST: meta["source_digest"]}
        package = archive(self.root / "sample.tgz", {"sample/Chart.yaml": yaml.safe_dump(chart),
                                                    "sample/values.yaml": "replicas: 1\n",
                                                    "sample/charts/dep/Chart.yaml": "name: dep\nversion: 0.1.0\n"})
        with patch.object(cache, "pull", return_value={"found": True, "path": str(package)}):
            cache.hydrate(source)
        self.assertEqual((source / "Chart.yaml").read_bytes(), original)
        self.assertEqual((source / ".dpf-src" / "keep").read_text(), "existing checkout")
        self.assertTrue((source / "charts/dep/Chart.yaml").is_file())

    def test_bad_provenance_and_denial_leave_source_untouched(self):
        source = self.source()
        before = {p.name: p.read_bytes() for p in source.iterdir()}
        package = archive(self.root / "bad.tgz", {"sample/Chart.yaml": "name: sample\nversion: 1.2.3\n",
                                                 "sample/values.yaml": "replicas: 100\n"})
        with patch.object(cache, "pull", return_value={"found": True, "path": str(package)}):
            with self.assertRaisesRegex(cache.ChartError, "provenance"):
                cache.hydrate(source)
        self.assertEqual(before, {p.name: p.read_bytes() for p in source.iterdir()})
        with patch.object(cache, "pull", side_effect=cache.ChartError("403 Forbidden")):
            with self.assertRaisesRegex(cache.ChartError, "403"):
                cache.hydrate(source)
        self.assertEqual(before, {p.name: p.read_bytes() for p in source.iterdir()})

    def test_archive_identity_ignores_tar_timestamps_and_preserves_content(self):
        files = {"sample/Chart.yaml": "name: sample\nversion: 1.2.3\n", "sample/values.yaml": "a: 1\n"}
        one = archive(self.root / "one.tgz", files)
        two = archive(self.root / "two.tgz", files, 123)
        self.assertEqual(cache.archive_identity(one), cache.archive_identity(two))
        files["sample/values.yaml"] = "a: 2\n"
        archive(two, files)
        self.assertNotEqual(cache.archive_identity(one), cache.archive_identity(two))
        with patch.object(cache, "pull_reference", return_value=two), patch.object(cache, "helm") as helm:
            with self.assertRaisesRegex(cache.ChartError, "collision"):
                cache.publish(one)
            helm.assert_not_called()

    def test_unsafe_archive_never_extracts(self):
        package = archive(self.root / "unsafe.tgz", {"sample/Chart.yaml": "name: sample\nversion: 1.0.0\n", "../escape": "bad"})
        with self.assertRaisesRegex(cache.ChartError, "unsafe"):
            cache.checked_members(package)
        self.assertFalse((self.root / "escape").exists())

    def test_empty_dependencies_do_not_contact_upstream(self):
        with patch.object(cache, "helm") as helm:
            cache.dependencies(self.source())
        helm.assert_not_called()

    def test_release_package_preserves_name_and_source_provenance(self):
        source = self.source("nats-event-bus", "0.2.0")
        original = (source / "Chart.yaml").read_bytes()
        destination = self.root / "packages"
        def fake_helm(args, **kwargs):
            self.assertEqual(args[0], "package")
            staged = Path(args[1])
            data = yaml.safe_load((staged / "Chart.yaml").read_bytes())
            self.assertEqual(data["name"], "nats-event-bus")
            self.assertEqual(data["version"], "2.9.0")
            self.assertEqual(data["annotations"][cache.SOURCE_VERSION], "0.2.0")
            self.assertEqual(data["annotations"]["org.opencontainers.image.revision"], "release-commit")
            archive(destination / "nats-event-bus-2.9.0.tgz", {"nats-event-bus/Chart.yaml": yaml.safe_dump(data)})
            return subprocess.CompletedProcess(args, 0, b"", b"")
        with patch.object(cache, "helm", side_effect=fake_helm):
            result = cache.package(source, destination, "2.9.0", "https://github.com/dsx-ai-factory/dsx-exchange.git", "release-commit")
        self.assertEqual(result["version"], "2.9.0")
        self.assertEqual(result["source_version"], "0.2.0")
        self.assertEqual(cache.metadata(result["path"])["source_version"], "0.2.0")
        self.assertEqual(cache.metadata(result["path"])["source_digest"], result["source_digest"])
        self.assertEqual((source / "Chart.yaml").read_bytes(), original)

    def test_public_source_retry_is_read_only_and_separate_from_destination(self):
        source = "oci://nvcr.io/nvidia/doca/dpu-networking"
        denied = subprocess.CompletedProcess([], 1, b"", b"403 Forbidden")
        success = subprocess.CompletedProcess([], 0, b"", b"")
        seen = []
        def run(args, **kwargs):
            seen.append(kwargs)
            if "environment" in kwargs:
                path = Path(kwargs["environment"]["HELM_REGISTRY_CONFIG"])
                self.assertEqual(json.loads(path.read_text()), {"auths": {"nvcr.io": {}}})
                return success
            return denied
        with patch.object(cache, "helm", side_effect=run):
            cache.upstream_helm(["pull", source], source)
        self.assertEqual(len(seen), 2)
        self.assertFalse(Path(seen[1]["environment"]["HELM_REGISTRY_CONFIG"]).exists())
        for args, ref in ((["pull", "oci://nvcr.io/org/team/chart"], "oci://nvcr.io/org/team/chart"),
                          (["upgrade", "release", source], source)):
            with patch.object(cache, "helm", return_value=denied) as helm:
                with self.assertRaises(cache.ChartError):
                    cache.upstream_helm(args, ref)
                self.assertEqual(helm.call_count, 1)

    def test_source_credentials_are_scoped_private_and_redacted(self):
        prefix = "https://helm.ngc.nvidia.com/source/team"
        key = "synthetic-upstream-key"
        with patch.dict(os.environ, {"DANTE_CHART_SOURCE_KEYS": json.dumps({prefix: key})}):
            cache.prepare_source_credentials()
        stored = self.root / "source-credentials.json"
        self.assertEqual(stored.stat().st_mode & 0o777, 0o600)
        self.assertNotIn(key, cache.diagnostic(("denied " + key).encode()))
        requests = []
        class Response:
            def __enter__(self): return self
            def __exit__(self, *args): pass
            def read(self, limit): return b"data"
        class Opener:
            def open(self, request, **kwargs):
                requests.append(request)
                return Response()
        with patch.object(cache.urllib.request, "build_opener", return_value=Opener()), \
                patch.object(cache, "stored_ngc_key", return_value=""):
            for url in (prefix + "/index.yaml", prefix + "-other/index.yaml", "https://other.example/charts/index.yaml",
                        "https://helm.ngc.nvidia.com/nvidia/index.yaml"):
                cache.download(url)
        self.assertTrue(requests[0].has_header("Authorization"))
        self.assertTrue(all(not request.has_header("Authorization") for request in requests[1:]))
        for url in ("https://other.example/charts", "https://helm.ngc.nvidia.com/other/team/chart.tgz"):
            request = cache.SafeRedirect().redirect_request(requests[0], None, 302, "redirect", {}, url)
            self.assertFalse(request.has_header("Authorization"))

    def test_identical_duplicate_archive_paths_are_supported_but_conflicts_fail(self):
        target = self.root / "duplicates.tgz"
        def write(second):
            with tarfile.open(target, "w:gz") as output:
                for content in (b"name: sample\nversion: 1.0.0\n", second):
                    entry = tarfile.TarInfo("sample/Chart.yaml")
                    entry.size = len(content)
                    output.addfile(entry, io.BytesIO(content))
        write(b"name: sample\nversion: 1.0.0\n")
        self.assertEqual(len(cache.checked_members(target)[1]), 1)
        write(b"name: sample\nversion: 2.0.0\n")
        with self.assertRaisesRegex(cache.ChartError, "conflicting"):
            cache.checked_members(target)


if __name__ == "__main__":
    unittest.main()
