# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
import yaml

ROOT = Path(__file__).resolve().parents[3]
spec = importlib.util.spec_from_file_location("bundle", ROOT / "ci/dsx-publication/prepare-bundle.py")
bundle = importlib.util.module_from_spec(spec)
spec.loader.exec_module(bundle)


class BundleTest(unittest.TestCase):
    def test_bundle_pin_paths_and_both_builds(self):
        with tempfile.TemporaryDirectory() as tmp:
            run = Path(tmp).resolve()
            nico = {"repository": "https://example.invalid/nico.git", "revision": "a" * 40}
            (run / "dante.yaml").write_text(yaml.safe_dump({"tasks": {"publish-dsx-images": {"sources": {"nico": nico}}}}))
            self.assertEqual(bundle.prepare(ROOT, run, "nvcr.io/test/team", "ci-builder"), nico)
            config = yaml.safe_load((run / "bundle.yaml").read_text())
            self.assertEqual(config["workflows"]["build-bundle"], ["build-dpf", "build-nico-vm-images", "build-nico-vm-runtime", "publish-nico-vm-images"])
            tasks = config["tasks"]
            self.assertEqual(tasks["build-dpf"]["source_revision"], nico["revision"])
            self.assertEqual(tasks["build-nico-vm-images"]["image_tag"], nico["revision"])
            self.assertEqual(tasks["build-nico-vm-images"]["vm_binary_path"], str(run / "bin/vm"))
            self.assertEqual(tasks["build-dpf"]["source_path"], tasks["build-nico-vm-images"]["source_path"])
            self.assertEqual(tasks["build-dpf"]["tag"], "v1")
            self.assertTrue(all(i["destination"].startswith("nvcr.io/test/team/") for i in tasks["publish-nico-vm-images"]["images"]))
            self.assertEqual(config["global"]["block_on_exit"], "always")
            self.assertTrue(config["global"]["visualizer"]["enabled"])

    def test_action_selects_bundle_capable_source(self):
        workflow = yaml.safe_load((ROOT / ".github/workflows/dante-dsx-bundle.yml").read_text())
        dispatch = workflow.get("on", workflow.get(True))["workflow_dispatch"]
        self.assertEqual(dispatch["inputs"]["source_ref"]["default"], "main")
        self.assertNotIn("vm_accelerator", dispatch["inputs"])
        for architecture in ("arm64", "amd64"):
            job = workflow["jobs"]["vm-images-" + architecture]
            installs = [step.get("run", "") for step in job["steps"]]
            self.assertTrue(any("install-prerequisites.sh vm-images" in command for command in installs))
        self.assertIn("vm-images-arm64", workflow["jobs"]["vm-images-amd64"]["needs"])
        images = workflow["jobs"]["images"]
        self.assertEqual(set(images["strategy"]["matrix"]["architecture"]), {"amd64", "arm64"})
        publish = next(step for step in images["steps"] if "DSX_MULTIARCH" in step.get("env", {}))
        self.assertEqual(publish["env"]["DSX_IMAGE_GROUPS"], "${{ needs.prepare.outputs.image_groups }}")
        self.assertEqual(publish["env"]["DSX_BUILD_VM_IMAGES"], "false")

    def test_full_publication_probes_vm_builder_before_any_publication(self):
        script = (ROOT / "ci/dsx-publication/run-publication.sh").read_text()
        preflight = script[script.index("# Every full image publication"):
                           script.index('run_dir="$RUNNER_TEMP/')]
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "src/dante/scripts/build_dsx_bundle").mkdir(parents=True)
            (root / "src/dante/scripts/build_dsx_bundle/main.go").touch()
            (root / "build-nico-vm-bundle.sh").write_text(
                'preflight_nico_vm_images() { echo probed >> "$EVENTS"; echo tcg; return "$PROBE_STATUS"; }\n')
            events = root / "events"
            for mode, workflow, tag, probe_status, expected in (
                ("images", "images-publish-all", "bundle-1.0.3", 0, True),
                ("images", "images-publish-all", "", 0, True),
                ("images", "images-publish-all", "bundle-1.0.3", 1, True),
                ("images", "images-publish", "", 0, False),
                ("native", "images-publish-all", "", 0, False),
                ("vm-images", "images-publish-all", "bundle-1", 0, True),
            ):
                with self.subTest(mode=mode, workflow=workflow, tag=tag, probe_status=probe_status):
                    events.write_text("")
                    result = subprocess.run(["bash", "-c", 'set -euo pipefail\n' + preflight + '\necho continued'],
                                            capture_output=True, text=True, timeout=10,
                                            env=dict(os.environ, mode=mode, DSX_WORKFLOW=workflow,
                                                     DSX_BUNDLE_TAG=tag, source_dir=str(root), script_dir=str(root),
                                                     EVENTS=str(events), PROBE_STATUS=str(probe_status)))
                    self.assertEqual(result.returncode, probe_status if expected else 0, result.stderr)
                    self.assertEqual(events.read_text().splitlines(), ["probed"] if expected else [])
                    self.assertEqual("continued" in result.stdout, probe_status == 0)

    def test_full_vm_sequence_runs_for_tagged_and_untagged_publications(self):
        script = (ROOT / "ci/dsx-publication/run-publication.sh").read_text()
        standalone = script[script.index("# The same full build sequence") :]
        command = 'set -euo pipefail\nbuild_nico_vm_bundle() { printf "%s\\n" "$@"; }\n' + standalone
        for mode, workflow, tag, expected in (
            ("images", "images-publish-all", "", True),
            ("images", "images-publish-all", "bundle-1.0.3", True),
            ("images", "images-publish", "", False),
            ("native", "images-publish-all", "", False),
            ("vm-images", "images-publish-all", "bundle-1", True),
        ):
            with self.subTest(mode=mode, workflow=workflow, tag=tag):
                result = subprocess.run(["bash", "-c", command], capture_output=True, text=True, timeout=10,
                                        env=dict(os.environ, mode=mode, DSX_WORKFLOW=workflow, DSX_BUNDLE_TAG=tag,
                                                 source_dir="/source", run_dir="/run", DSX_REPOSITORY="nvcr.io/test/team",
                                                 builder="ci-builder", DSX_VM_ACCELERATOR="tcg", native_builder_image="sha256:" + "e" * 64))
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(result.stdout.splitlines(),
                                 ["/source", "/run", "nvcr.io/test/team", "ci-builder", "tcg", tag, "sha256:" + "e" * 64] if expected else [])

    def test_tagged_vm_build_consumes_matching_published_containers_and_publishes_all_six(self):
        with tempfile.TemporaryDirectory() as tmp:
            run = Path(tmp).resolve()
            (run / "reports").mkdir()
            nico = {"repository": "https://example.invalid/nico.git", "revision": "a" * 40}
            (run / "dante.yaml").write_text(yaml.safe_dump({"tasks": {"publish-dsx-images": {"sources": {"nico": nico}}}}))
            (run / "reports/source.json").write_text(json.dumps({"publisher_commit": "b" * 40}))
            selected = {key: {"path": key, "tag": "source-bundle.1"} for key in ("nico-dpf-bmc-mock", "nico-dpf-pxe-builder", "nico-dpf-build-artifacts", "nico")}
            report = {"complete": True, "publisher_commit": "b" * 40, "repository": "nvcr.io/test/team",
                      "bundle_tag": "bundle.1", "profiles": [{"name": "base", "source_revisions": {"nico": "a" * 40},
                      "image_registry": {"repository": "nvcr.io/test/team", "images": selected},
                      "images": [{"key": key, "digest": "sha256:" + "c" * 64} for key in selected]}]}
            report_path = run / "reports/bundle-images.json"
            report_path.write_text(json.dumps(report))
            native_image = "nvcr.io/test/team/native-builder@sha256:" + "e" * 64
            bundle.prepare(ROOT, run, "nvcr.io/test/team", "ci-builder", "bundle.1", "tcg", native_image)
            config = yaml.safe_load((run / "bundle.yaml").read_text())
            tasks = config["tasks"]
            build = tasks["build-nico-vm-images"]
            self.assertEqual(build["accelerator"], "tcg")
            self.assertEqual(build["image_builder"], "native")
            self.assertEqual(build["native_builder_image"], native_image)
            self.assertTrue(build["artifact_cache"])
            self.assertFalse(build["setup_daemon"])
            self.assertFalse(build["rebuild"])
            self.assertTrue(tasks["build-nico-vm-runtime"]["artifact_cache"])
            self.assertTrue(config["global"]["image_registry"]["artifact_publish"])
            self.assertEqual(config["global"]["image_registry"]["images"], selected)
            images = tasks["publish-nico-vm-images"]["images"]
            self.assertEqual(len(images), 6)
            self.assertEqual({item["destination"].rsplit("/", 1)[1] for item in images},
                             {"nico-vm-" + name + ":v2-arm64-bundle.1" for name in
                              ("host-blank", "host-os", "dpu-target", "dpu-os", "fabric", "bmc-arm64")})
            self.assertIn("nico-local/bmc-aarch64", {item["image"] for item in images})
            # Reports retain all source pins even for RMS-only profiles; the
            # first publication profile disambiguates an older nameless report.
            report["profiles"][0].pop("name")
            report["profiles"][0]["id"] = "publication-01"
            report["profiles"].append({"id": "publication-03", "source_revisions": {"nico": "a" * 40}})
            report_path.write_text(json.dumps(report))
            bundle.prepare(ROOT, run, "nvcr.io/test/team", "ci-builder", "bundle.1")
            # CNI has an input suffix and was already aliased by container
            # publication. Runtime preparation must recover its raw canonical
            # selector instead of appending the bundle suffix twice.
            report["profiles"][0]["image_registry"]["images"]["nico-dpf-ovs-cni"] = {
                "path": "nico-local-ovs-cni", "tag": "0.0.1-bundle.1"}
            report["profiles"][0]["images"].append({"key": "nico-dpf-ovs-cni", "digest": "sha256:" + "c" * 64,
                "canonical_reference": "nvcr.io/test/team/nico-local-ovs-cni:0.0.1-inputs" + "e" * 64})
            report_path.write_text(json.dumps(report))
            bundle.prepare(ROOT, run, "nvcr.io/test/team", "ci-builder", "bundle.1")
            registry = yaml.safe_load((run / "bundle.yaml").read_text())["global"]["image_registry"]
            self.assertEqual(registry["images"]["nico-dpf-ovs-cni"]["tag"], "0.0.1")
            report["profiles"][0]["source_revisions"]["nico"] = "d" * 40
            report_path.write_text(json.dumps(report))
            with self.assertRaisesRegex(ValueError, "matching their pinned NICo source"):
                bundle.prepare(ROOT, run, "nvcr.io/test/team", "ci-builder", "bundle.1")
