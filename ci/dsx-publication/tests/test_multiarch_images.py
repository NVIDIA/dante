# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Every runnable bundle image requires two verified native architectures."""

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
SPEC = importlib.util.spec_from_file_location("multiarch_images", HERE / "multiarch-images.py")
multi = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(multi)
REPOSITORY = "nvcr.io/example/team"
COMMIT = "a" * 40
TAG = "bundle-3.0.0"
WORKFLOW = "images-publish-all"
DIGEST = "sha256:" + "b" * 64
DPF_SERVICES = (
    "nico-dpf-forge-dpu-agent", "nico-dpf-forge-dhcp-server",
    "nico-dpf-carbide-fmds", "nico-dpf-otelcol-contrib", "nico-dpf-transceiver-exporter",
)
ARM_ADAPTED_SERVICES = {"nico-dpf-forge-dpu-agent", "nico-dpf-forge-dhcp-server"}
CNI = "nico-dpf-ovs-cni"


def resolver_suffix(key, architecture):
    digest = ("a" if architecture == "arm64" else "b") * 64
    if key == CNI:
        return "-inputs" + digest
    if key in DPF_SERVICES and (architecture == "amd64" or key in ARM_ADAPTED_SERVICES):
        return "-dpf-" + digest
    return ""


def leaf(architecture, key, group, profile, suffix=""):
    image = {"key": key, "group": group, "source": {"Revision": "a" * 40},
             "platform": "linux/" + architecture, "status": "available", "digest": DIGEST}
    metadata = multi.identity(image, profile, COMMIT, architecture)
    prefix = REPOSITORY + "/" + metadata["inputs"]["key"]
    raw = multi.base_tag(metadata) + "-" + architecture
    canonical = prefix + ":" + raw + suffix
    reference = multi.BUNDLE.suffixed_reference(canonical, TAG)
    publication = reference
    if suffix:
        limit = 57 if key == "nico-dpf-ovs-cni" else 52
        publication = prefix + ":" + multi.BUNDLE.TAGS.image_tag(raw, TAG, limit=limit) + suffix
    image.update(multiarch=metadata, canonical_reference=canonical, source_reference=canonical,
                 original_reference=canonical, reference=reference, publication_reference=publication,
                 registry_source=prefix + "@" + DIGEST)
    return image


def report(architecture):
    profiles = []
    for name in ("base", "release"):
        profile = {"name": name, "id": "publication-01", "groups": sorted(multi.GROUPS),
                   "source_revisions": {"nico": name}, "images": [],
                   "image_registry": {"repository": REPOSITORY, "images": {}}}
        for group in sorted(multi.GROUPS):
            profile["images"].append(leaf(architecture, group + "-service", group, profile))
        for stem in ("nico-buildcontainer", "nico-runtime-container"):
            profile["images"].append(leaf(architecture, stem + "-" + architecture, "nico", profile))
        for key in (*DPF_SERVICES, CNI):
            profile["images"].append(leaf(architecture, key, "vm-support", profile, resolver_suffix(key, architecture)))
        if architecture == "arm64":
            for key in sorted(multi.GUEST_PAYLOADS):
                image = leaf(architecture, key, "nico" if key == "nico-dpf-build-artifacts" else "vm-support", profile)
                profile["images"].append(image)
                prefix, tag = image["publication_reference"].rsplit(":", 1)
                profile["image_registry"]["images"][key] = {"repository": REPOSITORY,
                    "path": prefix.removeprefix(REPOSITORY + "/"), "tag": tag}
        profiles.append(profile)
    return {"complete": True, "publisher_commit": COMMIT, "repository": REPOSITORY,
            "bundle_tag": TAG, "workflow": WORKFLOW, "profiles": profiles,
            "images": [image for profile in profiles for image in profile["images"]]}


class MultiarchPrivateIdentityTests(unittest.TestCase):
    def test_private_contract_migrates_only_private_native_destinations(self):
        profile = {"source_revisions": {"launch-layer": "v1.2.3"}}
        for key, group, private in (("mono-settings", "launch-layer", True),
                                    ("stratumsim", "simulators", True),
                                    ("stratumsim-rust-builder", "simulators", True),
                                    ("rms-test-device-environment", "rms-tests", True),
                                    ("rms", "rms-tests", False),
                                    ("nico-buildcontainer-amd64", "nico", False)):
            with self.subTest(key=key):
                image = {"key": key, "group": group, "source": {"Revision": "a" * 40}}
                legacy = {"version": 2, "key": "nico-buildcontainer" if key == "nico-buildcontainer-amd64" else key,
                          "group": group, "publisher_commit": COMMIT, "source": image["source"],
                          "source_revisions": profile["source_revisions"]}
                legacy_digest = hashlib.sha256(json.dumps(legacy, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
                current = multi.identity(image, profile, COMMIT, "amd64")
                with mock.patch.object(multi.BUNDLE.PRIVATE, "CONTRACT_VERSION", 2):
                    next_contract = multi.identity(image, profile, COMMIT, "amd64")
                if private:
                    self.assertEqual(current["inputs"]["private_image_contract"], 1)
                    self.assertNotEqual(current["digest"], legacy_digest)
                    self.assertNotEqual(current["digest"], next_contract["digest"])
                    self.assertEqual(current, multi.identity(image, profile, COMMIT, "arm64"))
                else:
                    self.assertEqual(current["inputs"], legacy)
                    self.assertEqual(current["digest"], legacy_digest)
                    self.assertEqual(current, next_contract)


class MultiarchPublicationTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.reports = {arch: report(arch) for arch in multi.ARCHITECTURES}
        self.path = self.root / "dsx-bundle-images-joined-1/bundle-images.json"
        self.registry = mock.Mock()
        self.registry.leaf.side_effect = lambda ref, digest, arch: {"digest": digest, "platform": {"os": "linux", "architecture": arch}}
        self.registry.publish_index.return_value = DIGEST

    def merge(self, tag=TAG):
        for arch, data in self.reports.items():
            path = self.root / f"dsx-bundle-images-{arch}-1/bundle-images.json"
            path.parent.mkdir(exist_ok=True)
            path.write_text(json.dumps(data))
        with mock.patch.dict(os.environ, {"DSX_COMPONENTS": "all"}):
            multi.merge(self.root, REPOSITORY, tag, COMMIT, "auth", self.registry)
        return json.loads(self.path.read_text())

    def test_every_group_joins_both_architectures_and_preserves_exact_lookup_keys(self):
        combined = self.merge()
        multi.CORE.validate_image_architectures(combined)
        for profile in combined["profiles"]:
            self.assertEqual(profile["image_registry"]["dpf_cni_source"], "public-v26.4.0")
        for profile in combined["profiles"]:
            for image in profile["images"]:
                if image["key"] in multi.GUEST_PAYLOADS:
                    self.assertEqual(image["artifact_kind"], "guest-build-payload")
                    self.assertEqual(image["platform"], "linux/arm64")
                    continue
                self.assertEqual(image["platform"], "linux/amd64,linux/arm64")
                self.assertEqual(set(image["architecture_sources"]), set(multi.ARCHITECTURES))
                self.assertEqual(set(image["architecture_publication_references"]), set(multi.ARCHITECTURES))
                choice = profile["image_registry"]["images"][image["key"]]
                self.assertEqual(image["reference"], REPOSITORY + "/" + choice["path"] + ":" + choice["tag"])
            choices = profile["image_registry"]["images"]
            for stem in ("nico-buildcontainer", "nico-runtime-container"):
                self.assertEqual(choices[stem + "-amd64"], choices[stem + "-arm64"])
        for call in self.registry.publish_index.call_args_list:
            self.assertEqual([x["platform"]["architecture"] for x in call.args[1]], ["amd64", "arm64"])
        # Raw leaf evidence remains intact and reruns produce identical metadata.
        with mock.patch.dict(os.environ, {"DSX_COMPONENTS": "all"}):
            multi.merge(self.root, REPOSITORY, TAG, COMMIT, "auth", self.registry)
        self.assertEqual(json.loads(self.path.read_text()), combined)
        for arch in multi.ARCHITECTURES:
            path = self.root / f"dsx-bundle-images-{arch}-1/bundle-images.json"
            self.assertEqual(json.loads(path.read_text()), self.reports[arch])

    def test_wrapped_sources_join_child_manifests_and_preserve_build_provenance(self):
        children = {arch: "sha256:" + character * 64 for arch, character in (("amd64", "c"), ("arm64", "d"))}
        self.registry.leaf.side_effect = lambda ref, digest, arch: {
            "digest": children[arch], "platform": {"os": "linux", "architecture": arch}}
        combined = self.merge()
        multi.CORE.validate_image_architectures(combined)
        for call in self.registry.publish_index.call_args_list:
            self.assertEqual([entry["digest"] for entry in call.args[1]], [children[arch] for arch in multi.ARCHITECTURES])
        for profile in combined["profiles"]:
            for image in profile["images"]:
                if image["key"] in multi.GUEST_PAYLOADS:
                    self.assertEqual(image["digest"], DIGEST)
                    continue
                repository = image["reference"].rsplit(":", 1)[0]
                self.assertEqual(image["architecture_sources"], {arch: repository + "@" + children[arch]
                                                                 for arch in multi.ARCHITECTURES})
                self.assertEqual(image["architecture_build_sources"], {arch: repository + "@" + DIGEST
                                                                       for arch in multi.ARCHITECTURES})
        for arch in multi.ARCHITECTURES:
            self.assertEqual(json.loads((self.root / f"dsx-bundle-images-{arch}-1/bundle-images.json").read_text()),
                             self.reports[arch])
        for invalid in ({"amd64": REPOSITORY + "/nico@" + DIGEST},
                        {"amd64": REPOSITORY + "/different@" + DIGEST, "arm64": "invalid"}):
            broken = copy.deepcopy(combined)
            broken["profiles"][0]["images"][0]["architecture_build_sources"] = invalid
            with self.assertRaisesRegex(ValueError, "build provenance"):
                multi.CORE.validate_image_architectures(broken)
        broken = copy.deepcopy(combined)
        broken["profiles"][0]["images"][0]["architecture_build_sources"]["amd64"] = (
            broken["profiles"][0]["images"][0]["architecture_sources"]["amd64"])
        with self.assertRaisesRegex(ValueError, "differs|disagree"):
            multi.CORE.validate_image_architectures(broken)

    def test_adapted_aliases_keep_distinct_platform_input_hashes(self):
        combined = self.merge()
        published = {call.args[0] for call in self.registry.publish_index.call_args_list}
        for image in combined["profiles"][0]["images"]:
            if image["key"] in (*DPF_SERVICES, CNI):
                aliases = image["architecture_publication_references"]
                self.assertNotEqual(aliases["amd64"], aliases["arm64"])
                self.assertTrue(aliases["amd64"].endswith("b" * 64))
                if suffix := resolver_suffix(image["key"], "arm64"):
                    self.assertTrue(aliases["arm64"].endswith(suffix))
                else:
                    self.assertEqual(aliases["arm64"], image["reference"])
                self.assertTrue(set(aliases.values()) <= published)
                self.assertTrue(all(len(ref.rsplit(":", 1)[1]) <= 128 for ref in aliases.values()))

    def test_bad_pairs_never_publish_indexes(self):
        mutations = [lambda r: r.update(complete=False), lambda r: r.update(publisher_commit="f" * 40),
                     lambda r: r.update(bundle_tag="other"), lambda r: r["profiles"].pop(),
                     lambda r: r["profiles"][0]["images"].pop(),
                     lambda r: r["profiles"][0]["images"][0].update(platform="linux/arm64"),
                     lambda r: r["profiles"][0]["images"][0].update(source={"Revision": "other"}),
                     lambda r: r["profiles"][0]["images"].append(copy.deepcopy(r["profiles"][0]["images"][0])),
                     lambda r: r["profiles"][0]["images"][0].update(publication_reference="foreign"),
                     lambda r: r["profiles"][0]["images"][0].pop("multiarch"),
                     lambda r: r["profiles"][0]["source_revisions"].update(nico="other")]
        for change in mutations:
            with self.subTest(change=change):
                self.reports = {arch: report(arch) for arch in multi.ARCHITECTURES}
                change(self.reports["amd64"])
                with self.assertRaises(ValueError):
                    self.merge()
                self.registry.publish_index.assert_not_called()

    def test_unknown_service_cannot_claim_a_dpf_resolver_suffix(self):
        for architecture in ("amd64", "arm64"):
            data = report(architecture)
            profile = data["profiles"][0]
            profile["images"].append(leaf(architecture, "nico-dpf-unknown-service", "vm-support", profile,
                                           "-dpf-" + "f" * 64))
            with self.subTest(architecture=architecture), self.assertRaisesRegex(ValueError, "invalid identity"):
                multi.entries(data, architecture, REPOSITORY, TAG)

    def test_wrong_actual_architecture_blocks_every_index(self):
        self.registry.leaf.side_effect = ValueError("wrong architecture")
        with self.assertRaisesRegex(ValueError, "wrong architecture"):
            self.merge()
        self.registry.publish_index.assert_not_called()

    def test_missing_or_ambiguous_architecture_reports_are_rejected(self):
        with self.assertRaisesRegex(ValueError, "exactly one report"):
            multi.merge(self.root, REPOSITORY, TAG, COMMIT, "auth", self.registry)
        self.merge()
        duplicate = self.root / "dsx-bundle-images-amd64-2/bundle-images.json"
        duplicate.parent.mkdir()
        duplicate.write_text(json.dumps(self.reports["amd64"]))
        self.registry.publish_index.reset_mock()
        with self.assertRaisesRegex(ValueError, "exactly one report"):
            multi.merge(self.root, REPOSITORY, TAG, COMMIT, "auth", self.registry)
        self.registry.publish_index.assert_not_called()

    def test_no_images_selected_does_not_require_reports(self):
        with mock.patch.dict(os.environ, {"DSX_COMPONENTS": "vmctl"}):
            multi.merge(self.root, REPOSITORY, TAG, COMMIT, "auth", self.registry)
        self.registry.assert_not_called()

    def test_prepare_isolates_every_native_cache_and_records_common_identity(self):
        metadata = {}
        for arch in multi.ARCHITECTURES:
            plan = report(arch)
            plan["profiles"] = [plan["profiles"][0]]
            config = {"workflows": {WORKFLOW: ["publish-dsx-images"]}}
            (self.root / "dante.yaml").write_text(yaml.safe_dump(config))
            with mock.patch.object(multi.BUNDLE, "validate"), mock.patch.object(multi.BUNDLE, "inventory", return_value=plan):
                multi.prepare(self.root, WORKFLOW, TAG)
            selected = yaml.safe_load((self.root / "dante.yaml").read_text())
            choices = selected["workflows"][WORKFLOW][0]["config"]["image_registry"]["images"]
            metadata[arch] = json.loads((self.root / "reports/multiarch-image-plan.json").read_text())["profiles"][0]["images"]
            self.assertEqual(set(choices), {image["key"] for image in plan["profiles"][0]["images"]})
            self.assertTrue(all(choice["tag"].startswith("ma2-") and choice["tag"].endswith("-" + arch) for choice in choices.values()))
            self.assertEqual(choices["nico-buildcontainer-" + arch]["path"], "nico-buildcontainer")
        for key, value in metadata["amd64"].items():
            arm_key = key.replace("-amd64", "-arm64")
            self.assertEqual(value, metadata["arm64"][arm_key])

    def test_real_preparation_and_alias_publication_keep_native_identity(self):
        for number, tag in enumerate((TAG, "Release_" + "a" * 120)):
            for arch in ("amd64", "arm64"):
                with self.subTest(architecture=arch, tag=tag):
                    root = self.root / str(number) / arch
                    (root / "reports").mkdir(parents=True)
                    config = {"global": {"image_registry": {"repository": REPOSITORY}},
                              "tasks": {"publish-dsx-images": {}},
                              "workflows": {WORKFLOW: [{"name": "publish-dsx-images", "config": {"work_dir": "/tmp/base"}}]}}
                    (root / "dante.yaml").write_text(yaml.safe_dump(config))
                    (root / "reports/source.json").write_text(json.dumps({"workflow": WORKFLOW, "bundle_tag": tag,
                                                                           "publisher_commit": COMMIT}))
                    keys = ("mono-service", *DPF_SERVICES, CNI, "nico-buildcontainer-" + arch)

                    def publisher(arguments, **kwargs):
                        selected = yaml.safe_load((root / arguments[arguments.index("--config") + 1]).read_text())
                        overrides = selected["workflows"][WORKFLOW][0]["config"].get("image_registry", {}).get("images", {})
                        images = []
                        for key in keys:
                            choice = overrides.get(key, {"path": key, "tag": "original"})
                            reference = REPOSITORY + "/" + choice["path"] + ":" + choice["tag"] + resolver_suffix(key, arch)
                            images.append({"key": key, "group": "nico", "reference": reference,
                                           "platform": "linux/" + arch, "source": {"Revision": COMMIT}, "status": "planned"})
                        output = Path(arguments[arguments.index("--report") + 1])
                        output.write_text(json.dumps({"workflow": WORKFLOW, "planned": True,
                            "profiles": [{"groups": ["nico"], "source_revisions": {"nico": COMMIT}}], "images": images}))

                    with mock.patch.object(multi.BUNDLE.subprocess, "run", side_effect=publisher):
                        multi.prepare(root, WORKFLOW, tag)
                        plan = multi.BUNDLE.prepare(root, WORKFLOW, tag)
                    completed = {"workflow": WORKFLOW, "complete": True, "planned": False,
                                 "profiles": [{"groups": ["nico"], "source_revisions": {"nico": COMMIT}}], "images": []}
                    for image in plan["profiles"][0]["images"]:
                        completed["images"].append(dict(image, reference=image["canonical_reference"], status="available"))
                    (root / "reports/image-publication.json").write_text(json.dumps(completed))
                    with mock.patch.object(multi.BUNDLE.artifacts, "Registry") as registry:
                        registry.return_value.alias.side_effect = lambda entry: {"digest": DIGEST,
                            "source": entry["canonical_reference"].rsplit(":", 1)[0] + "@" + DIGEST}
                        published = multi.BUNDLE.publish(root, WORKFLOW, tag, "auth")
                    actual = multi.entries(published, arch, REPOSITORY, tag)
                    self.assertEqual({image["key"] for image in actual.values()}, set(keys))
                    self.assertTrue(all(image["multiarch"]["inputs"]["publisher_commit"] == COMMIT for image in actual.values()))
                    for image in actual.values():
                        choice = published["profiles"][0]["image_registry"]["images"][image["key"]]
                        raw = REPOSITORY + "/" + choice["path"] + ":" + choice["tag"]
                        self.assertEqual(image["publication_reference"], raw + resolver_suffix(image["key"], arch))
                        self.assertTrue(all(len(image[field].rsplit(":", 1)[1]) <= 128
                                            for field in ("reference", "publication_reference", "canonical_reference")))
                    self.reports[arch] = published
            self.registry.publish_index.reset_mock()
            combined = self.merge(tag)
            multi.CORE.validate_image_architectures(combined)
            published_indexes = {call.args[0] for call in self.registry.publish_index.call_args_list}
            services = {image["key"]: image for image in combined["profiles"][0]["images"]}
            for key in (*DPF_SERVICES, CNI):
                image = services[key]
                self.assertEqual(image["platform"], "linux/amd64,linux/arm64")
                for arch in ("amd64", "arm64"):
                    alias = image["architecture_publication_references"][arch]
                    self.assertEqual(alias, image["reference"] + resolver_suffix(key, arch))
                    self.assertIn(alias, published_indexes)
                    self.assertLessEqual(len(alias.rsplit(":", 1)[1]), 128)


class RegistryTests(unittest.TestCase):
    def setUp(self):
        self.registry = multi.Registry("auth")

    def test_leaf_uses_verified_manifest_and_config_bytes(self):
        for actual in multi.ARCHITECTURES:
            config = json.dumps({"os": "linux", "architecture": actual}).encode()
            config_digest = "sha256:" + hashlib.sha256(config).hexdigest()
            manifest = json.dumps({"schemaVersion": 2, "mediaType": sorted(multi.MANIFEST_TYPES)[0],
                                   "config": {"digest": config_digest, "size": len(config)}}).encode()
            digest = "sha256:" + hashlib.sha256(manifest).hexdigest()
            for expected in multi.ARCHITECTURES:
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
                       for a in multi.ARCHITECTURES]
        raw = json.dumps({"schemaVersion": 2, "mediaType": multi.INDEX_TYPE, "manifests": descriptors},
                         sort_keys=True, separators=(",", ":")).encode()
        digest = "sha256:" + hashlib.sha256(raw).hexdigest()
        for existing in (None, digest, "sha256:" + "c" * 64):
            with self.subTest(existing=existing), \
                 mock.patch.object(self.registry, "resolve", side_effect=[existing, digest]), \
                 mock.patch.object(multi.CORE.VMCTL.RETRY, "run") as run:
                if existing not in (None, digest):
                    with self.assertRaisesRegex(ValueError, "different content"):
                        self.registry.publish_index(REPOSITORY + "/rms:bundle", descriptors)
                    run.assert_not_called()
                else:
                    self.assertEqual(self.registry.publish_index(REPOSITORY + "/rms:bundle", descriptors), digest)
                    self.assertEqual(run.call_count, int(existing is None))

    def wrapped_image(self, architecture, index_type=multi.INDEX_TYPE):
        config = json.dumps({"os": "linux", "architecture": architecture}).encode()
        manifest = json.dumps({"schemaVersion": 2, "mediaType": sorted(multi.MANIFEST_TYPES)[0],
                               "config": {"digest": "sha256:" + hashlib.sha256(config).hexdigest(),
                                          "size": len(config)}}).encode()
        child = {"mediaType": json.loads(manifest)["mediaType"],
                 "digest": "sha256:" + hashlib.sha256(manifest).hexdigest(), "size": len(manifest),
                 "platform": {"os": "linux", "architecture": architecture}}
        return {"schemaVersion": 2, "mediaType": index_type, "manifests": [child]}, manifest, config

    def verify_wrapper(self, index, manifest, config, architecture="arm64", resolved=None):
        raw = json.dumps(index).encode()
        digest = "sha256:" + hashlib.sha256(raw).hexdigest()
        with mock.patch.object(self.registry, "content", side_effect=[raw, manifest, config]), \
             mock.patch.object(self.registry, "resolve", return_value=resolved or digest):
            return self.registry.leaf(REPOSITORY + "/nico:native", digest, architecture)

    def test_single_native_indexes_return_verified_child_descriptors(self):
        for architecture in multi.ARCHITECTURES:
            for index_type in multi.INDEX_TYPES:
                with self.subTest(architecture=architecture, index_type=index_type):
                    index, manifest, config = self.wrapped_image(architecture, index_type)
                    actual = self.verify_wrapper(index, manifest, config, architecture)
                    self.assertEqual(actual, index["manifests"][0])

    def test_native_indexes_reject_ambiguous_nested_or_wrong_platform_descriptors(self):
        for mutation in ("empty", "multiple", "nested", "wrong-architecture", "wrong-os", "missing-platform",
                         "invalid-digest", "invalid-size", "missing-descriptor"):
            with self.subTest(mutation=mutation):
                index, manifest, config = self.wrapped_image("arm64")
                child = index["manifests"][0]
                if mutation == "empty":
                    index["manifests"] = []
                elif mutation == "multiple":
                    index["manifests"].append(copy.deepcopy(child))
                elif mutation == "nested":
                    child["mediaType"] = multi.INDEX_TYPE
                elif mutation == "wrong-architecture":
                    child["platform"]["architecture"] = "amd64"
                elif mutation == "wrong-os":
                    child["platform"]["os"] = "windows"
                elif mutation == "missing-platform":
                    child.pop("platform")
                elif mutation == "invalid-digest":
                    child["digest"] = "invalid"
                elif mutation == "invalid-size":
                    child["size"] = True
                else:
                    index["manifests"] = [None]
                with self.assertRaises(ValueError):
                    self.verify_wrapper(index, manifest, config)

    def test_native_indexes_verify_child_bytes_config_and_root_alias(self):
        for mutation in ("child-digest", "child-size", "media-type", "config-digest", "config-platform", "root-alias"):
            with self.subTest(mutation=mutation):
                index, manifest, config = self.wrapped_image("arm64")
                resolved = None
                if mutation == "child-digest":
                    manifest += b" "
                elif mutation == "child-size":
                    index["manifests"][0]["size"] += 1
                elif mutation == "media-type":
                    index["manifests"][0]["mediaType"] = sorted(multi.MANIFEST_TYPES)[1]
                elif mutation == "config-digest":
                    config += b" "
                elif mutation == "config-platform":
                    index, manifest, config = self.wrapped_image("amd64")
                    index["manifests"][0]["platform"]["architecture"] = "arm64"
                else:
                    resolved = DIGEST
                with self.assertRaises(ValueError):
                    self.verify_wrapper(index, manifest, config, resolved=resolved)

    def test_corrupt_manifest_config_and_changed_tags_are_rejected(self):
        config = json.dumps({"os": "linux", "architecture": "amd64"}).encode()
        manifest = json.dumps({"schemaVersion": 2, "mediaType": sorted(multi.MANIFEST_TYPES)[0],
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
