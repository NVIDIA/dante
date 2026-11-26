# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Find latest successful bundles without hiding broken or unavailable inputs."""

import copy
import importlib.util
import io
import json
from pathlib import Path
import stat
import unittest
from unittest import mock
import urllib.error
import urllib.request
import zipfile

from test_bundle_manifest import vm_report, NICO, DIGEST, PUBLISHER, TOOLING


SPEC = importlib.util.spec_from_file_location("bundle_base", Path(__file__).resolve().parents[1] / "bundle-base.py")
resolver = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(resolver)
REPOSITORY = "nvcr.io/example/team"
API = "https://api.github.com/repos/NVIDIA/dante"
RUNS = "/actions/workflows/dante-dsx-bundle.yml/runs?status=success"


def manifest(tag="base-test"):
    vm = vm_report(tag)
    return {"schema_version": 2, "complete": True, "repository": REPOSITORY, "tag": tag,
            "publisher_commit": PUBLISHER, "tooling_commit": TOOLING,
            "images": [{"reference": REPOSITORY + "/image:base", "digest": DIGEST}],
            "charts": [{"reference": REPOSITORY + "/chart:1.0.0", "digest": DIGEST}],
            "vmctl": [{"reference": REPOSITORY + "/vmctl-cli:inputs-" + "a" * 64, "digest": DIGEST}],
            "profiles": [{"name": "base", "source_revisions": {"nico": NICO}}],
            "vm_profile": {"nico_source_revision": NICO, "runtime_image_registry": vm["runtime_image_registry"]},
            **{field: vm[field] for field in ("vm_images", "vm_runtime", "vm_image_cache")}}


def archive(value=None, entries=None):
    output = io.BytesIO()
    with zipfile.ZipFile(output, "w", compression=zipfile.ZIP_DEFLATED) as zipped:
        for name, content in entries if entries is not None else [("reports/bundle.json", json.dumps(value or manifest()))]:
            zipped.writestr(name, content)
    return output.getvalue()


def run(number):
    return {"id": number, "status": "completed", "conclusion": "success",
            "created_at": f"2026-10-{number:02d}T00:00:00Z"}


def artifact(number, **changes):
    return {"id": number + 100, "name": f"dsx-bundle-manifest-{number}", "expired": False,
            "size_in_bytes": 5000, **changes}


class Requests:
    def __init__(self):
        self.responses, self.calls = {}, []

    def page(self, path, field, items, page=1):
        separator = "&" if "?" in path else "?"
        self.responses[path + f"{separator}per_page={resolver.PAGE_SIZE}&page={page}"] = json.dumps({field: items}).encode()

    def candidate(self, number, value=None, **changes):
        self.page(f"/actions/runs/{number}/artifacts", "artifacts", [artifact(number, **changes)])
        self.responses[f"/actions/artifacts/{number + 100}/zip"] = archive(value)

    def __call__(self, url, headers, limit):
        if not url.startswith(API):
            raise AssertionError("Request escaped the selected repository API")
        self.calls.append((url, copy.deepcopy(headers), limit))
        response = self.responses[url.removeprefix(API)]
        if isinstance(response, Exception):
            raise response
        return response


class LatestTests(unittest.TestCase):
    def setUp(self):
        self.requests = Requests()

    def resolve(self, **options):
        return resolver.resolve_latest(REPOSITORY, "NVIDIA/dante", "private-token", request=self.requests, **options)

    def test_selects_newest_success_without_registry_or_latest_marker(self):
        self.requests.page(RUNS, "workflow_runs", [run(1), run(3), run(2)])
        self.requests.candidate(3, manifest("Bundle.Case-3"))
        self.assertEqual(self.resolve(), {"tag": "Bundle.Case-3", "run_id": 3, "artifact_id": 103, "source": "latest-successful"})
        self.assertEqual(len(self.requests.calls), 3)
        for url, headers, _ in self.requests.calls:
            self.assertNotIn("private-token", url)
            self.assertEqual(headers["Authorization"], "Bearer private-token")

    def test_skips_expired_missing_and_other_destination(self):
        self.requests.page(RUNS, "workflow_runs", [run(number) for number in range(5, 0, -1)])
        self.requests.candidate(5, expired=True)
        self.requests.page("/actions/runs/4/artifacts", "artifacts", [])
        self.requests.candidate(3)
        self.requests.responses["/actions/artifacts/103/zip"] = resolver.MissingArtifact()
        other = json.loads(json.dumps(manifest()).replace(REPOSITORY, "nvcr.io/other/team"))
        self.requests.candidate(2, other)
        self.requests.candidate(1)
        self.assertEqual(self.resolve()["run_id"], 1)
        self.assertFalse(any("/105/zip" in url for url, _, _ in self.requests.calls))

    def test_skips_legacy_and_incomplete_bundles(self):
        self.requests.page(RUNS, "workflow_runs", [run(3), run(2), run(1)])
        legacy, incomplete = manifest(), manifest()
        legacy["schema_version"] = 1
        incomplete["complete"] = False
        self.requests.candidate(3, legacy)
        self.requests.candidate(2, incomplete)
        self.requests.candidate(1)
        self.assertEqual(self.resolve()["run_id"], 1)

    def test_run_and_artifact_pagination(self):
        with mock.patch.object(resolver, "PAGE_SIZE", 2):
            self.requests.page(RUNS, "workflow_runs", [run(3), run(2)])
            self.requests.page(RUNS, "workflow_runs", [run(1)], page=2)
            self.requests.page("/actions/runs/3/artifacts", "artifacts", [])
            self.requests.page("/actions/runs/2/artifacts", "artifacts", [])
            self.requests.page("/actions/runs/1/artifacts", "artifacts", [{"name": "a"}, {"name": "b"}])
            self.requests.page("/actions/runs/1/artifacts", "artifacts", [artifact(1)], page=2)
            self.requests.responses["/actions/artifacts/101/zip"] = archive()
            self.assertEqual(self.resolve()["run_id"], 1)

    def test_no_eligible_run_is_an_explicit_error(self):
        self.requests.page(RUNS, "workflow_runs", [])
        with self.assertRaisesRegex(ValueError, "No eligible"):
            self.resolve()

    def test_download_network_auth_errors_do_not_fall_back(self):
        for error in (ValueError("GitHub bundle lookup failed with HTTP 403"), ValueError("network failure")):
            with self.subTest(error=error):
                self.requests = Requests()
                self.requests.page(RUNS, "workflow_runs", [run(2), run(1)])
                self.requests.candidate(2)
                self.requests.responses["/actions/artifacts/102/zip"] = error
                with self.assertRaisesRegex(ValueError, str(error)):
                    self.resolve()
                self.assertEqual(len(self.requests.calls), 3)

    def test_malformed_matching_manifest_does_not_fall_back(self):
        for change in ({"tag": "bad/tag"}, {"tag": 7}, {"vm_images": []}, {"publisher_commit": "main"},
                       {"complete": "yes"}, {"vmctl": [None]}, {"schema_version": 3}):
            with self.subTest(change=change):
                self.requests = Requests()
                self.requests.page(RUNS, "workflow_runs", [run(2), run(1)])
                value = manifest()
                value.update(change)
                self.requests.candidate(2, value)
                with self.assertRaises(ValueError):
                    self.resolve()
                self.assertEqual(len(self.requests.calls), 3)

    def test_malformed_other_destination_does_not_fall_back(self):
        self.requests.page(RUNS, "workflow_runs", [run(2), run(1)])
        malformed = manifest()
        malformed.update(repository="nvcr.io/other/team", vm_images=[])
        self.requests.candidate(2, malformed)
        with self.assertRaises(ValueError):
            self.resolve()
        self.assertEqual(len(self.requests.calls), 3)

    def test_duplicate_artifacts_fail_before_download(self):
        self.requests.page(RUNS, "workflow_runs", [run(1)])
        self.requests.page("/actions/runs/1/artifacts", "artifacts", [artifact(1), artifact(1, id=999)])
        with self.assertRaisesRegex(ValueError, "duplicate manifest"):
            self.resolve()

    def test_metadata_size_and_response_size_limits(self):
        self.requests.page(RUNS, "workflow_runs", [run(1)])
        self.requests.candidate(1, size_in_bytes=resolver.MAX_ARCHIVE + 1)
        with self.assertRaisesRegex(ValueError, "archive size"):
            self.resolve()
        self.assertEqual(len(self.requests.calls), 2)
        self.requests = Requests()
        self.requests.page(RUNS, "workflow_runs", [run(1)])
        with mock.patch.object(resolver, "MAX_REQUESTS", 0):
            with self.assertRaisesRegex(ValueError, "request limit"):
                self.resolve()

    def test_page_and_download_limits_are_explicit(self):
        with mock.patch.object(resolver, "PAGE_SIZE", 1), mock.patch.object(resolver, "MAX_RUN_PAGES", 1):
            self.requests.page(RUNS, "workflow_runs", [run(1)])
            self.requests.page("/actions/runs/1/artifacts", "artifacts", [])
            with self.assertRaisesRegex(ValueError, "page limit"):
                self.resolve()
        self.requests = Requests()
        self.requests.page(RUNS, "workflow_runs", [run(1)])
        self.requests.candidate(1)
        with mock.patch.object(resolver, "MAX_DOWNLOADS", 0):
            with self.assertRaisesRegex(ValueError, "download limit"):
                self.resolve()

    def test_untrusted_artifact_download_url_is_not_used(self):
        self.requests.page(RUNS, "workflow_runs", [run(1)])
        self.requests.candidate(1, archive_download_url="https://untrusted.invalid/steal-token")
        self.assertEqual(self.resolve()["run_id"], 1)


class ArchiveTests(unittest.TestCase):
    def test_reads_nested_manifest_without_extracting(self):
        self.assertEqual(resolver.archive_manifest(archive())["tag"], "base-test")

    def test_rejects_ambiguous_unsafe_missing_and_invalid_manifests(self):
        for entries in ([('one/bundle.json', '{}'), ('two/bundle.json', '{}')],
                        [('../bundle.json', '{}')], [('unrelated.json', '{}')],
                        [('bundle.json', '{"tag":"one","tag":"two"}')], [('bundle.json', 'not json')]):
            with self.subTest(entries=entries), self.assertRaises(ValueError):
                resolver.archive_manifest(archive(entries=entries))
        with self.assertRaisesRegex(ValueError, "ZIP"):
            resolver.archive_manifest(b"not zip")

    def test_rejects_linked_and_oversized_manifests(self):
        info = zipfile.ZipInfo("bundle.json")
        info.external_attr = (stat.S_IFLNK | 0o777) << 16
        with self.assertRaisesRegex(ValueError, "linked"):
            resolver.archive_manifest(archive(entries=[(info, '{}')]))
        with mock.patch.object(resolver, "MAX_UNCOMPRESSED", 4):
            with self.assertRaisesRegex(ValueError, "expanded size"):
                resolver.archive_manifest(archive())
        with mock.patch.object(resolver, "MAX_MANIFEST", 4):
            with self.assertRaisesRegex(ValueError, "size limit"):
                resolver.archive_manifest(archive())


class HTTPTests(unittest.TestCase):
    def test_cross_origin_redirect_removes_token(self):
        handler = resolver.SafeRedirect()
        original = urllib.request.Request(API + "/actions/artifacts/1/zip", headers={
            "Authorization": "Bearer secret", "X-GitHub-Api-Version": "2022-11-28"})
        redirected = handler.redirect_request(original, None, 302, "Found", {}, "https://objects.example/archive?signature=secret")
        self.assertIsNone(redirected.get_header("Authorization"))
        self.assertIsNone(redirected.get_header("X-github-api-version"))
        with self.assertRaisesRegex(ValueError, "HTTPS"):
            handler.redirect_request(original, None, 302, "Found", {}, "http://objects.example/archive")

    def test_http_failure_classification_does_not_leak_sensitive_details(self):
        for code in (401, 403, 404, 410, 500):
            error = urllib.error.HTTPError("https://example.invalid/?secret=hidden", code, "hidden token", {}, None)
            with self.subTest(code=code), mock.patch.object(resolver.urllib.request, "build_opener") as opener:
                opener.return_value.open.side_effect = error
                expected = resolver.MissingArtifact if code in (404, 410) else ValueError
                with self.assertRaises(expected) as caught:
                    resolver.request_bytes(API + "/actions/artifacts/1/zip", {}, 100)
                self.assertNotIn("hidden", str(caught.exception))
        with mock.patch.object(resolver.urllib.request, "build_opener") as opener:
            opener.return_value.open.side_effect = urllib.error.HTTPError(API, 404, "not found", {}, None)
            with self.assertRaisesRegex(ValueError, "HTTP 404"):
                resolver.request_bytes(API + RUNS, {}, 100)

    def test_invalid_inputs_are_rejected_before_requests(self):
        for options in ({"api_url": "http://api.github.com"}, {"api_url": "https://user:secret@api.github.com"}):
            with self.subTest(options=options), self.assertRaises(ValueError):
                resolver.resolve_latest(REPOSITORY, "NVIDIA/dante", "", request=mock.Mock(), **options)
        with self.assertRaisesRegex(ValueError, "OWNER/REPO"):
            resolver.resolve_latest(REPOSITORY, "../NVIDIA/dante", "")


if __name__ == "__main__":
    unittest.main()
