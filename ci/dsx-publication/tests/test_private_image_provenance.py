# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Imported private inputs remain pinned through worker aliases and native joins."""

import copy
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock


HERE = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("private_provenance_multiarch", HERE / "multiarch-images.py")
multi = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(multi)
bundle, private = multi.BUNDLE, multi.BUNDLE.PRIVATE
REPOSITORY = "nvcr.io/example/team"
COMMIT = "a" * 40
TAG = "bundle-private-test"
WORKFLOW = "images-publish-all"
PRIVATE_SOURCE = {"Repository": "ssh://git@gitlab-master.nvidia.com:12051/ncp/vmaas/services.git", "Revision": "v1.1.0-rc.11"}


def digest(value):
    return "sha256:" + hashlib.sha256(value.encode()).hexdigest()


def seed(reference, architecture, marker="original"):
    selected = digest(reference + marker)
    return {"reference": reference, "source_digest": selected,
            "pinned_reference": reference.rsplit(":", 1)[0] + "@" + selected,
            "digest": selected, "config_digest": digest("config-" + reference + marker),
            "platform": "linux/" + architecture, "media_type": multi.INDEX_TYPE.replace("index", "manifest"), "size": 123}


def worker_report(architecture, marker="original", private_keys=("mono-settings",)):
    profile = {"name": "base", "id": "publication-01", "groups": ["launch-layer", "simulators"],
               "source_revisions": {"launch-layer": PRIVATE_SOURCE["Revision"]}, "images": [],
               "image_registry": {"repository": REPOSITORY, "images": {}}}
    selected = [(key, private.PRIVATE_GROUPS[key], PRIVATE_SOURCE) for key in private_keys]
    selected.append(("rms", "simulators", {"Repository": "https://github.com/NVIDIA/nv-rms.git", "Revision": COMMIT}))
    for key, group, source in selected:
        image = {"key": key, "group": group, "source": copy.deepcopy(source),
                 "platform": "linux/" + architecture, "status": "available"}
        metadata = multi.identity(image, profile, COMMIT, architecture)
        canonical = REPOSITORY + "/" + key + ":" + multi.base_tag(metadata) + "-" + architecture
        reference = bundle.suffixed_reference(canonical, TAG)
        selected = seed(private.seed_reference(REPOSITORY, image, architecture), architecture, marker)["digest"] if key in private.PRIVATE_KEYS else digest(reference)
        image.update(multiarch=metadata, canonical_reference=canonical, source_reference=canonical,
                     original_reference=canonical, reference=reference, publication_reference=reference,
                     digest=selected, registry_source=canonical.rsplit(":", 1)[0] + "@" + selected)
        profile["images"].append(image)
        profile["image_registry"]["images"][key] = {"repository": REPOSITORY, "path": key, "tag": reference.rsplit(":", 1)[1]}
    report = {"version": 1, "complete": True, "publisher_commit": COMMIT, "repository": REPOSITORY,
              "bundle_tag": TAG, "workflow": WORKFLOW, "profiles": [profile], "images": profile["images"]}
    requirements = private.bind_destinations(private.requirements(report), report)
    with mock.patch.object(private, "verify_seed", side_effect=lambda registry, ref, arch: seed(ref, arch, marker)):
        locked = private.check_requirements(requirements, mock.Mock())
    imports = {"version": 1, "complete": True, **{field: report[field] for field in ("publisher_commit", "bundle_tag", "workflow")}, **locked}
    destinations = {image["identity"]: image["destinations"] for image in requirements["images"]}
    for image in imports["images"]:
        image["destinations"] = destinations[image["identity"]]
    report["private_image_imports"] = imports
    return report


class PrivateImageProvenanceTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="dante-private-provenance-")
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        (self.root / "reports").mkdir()

    def publish_worker(self, report, imports=...):
        imports = report.get("private_image_imports") if imports is ... else imports
        prepared = copy.deepcopy(report)
        prepared.pop("private_image_imports", None)
        (self.root / "reports/bundle-image-build-plan.json").write_text(json.dumps(prepared))
        path = self.root / "reports/private-image-imports.json"
        path.unlink(missing_ok=True)
        if imports is not None:
            path.write_text(json.dumps(imports))
        completed = copy.deepcopy(prepared)
        completed["complete"] = False
        for image in completed["profiles"][0]["images"]:
            image["reference"] = image["canonical_reference"]
            image.pop("digest")
        expected = {image["canonical_reference"]: image["digest"] for image in prepared["profiles"][0]["images"]}
        registry = mock.Mock()
        registry.alias.side_effect = lambda entry: {**entry, "digest": expected[entry["canonical_reference"]],
            "source": entry["canonical_reference"].rsplit(":", 1)[0] + "@" + expected[entry["canonical_reference"]]}
        with mock.patch.object(bundle, "inventory", return_value=completed), mock.patch.object(bundle.artifacts, "Registry", return_value=registry) as create:
            self.last_registry, self.last_create = registry, create
            result = bundle.publish(self.root, WORKFLOW, TAG, "auth")
        return result, registry, create

    def merge(self, reports, registry):
        for architecture, report in reports.items():
            path = self.root / f"dsx-bundle-images-{architecture}-1/bundle-images.json"
            path.parent.mkdir(exist_ok=True)
            path.write_text(json.dumps(report))
        with mock.patch.dict(os.environ, {"DSX_COMPONENTS": "all"}):
            multi.merge(self.root, REPOSITORY, TAG, COMMIT, "auth", registry)
        return json.loads((self.root / "dsx-bundle-images-joined-1/bundle-images.json").read_text())

    def registry(self):
        registry = mock.Mock()
        registry.leaf.side_effect = lambda ref, selected, arch: {"digest": selected, "platform": {"os": "linux", "architecture": arch}}
        registry.publish_index.side_effect = lambda ref, descriptors: digest(ref)
        return registry

    def test_worker_preserves_full_import_report_and_pins_private_alias_digest(self):
        original = worker_report("amd64")
        result, registry, _ = self.publish_worker(original)
        self.assertEqual(result["private_image_imports"], original["private_image_imports"])
        self.assertTrue(result["complete"])
        private_call, public_call = sorted((call.args[0] for call in registry.alias.call_args_list), key=lambda entry: entry["reference"])
        self.assertEqual(private_call["expected_digest"], original["images"][0]["digest"])
        self.assertNotIn("expected_digest", public_call)
        self.assertEqual(json.loads((self.root / "reports/bundle-images.json").read_text()), result)

    def test_missing_or_incomplete_import_evidence_blocks_worker_aliases(self):
        report = worker_report("amd64")
        invalid = copy.deepcopy(report["private_image_imports"])
        invalid["complete"] = False
        for imports in (None, invalid):
            with self.subTest(imports=imports):
                with self.assertRaises(ValueError):
                    self.publish_worker(report, imports)
                self.last_create.assert_not_called()
                self.last_registry.alias.assert_not_called()

    def test_changed_private_alias_content_cannot_produce_a_complete_worker_report(self):
        report = worker_report("amd64")
        report["profiles"][0]["images"][0]["digest"] = digest("unexpected alias content")
        with self.assertRaisesRegex(ValueError, "differs from its verified imported source"):
            self.publish_worker(report)
        result = json.loads((self.root / "reports/bundle-images.json").read_text())
        self.assertFalse(result["complete"])
        self.assertTrue(result["failures"])

    def test_matching_workers_retain_both_native_import_destinations(self):
        reports = {arch: worker_report(arch) for arch in multi.ARCHITECTURES}
        combined = self.merge(reports, self.registry())
        evidence = combined["private_image_imports"]
        self.assertEqual(evidence["lock_digest"], reports["arm64"]["private_image_imports"]["lock_digest"])
        self.assertEqual(evidence["images"][0]["platforms"], reports["arm64"]["private_image_imports"]["images"][0]["platforms"])
        self.assertEqual({item["platform"] for item in evidence["images"][0]["destinations"]}, {"linux/amd64", "linux/arm64"})
        for arch in multi.ARCHITECTURES:
            original = self.root / f"dsx-bundle-images-{arch}-1/bundle-images.json"
            self.assertEqual(json.loads(original.read_text()), reports[arch])

    def test_different_valid_locks_block_all_registry_publication(self):
        reports = {arch: worker_report(arch, "changed" if arch == "amd64" else "original") for arch in multi.ARCHITECTURES}
        registry = self.registry()
        with self.assertRaisesRegex(ValueError, "different private source images"):
            self.merge(reports, registry)
        registry.leaf.assert_not_called()
        registry.publish_index.assert_not_called()

    def test_missing_changed_or_wrong_platform_imports_block_join_before_registry_access(self):
        mutations = (
            lambda report: report.pop("private_image_imports"),
            lambda report: report["private_image_imports"].update(lock_digest=digest("wrong")),
            lambda report: report["private_image_imports"]["images"][0]["destinations"][0].update(reference="nvcr.io/other/team/image:tag"),
            lambda report: report["private_image_imports"]["images"][0]["platforms"].pop("arm64"),
            lambda report: report["profiles"][0]["images"][0].update(digest=digest("different published content")),
        )
        for mutate in mutations:
            reports = {arch: worker_report(arch) for arch in multi.ARCHITECTURES}
            mutate(reports["amd64"])
            registry = self.registry()
            with self.subTest(mutation=mutate), self.assertRaises(ValueError):
                self.merge(reports, registry)
            registry.leaf.assert_not_called()
            registry.publish_index.assert_not_called()


if __name__ == "__main__":
    unittest.main()
