# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Keep selective publication bound to its first verified base and reservation."""

import copy
import hashlib
import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock

from test_partial_bundle import (base_manifest, base_manifest3, Registry, partial, bundle, vmctl,
                                 BASE_DIGEST, NEW_DIGEST, REPOSITORY, TOOLING)


PUBLISHER = "9" * 40


class ReservationRegistry(Registry):
    """An immutable JSON registry, alongside the real fixture artifact catalogs."""

    def __init__(self, base):
        super().__init__(base)
        self.digests[REPOSITORY + "/dsx-bundles:old"] = BASE_DIGEST
        self.documents = {REPOSITORY + "/dsx-bundles@" + BASE_DIGEST: copy.deepcopy(base)}
        self.resolutions, self.fetches, self.publications = [], [], []

    def resolve(self, reference):
        self.resolutions.append(reference)
        return super().resolve(reference)

    def fetch_bundle(self, reference):
        self.fetches.append(reference)
        if reference not in self.documents:
            raise ValueError("Missing pinned registry document")
        return copy.deepcopy(self.documents[reference])

    def publish_json(self, reference, path):
        value = json.loads(Path(path).read_text())
        self.publications.append((reference, copy.deepcopy(value)))
        payload = json.dumps(value, sort_keys=True, separators=(",", ":")).encode()
        digest = "sha256:" + hashlib.sha256(payload).hexdigest()
        existing = self.digests.get(reference)
        if existing is not None and existing != digest:
            raise ValueError("Bundle tag is already reserved for different inputs/content")
        self.digests[reference] = digest
        self.documents[reference.rsplit(":", 1)[0] + "@" + digest] = copy.deepcopy(value)
        return digest


class ReservationTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.source = self.root / "source"
        self.source.mkdir()
        self.output = self.root / "bundle.json"
        self.inputs = self.root / "dsx-bundle-plan-1" / "inputs.json"
        self.base = base_manifest3()
        self.registry = ReservationRegistry(self.base)
        self.expected = bundle.identity(REPOSITORY, "new", PUBLISHER, TOOLING)
        self.latest = self.enterContext(mock.patch.object(partial, "resolve_latest", return_value="old"))
        self.compatible = self.enterContext(mock.patch.object(partial, "validate_compatibility", return_value=None))

    def command(self, operation, components="launch-layer", requested="latest"):
        source = self.source if operation == "reserve" else self.root
        output = self.inputs if operation == "reserve" else self.output
        argv = ["bundle.py", operation, str(source), REPOSITORY, "new", PUBLISHER, TOOLING,
                str(self.root / "auth.json"), str(output)]
        with mock.patch.object(bundle, "Registry", return_value=self.registry), \
                mock.patch.object(bundle, "validate_publisher"), \
                mock.patch("sys.argv", argv), \
                mock.patch.dict(os.environ, {"DSX_COMPONENTS": components, "DSX_BASE_BUNDLE": requested,
                                             "DSX_TIMEOUT": "120", "GITHUB_OUTPUT": ""}), \
                mock.patch("sys.stdout", new_callable=io.StringIO):
            bundle.main()

    def reserve(self, components="launch-layer", requested="latest", expected=None):
        return partial.reserve(bundle, expected or self.expected, self.source, self.registry,
                               partial.selection(components), requested, self.inputs)

    def assert_no_complete_publication(self):
        self.assertFalse(any(reference.startswith(REPOSITORY + "/dsx-bundles:")
                             for reference, _ in self.registry.publications))
        if self.output.exists():
            self.assertIs(json.loads(self.output.read_text()).get("complete"), False)

    def reports(self, complete=True):
        for architecture in ("amd64", "arm64"):
            artifact = vmctl(architecture, "new", NEW_DIGEST)
            self.registry.digests[artifact["reference"]] = artifact["digest"]
            bundle.write_json(self.root / f"dsx-bundle-vmctl-{architecture}-1/vmctl-{architecture}.json",
                              {"complete": complete, "repository": REPOSITORY, "publisher_commit": PUBLISHER,
                               "bundle_tag": "new", "architecture": architecture, "artifacts": [artifact]})

    def test_latest_is_resolved_once_and_retries_keep_original_base_digest(self):
        self.latest.side_effect = ["old", "newest"]
        self.command("reserve")
        first = json.loads(self.inputs.read_text())
        self.assertEqual(first["composition"]["base"], {"tag": "old", "digest": BASE_DIGEST})
        # A newer success and even a moved original tag must not alter retries.
        self.registry.digests[REPOSITORY + "/dsx-bundles:old"] = NEW_DIGEST
        self.registry.digests[REPOSITORY + "/dsx-bundles:newest"] = NEW_DIGEST
        self.command("reserve")
        self.assertEqual(first, json.loads(self.inputs.read_text()))
        self.latest.assert_called_once_with(REPOSITORY)
        self.assertEqual(self.registry.resolutions.count(REPOSITORY + "/dsx-bundles:old"), 1)
        self.assertEqual(self.registry.fetches.count(REPOSITORY + "/dsx-bundles@" + BASE_DIGEST), 2)
        self.assertFalse(any(reference == REPOSITORY + "/dsx-bundles@" + NEW_DIGEST
                             for reference in self.registry.fetches))

    def test_explicit_base_does_not_query_latest(self):
        selected = self.reserve(requested="old")
        self.assertEqual(selected["composition"]["base"]["digest"], BASE_DIGEST)
        self.latest.assert_not_called()
        self.compatible.assert_called_once_with(self.source, self.base, partial.selection("launch-layer"))

    def test_retry_rejects_explicit_base_scope_and_publisher_collisions(self):
        self.command("reserve", requested="old")
        previous_fetches = list(self.registry.fetches)
        for components, requested, fields in (("launch-layer", "different", {}),
                                              ("vmctl", "old", {}),
                                              ("launch-layer", "old", {"publisher_commit": "8" * 40})):
            with self.subTest(components=components, requested=requested, fields=fields):
                expected = dict(self.expected, **fields)
                with self.assertRaisesRegex(ValueError, "already reserved"):
                    self.reserve(components, requested, expected)
        self.assertEqual(self.registry.fetches[len(previous_fetches):], [
            REPOSITORY + "/dsx-bundle-inputs@" + self.registry.digests[REPOSITORY + "/dsx-bundle-inputs:new"]] * 3)
        self.assertEqual(len(self.registry.publications), 1)

    def test_missing_base_or_self_reference_cannot_reserve(self):
        for requested, message in (("new", "different base"), ("absent", "does not exist")):
            with self.subTest(requested=requested), self.assertRaisesRegex(ValueError, message):
                self.reserve(requested=requested)
        self.assertFalse(self.registry.publications)
        self.assertFalse(self.inputs.exists())
        self.compatible.assert_not_called()

    def test_incomplete_or_wrong_identity_base_cannot_reserve(self):
        reference = REPOSITORY + "/dsx-bundles@" + BASE_DIGEST
        for fields in ({"complete": False}, {"tag": "different"}, {"schema_version": 1},
                       {"repository": "nvcr.io/another/team"}):
            with self.subTest(fields=fields):
                self.registry.documents[reference] = dict(self.base, **fields)
                with self.assertRaisesRegex(ValueError, "complete schema2"):
                    self.command("reserve")
        self.assertFalse(self.registry.publications)
        self.compatible.assert_not_called()

    def test_compatibility_failure_precedes_reservation_publication(self):
        self.compatible.side_effect = ValueError("Inherited VM recipe differs from the base source")
        with self.assertRaisesRegex(ValueError, "Inherited VM recipe"):
            self.command("reserve")
        self.assertFalse(self.registry.publications)
        self.assertFalse(self.inputs.exists())
        self.assertFalse(self.inputs.with_name("plan.json").exists())

    def test_arm_only_inherited_images_cannot_reserve_a_native_bundle(self):
        legacy = base_manifest()
        self.registry = ReservationRegistry(legacy)
        with self.assertRaisesRegex(ValueError, "AMD64 and ARM64 coverage"):
            self.command("reserve", components="launch-layer")
        self.assertFalse(self.registry.publications)
        self.assertFalse(self.registry.aliases)
        self.assertFalse(self.inputs.exists())

    def test_missing_or_duplicate_plan_cannot_publish_complete(self):
        for duplicate in (False, True):
            with self.subTest(duplicate=duplicate):
                if duplicate:
                    self.command("reserve", components="vmctl")
                    plan = json.loads(self.inputs.with_name("plan.json").read_text())
                    bundle.write_json(self.root / "dsx-bundle-plan-2/plan.json", plan)
                bundle.write_json(self.output, {"complete": True, "stale": "previous attempt"})
                with self.assertRaisesRegex(ValueError, "exactly one report"):
                    self.command("finalize", components="vmctl")
                self.assert_no_complete_publication()
        self.assertFalse(self.registry.aliases)

    def test_changed_plan_scope_or_publisher_cannot_publish_complete(self):
        self.command("reserve", components="vmctl")
        path = self.inputs.with_name("plan.json")
        original = json.loads(path.read_text())
        for change in (lambda plan: plan.update(selection=partial.selection("launch-layer")),
                       lambda plan: plan["identity"].update(publisher_commit="8" * 40),
                       lambda plan: plan["identity"]["composition"].update(components=["launch-layer"])):
            with self.subTest(change=change):
                plan = copy.deepcopy(original)
                change(plan)
                bundle.write_json(path, plan)
                with self.assertRaisesRegex(ValueError, "differs from the reserved"):
                    self.command("finalize", components="vmctl")
                self.assert_no_complete_publication()
        self.assertFalse(self.registry.aliases)

    def test_changed_plan_base_digest_conflicts_with_registry_reservation(self):
        self.command("reserve", components="vmctl")
        path = self.inputs.with_name("plan.json")
        plan = json.loads(path.read_text())
        plan["identity"]["composition"]["base"]["digest"] = NEW_DIGEST
        bundle.write_json(path, plan)
        with self.assertRaisesRegex(ValueError, "already reserved"):
            self.command("finalize", components="vmctl")
        self.assert_no_complete_publication()
        self.assertFalse(self.registry.aliases)

    def test_missing_and_incomplete_selected_reports_cannot_publish_complete(self):
        self.command("reserve", components="vmctl")
        with self.assertRaisesRegex(ValueError, "exactly one report"):
            self.command("finalize", components="vmctl")
        self.assert_no_complete_publication()
        self.reports(complete=False)
        with self.assertRaisesRegex(ValueError, "incomplete"):
            self.command("finalize", components="vmctl")
        self.assert_no_complete_publication()
        self.assertFalse(self.registry.aliases)

    def test_complete_marker_is_published_after_all_required_reports_verify(self):
        self.command("reserve", components="vmctl")
        self.reports()
        self.command("finalize", components="vmctl")
        result = json.loads(self.output.read_text())
        self.assertTrue(result["complete"])
        self.assertEqual(result["composition"]["base"]["digest"], BASE_DIGEST)
        self.assertEqual(self.registry.publications[-1][0], REPOSITORY + "/dsx-bundles:new")
        self.assertTrue(self.registry.publications[-1][1]["complete"])
        bundle.manifest_fields(result)
        self.latest.assert_called_once_with(REPOSITORY)


if __name__ == "__main__":
    unittest.main()
