# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Consume a composed bundle through the existing configure and CLI download paths."""

import copy
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest import mock

import yaml

from test_configure_bundle import consumer
from test_fetch_vmctl import fetcher, fixture as cli_fixture
import test_partial_bundle as composition


class PartialConsumptionTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name).resolve()
        self.source = self.root / "source"
        schema = self.source / "src/dante/pkg/dsx/imagecache/types/config.go"
        schema.parent.mkdir(parents=True)
        schema.write_text('ArtifactTag string `yaml:"artifact_tag,omitempty"`\n'
                          'VMImages map[string]string `yaml:"vm_images,omitempty"`\n')
        base = composition.base_manifest()
        cli, self.oci_manifest, self.blobs, self.executables = cli_fixture("arm64")
        inherited = copy.deepcopy(cli["vmctl"][0])
        inherited["reference"] = inherited["reference"].removesuffix("bundle-1.0.3") + "old"
        base["vmctl"] = [base["vmctl"][0], inherited]
        self.base = base
        registry = composition.Registry(base)
        selected = composition.partial.selection("launch-layer")
        expected = {"schema_version": 2, "repository": composition.REPOSITORY, "tag": "new",
                    "publisher_commit": "9" * 40, "tooling_commit": composition.TOOLING,
                    "composition": {"version": 1, "components": ["launch-layer"],
                                    "base": {"tag": "old", "digest": composition.BASE_DIGEST}}}
        images = [composition.image("launch-layer", "mono-compute-api", "new", composition.NEW_DIGEST)]
        profile = composition.profile(images)
        profile["source_revisions"]["launch-layer"] = "v3"
        charts = [composition.chart("launch-layer", "mono-launch-layer", "new", composition.NEW_DIGEST)]
        common = {"complete": True, "repository": composition.REPOSITORY,
                  "publisher_commit": expected["publisher_commit"], "bundle_tag": "new"}
        composition.bundle.write_json(self.root / "dsx-bundle-images-1/bundle-images.json",
                                      dict(common, images=images, profiles=[profile]))
        composition.bundle.write_json(self.root / "dsx-bundle-charts-1/bundle-charts.json",
                                      dict(common, tag="new", charts=charts))
        registry.digests.update({entry["reference"]: entry["digest"] for entry in [*images, *charts]})
        self.manifest = composition.partial.assemble(composition.bundle, self.root, expected, registry, selected)
        self.bundle_path = self.root / "bundle.json"
        composition.bundle.write_json(self.bundle_path, self.manifest)
        self.config = self.root / "dante.yaml"
        self.config.write_text(yaml.safe_dump({
            "global": {"block_on_exit": "always", "visualizer": {"enabled": True}},
            "tasks": {"checkout-nico-source": {"revision": composition.NICO}, "deploy-nico": {}},
        }))

    def git_result(self, command, **_):
        output = self.manifest["publisher_commit"] + "\n" if "rev-parse" in command else ""
        return subprocess.CompletedProcess(command, 0, stdout=output, stderr="")

    def configure(self, **options):
        with mock.patch.object(consumer.subprocess, "run", side_effect=self.git_result) as git:
            selected = consumer.configure(self.bundle_path, self.config, self.root / "selected.yaml", self.source,
                                          chart=["mono-launch-layer", "kamaji"], **options)
        self.assertEqual([call.args[0][3] for call in git.call_args_list], ["rev-parse", "status"])
        return selected

    def test_inherited_cli_download_and_configuration_use_complete_new_bundle(self):
        entry = fetcher.select(self.manifest, "arm64")
        original = next(item for item in self.base["vmctl"] if item["platform"] == "linux/arm64")
        self.assertEqual(entry["digest"], original["digest"])
        self.assertNotEqual(entry["reference"], original["reference"])
        registry = mock.Mock()
        registry.resolve.return_value = entry["digest"]
        registry.manifest.return_value = self.oci_manifest
        registry.blob.side_effect = lambda reference, path: path.write_bytes(self.blobs[reference.rpartition("@")[2]])
        output = self.root / "downloaded-vmctl"
        with mock.patch.object(fetcher.subprocess, "check_output", side_effect=[self.manifest["publisher_commit"] + "\n", ""]) as git:
            receipt = fetcher.fetch(self.bundle_path, "arm64", output, self.source, "auth.json", registry)
        self.assertEqual([call.args[0][3] for call in git.call_args_list], ["rev-parse", "status"])
        self.assertEqual(receipt["tag"], "new")
        self.assertEqual(receipt["publisher_commit"], self.manifest["publisher_commit"])
        for name, content in self.executables.items():
            self.assertEqual((output / name).read_bytes(), content)
        configured = self.configure(vmctl_directory=output)
        images = configured["global"]["image_registry"]
        self.assertEqual(images["artifact_tag"], "new")
        self.assertEqual(images["images"]["mono-compute-api"]["tag"], "v1-new")
        self.assertEqual(images["images"]["nico"]["tag"], "v1-old")
        self.assertEqual(images["vm_images"], {
            item["name"]: item["reference"].rsplit(":", 1)[0] + "@" + item["digest"]
            for item in self.base["vm_images"]})
        for key, selection in self.base["vm_profile"]["runtime_image_registry"].items():
            self.assertEqual(images["images"][key], selection)
        charts = configured["global"]["chart_registry"]["charts"]
        self.assertEqual(charts["mono-launch-layer"]["version"], "1.0.0-new")
        self.assertEqual(charts["kamaji"]["version"], "1.0.0-old")
        self.assertEqual(configured["tasks"]["deploy-nico"]["install-nico-vm-prereqs"]["local_vm_binary_path"],
                         str(output / "vm"))

    def test_current_bundle_source_is_required_even_when_cli_is_inherited(self):
        with mock.patch.object(fetcher.subprocess, "check_output", side_effect=[self.base["publisher_commit"] + "\n", ""]), \
                self.assertRaisesRegex(ValueError, "clean source checkout"):
            fetcher.fetch(self.bundle_path, "arm64", self.root / "download", self.source, "auth.json", mock.Mock())
        with mock.patch.object(consumer.subprocess, "run", return_value=subprocess.CompletedProcess([], 0,
                               stdout=self.base["publisher_commit"] + "\n")), \
                self.assertRaisesRegex(ValueError, "HEAD does not match"):
            consumer.configure(self.bundle_path, self.config, self.root / "selected.yaml", self.source,
                               chart=["mono-launch-layer"])
        self.assertFalse((self.root / "download").exists())
        self.assertFalse((self.root / "selected.yaml").exists())

    def test_old_cli_alias_and_incompatible_deployment_pin_are_rejected(self):
        wrong = copy.deepcopy(self.manifest)
        entry = next(item for item in wrong["vmctl"] if item["platform"] == "linux/arm64")
        entry["reference"] = next(item["reference"] for item in self.base["vmctl"] if item["platform"] == "linux/arm64")
        with self.assertRaisesRegex(ValueError, "CLI reference"):
            fetcher.select(wrong, "arm64")
        config = yaml.safe_load(self.config.read_text())
        config["tasks"]["checkout-nico-source"]["revision"] = "0" * 40
        self.config.write_text(yaml.safe_dump(config))
        with self.assertRaisesRegex(ValueError, "source_revisions"):
            self.configure()
        self.assertFalse((self.root / "selected.yaml").exists())


if __name__ == "__main__":
    unittest.main()
