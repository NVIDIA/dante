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
import test_vm_component_cache as cache_fixture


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
        self.extra_files = {}
        self.logs = {}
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
            data = zipped({filename: self.reports[role], **self.extra_files.get(role, {})})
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

    def job_log(self, run_id, job_id):
        if run_id != RUN_ID:
            raise AssertionError(run_id)
        return self.logs[job_id]


def vm_failure(github):
    for architecture in ("amd64", "arm64"):
        role = "vm-images-" + architecture
        report = json.loads(json.dumps(cache_fixture.report(TAG, architecture)).replace(cache_fixture.REPO, REPOSITORY))
        report.update(publisher_commit=EXPECTED3["publisher_commit"], nico_source_revision="f" * 40)
        github.reports[role] = report
        saved = cache_fixture.inputs()
        saved.update(publisher_commit=EXPECTED3["publisher_commit"], tooling_commit=TOOLING, repository=REPOSITORY,
                     host_architecture=architecture, catalog=RECOVERY.COMPONENT.R.vm_image_names(architecture),
                     source={"repository": "https://github.com/NVIDIA/infra-controller.git", "revision": "f" * 40},
                     tasks={"build-nico-vm-images": {"architecture": architecture, "image_tag": "f" * 40,
                                                    "image_builder": "native"}})
        if architecture == "amd64":
            saved["cloud"].pop("24.04")
        fields = ("image", "reference", "digest", "vm_hash", "architecture", "build_input")
        build = {"report_version": 2, "complete": True, "planned": False, "error": "",
                 "completed_tasks": list(RECOVERY.VM_TASKS), "nico_source_revision": "f" * 40,
                 "vm_images": [{key: entry[key] for key in fields} for entry in report["vm_images"]],
                 "runtime": {"complete": True, "cache_images": {
                     entry["key"]: entry["canonical_reference"] for entry in report["vm_runtime"]
                     if entry["kind"] == "container"}}}
        github.extra_files[role] = {"vm-component-inputs.json": saved, "build-bundle.json": build}
    job = next(item for item in github.jobs if item["name"] == "vm-images-amd64")
    job.update(id=456, conclusion="failure", steps=[
        {"number": 1, "name": "Install VM publication prerequisites", "status": "completed", "conclusion": "success"},
        {"number": 2, "name": "Publish amd64 VM host profile", "status": "completed", "conclusion": "failure"},
        {"number": 3, "name": "Upload VM host profile reports", "status": "completed", "conclusion": "success"},
        {"number": 4, "name": "Post Run actions/setup-go@v5", "status": "completed", "conclusion": "skipped"}])
    next(item for item in github.jobs if item["name"] == "bundle")["conclusion"] = "skipped"
    prefix = "vm-images-amd64\tPublish amd64 VM host profile\t2026-10-20T18:25:21.5739122Z "
    lines = ["Traceback (most recent call last):",
             '  File "/runner/vm-component-cache.py", line 452, in <module>',
             "    raise SystemExit(run(**vars(parser.parse_args())))",
             '  File "/runner/vm-component-cache.py", line 402, in run',
             '    raise ValueError("VM component inputs changed while the build was running")',
             "ValueError: VM component inputs changed while the build was running",
             "rm: cannot remove '/private/cache': Permission denied",
             "##[error]Process completed with exit code 1."]
    github.logs[456] = ("\n".join(prefix + line for line in lines) + "\n").encode()
    github.refresh()
    return job


class ProducerEvidenceTests(unittest.TestCase):
    def test_oras_runtime_check_resolves_the_actual_tag_and_rejects_wrong_config(self):
        reference = REPOSITORY + "/runtime:actual-input"
        for architecture in ("amd64", "arm64"):
            config = json.dumps({"os": "linux", "architecture": architecture}).encode()
            config_digest = "sha256:" + hashlib.sha256(config).hexdigest()
            manifest = json.dumps({"schemaVersion": 2, "mediaType": "application/vnd.oci.image.manifest.v1+json",
                                   "config": {"digest": config_digest, "size": len(config)}, "layers": []}).encode()
            digest = "sha256:" + hashlib.sha256(manifest).hexdigest()
            entry = {"kind": "container", "canonical_reference": reference, "reference": reference + "-test",
                     "digest": digest, "platform": "linux/amd64"}
            def resolve(_registry, selected):
                self.assertEqual(selected, reference)
                return digest
            def content(_registry, kind, selected):
                self.assertEqual(selected, REPOSITORY + "/runtime@" + (config_digest if kind == "blob" else digest))
                return config if kind == "blob" else manifest
            with mock.patch.object(RECOVERY.MULTI.Registry, "resolve", resolve), \
                    mock.patch.object(RECOVERY.MULTI.Registry, "content", content):
                registry = RECOVERY.VMRegistry("unused-authfile")
                if architecture == "amd64":
                    self.assertTrue(registry.verify_entry(entry))
                else:
                    with self.assertRaisesRegex(ValueError, "architecture|config"):
                        registry.verify_entry(entry)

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

    def test_disabled_recovery_job_is_allowed_but_other_failures_are_not(self):
        data = jobs() + [{"name": "recover", "status": "completed", "conclusion": "skipped", "steps": []}]
        self.assertEqual(RECOVERY.validate_jobs(data), [])
        for change in ({"conclusion": "failure"}, {"name": "unexpected"}, {"steps": [{"status": "in_progress"}]}):
            altered = copy.deepcopy(data)
            altered[-1].update(change)
            with self.assertRaises(ValueError):
                RECOVERY.validate_jobs(altered)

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


class VMCacheFailureRecoveryTests(unittest.TestCase):
    def setUp(self):
        RecoveryTests.setUp(self)
        self.job = vm_failure(self.github)
        self.vm_registry = mock.Mock()
        self.vm_registry.resolve.return_value = cache_fixture.digest(1)
        digests = {}
        for role, report in self.github.reports.items():
            if not role.startswith("vm-images-"):
                continue
            for field in RECOVERY.COMPONENT.FIELDS:
                for entry in report[field]:
                    for key in ("reference", "canonical_reference", "publication_reference"):
                        if key in entry:
                            digests[entry[key]] = entry["digest"]
                    if "cache_reference" in entry:
                        digests[entry["cache_reference"]] = entry["cache_digest"]
        self.vm_registry.resolve.side_effect = digests.get
        self.registry.resolve.side_effect = lambda ref: None if ref == self.complete_ref else digests.get(ref, DIGEST)
        self.vm_registry.verify_entry.return_value = True
        self.enterContext(mock.patch.object(RECOVERY, "VMRegistry", return_value=self.vm_registry))

    merge_reports = RecoveryTests.merge_reports
    recover = RecoveryTests.recover
    assert_no_publication = RecoveryTests.assert_no_publication

    def test_exact_post_publication_failure_recovers_after_all_vm_verification(self):
        def verified_before_merge(*args):
            self.assertEqual(self.vm_registry.verify_entry.call_count, 32)
            references = {call.args[0] for call in self.vm_registry.resolve.call_args_list}
            for architecture in ("amd64", "arm64"):
                report = self.github.reports["vm-images-" + architecture]
                for field in RECOVERY.COMPONENT.FIELDS:
                    for entry in report[field]:
                        self.assertIn(entry["reference"], references)
                        if "canonical_reference" in entry:
                            self.assertIn(entry["canonical_reference"], references)
            self.merge_reports(*args)
        self.merge.side_effect = verified_before_merge
        result = self.recover()
        evidence = result["component_recoveries"]
        self.assertEqual(len(evidence), 1)
        self.assertEqual(evidence[0]["job_id"], 456)
        self.assertEqual(evidence[0]["kind"], "vm-component-cache-input-drift")
        self.assertEqual(evidence[0]["log_digest"], "sha256:" + hashlib.sha256(self.github.logs[456]).hexdigest())
        self.assertEqual(set(evidence[0]["reports"]), {"build-bundle.json", "vm-images.json", "vm-component-inputs.json"})
        self.assertEqual(result["tooling_commit"], TOOLING)
        self.vm_registry.store.assert_not_called()
        self.vm_registry.alias.assert_not_called()

    def test_unrelated_multiple_cancelled_or_incomplete_steps_are_rejected(self):
        mutations = [
            lambda: self.job.update(conclusion="cancelled"),
            lambda: self.job["steps"][0].update(conclusion="skipped"),
            lambda: self.job["steps"][0].update(conclusion="failure"),
            lambda: self.job["steps"][1].update(name="Build unrelated component"),
            lambda: self.job["steps"][2].update(conclusion="failure"),
            lambda: self.job["steps"][3].update(name="Unrelated skipped task"),
            lambda: next(job for job in self.github.jobs if job["name"] == "vm-images-arm64").update(conclusion="failure"),
        ]
        for mutation in mutations:
            with self.subTest(mutation=mutation):
                original = copy.deepcopy(self.github.jobs)
                mutation()
                with self.assertRaises(ValueError):
                    self.recover()
                self.assert_no_publication()
                self.github.jobs = original
                self.job = next(job for job in original if job["name"] == "vm-images-amd64")

    def test_traceback_must_be_exact_terminal_cache_failure_in_failed_step(self):
        original = self.github.logs[456]
        variants = [
            original.replace(b"vm-component-cache.py", b"publish-vm-runtime.py"),
            original.replace(b"in run", b"in restore"),
            original.replace(b"ValueError:", b"RuntimeError:"),
            original.replace(b"exit code 1.", b"exit code 137."),
            original.replace(b"Publish amd64 VM host profile", b"Upload VM host profile reports"),
            original + original,
            original.split(b"Traceback", 1)[0],
        ]
        for value in variants:
            with self.subTest(value=value[:40]):
                self.github.logs[456] = value
                with self.assertRaises(ValueError):
                    self.recover()
                self.assert_no_publication()
                self.registry.resolve.assert_not_called()

    def test_complete_reports_require_matching_disks_runtime_and_saved_cloud_proof(self):
        extra = self.github.extra_files["vm-images-amd64"]
        mutations = [
            lambda: extra["build-bundle.json"].update(planned=True),
            lambda: extra["build-bundle.json"].update(complete=False),
            lambda: extra["build-bundle.json"].update(error="build failed"),
            lambda: extra["build-bundle.json"].update(completed_tasks=RECOVERY.VM_TASKS[:-1]),
            lambda: extra["build-bundle.json"]["vm_images"][0].update(digest=DIGEST),
            lambda: extra["build-bundle.json"]["runtime"]["cache_images"].pop("nico-dpf-pxe-static"),
            lambda: extra["vm-component-inputs.json"].update(tooling_commit=FINALIZER),
            lambda: extra["vm-component-inputs.json"].update(host_architecture="arm64"),
            lambda: extra["vm-component-inputs.json"]["source"].update(revision="e" * 40),
            lambda: extra["vm-component-inputs.json"]["cloud"].clear(),
            lambda: extra["vm-component-inputs.json"]["cloud"]["26.04"].update(manifest_sha256="9" * 64),
            lambda: extra["vm-component-inputs.json"]["cloud"]["26.04"].update(manifest_sha256=None),
        ]
        for mutation in mutations:
            with self.subTest(mutation=mutation):
                original = copy.deepcopy(extra)
                mutation()
                self.github.refresh()
                with self.assertRaises(ValueError):
                    self.recover()
                self.assert_no_publication()
                self.registry.resolve.assert_not_called()
                extra.clear()
                extra.update(original)

    def test_any_missing_alias_or_actual_config_failure_prevents_index_mutation(self):
        self.vm_registry.resolve.side_effect = lambda _: None
        with self.assertRaisesRegex(ValueError, "missing|changed"):
            self.recover()
        self.assert_no_publication()
        self.vm_registry.resolve.side_effect = None
        self.vm_registry.resolve.return_value = DIGEST
        with mock.patch.object(RECOVERY.CORE, "verify_references"):
            for result in (False, ValueError("actual architecture differs")):
                self.vm_registry.verify_entry.side_effect = result if isinstance(result, Exception) else None
                self.vm_registry.verify_entry.return_value = result
                with self.assertRaises(ValueError):
                    self.recover()
                self.assert_no_publication()


if __name__ == "__main__":
    unittest.main()
