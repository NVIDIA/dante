# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Validate consumer selection without overriding bundled chart dependencies."""

import copy
import hashlib
import importlib.util
import io
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest import mock

import yaml

from test_bundle_manifest import NICO, vm_report


spec = importlib.util.spec_from_file_location("configure_bundle", Path(__file__).resolve().parents[1] / "configure-bundle.py")
consumer = importlib.util.module_from_spec(spec)
spec.loader.exec_module(consumer)
REPOSITORY = "nvcr.io/example/team"
DIGEST = "sha256:" + "a" * 64
PUBLISHER = "b" * 40


def manifest():
    profiles = []
    for name, identity, images in (("base", "publication-01", {"nico": "v1-test", "exchange": "v2-test"}),
                                   ("ci-nico", "publication-02", {"nico": "ci-test"}),
                                   ("rms-release", "publication-03", {"rms": "v3-test"})):
        profiles.append({"id": identity, "name": name, "images": [{"key": key, "digest": DIGEST} for key in images],
                         "image_registry": {"repository": REPOSITORY, "images": {
                             key: {"repository": REPOSITORY, "path": key, "tag": tag} for key, tag in images.items()}}})
    charts = [{"name": "parent", "original_version": "1.0.0+source.abc", "version": "1.0.0-test+source.abc",
               "reference": REPOSITORY + "/parent:1.0.0-test_source.abc", "digest": DIGEST},
              {"name": "child", "original_version": "2.0.0", "version": "2.0.0-test",
               "reference": REPOSITORY + "/child:2.0.0-test", "digest": DIGEST, "dependency": True}]
    return {"schema_version": 1, "complete": True, "repository": REPOSITORY, "publisher_commit": PUBLISHER,
            "tag": "test", "profiles": profiles, "charts": charts, "images": [{"digest": DIGEST}], "vmctl": [{"digest": DIGEST}]}


def full_manifest():
    data, vm = manifest(), vm_report()
    data.update(schema_version=2, vm_profile={key: vm[key] for key in ("nico_source_revision", "runtime_image_registry")})
    data.update({key: vm[key] for key in ("vm_images", "vm_runtime", "vm_image_cache")})
    data["profiles"][0]["source_revisions"] = {"nico": NICO}
    data["profiles"][1]["source_revisions"] = {"nico": "e" * 40}
    return data


class ConfigurationTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.source = self.root / "source"
        self.source.mkdir()
        schema = self.source / "src/dante/pkg/dsx/imagecache/types/config.go"
        schema.parent.mkdir(parents=True)
        schema.write_text('ArtifactTag string `yaml:"artifact_tag,omitempty"`\n')
        self.manifest = self.root / "bundle.json"
        self.manifest.write_text(json.dumps(manifest()))
        self.config = self.root / "dante.yaml"
        self.configuration = {"global": {"block_on_exit": "always", "visualizer": {"enabled": True},
            "image_registry": {"repository": "old.invalid/team"}, "chart_registry": {"repository": "old.invalid/charts"}},
            "tasks": {"deploy-nico": {"hostname": "example.invalid", "image_registry": {"tag": "old"},
                "prepare": {"chart_registry": {"version": "9.9.9", "charts": {"child": {"enabled": False}}}}}},
            "workflows": {"deploy": [{"name": "deploy-nico", "config": {"image_registry": {"images": {"nico": {"tag": "old"}}}}}]}}
        self.config.write_text(yaml.safe_dump(self.configuration))
        self.output = self.root / "selected.yaml"

    def configure(self, **kwargs):
        options = dict(bundle=self.manifest, config=self.config, output=self.output, source=self.source,
                       chart=["parent=1.0.0+source.abc"])
        options.update(kwargs)
        with mock.patch.object(consumer, "source_matches"):
            return consumer.configure(**options)

    def test_projection_replaces_stale_overrides_and_leaves_unselected_children_implicit(self):
        before = self.config.read_bytes()
        result = self.configure(profile="ci-nico")
        registry = result["global"]["image_registry"]
        self.assertEqual(registry["images"]["nico"]["tag"], "ci-test")
        self.assertEqual(registry["images"]["exchange"]["tag"], "v2-test")
        self.assertFalse(registry["artifact_publish"])
        self.assertEqual(registry["artifact_tag"], "test")
        self.assertEqual(result["tasks"]["deploy-nico"]["image_registry"], registry)
        self.assertEqual(result["workflows"]["deploy"][0]["config"]["image_registry"], registry)
        charts = result["global"]["chart_registry"]
        self.assertEqual(charts["repository"], "")
        self.assertEqual(charts["version"], "")
        self.assertEqual(set(charts["charts"]), {"parent"})
        self.assertEqual(charts["charts"]["parent"]["version"], "1.0.0-test+source.abc")
        self.assertEqual(result["tasks"]["deploy-nico"]["prepare"]["chart_registry"], charts)
        self.assertEqual(result["tasks"]["deploy-nico"]["hostname"], "example.invalid")
        self.assertEqual(self.config.read_bytes(), before)
        self.assertEqual(yaml.safe_load(self.output.read_text()), result)

    def test_existing_exact_chart_selection_can_replace_explicit_argument(self):
        self.configuration["global"]["chart_registry"]["charts"] = {"parent": {"version": "1.0.0+source.abc"}}
        self.config.write_text(yaml.safe_dump(self.configuration))
        self.assertEqual(self.configure(chart=[])["global"]["chart_registry"]["charts"]["parent"]["version"], "1.0.0-test+source.abc")

    def test_chart_name_selects_profile_source_without_guessing_decorated_tag(self):
        data = manifest()
        data["tag"] = "bundle-1.0.3"
        for profile, commit in zip(data["profiles"], ("d" * 40, "e" * 40, "f" * 40)):
            profile["source_revisions"] = {"nico": commit}
        base = data["charts"][0]
        base.update(groups=["nico"], origins=["https://example.invalid/nico.git@" + "d" * 40 + "/charts/parent"])
        alternate = copy.deepcopy(base)
        alternate.update(original_version="1.0.0+source.def", version="1.0.0-bundle-1.0.3+source.def",
                         reference=REPOSITORY + "/parent:1.0.0-bundle-1.0.3_source.def",
                         origins=["https://example.invalid/nico.git@" + "e" * 40 + "/charts/parent"])
        data["charts"].append(alternate)
        self.manifest.write_text(json.dumps(data))
        result = self.configure(profile="ci-nico", chart=["parent"])
        self.assertEqual(result["global"]["chart_registry"]["charts"]["parent"]["version"], alternate["version"])
        self.assertEqual(result["global"]["image_registry"]["artifact_tag"], "bundle-1.0.3")
        with self.assertRaisesRegex(ValueError, "unknown, ambiguous"):
            self.configure(profile="ci-nico", chart=["parent=1.0.0+source.abc"])

    def test_chart_name_does_not_choose_between_versions_without_source_provenance(self):
        data = manifest()
        alternate = copy.deepcopy(data["charts"][0])
        alternate["original_version"] = "2.0.0"
        data["charts"].append(alternate)
        self.manifest.write_text(json.dumps(data))
        with self.assertRaisesRegex(ValueError, "ambiguous"):
            self.configure(chart=["parent"])
        self.assertFalse(self.output.exists())

    def test_legacy_publisher_uses_canonical_vmctl_cache_with_explicit_notice(self):
        (self.source / "src/dante/pkg/dsx/imagecache/types/config.go").unlink()
        with mock.patch.object(consumer.sys, "stderr", new_callable=io.StringIO) as warning:
            result = self.configure()
        self.assertNotIn("artifact_tag", result["global"]["image_registry"])
        self.assertIn("canonical input-addressed cache", warning.getvalue())

    def test_legacy_profile_cannot_inject_unverified_provisioned_disks(self):
        data = manifest()
        data["profiles"][0]["image_registry"]["vm_images"] = {"host-os": "nvcr.io/example/team/unverified:tag"}
        self.manifest.write_text(json.dumps(data))
        self.assertNotIn("vm_images", self.configure()["global"]["image_registry"])

    def test_full_bundle_selects_pinned_disks_and_raw_runtime_inputs(self):
        data = full_manifest()
        self.manifest.write_text(json.dumps(data))
        schema = self.source / "src/dante/pkg/dsx/imagecache/types/config.go"
        schema.write_text(schema.read_text() + 'VMImages map[string]string `yaml:"vm_images,omitempty"`\n')
        result = self.configure()
        images = result["global"]["image_registry"]
        self.assertEqual(set(images["vm_images"]), consumer.BUNDLE.VM_IMAGE_NAMES)
        for entry in data["vm_images"]:
            self.assertEqual(images["vm_images"][entry["name"]], entry["reference"].rsplit(":", 1)[0] + "@" + entry["digest"])
        for entry in data["vm_runtime"]:
            if entry["kind"] != "container":
                continue
            raw = images["images"][entry["key"]]
            self.assertEqual(raw["repository"] + "/" + raw["path"] + ":" + raw["tag"] + "-inputs" + entry["input_key"], entry["reference"])
        self.assertEqual(result["tasks"]["deploy-nico"]["image_registry"], images)

    def test_other_source_profile_cannot_reuse_incompatible_vm_or_runtime_images(self):
        self.manifest.write_text(json.dumps(full_manifest()))
        with mock.patch.object(consumer.sys, "stderr", new_callable=io.StringIO) as warning:
            images = self.configure(profile="ci-nico")["global"]["image_registry"]
        self.assertNotIn("vm_images", images)
        self.assertTrue(set(consumer.BUNDLE.RUNTIME_INPUTS).isdisjoint(images["images"]))
        self.assertIn("different NICo revision", warning.getvalue())

    def test_full_bundle_requires_vm_catalog_and_consumer_source_capability(self):
        data = full_manifest()
        self.manifest.write_text(json.dumps(data))
        with self.assertRaisesRegex(ValueError, "cannot consume"):
            self.configure()
        for field in ("vm_images", "vm_runtime", "vm_image_cache"):
            invalid = copy.deepcopy(data)
            invalid[field] = []
            self.manifest.write_text(json.dumps(invalid))
            with self.subTest(field=field), self.assertRaises(ValueError):
                self.configure()
        self.assertFalse(self.output.exists())

    def test_downloaded_vmctl_is_bound_to_bundle_and_projected_to_install_stage(self):
        directory = self.root / "downloaded-vmctl"
        directory.mkdir()
        executables = []
        for name in ("vm", "vm-library"):
            content = ("verified " + name).encode()
            (directory / name).write_bytes(content)
            executables.append({"path": "bin/" + name, "architecture": "arm64",
                                "sha256": hashlib.sha256(content).hexdigest()})
        data = manifest()
        entry = {"kind": "cli", "reference": REPOSITORY + "/vmctl-cli:inputs-test",
                 "digest": DIGEST, "platform": "linux/arm64", "executables": executables}
        data["vmctl"] = [entry]
        self.manifest.write_text(json.dumps(data))
        receipt = {**entry, "schema_version": 1,
                   **{key: data[key] for key in ("repository", "tag", "publisher_commit")}}
        (directory / "selection.json").write_text(json.dumps(receipt))
        result = self.configure(vmctl_directory=directory)
        settings = result["tasks"]["deploy-nico"]["install-nico-vm-prereqs"]
        self.assertEqual(settings["local_vm_binary_path"], str(directory.resolve() / "vm"))
        self.assertEqual(settings["vm_binary_sha256"], executables[0]["sha256"])
        self.assertEqual(result["workflows"]["deploy"][0]["config"]["install-nico-vm-prereqs"], settings)
        (directory / "vm").write_bytes(b"changed")
        with self.assertRaisesRegex(ValueError, "no longer matches"):
            self.configure(vmctl_directory=directory)
        receipt["tag"] = "another-bundle"
        (directory / "selection.json").write_text(json.dumps(receipt))
        with self.assertRaisesRegex(ValueError, "different bundle"):
            self.configure(vmctl_directory=directory)

    def test_downloaded_vmctl_is_verified_without_python_311_file_digest(self):
        # Bundle consumers run python3 on the controller or deployment host;
        # Ubuntu 22.04's Python 3.10 has no hashlib.file_digest.
        with mock.patch.dict(hashlib.__dict__):
            hashlib.__dict__.pop("file_digest", None)
            self.test_downloaded_vmctl_is_bound_to_bundle_and_projected_to_install_stage()

    def test_missing_unknown_ambiguous_or_dependency_chart_choices_fail(self):
        for selections in ([], ["missing=1.0.0"], ["parent=unknown"], ["child=2.0.0"],
                           ["parent=1.0.0+source.abc", "parent=1.0.0+source.abc"]):
            with self.subTest(selections=selections), self.assertRaises(ValueError):
                self.configure(chart=selections)
            self.assertFalse(self.output.exists())
        data = manifest()
        data["charts"].append(copy.deepcopy(data["charts"][0]))
        self.manifest.write_text(json.dumps(data))
        with self.assertRaisesRegex(ValueError, "ambiguous"):
            self.configure()

    def test_incomplete_or_unverified_profile_never_writes_output(self):
        for change in ("incomplete", "missing-profile", "unverified-image", "wrong-repository"):
            data = manifest()
            if change == "incomplete":
                data["complete"] = False
            elif change == "missing-profile":
                data["profiles"] = []
            elif change == "unverified-image":
                data["profiles"][0]["images"][0]["digest"] = "invalid"
            else:
                data["profiles"][0]["image_registry"]["repository"] = "nvcr.io/other/team"
            self.manifest.write_text(json.dumps(data))
            with self.subTest(change=change), self.assertRaises(ValueError):
                self.configure()
            self.assertFalse(self.output.exists())

    def test_source_and_original_config_cannot_be_overwritten(self):
        for output in (self.config, self.source / "selected.yaml"):
            with self.assertRaises(ValueError):
                self.configure(output=output)

    def test_known_deployment_source_mismatch_fails_without_rewriting(self):
        data = manifest()
        data["profiles"][0]["source_revisions"] = {"nico": "d" * 40}
        data["profiles"][1]["source_revisions"] = {"nico": "e" * 40}
        self.manifest.write_text(json.dumps(data))
        self.configuration["tasks"]["deploy-nico"]["checkout-nico-source"] = {"revision": "d" * 40}
        self.config.write_text(yaml.safe_dump(self.configuration))
        with self.assertRaisesRegex(ValueError, "checkout-nico-source.revision"):
            self.configure(profile="ci-nico")
        self.assertFalse(self.output.exists())
        self.assertEqual(self.configure()["tasks"]["deploy-nico"]["checkout-nico-source"]["revision"], "d" * 40)
        invocation = self.configuration["workflows"]["deploy"][0]
        invocation.update(name="build-nico-images", config={"source_revision": "f" * 40})
        self.config.write_text(yaml.safe_dump(self.configuration))
        with self.assertRaisesRegex(ValueError, "build-nico-images.source_revision"):
            self.configure()


class SourceTests(unittest.TestCase):
    def test_source_must_match_exact_commit_and_be_clean(self):
        for revision, status, passes in ((PUBLISHER, "", True), ("c" * 40, "", False),
                                         (PUBLISHER, " M src/file.go\n", False), (PUBLISHER, "?? new-source.go\n", False)):
            responses = [subprocess.CompletedProcess([], 0, revision + "\n", ""),
                         subprocess.CompletedProcess([], 0, status, "")]
            with self.subTest(revision=revision, status=status), mock.patch.object(consumer.subprocess, "run", side_effect=responses) as run:
                if passes:
                    consumer.source_matches("/source", PUBLISHER)
                    self.assertIn("--porcelain", run.call_args.args[0])
                else:
                    with self.assertRaises(ValueError):
                        consumer.source_matches("/source", PUBLISHER)


if __name__ == "__main__":
    unittest.main()
