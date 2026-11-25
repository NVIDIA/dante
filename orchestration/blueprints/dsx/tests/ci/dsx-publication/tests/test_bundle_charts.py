# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify deterministic chart suffixing, safe archives and immutable publication."""

import hashlib
import importlib.util
import io
import json
from pathlib import Path
import subprocess
import tarfile
import tempfile
import threading
import time
import unittest
from unittest import mock

import yaml


spec = importlib.util.spec_from_file_location("bundle_charts", Path(__file__).resolve().parents[1] / "bundle-charts.py")
charts = importlib.util.module_from_spec(spec)
spec.loader.exec_module(charts)
REPOSITORY = "nvcr.io/example/team"
VERSION = "1.2.3-rc.1+build.7"
REFERENCE = REPOSITORY + "/example:1.2.3-rc.1-dev_build.7"
DIGEST = "sha256:" + "a" * 64


def archive(path, entries=None, mtime=42, reverse=False):
    if entries is None:
        metadata = (f"apiVersion: v2\nname: example\nversion: {VERSION} # keep comment\n"
                    "appVersion: '1.0'\ndependencies:\n- name: child\n  version: 2.3.4\n  repository: file://charts/child\n")
        entries = {"example/Chart.yaml": metadata.encode(), "example/values.yaml": b"image: example:original\n",
                   "example/charts/child/Chart.yaml": b"apiVersion: v2\nname: child\nversion: 2.3.4\n",
                   "example/charts/nested-2.0.0.tgz": b"opaque dependency archive", "example/Chart.lock": b"untouched lock"}
    with tarfile.open(path, "w:gz") as result:
        members = entries.items() if isinstance(entries, dict) else entries
        for name, data in sorted(members, key=lambda item: item[0], reverse=reverse):
            member = tarfile.TarInfo(name)
            member.mtime = mtime
            member.uid = mtime
            member.gid = mtime
            member.uname = str(mtime)
            member.mode = 0o644
            if isinstance(data, bytes):
                member.size = len(data)
                result.addfile(member, io.BytesIO(data))
            else:
                member.type = data[0]
                member.linkname = "../../escape"
                result.addfile(member)
    return entries


class VersionAndArchiveTests(unittest.TestCase):
    def test_semver_prerelease_and_metadata(self):
        for original, expected in (("1.2.3", "1.2.3-test"), ("1.2.3-rc.1", "1.2.3-rc.1-test"),
                                   (VERSION, "1.2.3-rc.1-test+build.7"), ("0.0.0+012", "0.0.0-test+012"),
                                   ("v1.17.1", "v1.17.1-test")):
            self.assertEqual(charts.suffixed_version(original, "test"), expected)
        for invalid in ("1.2", "vv1.2.3", "01.2.3", "1.2.3-01", "1.2.3+", "1.2.3/../../escape"):
            with self.assertRaises(ValueError):
                charts.suffixed_version(invalid, "test")
        for invalid in ("", "a" * 129, "tag\n", "path/tag", "name:tag", "name+build", "white space"):
            with self.assertRaises(ValueError):
                charts.suffixed_version("1.2.3", invalid)

    def test_literal_user_tags_are_preserved_when_resulting_semver_is_valid(self):
        for tag in ("gg-test-1.0.0", "123", "0", "UPPER", "release.1", "a" * 17):
            with self.subTest(tag=tag):
                self.assertEqual(charts.suffixed_version("1.2.3", tag), "1.2.3-" + tag)
                self.assertEqual(charts.suffixed_version(VERSION, tag), "1.2.3-rc.1-" + tag + "+build.7")

    def test_other_oci_tags_have_valid_deterministic_distinct_chart_versions(self):
        values = ("under_score", "_", "two..dots", "trailing.", "01", "release.01", "a" * 128)
        results = []
        for tag in values:
            with self.subTest(tag=tag):
                result = charts.suffixed_version("1.2.3", tag)
                self.assertRegex(result, r"^1\.2\.3-b[0-9a-f]{32}$")
                self.assertIsNotNone(charts.semver(result))
                self.assertLessEqual(len(result), 128)
                self.assertEqual(charts.suffixed_version("1.2.3", tag), result)
                results.append(result)
        self.assertEqual(len(set(results)), len(values))

    def test_compact_chart_identity_includes_original_prerelease_and_metadata(self):
        versions = ("1.2.3-rc.1+build.1", "1.2.3-rc.2+build.1", "1.2.3-rc.1+build.2")
        results = [charts.suffixed_version(version, "under_score") for version in versions]
        self.assertEqual(len(set(results)), len(versions))
        for result in results:
            self.assertRegex(result, r"^1\.2\.3-b[0-9a-f]{32}$")
        self.assertRegex(charts.suffixed_version("v1.2.3", "under_score"), r"^v1\.2\.3-b[0-9a-f]{32}$")

    def test_long_original_versions_keep_unique_valid_oci_chart_tags(self):
        original = "1.2.3+" + "a" * 122
        self.assertEqual(len(original), 128)
        result = charts.suffixed_version(original, "demo")
        self.assertRegex(result, r"^1\.2\.3-b[0-9a-f]{32}$")
        huge_core = "1" * 124 + ".0.0"
        fallback = charts.suffixed_version(huge_core, "demo")
        self.assertRegex(fallback, r"^0\.0\.0-b[0-9a-f]{32}$")
        self.assertNotEqual(charts.suffixed_version(huge_core, "other"), fallback)

    def test_normalized_archive_is_repeatable_and_preserves_every_other_byte(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            original = archive(root / "first.tgz")
            archive(root / "second.tgz", mtime=98765, reverse=True)
            version = charts.suffixed_version(VERSION, "dev")
            digests = [charts.repack(root / source, root / target, "example", VERSION, version)
                       for source, target in (("first.tgz", "out1.tgz"), ("second.tgz", "out2.tgz"))]
            self.assertEqual(digests[0], digests[1])
            self.assertEqual((root / "out1.tgz").read_bytes(), (root / "out2.tgz").read_bytes())
            with tarfile.open(root / "out1.tgz") as result:
                for member in result:
                    self.assertEqual((member.uid, member.gid, member.mtime, member.uname, member.gname), (0, 0, 0, "", ""))
                    content = result.extractfile(member).read()
                    if member.name == "example/Chart.yaml":
                        expected = original[member.name].replace(VERSION.encode(), json.dumps(version).encode(), 1)
                        self.assertEqual(content, expected)
                        self.assertEqual(yaml.safe_load(content)["appVersion"], "1.0")
                    else:
                        self.assertEqual(content, original[member.name])

    def test_identical_duplicate_chart_members_normalize_to_the_same_package(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            unique = archive(root / "unique.tgz")
            unique["example/charts/"] = (tarfile.DIRTYPE,)
            archive(root / "unique.tgz", unique)
            repeated = list(unique.items()) * 2
            repeated.append(("example/charts", (tarfile.DIRTYPE,)))
            archive(root / "repeated.tgz", repeated, mtime=98765, reverse=True)
            digests = [charts.repack(root / source, root / destination, "example", VERSION, "1.2.3-demo")
                       for source, destination in (("unique.tgz", "unique-out.tgz"), ("repeated.tgz", "repeated-out.tgz"))]
            self.assertEqual(digests[0], digests[1])
            self.assertEqual((root / "unique-out.tgz").read_bytes(), (root / "repeated-out.tgz").read_bytes())
            with tarfile.open(root / "repeated-out.tgz") as result:
                names = [member.name.rstrip("/") for member in result]
            self.assertEqual(len(names), len(set(names)))
            self.assertEqual(len(names), len(unique))

    def test_conflicting_duplicate_members_and_unsafe_replacements_are_rejected(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            name = "example/charts/child/values.yaml"
            cases = ((b"changed", 0o644, tarfile.REGTYPE, "Conflicting duplicate"),
                     (b"original", 0o755, tarfile.REGTYPE, "Conflicting duplicate"),
                     (b"", 0o755, tarfile.DIRTYPE, "Conflicting duplicate"),
                     (b"", 0o644, tarfile.SYMTYPE, "Unsafe"),
                     (b"", 0o644, tarfile.LNKTYPE, "Unsafe"))
            for data, mode, kind, error in cases:
                with self.subTest(mode=mode, kind=kind, data=data):
                    with tarfile.open(root / "input.tgz", "w:gz") as output:
                        records = ((b"original", 0o644, tarfile.REGTYPE), (data, mode, kind))
                        for content, permissions, member_type in records:
                            member = tarfile.TarInfo(name)
                            member.mode = permissions
                            member.type = member_type
                            member.size = len(content) if member.isfile() else 0
                            output.addfile(member, io.BytesIO(content) if member.isfile() else None)
                    with self.assertRaisesRegex(ValueError, error):
                        charts.repack(root / "input.tgz", root / "output.tgz", "example", VERSION, "1.2.3-demo")
                    self.assertFalse((root / "output.tgz").exists())

    def test_rejects_unsafe_members_and_wrong_chart_identity(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            good = {"example/Chart.yaml": f"name: example\nversion: {VERSION}\n".encode()}
            for name, value in (("../escape", b"bad"), ("/absolute", b"bad"), ("example/../escape", b"bad"),
                                ("example//file", b"bad"), ("other/file", b"bad"),
                                ("example/link", (tarfile.SYMTYPE,)), ("example/hardlink", (tarfile.LNKTYPE,)),
                                ("example/device", (tarfile.CHRTYPE,))):
                archive(root / "input.tgz", dict(good, **{name: value}))
                with self.subTest(name=name), self.assertRaisesRegex(ValueError, "Unsafe"):
                    charts.repack(root / "input.tgz", root / "out.tgz", "example", VERSION, "1.2.3-dev")
            for content in (b"name: other\nversion: 1.2.3\n", b"name: example\nversion: 9.9.9\n",
                            b"name: example\nversion: 1.2.3\nversion: 1.2.3\n",
                            f"name: example\nappVersion: &same {VERSION}\nversion: *same\n".encode(),
                            f"name: example\nversion: &same {VERSION}\nappVersion: *same\n".encode()):
                archive(root / "input.tgz", {"example/Chart.yaml": content})
                with self.assertRaises(ValueError):
                    charts.repack(root / "input.tgz", root / "out.tgz", "example", VERSION, "1.2.3-dev")


class RegistryTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.auth = self.root / "auth.json"
        self.auth.write_text("{}")
        self.registry = charts.Registry(self.auth)
        self.package = self.root / "chart.tgz"
        self.package.write_bytes(b"package")
        self.package_digest = "sha256:" + hashlib.sha256(b"package").hexdigest()

    def test_only_confirmed_missing_allows_upload(self):
        for message in ("manifest unknown", "HTTP/1.1 404: manifest_unknown", f"Error: {REFERENCE}: not found"):
            self.assertTrue(charts.confirmed_missing(message, REFERENCE), message)
        for message in ("unauthorized: manifest unknown", "HTTP/1.1 403: manifest unknown",
                        "status code: 503; manifest unknown", "connection reset: manifest unknown", "404 Not Found",
                        "unexpected EOF: manifest unknown", "503 Service Unavailable: manifest unknown",
                        "context canceled: manifest unknown", f"access denied: {REFERENCE}: not found"):
            self.assertFalse(charts.confirmed_missing(message, REFERENCE), message)
        with mock.patch.object(charts.subprocess, "run", return_value=subprocess.CompletedProcess([], 1, b"", b"unauthorized")):
            with self.assertRaisesRegex(RuntimeError, "Cannot fetch"):
                self.registry.publish(self.package, REPOSITORY, REFERENCE, self.package_digest)

    def test_inspect_fetches_once_and_hashes_exact_manifest_without_chart_layers(self):
        raw = json.dumps({"schemaVersion": 2, "config": {"mediaType": charts.CONFIG_MEDIA_TYPE}, "layers": [
            {"mediaType": charts.CHART_MEDIA_TYPE, "digest": self.package_digest, "size": 7}]}).encode()
        digest = "sha256:" + hashlib.sha256(raw).hexdigest()
        with mock.patch.object(charts.subprocess, "run", return_value=subprocess.CompletedProcess([], 0, raw, b"")) as run:
            self.assertEqual(self.registry.inspect(REFERENCE), {"digest": digest, "package_digest": self.package_digest, "size": 7})
            run.assert_called_once()
            self.assertEqual(run.call_args.args[0][:3], ["oras", "manifest", "fetch"])
            self.assertEqual(run.call_args.args[0][-1], REFERENCE)
            self.assertIn(str(self.auth.resolve()), run.call_args.args[0])
        pinned = REPOSITORY + "/example@" + digest
        with mock.patch.object(charts.subprocess, "run", return_value=subprocess.CompletedProcess([], 0, raw + b"corrupt", b"")):
            with self.assertRaisesRegex(RuntimeError, "digest verification"):
                self.registry.inspect(pinned)

    def test_manifest_fetch_distinguishes_absence_from_exhausted_transient_and_auth_errors(self):
        for message, missing in ((f"Error: failed to fetch the content of \"{REFERENCE}\": {REFERENCE}: not found", True),
                                 ("503 Service Unavailable: manifest unknown", False),
                                 ("403 Forbidden: manifest unknown", False)):
            with self.subTest(message=message), mock.patch.object(charts.RETRY, "run", return_value=
                    subprocess.CompletedProcess([], 1, b"", message.encode())):
                if missing:
                    self.assertIsNone(self.registry.inspect(REFERENCE))
                else:
                    with self.assertRaisesRegex(RuntimeError, "Cannot fetch"):
                        self.registry.inspect(REFERENCE)

    def test_signaled_manifest_fetch_never_requests_upload_even_with_missing_diagnostic(self):
        for status in (-9, -15, 128, 137, 143):
            with self.subTest(status=status), mock.patch.object(charts.RETRY, "run", return_value=
                    subprocess.CompletedProcess([], status, b"", b"manifest unknown")) as run:
                with self.assertRaisesRegex(RuntimeError, "Cannot fetch"):
                    self.registry.publish(self.package, REPOSITORY, REFERENCE, self.package_digest)
                run.assert_called_once()

    def test_identical_existing_package_skips_upload_different_package_fails(self):
        hit = {"digest": DIGEST, "package_digest": self.package_digest, "size": 7}
        with mock.patch.object(self.registry, "inspect", return_value=hit), mock.patch.object(charts.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)) as run:
            self.assertEqual(self.registry.publish(self.package, REPOSITORY, REFERENCE, self.package_digest), (DIGEST, "existing"))
            run.assert_not_called()
        hit["package_digest"] = DIGEST
        with mock.patch.object(self.registry, "inspect", return_value=hit), mock.patch.object(charts.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)) as run:
            with self.assertRaisesRegex(RuntimeError, "collision"):
                self.registry.publish(self.package, REPOSITORY, REFERENCE, self.package_digest)
            run.assert_not_called()

    def test_missing_package_uploads_to_parent_and_verifies_result(self):
        hit = {"digest": DIGEST, "package_digest": self.package_digest, "size": 7}
        with mock.patch.object(self.registry, "inspect", side_effect=[None, hit]), mock.patch.object(charts.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)) as run:
            self.assertEqual(self.registry.publish(self.package, REPOSITORY, REFERENCE, self.package_digest), (DIGEST, "published"))
            self.assertEqual(run.call_args.args[0], ["helm", "push", str(self.package), "oci://" + REPOSITORY,
                                                   "--registry-config", str(self.auth.resolve())])
        with mock.patch.object(self.registry, "inspect", side_effect=[None, None]), mock.patch.object(charts.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)):
            with self.assertRaisesRegex(RuntimeError, "verification"):
                self.registry.publish(self.package, REPOSITORY, REFERENCE, self.package_digest)


class PublicationTests(unittest.TestCase):
    def test_parallel_catalog_is_bounded_ordered_and_records_every_failure(self):
        for failures in (set(), {1, 4}):
            with self.subTest(failures=failures), tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary)
                (root / "reports").mkdir()
                (root / "reports/source.json").write_text(json.dumps({"publisher_commit": "b" * 40}))
                catalog = []
                for index in range(7):
                    version = f"1.0.{index}"
                    path = root / f"source-{index}.tgz"
                    archive(path, {"example/Chart.yaml": f"name: example\nversion: {version}\n".encode()})
                    catalog.append({"name": "example", "version": version, "status": "planned", "archive": str(path),
                                    "reference": "oci://" + REPOSITORY + "/example:" + version})
                (root / "reports/chart-publication.json").write_text(json.dumps({"planned": True, "charts": catalog}))
                lock, started = threading.Lock(), threading.Barrier(4)
                counters = {"active": 0, "peak": 0, "calls": 0}

                def publish(_package, _repository, reference, _digest):
                    index = int(reference.split(":")[-1].split("-")[0].split(".")[-1])
                    with lock:
                        counters["active"] += 1
                        counters["calls"] += 1
                        count = counters["calls"]
                        counters["peak"] = max(counters["peak"], counters["active"])
                    try:
                        if count <= 4:
                            started.wait(timeout=5)
                        time.sleep(0.04 if index == 0 else 0.005)
                        if index in failures:
                            raise RuntimeError(f"chart-{index} failed")
                        return DIGEST, "existing"
                    finally:
                        with lock:
                            counters["active"] -= 1

                with mock.patch.object(charts, "Registry") as registry:
                    registry.return_value.publish.side_effect = publish
                    if failures:
                        with self.assertRaisesRegex(RuntimeError, "chart-1 failed"):
                            charts.publish(root, REPOSITORY, "dev")
                    else:
                        charts.publish(root, REPOSITORY, "dev")
                report = json.loads((root / "reports/bundle-charts.json").read_text())
                self.assertEqual(counters, {"active": 0, "peak": 4, "calls": 7})
                self.assertEqual(report["complete"], not failures)
                self.assertEqual([entry["original_version"] for entry in report["charts"]],
                                 [f"1.0.{index}" for index in range(7) if index not in failures])
                self.assertEqual(list(report["failures"]),
                                 [f"{REPOSITORY}/example:1.0.{index}-dev" for index in sorted(failures)])

    def test_user_tag_is_preserved_in_report_while_chart_package_uses_valid_version(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root / "reports").mkdir()
            (root / "reports/source.json").write_text(json.dumps({"publisher_commit": "b" * 40}))
            archive(root / "original.tgz")
            inventory = {"planned": True, "failures": {}, "charts": [{
                "name": "example", "version": VERSION, "status": "planned", "archive": "original.tgz",
                "reference": "oci://" + REPOSITORY + "/example:" + VERSION.replace("+", "_")}]}
            (root / "reports/chart-publication.json").write_text(json.dumps(inventory))
            for tag in ("gg-test-1.0.0", "RC_1", "a" * 128):
                with self.subTest(tag=tag), mock.patch.object(charts, "Registry") as registry:
                    registry.return_value.publish.return_value = (DIGEST, "published")
                    report = charts.publish(root, REPOSITORY, tag)
                    self.assertTrue(report["complete"])
                    self.assertEqual(report["tag"], tag)
                    item = report["charts"][0]
                    package, repository, reference, package_digest = registry.return_value.publish.call_args.args
                    self.assertEqual(repository, REPOSITORY)
                    self.assertEqual(reference, REPOSITORY + "/example:" + item["version"].replace("+", "_"))
                    self.assertEqual(item["reference"], reference)
                    self.assertEqual(item["original_version"], VERSION)
                    self.assertRegex(reference.rsplit(":", 1)[1], charts.TAGS.IMAGE_TAG)
                    self.assertEqual(package_digest, "sha256:" + hashlib.sha256(package.read_bytes()).hexdigest())
                    with tarfile.open(package) as result:
                        metadata = yaml.safe_load(result.extractfile("example/Chart.yaml").read())
                    self.assertEqual(metadata["version"], item["version"])
                    self.assertIsNotNone(charts.semver(metadata["version"]))

    def test_manifest_is_complete_only_after_all_charts_verify(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root / "reports").mkdir()
            (root / "reports/source.json").write_text(json.dumps({"publisher_commit": "b" * 40}))
            archive(root / "original.tgz")
            chart = {"name": "example", "version": VERSION, "reference": "oci://" + REPOSITORY + "/example:" + VERSION.replace("+", "_"),
                     "archive": "original.tgz", "origins": ["source/chart"], "groups": ["nico"], "status": "planned"}
            inventory = {"planned": True, "failures": {}, "charts": [chart]}
            (root / "reports/chart-publication.json").write_text(json.dumps(inventory))
            with mock.patch.object(charts, "Registry") as registry:
                registry.return_value.publish.return_value = (DIGEST, "published")
                report = charts.publish(root, REPOSITORY, "dev")
            self.assertTrue(report["complete"])
            self.assertEqual(report["publisher_commit"], "b" * 40)
            self.assertEqual(report["charts"][0]["reference"], REFERENCE)
            self.assertEqual(report["charts"][0]["origins"], chart["origins"])
            self.assertEqual(report["charts"][0]["original_version"], VERSION)
            self.assertIs(report["charts"][0]["dependency"], False)
            with mock.patch.object(charts, "Registry") as registry:
                registry.return_value.publish.side_effect = RuntimeError("registry denied")
                with self.assertRaisesRegex(RuntimeError, "denied"):
                    charts.publish(root, REPOSITORY, "dev")
            failed = json.loads((root / "reports/bundle-charts.json").read_text())
            self.assertFalse(failed["complete"])
            self.assertFalse(failed["charts"])
            self.assertEqual(failed["failures"], {REFERENCE: "registry denied"})
            second_version = "2.0.0"
            second_chart = dict(chart, version=second_version, archive="second.tgz",
                                reference="oci://" + REPOSITORY + "/example:" + second_version)
            archive(root / "second.tgz", {"example/Chart.yaml": b"name: example\nversion: 2.0.0\n"})
            inventory["charts"].append(second_chart)
            (root / "reports/chart-publication.json").write_text(json.dumps(inventory))
            with mock.patch.object(charts, "Registry") as registry:
                def publish(_package, _repository, reference, _digest):
                    if ":2.0.0" in reference:
                        raise RuntimeError("second failed")
                    return DIGEST, "existing"
                registry.return_value.publish.side_effect = publish
                with self.assertRaisesRegex(RuntimeError, "second failed"):
                    charts.publish(root, REPOSITORY, "dev")
            failed = json.loads((root / "reports/bundle-charts.json").read_text())
            self.assertFalse(failed["complete"])
            self.assertEqual(len(failed["charts"]), 1)
            self.assertEqual(failed["charts"][0]["digest"], DIGEST)
            inventory["charts"].append(dict(chart, reference="oci://nvcr.io/other/team/example:1.2.3"))
            (root / "reports/chart-publication.json").write_text(json.dumps(inventory))
            with mock.patch.object(charts, "Registry") as registry:
                with self.assertRaisesRegex(ValueError, "selected repository"):
                    charts.publish(root, REPOSITORY, "dev")
                registry.assert_not_called()
            self.assertFalse(json.loads((root / "reports/bundle-charts.json").read_text())["complete"])


if __name__ == "__main__":
    unittest.main()
