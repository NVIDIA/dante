# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Recovery must reuse authenticated producer evidence before any publication."""

import copy
import hashlib
import importlib.util
import io
import json
from pathlib import Path
import stat
import tempfile
import unittest
from unittest import mock
import zipfile

import yaml

from test_bundle_manifest import component_reports3, EXPECTED3, DIGEST, REPOSITORY, TAG, TOOLING


HERE = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("recover_bundle", HERE / "recover-bundle.py")
RECOVERY = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(RECOVERY)
FINALIZER = "f" * 40
RUN_ID = 123
GH_REPOSITORY = "NVIDIA/dante"


def producer():
    return {"id": RUN_ID, "repository": {"id": 42, "full_name": GH_REPOSITORY},
            "head_repository": {"id": 42, "full_name": GH_REPOSITORY},
            "path": RECOVERY.WORKFLOW, "event": "workflow_dispatch", "run_attempt": 1,
            "status": "completed", "conclusion": "failure", "head_sha": TOOLING}


def jobs():
    return [{"name": name, "status": "completed", "conclusion": "success"}
            for name, _ in RECOVERY.REPORTS.values()] + [
                {"name": "bundle", "status": "completed", "conclusion": "failure"}]


def zipped(files):
    stream = io.BytesIO()
    with zipfile.ZipFile(stream, "w", compression=zipfile.ZIP_DEFLATED) as archive:
        for name, value in files.items():
            archive.writestr(name, json.dumps(value))
    return stream.getvalue()


class FakeGitHub:
    repository = GH_REPOSITORY

    def __init__(self):
        self.run = producer()
        self.jobs = jobs()
        self.artifacts = []
        self.archives = {}
        self.reports = {"plan": copy.deepcopy(EXPECTED3)}
        reports = component_reports3()
        common = {"complete": True, "publisher_commit": EXPECTED3["publisher_commit"],
                  "repository": REPOSITORY, "bundle_tag": TAG, "workflow": "images-publish-all"}
        self.reports["native-amd64"] = dict(common, images=[])
        for architecture in ("arm64", "amd64"):
            self.reports["images-" + architecture] = dict(
                reports["dsx-bundle-images-joined-1/bundle-images.json"], workflow="images-publish-all")
            for prefix, filename in (("vm-images", "vm-images.json"), ("vmctl", "vmctl-" + architecture + ".json")):
                self.reports[prefix + "-" + architecture] = reports[f"dsx-bundle-{prefix}-{architecture}-1/{filename}"]
        self.reports["charts"] = reports["dsx-bundle-charts-1/bundle-charts.json"]
        self.refresh()

    def refresh(self):
        self.artifacts = []
        for index, (role, (_, filename)) in enumerate(RECOVERY.REPORTS.items(), 1):
            data = zipped({filename: self.reports[role]})
            self.archives[index] = data
            self.artifacts.append({
                "id": index, "name": f"dsx-bundle-{role}-{RUN_ID}", "expired": False,
                "size_in_bytes": len(data), "digest": "sha256:" + hashlib.sha256(data).hexdigest(),
                "workflow_run": {"id": RUN_ID, "head_sha": TOOLING, "repository_id": 42, "head_repository_id": 42},
            })

    def get(self, endpoint):
        if endpoint != f"runs/{RUN_ID}":
            raise AssertionError(endpoint)
        return copy.deepcopy(self.run)

    def pages(self, endpoint, field):
        expected = f"runs/{RUN_ID}/" + ("attempts/1/jobs" if field == "jobs" else "artifacts")
        if endpoint != expected:
            raise AssertionError(endpoint)
        return copy.deepcopy(self.jobs if field == "jobs" else self.artifacts)

    def download(self, artifact):
        return self.archives[artifact["id"]]


class ProducerEvidenceTests(unittest.TestCase):
    def test_only_original_completed_bundle_dispatch_is_eligible(self):
        for field, value in (("id", 2), ("path", "other.yml"), ("event", "pull_request"),
                             ("run_attempt", 2), ("status", "in_progress"), ("head_sha", "short"),
                             ("repository", {"full_name": "other/repo"}),
                             ("head_repository", {"full_name": "other/repo"})):
            with self.subTest(field=field):
                run = producer()
                run[field] = value
                with self.assertRaises(ValueError):
                    RECOVERY.validate_run(run, GH_REPOSITORY, RUN_ID)
        RECOVERY.validate_run(producer(), GH_REPOSITORY, RUN_ID)

    def test_failed_finalizer_allowed_but_every_component_must_succeed(self):
        RECOVERY.validate_jobs(jobs())
        for name, _ in RECOVERY.REPORTS.values():
            for conclusion in ("failure", "skipped", "cancelled"):
                with self.subTest(name=name, conclusion=conclusion):
                    data = jobs()
                    next(job for job in data if job["name"] == name)["conclusion"] = conclusion
                    with self.assertRaises(ValueError):
                        RECOVERY.validate_jobs(data)
        for data in (jobs()[1:], jobs() + [jobs()[0]], jobs()[:-1]):
            with self.assertRaises(ValueError):
                RECOVERY.validate_jobs(data)
        active = jobs()
        active[0]["status"] = "in_progress"
        with self.assertRaises(ValueError):
            RECOVERY.validate_jobs(active)

    def test_exact_unique_unexpired_artifacts_from_same_run_and_commit(self):
        original = FakeGitHub().artifacts
        for field, value in (("expired", True), ("digest", ""), ("id", -1), ("size_in_bytes", 0)):
            with self.subTest(field=field):
                data = copy.deepcopy(original)
                data[0][field] = value
                with self.assertRaises(ValueError):
                    RECOVERY.select_artifacts(data, producer())
        for field, value in (("id", 4), ("head_sha", FINALIZER), ("repository_id", 9), ("head_repository_id", 9)):
            with self.subTest(origin=field):
                data = copy.deepcopy(original)
                data[0]["workflow_run"][field] = value
                with self.assertRaises(ValueError):
                    RECOVERY.select_artifacts(data, producer())
        for data in (original[:-1], original + [original[0]]):
            with self.assertRaises(ValueError):
                RECOVERY.select_artifacts(data, producer())
        self.assertEqual(len(RECOVERY.select_artifacts(original, producer())), 9)

    def test_digest_and_unsafe_zip_paths_are_rejected_before_extraction(self):
        with tempfile.TemporaryDirectory() as temporary:
            destination = Path(temporary) / "report"
            valid = zipped({"report.json": {}})
            with self.assertRaisesRegex(ValueError, "digest"):
                RECOVERY.extract_report(valid, {"digest": DIGEST}, destination)
            for path in ("../escape", "/absolute", "./noncanonical", "a\\b", "."):
                with self.subTest(path=path):
                    data = zipped({path: {}})
                    digest = "sha256:" + hashlib.sha256(data).hexdigest()
                    with self.assertRaisesRegex(ValueError, "unsafe"):
                        RECOVERY.extract_report(data, {"digest": digest}, destination)
            stream = io.BytesIO()
            with zipfile.ZipFile(stream, "w") as archive:
                link = zipfile.ZipInfo("link")
                link.external_attr = (stat.S_IFLNK | 0o777) << 16
                archive.writestr(link, "../../escape")
            data = stream.getvalue()
            with self.assertRaisesRegex(ValueError, "unsafe"):
                RECOVERY.extract_report(data, {"digest": "sha256:" + hashlib.sha256(data).hexdigest()}, destination)
            self.assertFalse(destination.exists())


class RecoveryTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.output = Path(self.temporary.name) / "bundle.json"
        self.github = FakeGitHub()
        self.registry = mock.Mock()
        self.complete_ref = REPOSITORY + "/dsx-bundles:" + TAG
        self.reservation_ref = REPOSITORY + "/dsx-bundle-inputs:" + TAG
        self.registry.resolve.side_effect = lambda ref: None if ref == self.complete_ref else DIGEST
        self.registry.fetch_bundle.return_value = copy.deepcopy(EXPECTED3)
        self.merge = self.enterContext(mock.patch.object(RECOVERY.MULTI, "merge", side_effect=self.merge_reports))
        self.enterContext(mock.patch.dict("os.environ", {"DSX_COMPONENTS": "all"}))

    def merge_reports(self, root, *_):
        report = component_reports3()["dsx-bundle-images-joined-1/bundle-images.json"]
        RECOVERY.CORE.write_json(root / f"dsx-bundle-images-joined-{RUN_ID}/bundle-images.json", report)

    def recover(self):
        return RECOVERY.recover(RUN_ID, REPOSITORY, TAG, FINALIZER, "unused-authfile",
                                self.output, self.github, self.registry)

    def assert_no_publication(self):
        self.merge.assert_not_called()
        self.registry.publish_json.assert_not_called()

    def test_complete_recovery_preserves_original_build_and_records_finalizer(self):
        def check_reservation_before_merge(*args):
            self.registry.fetch_bundle.assert_called_once_with(
                self.reservation_ref.rsplit(":", 1)[0] + "@" + DIGEST)
            self.merge_reports(*args)
        self.merge.side_effect = check_reservation_before_merge
        manifest = self.recover()
        self.assertTrue(manifest["complete"])
        for key, value in EXPECTED3.items():
            self.assertEqual(manifest[key], value)
        self.assertEqual(manifest["finalizer_commit"], FINALIZER)
        self.assertEqual(manifest["producer_run"]["id"], RUN_ID)
        self.assertEqual(manifest["producer_run"]["head_sha"], TOOLING)
        self.assertEqual(len(manifest["producer_run"]["artifacts"]), 9)
        self.assertEqual(manifest["input_reservation"], {"reference": self.reservation_ref, "digest": DIGEST})
        self.assertEqual(json.loads(self.output.read_text()), manifest)
        self.assertEqual([call.args[0] for call in self.registry.publish_json.call_args_list], [self.complete_ref])
        self.assertEqual(set(manifest["vm_profiles"]), {"amd64", "arm64"})

    def test_missing_or_changed_original_reservation_prevents_any_publication(self):
        self.registry.resolve.side_effect = lambda _: None
        with self.assertRaisesRegex(ValueError, "reservation"):
            self.recover()
        self.assert_no_publication()
        self.registry.resolve.side_effect = lambda ref: None if ref == self.complete_ref else DIGEST
        self.registry.fetch_bundle.return_value = dict(EXPECTED3, tooling_commit=FINALIZER)
        with self.assertRaisesRegex(ValueError, "reservation"):
            self.recover()
        self.assert_no_publication()

    def test_incomplete_or_mixed_reports_fail_before_registry_access(self):
        for role, field, value in (
                ("plan", "tooling_commit", FINALIZER), ("plan", "composition", {}),
                ("images-arm64", "complete", False), ("charts", "publisher_commit", FINALIZER),
                ("vm-images-amd64", "host_architecture", "arm64"), ("vmctl-arm64", "architecture", "amd64"),
                ("images-amd64", "workflow", "images-publish-nico"),
                ("native-amd64", "bundle_tag", "other")):
            with self.subTest(role=role, field=field):
                self.github = FakeGitHub()
                self.github.reports[role][field] = value
                self.github.refresh()
                with self.assertRaises(ValueError):
                    self.recover()
                self.assert_no_publication()
                self.registry.resolve.assert_not_called()

    def test_archive_corruption_fails_before_registry_access(self):
        self.github.archives[1] += b"modified"
        with self.assertRaisesRegex(ValueError, "digest"):
            self.recover()
        self.assert_no_publication()
        self.registry.resolve.assert_not_called()

    def test_producer_rerun_started_during_download_is_rejected(self):
        original = self.github.download
        def download(artifact):
            self.github.run["run_attempt"] = 2
            return original(artifact)
        self.github.download = download
        with self.assertRaisesRegex(ValueError, "first-attempt"):
            self.recover()
        self.assert_no_publication()

    def test_existing_different_complete_bundle_is_never_overwritten(self):
        self.registry.resolve.side_effect = lambda _: DIGEST
        with self.assertRaisesRegex(ValueError, "different build/finalizer"):
            self.recover()
        self.assert_no_publication()

    def test_identical_completed_recovery_is_read_only_and_reverified(self):
        manifest = self.recover()
        self.merge.reset_mock()
        self.registry.reset_mock()
        self.registry.resolve.side_effect = lambda _: DIGEST
        self.registry.fetch_bundle.side_effect = lambda ref: EXPECTED3 if "/dsx-bundle-inputs@" in ref else manifest
        self.assertEqual(self.recover(), manifest)
        self.assert_no_publication()
        self.assertGreater(self.registry.resolve.call_count, 2)

    def test_recovery_does_not_allow_partial_component_environment(self):
        with mock.patch.dict("os.environ", {"DSX_COMPONENTS": "nico"}):
            with self.assertRaisesRegex(ValueError, "full bundles"):
                self.recover()
        self.assert_no_publication()

    def test_workflow_recovery_uses_same_queue_without_build_dependencies(self):
        workflow = yaml.safe_load((HERE.parents[1] / RECOVERY.WORKFLOW).read_text())
        self.assertEqual(workflow["concurrency"], {"group": "dante-dsx-bundle-publication", "cancel-in-progress": False})
        self.assertEqual(workflow["jobs"]["prepare"]["if"], "${{ inputs.finalize_run_id == '' }}")
        recovery = workflow["jobs"]["recover"]
        self.assertEqual(recovery["if"], "${{ inputs.finalize_run_id != '' }}")
        self.assertNotIn("needs", recovery)
        commands = "\n".join(step.get("run", "") for step in recovery["steps"])
        self.assertIn('run-bundle.sh recover "$DSX_PRODUCER_RUN"', commands)
        self.assertNotIn("run-publication.sh", commands)
        self.assertNotIn("source_ref", json.dumps(recovery))


if __name__ == "__main__":
    unittest.main()
