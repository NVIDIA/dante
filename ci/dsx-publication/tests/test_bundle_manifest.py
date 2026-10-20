# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify bundle reservations and final publication across component reports."""

import copy
import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import unittest
from unittest import mock


spec = importlib.util.spec_from_file_location("bundle", Path(__file__).resolve().parents[1] / "bundle.py")
bundle = importlib.util.module_from_spec(spec)
spec.loader.exec_module(bundle)
REPOSITORY = "nvcr.io/example/team"
TAG = "test"
PUBLISHER = "a" * 40
TOOLING = "b" * 40
DIGEST = "sha256:" + "c" * 64
NICO = "f" * 40
EXPECTED = {"schema_version": 2, "repository": REPOSITORY, "tag": TAG,
            "publisher_commit": PUBLISHER, "tooling_commit": TOOLING}
EXPECTED3 = dict(EXPECTED, schema_version=3)


def vm_report(tag=TAG, architecture=None):
    report = {"complete": True, "publisher_commit": PUBLISHER, "repository": REPOSITORY,
              "bundle_tag": tag, "nico_source_revision": NICO, "vm_images": [], "vm_runtime": [],
              "vm_image_cache": [], "runtime_image_registry": {}}
    if architecture:
        report["host_architecture"] = architecture
    for name in sorted(bundle.VM_IMAGE_NAMES):
        if name == "bmc-arm64" and architecture:
            name = "bmc-" + architecture
        guest = "arm64" if name in ("dpu-os", "dpu-target") else architecture or "arm64"
        key = hashlib.sha256((name + ("-" + guest if architecture else "")).encode()).hexdigest()
        cache_ref = REPOSITORY + "/vmctl-images:" + bundle.VMCTL.TAGS.image_tag("inputs-" + key, tag)
        report["vm_images"].append({"name": name, "architecture": guest, "vm_hash": DIGEST,
            "build_input": {"hash": "sha256:" + key}, "input_key": key, "cache_reference": cache_ref, "cache_digest": DIGEST,
            "reference": REPOSITORY + "/nico-vm-" + name + ":" + bundle.VMCTL.TAGS.image_tag("v2-" + architecture if architecture else "v1", tag), "digest": DIGEST})
        report["vm_image_cache"].append({"input_key": key, "vm_hash": DIGEST, "reference": cache_ref, "digest": DIGEST})
    for key, length in bundle.RUNTIME_INPUTS.items():
        runtime_arch = "arm64" if key == "nico-dpf-ovs-cni" else architecture or "arm64"
        raw = bundle.VMCTL.TAGS.image_tag("v2-" + runtime_arch if architecture else "v1", tag, 128 - 7 - length)
        selection = {"repository": REPOSITORY, "path": key, "tag": raw}
        report["runtime_image_registry"][key] = selection
        report["vm_runtime"].append({"key": key, "kind": "container", "platform": "linux/" + runtime_arch,
            "input_key": "e" * length, "reference": REPOSITORY + "/" + key + ":" + raw + "-inputs" + "e" * length, "digest": DIGEST})
    report["vm_runtime"].append({"key": bundle.RUNTIME_PAYLOAD, "kind": "directory",
        "reference": REPOSITORY + "/nico-vm-runtime:" + bundle.VMCTL.TAGS.image_tag("v2-" + architecture if architecture else "v1", tag), "digest": DIGEST,
        "files": {path: "c" * 64 for path in bundle.RUNTIME_FILES}})
    if architecture:
        report["vm_runtime"][-1]["platform"] = "linux/" + architecture
    return report


def publisher_files(root):
    for path in ("src/dante/scripts/publish_dsx_images/main.go", "src/dante/scripts/publish_dsx_charts/main.go",
                 "src/dante/scripts/build_dsx_bundle/main.go", "ci/vmctl-artifacts/build-arm64.sh",
                 "ci/vmctl-artifacts/prepare-sources.py",
                 *("src/dante/pkg/dsx/nico_vm/assets/adapter/" + name for name in
                   ("native-image-recipes.py", "native-image-builder.py", "native-image-container.sh", "native-image.Dockerfile"))):
        target = root / path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.touch()
    bundle.write_json(root / "ci/dsx-publication/publisher-capabilities.json", {
        "schema_version": 1, "bundle_schema_versions": [2, 3], "vm_image_catalog": sorted(bundle.VM_IMAGE_NAMES),
        "runtime_cache_publication": True, "native_vm_provisioning": 1,
        "native_vm_host_architectures": ["amd64", "arm64"], "shared_dpu_architecture": "arm64",
        "container_architectures": ["amd64", "arm64"]})
    for path, text in (("src/dante/pkg/dsx/nico_vm/types/image_build.go", 'yaml:"accelerator" yaml:"artifact_cache" yaml:"image_builder" yaml:"native_builder_image"'),
                       ("src/dante/pkg/dsx/imagecache/types/config.go", 'yaml:"vm_images,omitempty"')):
        target = root / path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(text)


def component_reports():
    common = {"complete": True, "publisher_commit": PUBLISHER, "repository": REPOSITORY}
    reports = {
        "dsx-bundle-images-1/bundle-images.json": dict(common, bundle_tag=TAG, profiles=[{"name": "base", "source_revisions": {"nico": NICO}}],
            images=[{"reference": REPOSITORY + "/nico:1.0-test", "digest": DIGEST}]),
        "dsx-bundle-images-1/vm-images.json": vm_report(),
        "dsx-bundle-charts-1/bundle-charts.json": dict(common, tag=TAG, charts=[{
            "reference": "oci://" + REPOSITORY + "/chart:1.0.0-test", "digest": DIGEST}]),
    }
    for architecture in ("amd64", "arm64"):
        reports[f"dsx-bundle-vmctl-{architecture}-1/vmctl-{architecture}.json"] = dict(
            common, bundle_tag=TAG, architecture=architecture, artifacts=[{
                "reference": REPOSITORY + "/vmctl-cli:inputs-" + "d" * 64 + "-test", "digest": DIGEST}])
    return reports


def component_reports3(tag=TAG):
    reports = component_reports()
    images = reports.pop("dsx-bundle-images-1/bundle-images.json")
    reports.pop("dsx-bundle-images-1/vm-images.json")
    image = {"key": "nico", "group": "nico", "platform": "linux/amd64,linux/arm64",
             "reference": REPOSITORY + "/nico:" + bundle.VMCTL.TAGS.image_tag("v2", tag), "digest": DIGEST,
             "architecture_sources": {arch: REPOSITORY + "/nico@" + DIGEST for arch in ("amd64", "arm64")}}
    image["architecture_publication_references"] = {arch: image["reference"] for arch in ("amd64", "arm64")}
    images["images"] = [image]
    images["profiles"][0].update(images=[copy.deepcopy(image)], groups=["nico"], image_registry={
        "repository": REPOSITORY, "images": {"nico": {"repository": REPOSITORY, "path": "nico",
                                                        "tag": image["reference"].rsplit(":", 1)[1]}}})
    reports["dsx-bundle-images-joined-1/bundle-images.json"] = images
    for arch in ("amd64", "arm64"):
        reports[f"dsx-bundle-vm-images-{arch}-1/vm-images.json"] = vm_report(tag, arch)
    for name, report in reports.items():
        report["tag" if "charts" in name else "bundle_tag"] = tag
    return reports


def write_reports(root, reports=None):
    for name, report in (reports or component_reports()).items():
        bundle.write_json(root / name, report)


class AssemblyTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.registry = mock.Mock()
        self.registry.resolve.return_value = DIGEST

    def test_complete_bundle_includes_only_verified_components(self):
        write_reports(self.root)
        report = bundle.assemble(self.root, EXPECTED, self.registry)
        self.assertTrue(report["complete"])
        self.assertEqual(report["publisher_commit"], PUBLISHER)
        self.assertEqual(report["tooling_commit"], TOOLING)
        for field in ("images", "charts", "vmctl"):
            self.assertEqual(len(report[field]), 1)
            self.assertTrue(report[field][0]["reference"].startswith(REPOSITORY + "/"))
            self.assertEqual(report[field][0]["digest"], DIGEST)
        self.assertEqual(len(report["vm_images"]), 6)
        self.assertEqual(len(report["vm_runtime"]), 4)
        checked = [call.args[0] for call in self.registry.resolve.call_args_list]
        expected_references = {entry["reference"] for field in bundle.manifest_fields(report) for entry in report[field]}
        expected_references.update(entry["publication_reference"] for field in bundle.manifest_fields(report)
                                   for entry in report[field] if "publication_reference" in entry)
        self.assertEqual(set(checked), expected_references)
        self.assertEqual(len(checked), len(expected_references))
        self.assertNotIn("generated-dpf-pxe", report["excluded"]["images"])
        self.assertIn("generated-pxe", report["excluded"]["images"])

    def test_complete_manifest_retains_original_private_import_evidence(self):
        from test_private_image_provenance import worker_report
        reports = component_reports3()
        imports = worker_report("arm64")["private_image_imports"]
        reports["dsx-bundle-images-joined-1/bundle-images.json"]["private_image_imports"] = imports
        write_reports(self.root, reports)
        result = bundle.assemble(self.root, EXPECTED3, self.registry)
        self.assertEqual(result["private_image_imports"], imports)
        self.assertIsNot(result["private_image_imports"], imports)

    def test_both_native_vmctl_reports_required_and_architectures_match(self):
        reports = component_reports()
        arm_path = "dsx-bundle-vmctl-arm64-1/vmctl-arm64.json"
        arm = reports.pop(arm_path)
        write_reports(self.root, reports)
        with self.assertRaisesRegex(ValueError, "exactly one"):
            bundle.assemble(self.root, EXPECTED, self.registry)
        arm["architecture"] = "amd64"
        bundle.write_json(self.root / arm_path, arm)
        with self.assertRaisesRegex(ValueError, "built for arm64"):
            bundle.assemble(self.root, EXPECTED, self.registry)
        self.registry.resolve.assert_not_called()

    def test_transient_run_paths_and_status_do_not_change_bundle_identity(self):
        reports = component_reports()
        images = reports["dsx-bundle-images-1/bundle-images.json"]
        images["profiles"][0].update(work_dir="/run/one/build", images=[dict(images["images"][0], status="available")])
        charts = reports["dsx-bundle-charts-1/bundle-charts.json"]["charts"][0]
        charts.update(status="published", archive="/run/one/chart.tgz")
        write_reports(self.root, reports)
        first = bundle.assemble(self.root, EXPECTED, self.registry)
        images["profiles"][0]["work_dir"] = "/run/two/build"
        charts.update(status="existing", archive="/run/two/chart.tgz")
        write_reports(self.root, reports)
        self.assertEqual(first, bundle.assemble(self.root, EXPECTED, self.registry))

    def test_vmctl_structured_exclusions_merge_without_duplicates(self):
        reports = component_reports()
        common = {"kind": "disk", "reason": "requires deployment inputs"}
        for name, report in reports.items():
            if "vmctl" in name:
                report["excluded"] = [copy.deepcopy(common)]
        reports["dsx-bundle-vmctl-amd64-1/vmctl-amd64.json"]["excluded"].append({"kind": "machine", "reason": "unsupported"})
        write_reports(self.root, reports)
        exclusions = bundle.assemble(self.root, EXPECTED, self.registry)["excluded"]["vmctl"]
        self.assertEqual(len(exclusions), 2)
        self.assertIn(common, exclusions)

    def test_consumer_publication_reference_must_match_verified_alias(self):
        alias = REPOSITORY + "/dpu:base-test-dpf-" + "a" * 64 + "-test"
        actual = REPOSITORY + "/dpu:base-test-dpf-" + "a" * 64
        entry = {"reference": alias, "publication_reference": actual, "digest": DIGEST}
        self.assertEqual(bundle.verify_reference(self.registry, REPOSITORY, entry)["publication_reference"], actual)
        self.assertEqual(self.registry.resolve.call_args.args[0], actual)
        for result in (None, "sha256:" + "e" * 64):
            self.registry.resolve.side_effect = [DIGEST, result]
            with self.assertRaisesRegex(ValueError, "missing|changed"):
                bundle.verify_reference(self.registry, REPOSITORY, entry)

    def test_parallel_checks_are_bounded_deduplicated_and_require_all_digests(self):
        entries = [{"reference": REPOSITORY + f"/image:{index}", "digest": DIGEST} for index in range(8)]
        barrier, lock = threading.Barrier(4, timeout=5), threading.Lock()
        active = peak = 0

        def resolve(reference):
            nonlocal active, peak
            with lock:
                active += 1
                peak = max(peak, active)
            barrier.wait()
            with lock:
                active -= 1
            return DIGEST

        self.registry.resolve.side_effect = resolve
        result = bundle.verify_references(self.registry, REPOSITORY, entries + entries)
        self.assertEqual(result, {entry["reference"]: DIGEST for entry in entries})
        self.assertEqual(self.registry.resolve.call_count, 8)
        self.assertEqual(peak, 4)
        for bad in (None, "sha256:" + "e" * 64):
            self.registry.resolve.side_effect = lambda ref: bad if ref == entries[-1]["reference"] else DIGEST
            with self.subTest(result=bad), self.assertRaisesRegex(ValueError, "missing|changed"):
                bundle.verify_references(self.registry, REPOSITORY, entries)

    def test_conflicting_parallel_inputs_fail_before_registry_work(self):
        entry = {"reference": REPOSITORY + "/image:tag", "digest": DIGEST}
        conflicts = [dict(entry, digest="sha256:" + "e" * 64),
                     {"reference": REPOSITORY + "/image:other", "publication_reference": entry["reference"],
                      "digest": "sha256:" + "e" * 64}]
        for conflicting in conflicts:
            with self.subTest(conflicting=conflicting), self.assertRaisesRegex(ValueError, "disagree"):
                bundle.verify_references(self.registry, REPOSITORY, [entry, conflicting])
        self.registry.resolve.assert_not_called()

    def test_mixed_source_incomplete_and_wrong_bundle_fail_before_registry_checks(self):
        for name in component_reports():
            for fields in ({"publisher_commit": "e" * 40}, {"complete": False},
                           {"repository": "nvcr.io/other/team"}, {"failures": {"item": "failed"}}):
                reports = component_reports()
                reports[name].update(fields)
                write_reports(self.root, reports)
                with self.subTest(name=name, fields=fields), self.assertRaisesRegex(ValueError, "incomplete|different"):
                    bundle.assemble(self.root, EXPECTED, self.registry)
            reports = component_reports()
            reports[name]["tag" if "charts" in name else "bundle_tag"] = "other"
            write_reports(self.root, reports)
            with self.assertRaisesRegex(ValueError, "different"):
                bundle.assemble(self.root, EXPECTED, self.registry)
        self.registry.resolve.assert_not_called()

    def test_missing_and_duplicate_reports_fail(self):
        with self.assertRaisesRegex(ValueError, "exactly one"):
            bundle.assemble(self.root, EXPECTED, self.registry)
        write_reports(self.root)
        extra = next(iter(component_reports().values()))
        bundle.write_json(self.root / "dsx-bundle-images-2/bundle-images.json", extra)
        with self.assertRaisesRegex(ValueError, "exactly one"):
            bundle.assemble(self.root, EXPECTED, self.registry)

    def test_incomplete_vm_catalog_or_provenance_fails_before_registry_checks(self):
        def remove_image(report): report["vm_images"].pop()
        def duplicate_image(report): report["vm_images"][1] = copy.deepcopy(report["vm_images"][0])
        def wrong_arch(report): report["vm_images"][0]["architecture"] = "amd64"
        def wrong_hash(report): report["vm_images"][0]["build_input"]["hash"] = "invalid"
        def missing_runtime(report): report["vm_runtime"].pop()
        def missing_files(report): report["vm_runtime"][-1]["files"].pop("runtime-inputs.json")
        def unsafe_files(report): report["vm_runtime"][-1]["files"]["boot-artifacts/../secret"] = "a" * 64
        def wrong_raw_tag(report): report["runtime_image_registry"]["nico-dpf-pxe-static"]["tag"] = "wrong"
        def wrong_source(report): report["nico_source_revision"] = "e" * 40
        def missing_cache(report): report["vm_image_cache"] = []
        def wrong_cache_key(report): report["vm_image_cache"][0]["input_key"] = "e" * 64
        for change in (remove_image, duplicate_image, wrong_arch, wrong_hash, missing_runtime, missing_files,
                       unsafe_files, wrong_raw_tag, wrong_source, missing_cache, wrong_cache_key):
            reports = component_reports()
            change(reports["dsx-bundle-images-1/vm-images.json"])
            write_reports(self.root, reports)
            with self.subTest(change=change.__name__), self.assertRaises(ValueError):
                bundle.assemble(self.root, EXPECTED, self.registry)
        self.registry.resolve.assert_not_called()

    def test_missing_vm_report_or_changed_vm_digest_cannot_complete(self):
        reports = component_reports()
        del reports["dsx-bundle-images-1/vm-images.json"]
        write_reports(self.root, reports)
        with self.assertRaisesRegex(ValueError, "exactly one"):
            bundle.assemble(self.root, EXPECTED, self.registry)
        write_reports(self.root)
        vm_reference = vm_report()["vm_images"][0]["reference"]
        for digest in (None, "sha256:" + "e" * 64):
            self.registry.resolve.side_effect = lambda ref: digest if ref == vm_reference else DIGEST
            with self.assertRaisesRegex(ValueError, "missing|changed"):
                bundle.assemble(self.root, EXPECTED, self.registry)

    def test_missing_changed_unverified_or_out_of_scope_reference_fails(self):
        write_reports(self.root)
        for result in (None, "sha256:" + "e" * 64, "garbage"):
            self.registry.resolve.return_value = result
            with self.assertRaisesRegex(ValueError, "missing|changed"):
                bundle.assemble(self.root, EXPECTED, self.registry)
        self.registry.resolve.return_value = DIGEST
        for reference in ("nvcr.io/other/team/chart:1.0-test", REPOSITORY + "/nested/chart:1.0-test",
                          REPOSITORY + "/chart@" + DIGEST, REPOSITORY + "/../chart:tag"):
            with self.assertRaisesRegex(ValueError, "escaped"):
                bundle.verify_reference(self.registry, REPOSITORY, {"reference": reference, "digest": DIGEST})
        for digest in (None, "", "garbage"):
            entry = {"reference": REPOSITORY + "/chart:1.0-test"}
            if digest is not None:
                entry["digest"] = digest
            with self.assertRaisesRegex(ValueError, "no verified digest"):
                bundle.verify_reference(self.registry, REPOSITORY, entry)


class RegistryTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.path = self.root / "bundle.json"
        bundle.write_json(self.path, EXPECTED)
        self.reference = REPOSITORY + "/dsx-bundle-inputs:test"
        self.registry = bundle.Registry(self.root / "auth.json")
        self.layer = {"mediaType": bundle.MEDIA_TYPE,
                      "digest": "sha256:" + hashlib.sha256(self.path.read_bytes()).hexdigest()}

    def test_identical_reservation_skips_push_conflict_fails(self):
        with mock.patch.object(self.registry, "resolve", return_value=DIGEST), mock.patch.object(
                self.registry, "manifest", return_value={"layers": [self.layer]}), mock.patch.object(bundle.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)) as run:
            self.assertEqual(self.registry.publish_json(self.reference, self.path), DIGEST)
            run.assert_not_called()
        changed = dict(self.layer, digest="sha256:" + "e" * 64)
        with mock.patch.object(self.registry, "resolve", return_value=DIGEST), mock.patch.object(
                self.registry, "manifest", return_value={"layers": [changed]}), mock.patch.object(bundle.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)) as run:
            with self.assertRaisesRegex(ValueError, "different inputs/content"):
                self.registry.publish_json(self.reference, self.path)
            run.assert_not_called()

    def test_new_reservation_is_verified_after_push(self):
        with mock.patch.object(self.registry, "resolve", side_effect=[None, DIGEST]), mock.patch.object(
                self.registry, "manifest", return_value={"layers": [self.layer]}), mock.patch.object(bundle.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)) as run:
            self.assertEqual(self.registry.publish_json(self.reference, self.path), DIGEST)
            self.assertIn(self.reference, run.call_args.args[0])
            self.assertIn("org.opencontainers.image.created=1970-01-01T00:00:00Z", run.call_args.args[0])
        with mock.patch.object(self.registry, "resolve", side_effect=[None, DIGEST]), mock.patch.object(
                self.registry, "manifest", return_value={"layers": []}), mock.patch.object(bundle.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)):
            with self.assertRaisesRegex(ValueError, "content verification"):
                self.registry.publish_json(self.reference, self.path)

    def test_manifest_fetch_preserves_exact_bytes_and_validates_digest(self):
        content = b'{"schemaVersion":2,"layers":[]}'
        digest = "sha256:" + hashlib.sha256(content).hexdigest()
        with mock.patch.object(bundle.subprocess, "run", return_value=subprocess.CompletedProcess([], 0, content, b"")) as run:
            self.assertEqual(self.registry.manifest(REPOSITORY + "/dsx-bundles@" + digest)["schemaVersion"], 2)
            self.assertIn("--output", run.call_args.args[0])
            with self.assertRaisesRegex(ValueError, "digest mismatch"):
                self.registry.manifest(REPOSITORY + "/dsx-bundles@" + DIGEST)

    def test_fresh_ngc_tag_not_found_proceeds_to_verified_reservation(self):
        reference = REPOSITORY + "/dsx-bundle-inputs:gg-test-1.0.0"
        content = json.dumps({"schemaVersion": 2, "layers": [self.layer]}).encode()
        digest = "sha256:" + hashlib.sha256(content).hexdigest()
        missing = (f'Error response from registry: failed to fetch the content of "{reference}": '
                   f'{reference}: not found\n').encode()
        responses = [subprocess.CompletedProcess([], 1, b"", missing),
                     subprocess.CompletedProcess([], 0, b"", b""),
                     subprocess.CompletedProcess([], 0, content, b""),
                     subprocess.CompletedProcess([], 0, content, b"")]
        with mock.patch.object(bundle.subprocess, "run", side_effect=responses) as run:
            self.assertEqual(self.registry.publish_json(reference, self.path), digest)
        self.assertEqual(run.call_args_list[1].args[0][1], "push")
        self.assertIn(reference, run.call_args_list[1].args[0])
        self.assertEqual(run.call_count, 4)


class CommandTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.output = self.root / "output/bundle.json"

    def invoke(self, command, registry, tag=TAG):
        args = ["bundle.py", command, str(self.root), REPOSITORY, tag, PUBLISHER, TOOLING,
                str(self.root / "auth.json"), str(self.output)]
        with mock.patch.object(sys, "argv", args), mock.patch.object(bundle, "Registry", return_value=registry):
            bundle.main()

    def test_reserve_rejects_missing_capability_before_publication(self):
        registry = mock.Mock()
        with self.assertRaisesRegex(ValueError, "missing"):
            self.invoke("reserve", registry)
        registry.publish_json.assert_not_called()
        self.assertFalse(self.output.exists())

    def test_reserve_rejects_org_only_destination_before_publication(self):
        registry = mock.Mock()
        args = ["bundle.py", "reserve", str(self.root), "nvcr.io/example", TAG, PUBLISHER, TOOLING,
                str(self.root / "auth.json"), str(self.output)]
        with mock.patch.object(sys, "argv", args), mock.patch.object(bundle, "Registry", return_value=registry):
            with self.assertRaisesRegex(ValueError, "organization/team"):
                bundle.main()
        registry.publish_json.assert_not_called()
        self.assertFalse(self.output.exists())

    def test_reserve_validates_source_and_timeout_then_publishes_identity(self):
        publisher_files(self.root)
        registry = mock.Mock()
        for timeout in ("0", "1441", "10000", "01440", "1440\n", "1.5"):
            with self.subTest(timeout=timeout), mock.patch.dict(bundle.os.environ, {"DSX_TIMEOUT": timeout}):
                with self.assertRaisesRegex(ValueError, "1 to 1440"):
                    self.invoke("reserve", registry)
                registry.publish_json.assert_not_called()
                self.assertFalse(self.output.exists())
        for timeout in ("1", "120", "360", "361", "600", "1440", None):
            with self.subTest(timeout=timeout), mock.patch.dict(bundle.os.environ):
                if timeout is None:
                    bundle.os.environ.pop("DSX_TIMEOUT", None)
                else:
                    bundle.os.environ["DSX_TIMEOUT"] = timeout
                registry.reset_mock()
                self.invoke("reserve", registry)
                self.assertEqual(json.loads(self.output.read_text()), EXPECTED3)
                registry.publish_json.assert_called_once_with(REPOSITORY + "/dsx-bundle-inputs:test", self.output)

    def test_finalize_promotes_complete_marker_only_after_registry_success(self):
        write_reports(self.root, component_reports3())
        registry = mock.Mock()
        registry.resolve.return_value = DIGEST
        staged = []

        def publish(reference, path):
            staged.append((reference, json.loads(Path(path).read_text())))
            self.assertFalse(json.loads(self.output.read_text())["complete"])
            return DIGEST

        registry.publish_json.side_effect = publish
        self.invoke("finalize", registry)
        self.assertTrue(json.loads(self.output.read_text())["complete"])
        self.assertEqual([reference for reference, _ in staged], [REPOSITORY + "/dsx-bundle-inputs:test", REPOSITORY + "/dsx-bundles:test"])
        self.assertTrue(staged[1][1]["complete"])
        for side_effect in ([RuntimeError("reservation failed")], [DIGEST, RuntimeError("publication failed")]):
            registry.publish_json.side_effect = side_effect
            with self.assertRaisesRegex(RuntimeError, "failed"):
                self.invoke("finalize", registry)
            self.assertFalse(json.loads(self.output.read_text())["complete"])

    def test_original_tag_survives_reservation_finalization_and_fetch(self):
        publisher_files(self.root)
        for tag in ("gg-test-1.0.0", "1.0.0", "Release_1", "x" * 128):
            with self.subTest(tag=tag):
                registry = mock.Mock()
                registry.publish_json.return_value = DIGEST
                registry.resolve.return_value = DIGEST
                self.invoke("reserve", registry, tag)
                self.assertEqual(registry.publish_json.call_args.args[0], REPOSITORY + "/dsx-bundle-inputs:" + tag)
                self.assertEqual(json.loads(self.output.read_text())["tag"], tag)
                reports = component_reports3(tag)
                write_reports(self.root, reports)
                self.invoke("finalize", registry, tag)
                self.assertEqual(registry.publish_json.call_args.args[0], REPOSITORY + "/dsx-bundles:" + tag)
                completed = json.loads(self.output.read_text())
                self.assertEqual(completed["tag"], tag)
                registry.fetch_bundle.return_value = completed
                args = ["bundle.py", "fetch", REPOSITORY, tag, str(self.output)]
                with mock.patch.object(sys, "argv", args), mock.patch.object(bundle, "Registry", return_value=registry):
                    bundle.main()
                registry.fetch_bundle.assert_called_once_with(REPOSITORY + "/dsx-bundles:" + tag)
                self.assertEqual(json.loads(self.output.read_text()), completed)

    def test_legacy_schema_one_fetch_remains_supported_and_schema_two_requires_vm_catalog(self):
        write_reports(self.root)
        registry = mock.Mock()
        registry.resolve.return_value = DIGEST
        completed = bundle.assemble(self.root, EXPECTED, registry)
        args = ["bundle.py", "fetch", REPOSITORY, TAG, str(self.output)]
        for schema, succeeds in ((1, True), (2, False), (3, False)):
            data = {key: value for key, value in completed.items() if not key.startswith("vm_")}
            data["schema_version"] = schema
            registry.fetch_bundle.return_value = data
            with mock.patch.object(sys, "argv", args), mock.patch.object(bundle, "Registry", return_value=registry):
                if succeeds:
                    bundle.main()
                    self.assertEqual(json.loads(self.output.read_text())["schema_version"], 1)
                else:
                    with self.assertRaises(ValueError):
                        bundle.main()

    def test_reserve_rejects_stale_publisher_capability_before_publication(self):
        publisher_files(self.root)
        registry = mock.Mock()
        for path in ("ci/dsx-publication/publisher-capabilities.json", "src/dante/pkg/dsx/nico_vm/types/image_build.go"):
            file = self.root / path
            original = file.read_text()
            file.write_text("{}")
            with self.subTest(path=path), self.assertRaisesRegex(ValueError, "capabilities|schema3"):
                self.invoke("reserve", registry)
            file.write_text(original)
        registry.publish_json.assert_not_called()
    def test_bad_component_never_creates_public_completion_marker(self):
        reports = component_reports3()
        reports["dsx-bundle-charts-1/bundle-charts.json"]["complete"] = False
        write_reports(self.root, reports)
        registry = mock.Mock()
        registry.publish_json.return_value = DIGEST
        with self.assertRaisesRegex(ValueError, "incomplete"):
            self.invoke("finalize", registry)
        self.assertEqual(registry.publish_json.call_count, 1)
        self.assertTrue(registry.publish_json.call_args.args[0].startswith(REPOSITORY + "/dsx-bundle-inputs:"))
        self.assertFalse(json.loads(self.output.read_text())["complete"])


if __name__ == "__main__":
    unittest.main()
