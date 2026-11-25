# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Private-source imports require immutable inputs for both native platforms."""

import copy
import hashlib
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest


SPEC = importlib.util.spec_from_file_location("private_images", Path(__file__).resolve().parents[1] / "private-images.py")
private = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(private)
REPOSITORY = "nvcr.io/example/team"
WORKFLOW = "images-publish-all"
SOURCE = {"Repository": "ssh://git@git.example.com:12051/team/services.git", "Revision": "v1.2.3"}
MANIFEST = "application/vnd.oci.image.manifest.v1+json"
INDEX = "application/vnd.oci.image.index.v1+json"


def raw(value):
    return json.dumps(value, sort_keys=True).encode()


def digest(value):
    return "sha256:" + hashlib.sha256(value).hexdigest()


def image(key="mono-settings", platform="linux/arm64", source=None):
    group = "simulators" if key in {"stratumsim", "stratumsim-rust-builder"} else "rms-tests" if key == "rms-test-device-environment" else "launch-layer"
    return {"key": key, "group": group, "source": copy.deepcopy(source or SOURCE), "platform": platform,
            "reference": REPOSITORY + "/" + key + ":v1.2.3"}


def inventory(images=None):
    return {"repository": REPOSITORY, "publisher_commit": "a" * 40, "workflow": WORKFLOW, "bundle_tag": "test-1",
            "profiles": [{"id": "publication-01", "images": images or [image()]}]}


class MemoryRegistry:
    def __init__(self):
        self.tags, self.contents, self.writes = {}, {}, []

    def leaf(self, reference, architecture, marker="source"):
        repository = reference.rsplit(":", 1)[0]
        config = raw({"os": "linux", "architecture": architecture, "config": {"Labels": {"source": marker}}})
        config_digest = digest(config)
        manifest = raw({"schemaVersion": 2, "mediaType": MANIFEST,
                        "config": {"digest": config_digest, "size": len(config), "mediaType": "application/vnd.oci.image.config.v1+json"},
                        "layers": []})
        manifest_digest = digest(manifest)
        self.contents[("manifest", repository + "@" + manifest_digest)] = manifest
        self.contents[("blob", repository + "@" + config_digest)] = config
        self.tags[reference] = manifest_digest
        return {"mediaType": MANIFEST, "digest": manifest_digest, "size": len(manifest),
                "platform": {"os": "linux", "architecture": architecture}}

    def index(self, reference, descriptors):
        repository = reference.rsplit(":", 1)[0]
        manifest = raw({"schemaVersion": 2, "mediaType": INDEX, "manifests": descriptors})
        self.tags[reference] = digest(manifest)
        self.contents[("manifest", repository + "@" + digest(manifest))] = manifest

    def resolve(self, reference):
        if "@" in reference:
            content = self.contents.get(("manifest", reference))
            return digest(content) if content is not None else None
        return self.tags.get(reference)

    def content(self, kind, reference):
        return self.contents[(kind, reference)]

    def alias(self, entry):
        # Exercise the required pinned-copy contract rather than trusting a tag.
        source = entry["canonical_reference"]
        assert "@sha256:" in source
        selected = self.resolve(source)
        assert selected == entry["expected_digest"]
        existing = self.resolve(entry["reference"])
        assert existing is None or existing == selected
        if existing is None:
            self.writes.append(copy.deepcopy(entry))
            self.tags[entry["reference"]] = selected
        return {**entry, "digest": selected, "source": source}


class PrivateImageContractTests(unittest.TestCase):
    def test_contract_contains_all_launch_layer_and_private_stratum_images(self):
        expected = {
            "mono-settings", "mono-tenant-mgmt", "mono-vpc", "mono-sg", "mono-compute-api", "mono-events", "mono-events-monitor",
            "mono-inventory", "mono-baremetal-instance-controller", "mono-shard-allocation", "mono-compute-provisioning",
            "mono-vpc-shard", "mono-virtual-instance-controller", "mono-vm-image-controller", "mono-vm-images", "mono-sg-shard",
            "stratumsim", "stratumsim-rust-builder", "rms-test-device-environment",
        }
        self.assertEqual(private.PRIVATE_KEYS, expected)
        selected = private.requirements(inventory([image(key) for key in sorted(expected)]))
        self.assertEqual({item["key"] for item in selected["images"]}, expected)
        self.assertTrue(all(set(item["seed_references"]) == {"amd64", "arm64"} for item in selected["images"]))

    def test_seed_tags_are_source_specific_architecture_specific_and_commit_independent(self):
        original = inventory()
        first = private.requirements(original)
        changed = copy.deepcopy(original)
        changed.update(publisher_commit="b" * 40, bundle_tag="other")
        second = private.requirements(changed)
        self.assertEqual(first["images"], second["images"])
        arm = private.seed_reference(REPOSITORY, image(), "arm64")
        amd = private.seed_reference(REPOSITORY, image(), "amd64")
        self.assertNotEqual(arm, amd)
        self.assertTrue(arm.startswith(REPOSITORY + "/mono-settings:prebuilt-v1-v1.2.3-"))
        self.assertTrue(arm.endswith("-arm64"))
        for source in ({**SOURCE, "Revision": "v1.2.4"}, {**SOURCE, "Repository": "ssh://git@other.example/team/services.git"}):
            self.assertNotEqual(arm, private.seed_reference(REPOSITORY, image(source=source), "arm64"))

    def test_long_release_tags_remain_valid_and_keep_distinct_source_identities(self):
        revision = "v1.2.3-" + "a" * 121
        first = private.seed_reference(REPOSITORY, image(source={**SOURCE, "Revision": revision}), "arm64")
        second = private.seed_reference(REPOSITORY, image(source={**SOURCE, "Revision": revision[:-1] + "b"}), "arm64")
        self.assertLessEqual(len(first.rsplit(":", 1)[1]), 128)
        self.assertNotEqual(first, second)

    def test_wrong_source_group_credentials_and_unpinned_branch_are_rejected(self):
        for invalid in ({**image(), "group": "nico"}, image(source={**SOURCE, "Revision": "dev"}),
                        image(source={**SOURCE, "Repository": "ssh://git:password@git.example.com/repo"})):
            with self.subTest(image=invalid), self.assertRaises(ValueError):
                private.requirements(inventory([invalid]))

    def test_sources_are_deduplicated_across_profiles_without_losing_bindings(self):
        original = inventory()
        original["profiles"].append({"id": "publication-02", "images": [image()]})
        planned = private.requirements(original)
        self.assertEqual(len(planned["images"]), 1)
        self.assertEqual([entry["profile"] for entry in planned["images"][0]["bindings"]], ["publication-01", "publication-02"])

    def test_manual_overrides_keep_public_companions_on_their_native_ma2_tags(self):
        config = {"workflows": {WORKFLOW: [{"name": "publish-dsx-images", "config": {"image_registry": {"images": {
            "rms": {"path": "rms", "tag": "ma2-companion-arm64"}, "mono-settings": {"tag": "old"},
        }}}}]}}
        before = copy.deepcopy(config)
        selected = private.apply_seed_overrides(config, inventory(), WORKFLOW)
        overrides = selected["workflows"][WORKFLOW][0]["config"]["image_registry"]["images"]
        self.assertEqual(overrides["rms"], {"path": "rms", "tag": "ma2-companion-arm64"})
        self.assertEqual(REPOSITORY + "/mono-settings:" + overrides["mono-settings"]["tag"],
                         private.seed_reference(REPOSITORY, image(), "arm64"))
        self.assertEqual(config, before)


class PrivateImageImportTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        (self.root / "reports").mkdir()
        self.original = inventory([image(), image("stratumsim-rust-builder")])
        self.plan = private.requirements(self.original)
        self.build_plan = copy.deepcopy(self.original)
        for position, item in enumerate(self.build_plan["profiles"][0]["images"]):
            item["canonical_reference"] = REPOSITORY + "/" + item["key"] + ":ma2-" + str(position) * 32 + "-arm64"
        self.registry = MemoryRegistry()
        for item in self.plan["images"]:
            for architecture, reference in item["seed_references"].items():
                self.registry.leaf(reference, architecture, item["key"])

    def run_import(self):
        for filename, data in (("private-image-requirements.json", self.plan), ("bundle-image-build-plan.json", self.build_plan),
                               ("source.json", {key: self.plan[key] for key in ("publisher_commit", "workflow", "bundle_tag")})):
            (self.root / "reports" / filename).write_text(json.dumps(data))
        return private.import_images(self.root, "auth.json", self.registry)

    def test_both_architectures_are_verified_then_only_worker_leaves_are_imported_idempotently(self):
        result = self.run_import()
        self.assertTrue(result["complete"])
        self.assertEqual(len(self.registry.writes), 2)
        for item in result["images"]:
            self.assertEqual(set(item["platforms"]), {"amd64", "arm64"})
            self.assertEqual(item["destinations"][0]["platform"], "linux/arm64")
            destination = item["destinations"][0]["reference"]
            self.assertEqual(self.registry.resolve(destination), item["platforms"]["arm64"]["digest"])
        self.assertEqual(result, self.run_import())
        self.assertEqual(len(self.registry.writes), 2)

    def test_missing_opposite_architecture_or_later_image_prevents_every_copy(self):
        reference = self.plan["images"][-1]["seed_references"]["amd64"]
        del self.registry.tags[reference]
        with self.assertRaisesRegex(ValueError, "Required prepublished private image is missing"):
            self.run_import()
        self.assertEqual(self.registry.writes, [])
        self.assertFalse(json.loads((self.root / "reports/private-image-imports.json").read_text())["complete"])

    def test_wrong_actual_config_cannot_be_relabelled_to_opposite_architecture(self):
        reference = self.plan["images"][-1]["seed_references"]["amd64"]
        self.registry.leaf(reference, "arm64")
        with self.assertRaisesRegex(ValueError, "config does not match linux/amd64"):
            self.run_import()
        self.assertEqual(self.registry.writes, [])

    def test_conflicting_late_destination_is_rejected_before_any_copy(self):
        reference = self.build_plan["profiles"][0]["images"][-1]["canonical_reference"]
        self.registry.tags[reference] = "sha256:" + "f" * 64
        with self.assertRaisesRegex(ValueError, "already contains different content"):
            self.run_import()
        self.assertEqual(self.registry.writes, [])

    def test_corrupt_manifest_or_config_bytes_are_rejected_before_copy(self):
        for kind in ("manifest", "blob"):
            with self.subTest(kind=kind):
                saved = copy.deepcopy(self.registry.contents)
                selected = next(key for key in self.registry.contents if key[0] == kind)
                self.registry.contents[selected] += b" "
                with self.assertRaisesRegex(ValueError, "digest or size mismatch"):
                    self.run_import()
                self.assertEqual(self.registry.writes, [])
                self.registry.contents = saved

    def test_source_contract_and_destination_tampering_are_rejected(self):
        mutations = (
            lambda: self.plan["images"][0]["seed_references"].update(arm64=REPOSITORY + "/unrelated:latest"),
            lambda: self.build_plan["profiles"][0]["images"][0]["source"].update(Revision="v9.0.0"),
            lambda: self.build_plan["profiles"][0]["images"].pop(),
            lambda: self.build_plan["profiles"][0]["images"][0].update(canonical_reference=REPOSITORY + "/mono-settings:latest"),
            lambda: self.build_plan.update(publisher_commit="f" * 40),
        )
        for mutation in mutations:
            planned, built = copy.deepcopy(self.plan), copy.deepcopy(self.build_plan)
            mutation()
            with self.assertRaises(ValueError):
                self.run_import()
            self.assertEqual(self.registry.writes, [])
            self.plan, self.build_plan = planned, built

    def test_invalid_retry_clears_previous_successful_import_evidence(self):
        self.run_import()
        self.build_plan["profiles"][0]["images"][0]["source"]["Revision"] = "v9.0.0"
        with self.assertRaises(ValueError):
            self.run_import()
        saved = json.loads((self.root / "reports/private-image-imports.json").read_text())
        self.assertFalse(saved["complete"])

    def test_source_tag_changes_after_inspection_do_not_change_pinned_copy(self):
        original_alias = self.registry.alias
        first = True

        def moved(entry):
            nonlocal first
            if first:
                first = False
                for reference in list(self.registry.tags):
                    if ":prebuilt-" in reference:
                        self.registry.leaf(reference, "amd64" if reference.endswith("-amd64") else "arm64", "changed-after-verification")
            return original_alias(entry)

        self.registry.alias = moved
        result = self.run_import()
        self.assertTrue(result["complete"])
        for entry in self.registry.writes:
            self.assertEqual(self.registry.resolve(entry["reference"]), entry["expected_digest"])
        refreshed = private.check_requirements(self.plan, self.registry)
        self.assertNotEqual(result["lock_digest"], refreshed["lock_digest"])

    def test_worker_architecture_does_not_change_shared_source_lock(self):
        arm = private.check_requirements(self.plan, self.registry)
        changed = copy.deepcopy(self.original)
        for item in changed["profiles"][0]["images"]:
            item["platform"] = "linux/amd64"
        amd = private.check_requirements(private.requirements(changed), self.registry)
        self.assertEqual(arm, amd)

    def test_report_validation_returns_same_lock_for_both_native_workers(self):
        report = self.run_import()
        arm = private.validate_imports(report, self.build_plan)
        self.assertEqual(arm, private.check_requirements(self.plan, self.registry))
        for item in self.original["profiles"][0]["images"]:
            item["platform"] = "linux/amd64"
        self.plan = private.requirements(self.original)
        for item in self.build_plan["profiles"][0]["images"]:
            item["platform"] = "linux/amd64"
            item["canonical_reference"] = item["canonical_reference"].removesuffix("-arm64") + "-amd64"
        amd = private.validate_imports(self.run_import(), self.build_plan)
        self.assertEqual(arm, amd)
        self.assertTrue(all("destinations" not in item for item in arm["images"]))

    def test_report_validation_binds_published_native_digests(self):
        report = self.run_import()
        for item in self.build_plan["profiles"][0]["images"]:
            item["digest"] = self.registry.resolve(item["canonical_reference"])
        private.validate_imports(report, self.build_plan)
        for changed in ("sha256:" + "f" * 64, None):
            self.build_plan["profiles"][0]["images"][0]["digest"] = changed
            with self.assertRaisesRegex(ValueError, "publication digest differs"):
                private.validate_imports(report, self.build_plan)

    def test_report_validation_rejects_missing_incomplete_and_changed_evidence(self):
        report = self.run_import()
        mutations = (
            lambda value: value.update(complete=False),
            lambda value: value.update(version=2),
            lambda value: value.update(contract_version=2),
            lambda value: value.update(publisher_commit="f" * 40),
            lambda value: value.update(lock_digest="sha256:" + "f" * 64),
            lambda value: value["images"].pop(),
            lambda value: value["images"].append(copy.deepcopy(value["images"][0])),
            lambda value: value["images"][0]["source"].update(Revision="v9.0.0"),
            lambda value: value["images"][0]["destinations"][0].update(reference=REPOSITORY + "/mono-settings:latest"),
            lambda value: value["images"][0]["platforms"].pop("amd64"),
            lambda value: value["images"][0]["platforms"]["amd64"].update(platform="linux/arm64"),
            lambda value: value["images"][0]["platforms"]["amd64"].update(reference=REPOSITORY + "/mono-settings:latest"),
            lambda value: value["images"][0]["platforms"]["amd64"].update(pinned_reference=REPOSITORY + "/wrong@sha256:" + "f" * 64),
            lambda value: value["images"][0]["platforms"]["amd64"].update(source_digest="not-a-digest"),
            lambda value: value["images"][0]["platforms"]["amd64"].update(config_digest="not-a-digest"),
            lambda value: value["images"][0]["platforms"]["amd64"].update(media_type=INDEX),
            lambda value: value["images"][0]["platforms"]["amd64"].update(size=True),
        )
        with self.assertRaisesRegex(ValueError, "complete import report"):
            private.validate_imports(None, self.build_plan)
        for index, mutation in enumerate(mutations):
            changed = copy.deepcopy(report)
            mutation(changed)
            with self.subTest(mutation=index), self.assertRaises(ValueError):
                private.validate_imports(changed, self.build_plan)

    def test_no_private_inputs_may_omit_import_report(self):
        plan = copy.deepcopy(self.build_plan)
        plan["profiles"][0]["images"] = []
        self.assertIsNone(private.validate_imports(None, plan))
        with self.assertRaisesRegex(ValueError, "selected private image set"):
            private.validate_imports(self.run_import(), plan)


class PrivateImageIndexTests(unittest.TestCase):
    def setUp(self):
        self.registry = MemoryRegistry()
        self.reference = private.seed_reference(REPOSITORY, image(), "amd64")
        self.amd = self.registry.leaf(self.reference, "amd64")
        self.arm = self.registry.leaf(self.reference, "arm64")

    def test_index_selects_and_verifies_native_leaf_before_import(self):
        self.registry.index(self.reference, [self.arm, self.amd])
        result = private.verify_seed(self.registry, self.reference, "amd64")
        self.assertEqual(result["digest"], self.amd["digest"])
        self.assertEqual(result["source_digest"], self.registry.resolve(self.reference))
        self.assertNotEqual(result["digest"], result["source_digest"])

    def test_duplicate_descriptor_missing_architecture_and_wrong_leaf_size_are_rejected(self):
        for descriptors in ([self.arm], [self.amd, self.amd], [{**self.amd, "size": self.amd["size"] + 1}]):
            with self.subTest(descriptors=descriptors):
                self.registry.index(self.reference, descriptors)
                with self.assertRaises(ValueError):
                    private.verify_seed(self.registry, self.reference, "amd64")

    def test_index_platform_claim_cannot_hide_arm_only_config(self):
        claimed = {**self.arm, "platform": {"os": "linux", "architecture": "amd64"}}
        self.registry.index(self.reference, [claimed])
        with self.assertRaisesRegex(ValueError, "config does not match linux/amd64"):
            private.verify_seed(self.registry, self.reference, "amd64")


if __name__ == "__main__":
    unittest.main()
