# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise complete dual-host bundles and architecture-specific consumption."""

import copy
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest import mock

import yaml

from test_bundle_manifest import (bundle, component_reports3, write_reports, EXPECTED3,
                                  REPOSITORY, DIGEST, PUBLISHER, NICO)
from test_configure_bundle import consumer
from test_partial_bundle import base_manifest, Registry, partial, BASE_DIGEST, vmctl


class ArchitectureBundleTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.registry = mock.Mock()
        self.registry.resolve.return_value = DIGEST

    def assemble(self, reports=None):
        write_reports(self.root, reports or component_reports3())
        return bundle.assemble(self.root, EXPECTED3, self.registry)

    def test_complete_bundle_keeps_both_host_profiles_and_shared_arm_dpu_targets(self):
        data = self.assemble()
        self.assertEqual(data["schema_version"], 3)
        self.assertEqual(set(data["vm_profiles"]), {"amd64", "arm64"})
        for architecture, profile in data["vm_profiles"].items():
            self.assertEqual(profile["host_architecture"], architecture)
            self.assertEqual(len(profile["vm_images"]), 6)
            for image in profile["vm_images"]:
                expected = "arm64" if image["name"] in ("dpu-os", "dpu-target") else architecture
                self.assertEqual(image["architecture"], expected)
                self.assertIn(":v2-" + architecture + "-", image["reference"])
        for field in ("vm_images", "vm_runtime", "vm_image_cache"):
            expected = {item["reference"] for profile in data["vm_profiles"].values() for item in profile[field]}
            self.assertEqual({item["reference"] for item in data[field]}, expected)
        self.assertNotIn("vm_profile", data)

    def test_missing_wrong_host_or_wrong_guest_profiles_never_complete(self):
        path = "dsx-bundle-vm-images-amd64-1/vm-images.json"
        for mutation in (lambda report: report.update(host_architecture="arm64"),
                         lambda report: report["vm_images"].pop(),
                         lambda report: report.update(nico_source_revision="d" * 40),
                         lambda report: next(x for x in report["vm_images"] if x["name"] == "host-os").update(architecture="arm64"),
                         lambda report: next(x for x in report["vm_images"] if x["name"] == "dpu-os").update(architecture="amd64"),
                         lambda report: report["vm_runtime"][-1].update(platform="linux/arm64")):
            reports = component_reports3()
            mutation(reports[path])
            with self.subTest(mutation=mutation), self.assertRaises(ValueError):
                self.assemble(reports)
        self.registry.resolve.assert_not_called()
        (self.root / path).unlink()
        with self.assertRaisesRegex(ValueError, "exactly one report"):
            bundle.assemble(self.root, EXPECTED3, self.registry)

    def test_every_container_requires_two_architectures_even_when_inherited(self):
        data = self.assemble()
        mutations = [lambda value: value["profiles"][0]["images"][0].update(platform="linux/arm64"),
                     lambda value: value["profiles"][0]["images"][0]["architecture_sources"].pop("amd64"),
                     lambda value: value["profiles"][0]["images"][0]["architecture_publication_references"].pop("amd64"),
                     lambda value: value["profiles"][0].update(images=[]),
                     lambda value: value.update(profiles=[]),
                     lambda value: value["images"].append({"reference": REPOSITORY + "/unaccounted:tag", "digest": DIGEST})]
        for mutate in mutations:
            candidate = copy.deepcopy(data)
            mutate(candidate)
            with self.subTest(mutation=mutate), self.assertRaises(ValueError):
                bundle.manifest_fields(candidate)

    def test_shared_dpu_disks_must_have_identical_content_and_inputs_on_both_hosts(self):
        for name in ("dpu-os", "dpu-target"):
            for field, value in (("digest", "sha256:" + "d" * 64), ("input_key", "a" * 64)):
                reports = component_reports3()
                report = reports["dsx-bundle-vm-images-amd64-1/vm-images.json"]
                image = next(item for item in report["vm_images"] if item["name"] == name)
                previous_key = image["input_key"]
                image[field] = value
                if field == "input_key":
                    image["build_input"]["hash"] = "sha256:" + value
                    image["cache_reference"] = REPOSITORY + "/vmctl-images:" + bundle.VMCTL.TAGS.image_tag("inputs-" + value, EXPECTED3["tag"])
                    cache = next(item for item in report["vm_image_cache"] if item["input_key"] == previous_key)
                    cache.update(input_key=value, reference=image["cache_reference"])
                with self.subTest(name=name, field=field), self.assertRaisesRegex(ValueError, "same verified ARM64 DPU disks"):
                    self.assemble(reports)
        self.registry.resolve.assert_not_called()

    def test_only_explicit_binary_payloads_can_keep_arm_guest_target(self):
        data = self.assemble()
        guest = {"key": "nico-dpf-build-artifacts", "group": "nico", "artifact_kind": "guest-build-payload",
                 "platform": "linux/arm64", "target_platform": "linux/arm64",
                 "reference": REPOSITORY + "/guest-data:tag", "digest": DIGEST}
        data["profiles"][0]["images"].append(guest)
        data["profiles"][0]["image_registry"]["images"][guest["key"]] = {"path": "guest-data", "tag": "tag"}
        data["images"].append(copy.deepcopy(guest))
        bundle.manifest_fields(data)
        for changes in ({"target_platform": "linux/amd64"}, {"artifact_kind": "container"},
                        {"group": "exchange"}, {"key": "arbitrary-single-architecture-image"}):
            candidate = copy.deepcopy(data)
            candidate["profiles"][0]["images"][-1].update(changes)
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                bundle.manifest_fields(candidate)

    def test_declared_runtime_aliases_must_all_resolve_to_the_index_digest(self):
        image = {"reference": REPOSITORY + "/image:index", "digest": DIGEST,
                 "architecture_publication_references": {arch: REPOSITORY + "/image:runtime-" + arch
                                                           for arch in ("amd64", "arm64")}}
        self.registry.resolve.side_effect = lambda ref: None if ref.endswith("runtime-amd64") else DIGEST
        with self.assertRaisesRegex(ValueError, "missing|changed"):
            bundle.verify_references(self.registry, REPOSITORY, [image])

    def test_partial_upgrade_rejects_arm_only_base_before_publishing_aliases(self):
        base = base_manifest()
        registry = Registry(base)
        selected = partial.selection("vmctl")
        expected = dict(EXPECTED3, tag="new", composition={"version": 1, "components": selected["components"],
                                                          "base": {"tag": "old", "digest": BASE_DIGEST}})
        for arch in ("amd64", "arm64"):
            artifact = vmctl(arch, "new")
            registry.digests[artifact["reference"]] = artifact["digest"]
            bundle.write_json(self.root / f"dsx-bundle-vmctl-{arch}-1/vmctl-{arch}.json",
                              {"complete": True, "repository": REPOSITORY, "publisher_commit": PUBLISHER,
                               "bundle_tag": "new", "architecture": arch, "artifacts": [artifact]})
        with self.assertRaises(ValueError):
            partial.assemble(bundle, self.root, expected, registry, selected)
        self.assertEqual(registry.aliases, [])


class ArchitectureConfigurationTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.source = self.root / "source"
        schema = self.source / "src/dante/pkg/dsx/imagecache/types/config.go"
        schema.parent.mkdir(parents=True)
        schema.write_text('yaml:"artifact_tag,omitempty" yaml:"vm_images,omitempty"')
        reports = self.root / "reports"
        reports.mkdir()
        write_reports(reports, component_reports3())
        registry = mock.Mock()
        registry.resolve.return_value = DIGEST
        self.data = bundle.assemble(reports, EXPECTED3, registry)
        self.data["charts"] = [{"name": "parent", "original_version": "1.0", "version": "1.0-test",
                                "reference": REPOSITORY + "/parent:1.0-test", "digest": DIGEST}]
        self.manifest = self.root / "bundle.json"
        self.configuration = self.root / "dante.yaml"
        self.configuration.write_text(yaml.safe_dump({"global": {}, "tasks": {"deploy-nico": {}}, "workflows": {}}))
        self.output = self.root / "selected.yaml"

    def configure(self, **kwargs):
        self.manifest.write_text(json.dumps(self.data))
        with mock.patch.object(consumer, "source_matches"):
            return consumer.configure(self.manifest, self.configuration, self.output, self.source,
                                      chart=["parent=1.0"], **kwargs)

    def test_explicit_architecture_selects_only_matching_host_disks_and_runtime(self):
        for architecture in ("amd64", "arm64"):
            with self.subTest(architecture=architecture):
                data = self.configure(architecture=architecture)
                images = data["global"]["image_registry"]
                profile = self.data["vm_profiles"][architecture]
                self.assertEqual(images["vm_images"], {image["name"]: image["reference"].rsplit(":", 1)[0] + "@" + image["digest"]
                                                      for image in profile["vm_images"]})
                for key, selection in profile["runtime_image_registry"].items():
                    self.assertEqual(images["images"][key], selection)

    def test_schema3_requires_explicit_host_architecture(self):
        with self.assertRaisesRegex(ValueError, "deployment host"):
            self.configure()
        self.assertFalse(self.output.exists())

    def test_verified_vmctl_receipt_selects_host_and_rejects_conflicting_request(self):
        directory = self.root / "vmctl"
        directory.mkdir()
        executables = []
        for name in ("vm", "vm-library"):
            content = ("amd64 " + name).encode()
            (directory / name).write_bytes(content)
            executables.append({"path": "bin/" + name, "architecture": "amd64", "sha256": hashlib.sha256(content).hexdigest()})
        artifact = {"kind": "cli", "reference": REPOSITORY + "/vmctl-cli:amd64", "digest": DIGEST,
                    "platform": "linux/amd64", "executables": executables}
        self.data["vmctl"] = [artifact]
        receipt = dict(artifact, schema_version=1, **{key: self.data[key] for key in ("repository", "tag", "publisher_commit")})
        (directory / "selection.json").write_text(json.dumps(receipt))
        with self.assertRaisesRegex(ValueError, "architecture differs"):
            self.configure(architecture="arm64", vmctl_directory=directory)
        self.assertFalse(self.output.exists())
        selected = self.configure(vmctl_directory=directory)
        self.assertIn(":v2-amd64-", self.data["vm_profiles"]["amd64"]["vm_images"][0]["reference"])
        self.assertEqual(selected["global"]["image_registry"]["images"]["nico-dpf-pxe-static"],
                         self.data["vm_profiles"]["amd64"]["runtime_image_registry"]["nico-dpf-pxe-static"])


if __name__ == "__main__":
    unittest.main()
