# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify image bundle aliases retain profile and content-derived identities."""

import importlib.util
import json
from pathlib import Path
import tempfile
import threading
import time
import unittest
from unittest import mock

import yaml


SCRIPTS = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("bundle_images", SCRIPTS / "bundle-images.py")
bundle = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(bundle)
REPOSITORY = "nvcr.io/example/team"
WORKFLOW = "images-publish-all"
DIGEST = "sha256:" + "a" * 64
DPF_SERVICES = (
    "nico-dpf-forge-dpu-agent", "nico-dpf-forge-dhcp-server",
    "nico-dpf-carbide-fmds", "nico-dpf-otelcol-contrib", "nico-dpf-transceiver-exporter",
)


class BundleImageTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.config = {"global": {"image_registry": {"repository": REPOSITORY}},
                       "tasks": {"publish-dsx-images": {}},
                       "workflows": {WORKFLOW: ["publish-dsx-images", "publish-dsx-images"]}}
        self.path = self.root / "dante.yaml"
        self.path.write_text(yaml.safe_dump(self.config))
        self.report = self.root / "reports/image-publication.json"
        self.report.parent.mkdir()
        (self.report.parent / "source.json").write_text(json.dumps({"workflow": WORKFLOW, "bundle_tag": "demo",
                                                                    "publisher_commit": "a" * 40}))
        self.aggregate = {"workflow": WORKFLOW, "complete": True, "planned": False,
                          "profiles": [{"source_revisions": {"nico": "first"}, "work_dir": "/tmp/build-run-123/base"},
                                       {"source_revisions": {"nico": "second"}}]}
        self.profiles = [{"complete": True, "planned": False, "images": [{
            "key": "nico", "reference": f"{REPOSITORY}/nico:{revision}", "group": "nico",
            "platform": "linux/amd64,linux/arm64", "source": {"Revision": revision}, "status": "available",
        }]} for revision in ("source-one", "source-two")]
        self.write_reports()

    def write_reports(self):
        self.report.write_text(json.dumps(self.aggregate))
        for index, profile in enumerate(self.profiles, 1):
            self.report.with_name(f"image-publication-{index:02}.json").write_text(json.dumps(profile))
        prepared = {"publisher_commit": "a" * 40, "repository": REPOSITORY, "bundle_tag": "demo",
                    "workflow": WORKFLOW, "profiles": []}
        for profile in self.profiles:
            images = []
            for image in profile["images"]:
                reference = image["reference"]
                alias = reference + "-demo"
                images.append(dict(image, publication_reference=alias, canonical_reference=reference,
                                   source_reference=reference, original_reference=reference, reference=alias))
            prepared["profiles"].append({"name": "base", "images": images, "image_registry": {"repository": REPOSITORY}})
        (self.report.parent / "bundle-image-build-plan.json").write_text(json.dumps(prepared))

    @staticmethod
    def alias(entry):
        return dict(entry, digest=DIGEST, source=entry["canonical_reference"].rsplit(":", 1)[0] + "@" + DIGEST)

    def test_all_profiles_alias_exact_completed_versions_without_changing_build_config(self):
        original = self.path.read_text()
        with mock.patch.object(bundle.artifacts, "Registry") as registry:
            registry.return_value.alias.side_effect = self.alias
            plan = bundle.publish(self.root, WORKFLOW, "demo", "auth.json")
            self.assertEqual(registry.return_value.alias.call_count, 2)
        self.assertTrue(plan["complete"])
        self.assertEqual(original, self.path.read_text())
        self.assertEqual(plan["publisher_commit"], "a" * 40)
        self.assertEqual(len(plan["images"]), 2)
        self.assertNotIn("work_dir", plan["profiles"][0])
        for index, version in enumerate(("source-one", "source-two")):
            image = plan["profiles"][index]["images"][0]
            self.assertEqual(image["reference"], f"{REPOSITORY}/nico:{version}-demo")
            self.assertEqual(image["source_reference"], f"{REPOSITORY}/nico:{version}")
            self.assertEqual(image["canonical_reference"], f"{REPOSITORY}/nico:{version}")
            self.assertEqual(image["source"], {"Revision": version})
            self.assertEqual(image["digest"], DIGEST)

    def test_content_derived_and_generated_references_keep_exact_original_identity(self):
        for key, tag in (("nico-dpf-dns", "a" * 40 + "-dpf-" + "b" * 64),
                         ("nico-vm-pxe-artifacts", "0.0.1-inputs" + "c" * 32)):
            self.profiles[0]["images"][0].update(key=key, reference=f"{REPOSITORY}/artifact:{tag}", input_derived=True)
            self.write_reports()
            plan = bundle.inventory(self.root, WORKFLOW, "demo")
            self.assertEqual(plan["profiles"][0]["images"][0]["reference"], f"{REPOSITORY}/artifact:{tag}-demo")

    def test_repeated_concrete_image_is_aliased_once_across_profiles(self):
        self.profiles[1] = self.profiles[0]
        self.write_reports()
        with mock.patch.object(bundle.artifacts, "Registry") as registry:
            registry.return_value.alias.side_effect = self.alias
            plan = bundle.publish(self.root, WORKFLOW, "demo", "auth.json")
            registry.return_value.alias.assert_called_once()
            self.assertEqual(len(plan["images"]), 1)

    def test_shared_image_keeps_distinct_runtime_aliases_from_every_profile(self):
        self.profiles[1] = self.profiles[0]
        self.write_reports()
        path = self.report.parent / "bundle-image-build-plan.json"
        prepared = json.loads(path.read_text())
        runtime = f"{REPOSITORY}/nico:other-runtime-demo"
        prepared["profiles"][1]["images"][0]["publication_reference"] = runtime
        path.write_text(json.dumps(prepared))
        with mock.patch.object(bundle.artifacts, "Registry") as registry:
            registry.return_value.alias.side_effect = self.alias
            plan = bundle.publish(self.root, WORKFLOW, "demo", "auth.json")
        self.assertEqual({call.args[0]["reference"] for call in registry.return_value.alias.call_args_list},
                         {f"{REPOSITORY}/nico:source-one-demo", runtime})
        self.assertTrue(plan["complete"])
        self.assertEqual(len(plan["images"]), 1)
        self.assertTrue(all(profile["images"][0]["digest"] == DIGEST for profile in plan["profiles"]))

    def test_conflicting_runtime_aliases_fail_before_parallel_registry_writes(self):
        path = self.report.parent / "bundle-image-build-plan.json"
        prepared = json.loads(path.read_text())
        prepared["profiles"][0]["images"][0]["publication_reference"] = prepared["profiles"][1]["images"][0]["reference"]
        path.write_text(json.dumps(prepared))
        with mock.patch.object(bundle.artifacts, "Registry") as registry:
            with self.assertRaisesRegex(ValueError, "conflicting canonical"):
                bundle.publish(self.root, WORKFLOW, "demo", "auth.json")
            registry.assert_not_called()

    def test_parallel_aliases_are_bounded_ordered_and_aggregate_failures(self):
        first = dict(self.profiles[0]["images"][0])
        self.profiles[0]["images"] = [dict(first, key=f"image-{index}", reference=f"{REPOSITORY}/nico:source-{index}")
                                      for index in range(6)]
        self.profiles[1]["images"][0]["reference"] = f"{REPOSITORY}/nico:source-6"
        self.write_reports()
        for failures in (set(), {1, 4}):
            lock, started = threading.Lock(), threading.Barrier(4)
            counters = {"active": 0, "peak": 0, "calls": 0}

            def alias(entry):
                index = int(entry["canonical_reference"].rsplit("-", 1)[1])
                with lock:
                    counters["active"] += 1
                    counters["calls"] += 1
                    count = counters["calls"]
                    counters["peak"] = max(counters["peak"], counters["active"])
                try:
                    if count <= 4:
                        started.wait(timeout=5)
                    time.sleep(0.04 if index == 0 else 0.005)
                    if index in failures:
                        raise ValueError(f"image-{index} collision")
                    return self.alias(entry)
                finally:
                    with lock:
                        counters["active"] -= 1

            with self.subTest(failures=failures), mock.patch.object(bundle.artifacts, "Registry") as registry:
                registry.return_value.alias.side_effect = alias
                if failures:
                    with self.assertRaisesRegex(ValueError, "image-1 collision"):
                        bundle.publish(self.root, WORKFLOW, "demo", "auth.json")
                else:
                    bundle.publish(self.root, WORKFLOW, "demo", "auth.json")
            report = json.loads((self.report.parent / "bundle-images.json").read_text())
            self.assertEqual(counters, {"active": 0, "peak": 4, "calls": 7})
            self.assertEqual(report["complete"], not failures)
            self.assertEqual([entry["reference"] for entry in report["images"]],
                             [f"{REPOSITORY}/nico:source-{index}-demo" for index in range(7)])
            self.assertEqual(list(report.get("failures", {})),
                             [f"{REPOSITORY}/nico:source-{index}-demo" for index in sorted(failures)])
            for index, entry in enumerate(report["images"]):
                self.assertEqual("digest" in entry, index not in failures)

    def test_inventory_or_failed_publication_never_mutates_registry(self):
        for change in ({"complete": False}, {"planned": True}, {"failures": {"nico": "failed"}},
                       {"workflow": "images-publish"}):
            with self.subTest(change=change):
                self.report.write_text(json.dumps(dict(self.aggregate, **change)))
                with mock.patch.object(bundle.artifacts, "Registry") as registry:
                    with self.assertRaises(ValueError):
                        bundle.publish(self.root, WORKFLOW, "demo", "auth.json")
                    registry.assert_not_called()

    def test_invalid_profile_or_image_fails_before_registry_mutation(self):
        image = self.profiles[1]["images"][0]
        for reference in ("evil.example/team/nico:source", f"{REPOSITORY}/nested/nico:source",
                          f"{REPOSITORY}/nico:" + "a" * 129):
            image["reference"] = reference
            self.write_reports()
            with mock.patch.object(bundle.artifacts, "Registry") as registry:
                with self.assertRaises(ValueError):
                    bundle.publish(self.root, WORKFLOW, "demo", "auth.json")
                registry.assert_not_called()
        image.update(reference=f"{REPOSITORY}/nico:source", status="planned")
        self.write_reports()
        with self.assertRaisesRegex(ValueError, "verified available"):
            bundle.inventory(self.root, WORKFLOW, "demo")

    def test_failed_alias_does_not_leave_complete_bundle_report(self):
        with mock.patch.object(bundle.artifacts, "Registry") as registry:
            registry.return_value.alias.side_effect = ValueError("collision")
            with self.assertRaisesRegex(ValueError, "collision"):
                bundle.publish(self.root, WORKFLOW, "demo", "auth.json")
        plan = json.loads((self.root / "reports/bundle-images.json").read_text())
        self.assertFalse(plan["complete"])

    def test_preflight_uses_inventory_without_mutating_workspace_or_registry(self):
        original = self.path.read_text()
        def run(arguments, **kwargs):
            config = yaml.safe_load((self.root / "bundle-image-inventory.yaml").read_text())
            self.assertTrue(all(step["config"]["inventory_only"] for step in config["workflows"][WORKFLOW]))
            output = Path(arguments[arguments.index("--report") + 1])
            output.write_text(json.dumps(dict(self.aggregate, complete=False, planned=True)))
            for index, profile in enumerate(self.profiles, 1):
                output.with_name(f"bundle-image-inventory-{index:02}.json").write_text(json.dumps(
                    dict(profile, complete=False, planned=True)))
        with mock.patch.object(bundle.subprocess, "run", side_effect=run), mock.patch.object(bundle.artifacts, "Registry") as registry:
            bundle.validate(self.root, WORKFLOW, "demo")
            registry.assert_not_called()
        self.assertEqual(original, self.path.read_text())

    def test_prepare_preserves_canonical_builds_and_plans_resolvable_bundle_aliases(self):
        ordinary = f"{REPOSITORY}/nico:source"
        derived = f"{REPOSITORY}/forge-dpu-agent:" + "a" * 40 + "-dpf-" + "b" * 64
        cni = f"{REPOSITORY}/nico-local-ovs-cni:0.0.1-inputs" + "c" * 64
        self.config["workflows"][WORKFLOW] = ["publish-dsx-images"]
        self.path.write_text(yaml.safe_dump(self.config))
        original_config = self.path.read_bytes()
        def run(arguments, **kwargs):
            selected = yaml.safe_load((self.root / arguments[arguments.index("--config") + 1]).read_text())
            registry = selected["workflows"][WORKFLOW][0]["config"].get("image_registry", {})
            images = []
            for key, reference in (("nico", ordinary), ("nico-dpf-forge-dpu-agent", derived), ("nico-dpf-ovs-cni", cni)):
                if registry:
                    tag = registry["images"][key]["tag"]
                    reference = reference.rsplit(":", 1)[0] + ":" + tag
                    if key == "nico-dpf-forge-dpu-agent":
                        reference += "-dpf-" + "b" * 64
                    elif key == "nico-dpf-ovs-cni":
                        reference += "-inputs" + "c" * 64
                images.append({"key": key, "reference": reference, "platform": "linux/arm64", "status": "planned"})
            output = Path(arguments[arguments.index("--report") + 1])
            output.write_text(json.dumps({"workflow": WORKFLOW, "planned": True, "profiles": [{"id": "one"}], "images": images}))
        with mock.patch.object(bundle.subprocess, "run", side_effect=run):
            plan = bundle.prepare(self.root, WORKFLOW, "demo")
        profile = plan["profiles"][0]
        self.assertEqual(profile["images"][0]["publication_reference"], ordinary + "-demo")
        self.assertEqual(profile["images"][1]["reference"], derived + "-demo")
        self.assertEqual(profile["images"][1]["publication_reference"],
                         f"{REPOSITORY}/forge-dpu-agent:" + "a" * 40 + "-demo-dpf-" + "b" * 64)
        self.assertEqual(profile["image_registry"]["images"]["nico-dpf-forge-dpu-agent"]["tag"], "a" * 40 + "-demo")
        self.assertEqual(profile["image_registry"]["images"]["nico-dpf-ovs-cni"]["tag"], "0.0.1-demo")
        self.assertEqual(profile["images"][2]["publication_reference"], f"{REPOSITORY}/nico-local-ovs-cni:0.0.1-demo-inputs" + "c" * 64)
        self.assertEqual(self.path.read_bytes(), original_config)
        self.assertEqual([image["canonical_reference"] for image in profile["images"]], [ordinary, derived, cni])

    def test_full_oci_bundle_tags_prepare_and_publish_all_image_kinds(self):
        self.config["workflows"][WORKFLOW] = ["publish-dsx-images"]

        def run(arguments, **kwargs):
            selected = yaml.safe_load((self.root / arguments[arguments.index("--config") + 1]).read_text())
            registry = selected["workflows"][WORKFLOW][0]["config"].get("image_registry", {})
            images = []
            for key, reference in originals.items():
                if registry:
                    tag = registry["images"][key]["tag"]
                    reference = reference.rsplit(":", 1)[0] + ":" + tag
                    reference += suffixes.get(key, "")
                images.append({"key": key, "reference": reference, "platform": "linux/" + architecture, "status": "planned"})
            output = Path(arguments[arguments.index("--report") + 1])
            output.write_text(json.dumps({"workflow": WORKFLOW, "planned": True, "profiles": [{"id": "one"}], "images": images}))

        cases = [(architecture, tag) for architecture in ("arm64", "amd64")
                 for tag in ("gg-test-1.0.0", "1.0.0", "Release_1", "foo..01.", "Release_" + "a" * 120)]
        for architecture, tag in cases:
            with self.subTest(architecture=architecture, tag=tag):
                # ARM keeps plain tags for three services; AMD gives all five
                # services source-derived DPF suffixes.
                suffixes = {key: "-dpf-" + ("a" if architecture == "arm64" else "b") * 64
                            for key in DPF_SERVICES if architecture == "amd64" or
                            key in ("nico-dpf-forge-dpu-agent", "nico-dpf-forge-dhcp-server")}
                suffixes["nico-dpf-ovs-cni"] = "-inputs" + "c" * 64
                originals = {"nico": f"{REPOSITORY}/nico:" + "a" * 40,
                             "ordinary": f"{REPOSITORY}/ordinary:" + "v" * 128,
                             "nico-dpf-ovs-cni": f"{REPOSITORY}/nico-local-ovs-cni:0.0.1" + suffixes["nico-dpf-ovs-cni"]}
                originals.update({key: REPOSITORY + "/" + key + ":" + "a" * 40 + suffixes.get(key, "")
                                  for key in DPF_SERVICES})
                self.path.write_text(yaml.safe_dump(self.config))
                (self.report.parent / "source.json").write_text(json.dumps({
                    "workflow": WORKFLOW, "bundle_tag": tag, "publisher_commit": "a" * 40}))
                with mock.patch.object(bundle.subprocess, "run", side_effect=run):
                    prepared = bundle.prepare(self.root, WORKFLOW, tag)
                self.assertEqual(yaml.safe_load(self.path.read_text()), self.config)
                profile = prepared["profiles"][0]
                for image in profile["images"]:
                    self.assertEqual(image["original_reference"], originals[image["key"]])
                    self.assertEqual(image["canonical_reference"], originals[image["key"]])
                    self.assertRegex(image["reference"].rsplit(":", 1)[1], bundle.IMAGE_TAG)
                    publication_tag = image["publication_reference"].rsplit(":", 1)[1]
                    self.assertRegex(publication_tag, bundle.IMAGE_TAG)
                    raw = profile["image_registry"]["images"][image["key"]]["tag"]
                    if suffix := suffixes.get(image["key"]):
                        self.assertTrue(publication_tag.endswith(suffix))
                        self.assertEqual(publication_tag, raw + suffix)
                        self.assertNotIn("-dpf-", raw)
                        self.assertNotIn("-inputs", raw)
                        self.assertLessEqual(len(raw), 57 if image["key"] == "nico-dpf-ovs-cni" else 52)
                    else:
                        self.assertEqual(publication_tag, raw)
                    if image["key"] == "nico":
                        self.assertRegex(image["canonical_reference"].rsplit(":", 1)[1] + "-amd64", bundle.IMAGE_TAG)
                completed = json.loads((self.report.parent / "bundle-image-prepared.json").read_text())
                completed.update(complete=True, planned=False)
                for image in completed["images"]:
                    image["status"] = "available"
                    image["reference"] = originals[image["key"]]
                self.report.write_text(json.dumps(completed))
                with mock.patch.object(bundle.artifacts, "Registry") as registry:
                    registry.return_value.alias.side_effect = self.alias
                    published = bundle.publish(self.root, WORKFLOW, tag, "auth.json")
                    aliases = [call.args[0] for call in registry.return_value.alias.call_args_list]
                    self.assertEqual(len(aliases), len(originals) + len(suffixes))
                    self.assertEqual({entry["canonical_reference"] for entry in aliases}, set(originals.values()))
                    self.assertEqual({entry["reference"] for entry in aliases},
                                     {image[field] for image in profile["images"] for field in ("reference", "publication_reference")})
                    self.assertTrue(all(entry["expected_digest"] == DIGEST for entry in aliases if "expected_digest" in entry))
                self.assertTrue(published["complete"])
                self.assertEqual(published["bundle_tag"], tag)
                self.assertEqual(len(published["images"]), len(originals))
                self.assertEqual([image["reference"] for image in published["images"]],
                                 [image["reference"] for image in prepared["images"]])

    def test_changed_canonical_or_incomplete_profile_never_creates_aliases(self):
        for change in ({"reference": f"{REPOSITORY}/nico:unexpected"}, {"status": "planned"}):
            self.write_reports()
            changed = dict(self.profiles[0])
            changed["images"] = [dict(changed["images"][0], **change)]
            self.report.with_name("image-publication-01.json").write_text(json.dumps(changed))
            with self.subTest(change=change), mock.patch.object(bundle.artifacts, "Registry") as registry:
                with self.assertRaises(ValueError):
                    bundle.publish(self.root, WORKFLOW, "demo", "auth.json")
                registry.assert_not_called()

    def test_runtime_alias_must_match_the_exact_bundle_digest(self):
        path = self.report.parent / "bundle-image-build-plan.json"
        prepared = json.loads(path.read_text())
        prepared["profiles"][0]["images"][0]["publication_reference"] = f"{REPOSITORY}/nico:runtime-demo"
        path.write_text(json.dumps(prepared))
        def alias(entry):
            if entry["reference"].endswith("runtime-demo"):
                self.assertEqual(entry["expected_digest"], DIGEST)
                return dict(self.alias(entry), digest="sha256:" + "b" * 64)
            return self.alias(entry)
        with mock.patch.object(bundle.artifacts, "Registry") as registry:
            registry.return_value.alias.side_effect = alias
            with self.assertRaisesRegex(ValueError, "runtime alias differs"):
                bundle.publish(self.root, WORKFLOW, "demo", "auth.json")
        self.assertFalse(json.loads((self.report.parent / "bundle-images.json").read_text())["complete"])

    def test_prepare_rejects_missing_or_extra_profiles_before_changing_workspace(self):
        original = self.path.read_text()
        for count in (1, 3):
            def run(arguments, **kwargs):
                output = Path(arguments[arguments.index("--report") + 1])
                report = dict(self.profiles[0], planned=True, complete=False, workflow=WORKFLOW,
                              profiles=[{"id": str(index)} for index in range(count)])
                output.write_text(json.dumps(report))
                for index in range(1, count + 1):
                    output.with_name(f"bundle-image-inventory-{index:02}.json").write_text(json.dumps(report))
            with self.subTest(count=count), mock.patch.object(bundle.subprocess, "run", side_effect=run) as execute:
                with self.assertRaisesRegex(ValueError, "profile count differs"):
                    bundle.prepare(self.root, WORKFLOW, "demo")
                execute.assert_called_once()
                self.assertEqual(original, self.path.read_text())


if __name__ == "__main__":
    unittest.main()
