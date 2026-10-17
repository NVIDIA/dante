# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""RMS bundle publication must retain both native architectures and exact inputs."""

import copy
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock

import yaml


HERE = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("rms_images", HERE / "rms-images.py")
rms = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(rms)
REPOSITORY = "nvcr.io/example/team"
COMMIT = "a" * 40
TAG = "bundle-3.0.0"
WORKFLOW = "images-publish-all"
DIGEST = "sha256:" + "b" * 64


def image(architecture, key="rms", version="source", group="simulators"):
    canonical = f"{REPOSITORY}/{key}:{version}-multiarch-v1-{architecture}"
    reference = rms.BUNDLE.suffixed_reference(canonical, TAG)
    return {"key": key, "group": group, "source": {"Revision": version},
            "canonical_reference": canonical, "source_reference": canonical,
            "original_reference": canonical, "reference": reference,
            "publication_reference": reference, "platform": "linux/" + architecture,
            "digest": DIGEST, "status": "available", "registry_source": canonical.split(":")[0] + "@" + DIGEST}


def report(architecture):
    profiles = []
    for name, version in (("base", "first"), ("rms-release", "second")):
        images = [image(architecture, version=version),
                  image(architecture, key="rms-test-runner", group="rms-tests")]
        profiles.append({"name": name, "id": "publication-01", "groups": ["simulators", "rms-tests"],
                         "source_revisions": {"rms": version}, "images": images,
                         "image_registry": {"repository": REPOSITORY, "images": {}}})
    return {"complete": True, "publisher_commit": COMMIT, "repository": REPOSITORY,
            "bundle_tag": TAG, "workflow": WORKFLOW, "profiles": profiles,
            "images": [x for p in profiles for x in p["images"]]}


class RMSPublicationTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.arm = report("arm64")
        self.amd = report("amd64")
        self.path = self.root / "dsx-bundle-images-1/bundle-images.json"
        self.registry = mock.Mock()
        self.registry.leaf.side_effect = lambda ref, digest, arch: {"digest": digest, "architecture": arch}
        self.registry.publish_index.return_value = DIGEST

    def merge(self):
        for path, data in ((self.path, self.arm),
                           (self.root / "dsx-bundle-rms-amd64-1/bundle-images.json", self.amd)):
            path.parent.mkdir(exist_ok=True)
            path.write_text(json.dumps(data))
        with mock.patch.dict(os.environ, {"DSX_COMPONENTS": "rms"}):
            rms.merge(self.root, REPOSITORY, TAG, COMMIT, "auth", self.registry)
        return json.loads(self.path.read_text())

    def test_both_architectures_all_profiles_and_shared_images_are_joined(self):
        unrelated = {"key": "nico", "group": "nico", "reference": "unchanged"}
        self.arm["profiles"][0]["images"].append(unrelated)
        combined = self.merge()
        self.assertEqual(self.registry.publish_index.call_count, 3)
        self.assertEqual(combined["profiles"][0]["images"][-1], unrelated)
        for profile in combined["profiles"]:
            for entry in profile["images"]:
                if entry["key"] == "nico":
                    continue
                self.assertEqual(entry["platform"], "linux/amd64,linux/arm64")
                self.assertEqual(set(entry["architecture_sources"]), {"amd64", "arm64"})
                self.assertNotIn("-arm64-", entry["reference"])
                choice = profile["image_registry"]["images"][entry["key"]]
                self.assertEqual(entry["reference"], REPOSITORY + "/" + choice["path"] + ":" + choice["tag"])
        self.assertEqual(len(combined["images"]), 4)
        self.assertTrue(self.path.with_name("bundle-images-arm64.json").exists())
        for call in self.registry.publish_index.call_args_list:
            self.assertEqual([x["architecture"] for x in call.args[1]], ["amd64", "arm64"])

    def test_bad_or_incomplete_pairs_never_publish_indexes(self):
        mutations = [lambda r: r.update(complete=False), lambda r: r.update(publisher_commit="f" * 40),
                     lambda r: r.update(bundle_tag="other"), lambda r: r["profiles"].pop(),
                     lambda r: r["profiles"][0]["images"].pop(),
                     lambda r: r["profiles"][0]["images"][0].update(platform="linux/arm64"),
                     lambda r: r["profiles"][0]["images"][0].update(source={"Revision": "other"}),
                     lambda r: r["profiles"][0]["images"].append(copy.deepcopy(r["profiles"][0]["images"][0])),
                     lambda r: r["profiles"][0]["images"][0].update(publication_reference="foreign")]
        for change in mutations:
            with self.subTest(change=change):
                self.amd = report("amd64")
                change(self.amd)
                with self.assertRaises(ValueError):
                    self.merge()
                self.registry.publish_index.assert_not_called()

    def test_wrong_actual_architecture_blocks_every_index(self):
        self.registry.leaf.side_effect = ValueError("wrong architecture")
        with self.assertRaisesRegex(ValueError, "wrong architecture"):
            self.merge()
        self.registry.publish_index.assert_not_called()

    def test_joined_profiles_work_with_partial_bundles_and_deployment_selection(self):
        combined = self.merge()
        partial = rms.helper("partial-bundle")
        configure = rms.helper("configure-bundle")
        for profile in combined["profiles"]:
            partial.validate_profile(profile, REPOSITORY)
            self.assertEqual(configure.selected_profile(combined, profile["name"]), profile["image_registry"])
        with mock.patch.dict(os.environ, {"DSX_COMPONENTS": "rms"}):
            rms.merge(self.root, REPOSITORY, TAG, COMMIT, "auth", self.registry)
        self.assertEqual(json.loads(self.path.read_text()), combined)

    def test_unselected_rms_does_not_require_reports_or_registry_access(self):
        with mock.patch.dict(os.environ, {"DSX_COMPONENTS": "vmctl"}):
            rms.merge(self.root, REPOSITORY, TAG, COMMIT, "auth", self.registry)
        self.registry.assert_not_called()

    def test_prepare_isolates_architecture_caches_and_preserves_other_groups(self):
        for architecture in rms.ARCHITECTURES:
            with self.subTest(architecture=architecture):
                images = [{"key": key, "reference": f"{REPOSITORY}/{path}:{version}",
                           "group": group, "platform": "linux/" + architecture}
                          for key, path, version, group in (
                              ("rms", "rms-api", "source", "simulators"),
                              ("stratumsim", "stratumsim-" + architecture, "source", "simulators"),
                              ("stratumsim-rust-builder", "stratumsim-rust-builder", "source-" + architecture, "simulators"),
                              ("rms-test-runner", "dante-local-run", "0.0.1", "rms-tests"),
                              ("nico", "nico", "source", "nico"))]
                plan = {"repository": REPOSITORY, "profiles": [{"images": images}]}
                config = {"workflows": {WORKFLOW: ["publish-dsx-images"]}}
                (self.root / "dante.yaml").write_text(yaml.safe_dump(config))
                with mock.patch.object(rms.BUNDLE, "validate"), mock.patch.object(rms.BUNDLE, "inventory", return_value=plan):
                    rms.prepare(self.root, WORKFLOW, TAG)
                config = yaml.safe_load((self.root / "dante.yaml").read_text())
                choices = config["workflows"][WORKFLOW][0]["config"]["image_registry"]["images"]
                self.assertNotIn("nico", choices)
                self.assertEqual(choices["stratumsim"]["path"], "stratumsim")
                self.assertEqual(choices["stratumsim-rust-builder"]["tag"], "source-multiarch-v1-" + architecture)
                self.assertTrue(all(c["tag"].endswith("-multiarch-v1-" + architecture) for c in choices.values()))

    def test_selection_and_workflow_schedule_native_rms_without_nico(self):
        partial = rms.helper("partial-bundle")
        self.assertTrue(partial.selection("all")["build_rms"])
        self.assertTrue(partial.selection("rms")["build_rms"])
        self.assertFalse(partial.selection("rms")["build_native"])
        self.assertFalse(partial.selection("nico")["build_rms"])
        workflow = yaml.safe_load((HERE.parents[1] / ".github/workflows/dante-dsx-bundle.yml").read_text())
        jobs = workflow["jobs"]
        self.assertNotIn("rms-amd64", jobs)
        self.assertIn("images", jobs["bundle"]["needs"])
        images = jobs["images"]
        self.assertFalse(images["strategy"]["fail-fast"])
        self.assertIn("build_rms", images["strategy"]["matrix"]["architecture"])
        self.assertIn("needs.native-amd64.result == 'skipped'", images["if"])
        self.assertIn("matrix.architecture", images["name"])
        self.assertIn("inputs.arm64_runner", images["runs-on"])
        self.assertIn("inputs.amd64_runner", images["runs-on"])
        step = next(s for s in images["steps"] if "DSX_IMAGE_PLATFORM" in s.get("env", {}))
        self.assertEqual(step["env"]["DSX_IMAGE_PLATFORM"], "linux/${{ matrix.architecture }}")
        self.assertIn("simulators,rms-tests", step["env"]["DSX_IMAGE_GROUPS"])
        self.assertIn("needs.prepare.outputs.image_groups", step["env"]["DSX_IMAGE_GROUPS"])



class RegistryTests(unittest.TestCase):
    def setUp(self):
        self.registry = rms.Registry("auth")

    def test_leaf_uses_verified_manifest_and_config_bytes(self):
        for actual in rms.ARCHITECTURES:
            config = json.dumps({"os": "linux", "architecture": actual}).encode()
            config_digest = "sha256:" + hashlib.sha256(config).hexdigest()
            manifest = json.dumps({"schemaVersion": 2, "mediaType": sorted(rms.MANIFEST_TYPES)[0],
                                   "config": {"digest": config_digest, "size": len(config)}}).encode()
            digest = "sha256:" + hashlib.sha256(manifest).hexdigest()
            for expected in rms.ARCHITECTURES:
                with self.subTest(actual=actual, expected=expected), \
                     mock.patch.object(self.registry, "content", side_effect=[manifest, config]), \
                     mock.patch.object(self.registry, "resolve", return_value=digest):
                    if actual != expected:
                        with self.assertRaisesRegex(ValueError, "wrong architecture"):
                            self.registry.leaf(REPOSITORY + "/rms:leaf", digest, expected)
                    else:
                        descriptor = self.registry.leaf(REPOSITORY + "/rms:leaf", digest, expected)
                        self.assertEqual(descriptor["size"], len(manifest))
                        self.assertEqual(descriptor["platform"], {"os": "linux", "architecture": actual})

    def test_index_retries_identically_and_refuses_tag_collision(self):
        descriptors = [{"digest": DIGEST, "platform": {"os": "linux", "architecture": a}}
                       for a in rms.ARCHITECTURES]
        raw = json.dumps({"schemaVersion": 2, "mediaType": rms.INDEX_TYPE, "manifests": descriptors},
                         sort_keys=True, separators=(",", ":")).encode()
        digest = "sha256:" + hashlib.sha256(raw).hexdigest()
        for existing in (None, digest, "sha256:" + "c" * 64):
            with self.subTest(existing=existing), \
                 mock.patch.object(self.registry, "resolve", side_effect=[existing, digest]), \
                 mock.patch.object(rms.CORE.VMCTL.RETRY, "run") as run:
                if existing not in (None, digest):
                    with self.assertRaisesRegex(ValueError, "different content"):
                        self.registry.publish_index(REPOSITORY + "/rms:bundle", descriptors)
                    run.assert_not_called()
                else:
                    self.assertEqual(self.registry.publish_index(REPOSITORY + "/rms:bundle", descriptors), digest)
                    self.assertEqual(run.call_count, int(existing is None))

    def test_corrupt_manifest_config_and_changed_tags_are_rejected(self):
        config = json.dumps({"os": "linux", "architecture": "amd64"}).encode()
        manifest = json.dumps({"schemaVersion": 2, "mediaType": sorted(rms.MANIFEST_TYPES)[0],
                               "config": {"digest": "sha256:" + hashlib.sha256(config).hexdigest(),
                                          "size": len(config)}}).encode()
        digest = "sha256:" + hashlib.sha256(manifest).hexdigest()
        for raw, blob, resolved in ((manifest + b" ", config, digest),
                                    (manifest, config + b" ", digest), (manifest, config, DIGEST)):
            with self.subTest(raw=raw, blob=blob, resolved=resolved), \
                 mock.patch.object(self.registry, "content", side_effect=[raw, blob]), \
                 mock.patch.object(self.registry, "resolve", return_value=resolved):
                with self.assertRaises(ValueError):
                    self.registry.leaf(REPOSITORY + "/rms:leaf", digest, "amd64")


if __name__ == "__main__":
    unittest.main()
