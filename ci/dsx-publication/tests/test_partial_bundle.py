# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise selective composition with real catalogs and a digest-checking registry."""

import copy
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest import mock

from test_bundle_manifest import bundle, vm_report, REPOSITORY, PUBLISHER, TOOLING, NICO, DIGEST


partial = bundle.PARTIAL
NEW_DIGEST = "sha256:" + "d" * 64
BASE_DIGEST = "sha256:" + "e" * 64


def image(group, key, tag="old", digest=DIGEST):
    return {"key": key, "group": group, "reference": REPOSITORY + "/" + key + ":v1-" + tag,
            "digest": digest, "platform": "linux/arm64"}


def chart(group, name, tag="old", digest=DIGEST):
    return {"name": name, "groups": [group], "original_version": "1.0.0", "version": "1.0.0-" + tag,
            "reference": REPOSITORY + "/" + name + ":1.0.0-" + tag, "digest": digest, "dependency": False}


def profile(images):
    return {"name": "base", "id": "publication-01", "images": images,
            "groups": sorted({item["group"] for item in images}),
            "source_revisions": {"launch-layer": "v1", "nico": NICO, "exchange": "v2"},
            "image_registry": {"repository": REPOSITORY, "images": {
                item["key"]: {"repository": REPOSITORY, "path": item["key"], "tag": item["reference"].rsplit(":", 1)[1]}
                for item in images}}}


def vmctl(architecture, tag="old", digest=DIGEST):
    key = ("1" if architecture == "amd64" else "2") * 64
    return {"kind": "cli", "platform": "linux/" + architecture, "input_key": key,
            "reference": REPOSITORY + "/vmctl-cli:inputs-" + key + "-" + tag, "digest": digest}


def base_manifest():
    vm = vm_report("old")
    images = [image("launch-layer", "mono-compute-api"), image("nico", "nico"), image("exchange", "auth-callout")]
    return {"schema_version": 2, "complete": True, "repository": REPOSITORY, "tag": "old",
            "publisher_commit": PUBLISHER, "tooling_commit": TOOLING,
            "images": images, "profiles": [profile(images)],
            "charts": [chart("launch-layer", "mono-launch-layer"), chart("vmaas", "kamaji"), chart("nico", "vault")],
            "vmctl": [vmctl(arch) for arch in ("amd64", "arm64")],
            "vm_profile": {"nico_source_revision": NICO, "runtime_image_registry": vm["runtime_image_registry"]},
            **{field: vm[field] for field in ("vm_images", "vm_runtime", "vm_image_cache")}, "excluded": {"vmctl": []}}


def base_manifest3():
    """A complete native base for current reservation and inheritance tests."""
    base = base_manifest()
    base["schema_version"] = 3
    del base["vm_profile"]
    for item in base["images"]:
        item["platform"] = "linux/amd64,linux/arm64"
        item["architecture_sources"] = {
            arch: item["reference"].rsplit(":", 1)[0] + "@" + item["digest"]
            for arch in ("amd64", "arm64")}
        item["architecture_publication_references"] = {
            arch: item["reference"] for arch in ("amd64", "arm64")}
    fields = ("vm_images", "vm_runtime", "vm_image_cache")
    base["vm_profiles"] = {}
    for arch in ("amd64", "arm64"):
        report = vm_report("old", arch)
        base["vm_profiles"][arch] = {
            field: report[field] for field in (*fields, "host_architecture", "nico_source_revision", "runtime_image_registry")}
    for field in fields:
        base[field] = list({item["reference"]: item for profile in base["vm_profiles"].values()
                            for item in profile[field]}.values())
    return base


class Registry:
    def __init__(self, base):
        self.base = copy.deepcopy(base)
        self.digests = {entry["reference"]: entry["digest"] for entry in partial.references(bundle, base)}
        self.aliases = []

    def fetch_bundle(self, reference):
        if reference != REPOSITORY + "/dsx-bundles@" + BASE_DIGEST:
            raise AssertionError(reference)
        return copy.deepcopy(self.base)

    def resolve(self, reference):
        return self.digests.get(reference)

    def alias(self, entry):
        self.aliases.append(copy.deepcopy(entry))
        digest = entry["canonical_reference"].rsplit("@", 1)[1]
        if entry["expected_digest"] != digest or self.digests.get(entry["reference"], digest) != digest:
            raise ValueError("Alias collision")
        self.digests[entry["reference"]] = digest
        return {"digest": digest}


class CompositionTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.base = base_manifest()
        self.registry = Registry(self.base)

    def expected(self, components):
        return {"schema_version": 2, "repository": REPOSITORY, "tag": "new",
                "publisher_commit": "9" * 40, "tooling_commit": TOOLING,
                "composition": {"version": 1, "components": partial.selection(components)["components"],
                                "base": {"tag": "old", "digest": BASE_DIGEST}}}

    def report(self, path, entries, **fields):
        report = {"complete": True, "repository": REPOSITORY, "publisher_commit": "9" * 40, "bundle_tag": "new", **fields}
        bundle.write_json(self.root / path, report)
        for entry in entries:
            self.registry.digests[entry["reference"]] = entry["digest"]
        return report

    def launch_reports(self):
        images = [image("launch-layer", "mono-compute-api", "new", NEW_DIGEST)]
        fresh = profile(images)
        # A publisher report includes pins for unrelated groups too. These must
        # not overwrite the provenance of inherited artifacts.
        fresh["source_revisions"].update({"launch-layer": "v3", "nico": "0" * 40, "exchange": "WRONG"})
        self.report("dsx-bundle-images-1/bundle-images.json", images, images=images, profiles=[fresh])
        charts = [chart("launch-layer", "mono-launch-layer", "new", NEW_DIGEST)]
        self.report("dsx-bundle-charts-1/bundle-charts.json", charts, tag="new", charts=charts)

    def vmctl_reports(self):
        for architecture in ("amd64", "arm64"):
            artifacts = [vmctl(architecture, "new", NEW_DIGEST)]
            self.report(f"dsx-bundle-vmctl-{architecture}-1/vmctl-{architecture}.json", artifacts,
                        architecture=architecture, artifacts=artifacts)

    def compose(self, components):
        return partial.assemble(bundle, self.root, self.expected(components), self.registry, partial.selection(components))

    def test_launch_layer_replaces_only_its_artifacts_and_source_pins(self):
        self.launch_reports()
        result = self.compose("launch-layer")
        self.assertTrue(result["complete"])
        for field, owner in (("images", "group"), ("charts", "groups")):
            for item in self.base[field]:
                if "launch-layer" not in item[owner]:
                    self.assertIn(item, result[field])
        images = {x["key"]: x for x in result["images"]}
        self.assertEqual(images["mono-compute-api"]["digest"], NEW_DIGEST)
        self.assertEqual(result["profiles"][0]["source_revisions"], {"launch-layer": "v3", "nico": NICO, "exchange": "v2"})
        self.assertEqual(result["component_provenance"]["launch-layer"]["publisher_commit"], "9" * 40)
        self.assertEqual(result["component_provenance"]["vmctl"]["publisher_commit"], PUBLISHER)
        self.assertEqual(result["vm_runtime"], sorted(self.base["vm_runtime"], key=lambda x: x["reference"]))
        self.assertEqual(len(self.registry.aliases), 14)  # two vmctl + six cache + six disks
        self.assertTrue(all(x["expected_digest"] == DIGEST for x in self.registry.aliases))
        bundle.manifest_fields(result)

    def test_vmctl_only_needs_no_image_or_chart_reports(self):
        self.vmctl_reports()
        result = self.compose("vmctl")
        for field in ("images", "charts"):
            self.assertEqual(result[field], sorted(self.base[field], key=lambda x: x["reference"]))
        self.assertEqual(result["profiles"], self.base["profiles"])
        self.assertTrue(all(x["digest"] == NEW_DIGEST for x in result["vmctl"]))
        self.assertEqual(len(self.registry.aliases), 12)
        self.assertTrue(all(x["digest"] == DIGEST and x["reference"].endswith("-new") for x in result["vm_images"]))

    def test_partial_private_refresh_preserves_original_locks_for_unreplaced_groups(self):
        from test_private_image_provenance import worker_report
        old_imports = worker_report("arm64", private_keys=("mono-settings", "stratumsim"))["private_image_imports"]
        # This inherited lock also supplies a simulator group. Its original
        # complete report must survive without claiming the refreshed group.
        self.registry.base["private_image_imports"] = copy.deepcopy(old_imports)
        self.launch_reports()
        path = self.root / "dsx-bundle-images-1/bundle-images.json"
        fresh = json.loads(path.read_text())
        new_imports = worker_report("arm64", "new source content")["private_image_imports"]
        fresh["private_image_imports"] = new_imports
        bundle.write_json(path, fresh)
        result = self.compose("launch-layer")
        self.assertNotIn("private_image_imports", result)
        self.assertEqual(result["private_image_import_provenance"], [
            {"groups": ["simulators"], "imports": old_imports},
            {"groups": ["launch-layer"], "imports": new_imports},
        ])
        # A later refresh with no new evidence must remove the replaced group's
        # claim, while retaining the untouched original lock and active group.
        retained = partial.merge_private_image_provenance(result, {}, {"launch-layer"})
        self.assertEqual(retained, [{"groups": ["simulators"], "imports": old_imports}])

    def test_non_image_refresh_preserves_private_evidence_and_historical_bases(self):
        from test_private_image_provenance import worker_report
        imports = worker_report("arm64")["private_image_imports"]
        self.registry.base["private_image_imports"] = copy.deepcopy(imports)
        self.vmctl_reports()
        result = self.compose("vmctl")
        self.assertEqual(result["private_image_imports"], imports)
        self.assertEqual(partial.merge_private_image_provenance({}, {}, {"launch-layer"}), [])

    def test_combined_selection_requires_both_vmctl_architectures(self):
        self.launch_reports()
        self.vmctl_reports()
        result = self.compose("launch-layer,vmctl")
        self.assertTrue(result["complete"])
        (self.root / "dsx-bundle-vmctl-arm64-1/vmctl-arm64.json").unlink()
        with self.assertRaisesRegex(ValueError, "exactly one report"):
            self.compose("launch-layer,vmctl")

    def test_missing_inherited_digest_fails_before_aliasing(self):
        self.launch_reports()
        del self.registry.digests[self.base["charts"][1]["reference"]]
        with self.assertRaisesRegex(ValueError, "missing or its digest changed"):
            self.compose("launch-layer")
        self.assertFalse(self.registry.aliases)

    def test_inherited_profile_cannot_claim_an_unverified_digest(self):
        self.vmctl_reports()
        self.registry.base["profiles"] = copy.deepcopy(self.registry.base["profiles"])
        self.registry.base["profiles"][0]["images"][0]["digest"] = NEW_DIGEST
        with self.assertRaisesRegex(ValueError, "profiles differ from the verified image catalog"):
            self.compose("vmctl")
        self.assertFalse(self.registry.aliases)

    def test_incorrect_selected_source_or_unselected_group_fails(self):
        for mutate in (lambda report: report.update(publisher_commit=PUBLISHER),
                       lambda report: report["profiles"][0]["images"][0].update(group="exchange")):
            self.launch_reports()
            path = self.root / "dsx-bundle-images-1/bundle-images.json"
            import json
            report = json.loads(path.read_text())
            mutate(report)
            bundle.write_json(path, report)
            with self.assertRaises(ValueError):
                self.compose("launch-layer")
        self.assertFalse(self.registry.aliases)

    def test_alias_collision_cannot_change_base_contents(self):
        self.vmctl_reports()
        destination = REPOSITORY + "/nico-vm-host-os:v1-new"
        self.registry.digests[destination] = NEW_DIGEST
        with self.assertRaisesRegex(ValueError, "collision"):
            self.compose("vmctl")
        self.assertEqual(self.base, self.registry.base)

    def test_chained_partial_preserves_original_component_producers(self):
        self.launch_reports()
        first = self.compose("launch-layer")
        self.base = first
        self.registry = Registry(first)
        self.vmctl_reports()
        self.registry = Registry(first)
        expected = self.expected("vmctl")
        expected["composition"]["base"]["tag"] = "new"
        expected["tag"] = "next"
        # Reports must use the new bundle identity on every build.
        import json
        for path in self.root.glob("dsx-bundle-vmctl-*/*.json"):
            report = json.loads(path.read_text())
            report["bundle_tag"] = "next"
            for entry in report["artifacts"]:
                entry["reference"] = entry["reference"].removesuffix("-new") + "-next"
                self.registry.digests[entry["reference"]] = entry["digest"]
            bundle.write_json(path, report)
        result = partial.assemble(bundle, self.root, expected, self.registry, partial.selection("vmctl"))
        self.assertEqual(result["component_provenance"]["launch-layer"]["bundle_tag"], "new")
        self.assertEqual(result["component_provenance"]["nico"]["bundle_tag"], "old")
        self.assertEqual(result["component_provenance"]["vmctl"]["bundle_tag"], "next")


class SelectionTests(unittest.TestCase):
    def test_group_dependencies_and_full_default(self):
        full = partial.selection("all")
        self.assertTrue(all(full[key] for key in full if key.startswith("build_")))
        vm = partial.selection("vmctl")
        self.assertTrue(vm["build_vmctl"])
        self.assertFalse(vm["build_images"])
        self.assertFalse(vm["build_native"])
        launch = partial.selection("launch-layer")
        self.assertFalse(launch["build_vm_images"])
        vmaas = partial.selection("vmaas")
        self.assertEqual(vmaas["image_groups"], ["launch-layer"])
        self.assertEqual(vmaas["chart_groups"], ["launch-layer", "vmaas"])

    def test_invalid_scopes_fail(self):
        for value in ("", "all,vmctl", "vmctl,vmctl", "unknown", "vmctl,", "ALL"):
            with self.subTest(value=value), self.assertRaises(ValueError):
                partial.selection(value)

    def test_shared_dependency_keeps_unselected_ownership(self):
        old = chart("launch-layer", "dependency")
        old.update(groups=["launch-layer", "vmaas"], dependency=True)
        new = chart("launch-layer", "dependency", "new")
        new["dependency"] = True
        result = partial.merge_charts([old], [new], {"launch-layer"})
        self.assertEqual(result[0]["groups"], ["vmaas"])
        self.assertEqual(result[0]["digest"], old["digest"])
        self.assertEqual(old["groups"], ["launch-layer", "vmaas"])

    def test_shared_top_level_chart_must_not_create_ambiguous_selection(self):
        old = chart("launch-layer", "cluster")
        old["groups"].append("vmaas")
        with self.assertRaisesRegex(ValueError, "all its owning components"):
            partial.merge_charts([old], [chart("launch-layer", "cluster", "new")], {"launch-layer"})

    def test_missing_chart_group_cannot_delete_inherited_group(self):
        with self.assertRaisesRegex(ValueError, "missing a requested chart group"):
            partial.merge_charts([chart("vmaas", "kamaji")], [chart("launch-layer", "mono-launch-layer")],
                                 {"launch-layer", "vmaas"})

    def test_missing_image_group_cannot_delete_inherited_group(self):
        old = profile([image("simulators", "rms"), image("rms-tests", "rms-test-runner")])
        fresh = profile([image("simulators", "rms", "new")])
        with self.assertRaisesRegex(ValueError, "missing a selected group"):
            partial.merge_profiles([old], [fresh], {"simulators", "rms-tests"})

    def test_missing_selected_source_pin_is_rejected(self):
        old = profile([image("launch-layer", "mono-compute-api")])
        fresh = profile([image("launch-layer", "mono-compute-api", "new")])
        del fresh["source_revisions"]["launch-layer"]
        with self.assertRaisesRegex(ValueError, "no source revision"):
            partial.merge_profiles([old], [fresh], {"launch-layer"})

    def test_secondary_profile_cannot_override_updated_base_source_pin(self):
        old = profile([image("launch-layer", "mono-compute-api"), image("nico", "nico")])
        ci = profile([image("nico", "nico-ci")])
        ci.update(name="ci-nico", id="publication-02")
        fresh = profile([image("launch-layer", "mono-compute-api", "new")])
        fresh["source_revisions"]["launch-layer"] = "v3"
        result = partial.merge_profiles([old, ci], [fresh], {"launch-layer"})
        self.assertEqual(result[0]["source_revisions"]["launch-layer"], "v3")
        self.assertNotIn("launch-layer", result[1]["source_revisions"])
        self.assertEqual(result[1]["source_revisions"]["nico"], NICO)

    def test_registry_selector_must_identify_verified_image(self):
        value = profile([image("launch-layer", "mono-compute-api")])
        partial.validate_profile(value, REPOSITORY)
        for field, replacement in (("path", "other-image"), ("tag", "unverified"), ("repository", "nvcr.io/other/team")):
            changed = copy.deepcopy(value)
            changed["image_registry"]["images"]["mono-compute-api"][field] = replacement
            with self.subTest(field=field), self.assertRaises(ValueError):
                partial.validate_profile(changed, REPOSITORY)


if __name__ == "__main__":
    unittest.main()
