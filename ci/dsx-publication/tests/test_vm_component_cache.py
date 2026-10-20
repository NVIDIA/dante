# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Complete VM cache reuse must be cheap, immutable and fail closed."""
import copy
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import yaml

SPEC = importlib.util.spec_from_file_location("vm_component_cache", Path(__file__).resolve().parents[1] / "vm-component-cache.py")
M = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(M)
REPO = "nvcr.io/example/team"
TAG = "bundle-1.0.3"
COMMIT = "c" * 40
REVISION = "b" * 40


def digest(number):
    return "sha256:" + format(number, "064x")


def inputs():
    return {"schema": M.SCHEMA, "publisher_commit": COMMIT, "repository": REPO,
            "source": {"repository": "git@example.invalid:nico.git", "revision": REVISION},
            "cloud": {version: {"ubuntu_image_checksum": "file:https://cloud-images.ubuntu.com/" + version + "/SHA256SUMS",
                                 "ubuntu_image_url": "https://cloud-images.ubuntu.com/" + version + "/image.img",
                                 "image_sha256": format(index + 2, "064x"),
                                 "manifest_sha256": format(index, "064x")} for index, version in enumerate(("24.04", "26.04"), 1)}}


def report(tag=TAG, architecture="arm64"):
    images, caches = [], []
    cloud_arguments = [{"name": "vm_cache_remote_input_" + str(index),
                        "hash": "sha256:" + M.sha((entry["ubuntu_image_checksum"][5:] + "\nsha256:" + entry["manifest_sha256"]).encode())}
                       for index, entry in enumerate(inputs()["cloud"].values())]
    for index, (name, local) in enumerate(M.R.vm_image_names(architecture).items(), 1):
        key = format(index, "064x")
        provenance = {"hash": digest(index), "manifest": {"schema": "vm.image.build-input/v1", "inputs": [], "arguments": cloud_arguments}}
        cache = {"name": local, "input_key": key, "vm_hash": digest(index + 20), "build_input": provenance,
                 "architecture": M.R.image_architecture(name, architecture),
                 "reference": REPO + "/vmctl-images:" + M.R.TAGS.image_tag("inputs-" + key, tag),
                 "canonical_reference": REPO + "/vmctl-images:inputs-" + key, "digest": digest(index + 30)}
        caches.append(cache)
        images.append({"name": name, "image": local, "input_key": key, "build_input": provenance,
                       "architecture": M.R.image_architecture(name, architecture), "vm_hash": cache["vm_hash"], "digest": digest(index + 10),
                       "reference": M.R.image_destination(REPO, name, tag, architecture),
                       "cache_reference": cache["reference"], "cache_digest": cache["digest"]})
    refs = {key: REPO + "/runtime:" + key + "-inputs" + "f" * width for key, width in M.R.RUNTIME_INPUTS.items()}
    runtime, selections = M.R.runtime_inventory(refs, REPO, tag, architecture)
    for index, entry in enumerate(runtime):
        entry["digest"] = digest(100 + index)
    content = format(200, "064x")
    runtime.append({"key": "nico-vm-runtime-payload", "kind": "directory", "platform": "linux/" + architecture, "input_key": content,
                    "digest": digest(201), "canonical_reference": REPO + "/nico-vm-runtime:inputs-" + content,
                    "reference": REPO + "/nico-vm-runtime:" + M.R.TAGS.image_tag("inputs-" + content, tag),
                    "files": {name: format(202, "064x") for name in M.B.RUNTIME_FILES}})
    return {"version": 1, "complete": True, "host_architecture": architecture, "publisher_commit": COMMIT, "repository": REPO, "bundle_tag": tag,
            "nico_source_revision": REVISION, "runtime_image_registry": selections,
            "vm_images": images, "vm_image_cache": caches, "vm_runtime": runtime}


class FakeRegistry:
    def __init__(self, value):
        self.value = value
        self.verified = []
        self.aliases = []
        self.saved = []
        self.missing = None
        self.error = None

    def read(self, reference):
        if self.error:
            raise self.error
        return self.value

    def verify_entry(self, entry):
        self.verified.append(entry)
        return entry.get("name", entry.get("key")) != self.missing

    def alias(self, entry):
        self.aliases.append(entry)
        return dict(entry, digest=entry["expected_digest"])

    def store(self, reference, value):
        self.saved.append((reference, value))


class HelperToolchainTests(unittest.TestCase):
    def test_actual_module_selection_tracks_backend_compiler_and_ambient_override(self):
        source = Path(__file__).resolve().parents[3]
        original = source / "src/dante/pkg/dsx/nico_vm/assets/reference"
        original_hashes = {str(path): M.R.VMCTL.file_digest(path) for path in original.rglob("go.*.txt")}
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            installations = {}
            for version in ("go1.25.12", "go1.26.0", "go1.26.7"):
                installation = root / version
                for name in ("bin/go", "pkg/tool/linux_arm64/compile", "pkg/tool/linux_arm64/link", "src/stdlib.go"):
                    path = installation / name
                    path.parent.mkdir(parents=True, exist_ok=True)
                    path.write_text(version + ":" + name)
                installations[version] = installation
            queries = []

            def query(*args, cwd=None, **kwargs):
                self.assertEqual(args[:2], ("env", "GOWORK=off"))
                self.assertNotIn("go", args[args.index("go") + 2:])
                self.assertEqual(args[args.index("go") + 1], "env")
                selectors = dict(value.split("=", 1) for value in args[2:args.index("go")])
                self.assertNotIn("GOTOOLCHAIN", selectors)
                content = (Path(cwd) / "go.mod").read_text()
                self.assertNotIn("github.com/nvidia-dev/vmctl", content)
                self.assertFalse(Path(cwd).is_relative_to(original))
                name = "." if "devices/" not in content else "devices/" + content.split("devices/", 1)[1].split()[0]
                self.assertEqual(selectors, {"GOOS": "linux", "GOARCH": "arm64", "CGO_ENABLED": "0" if name == "." else "1", "GOFLAGS": "-buildvcs=false"})
                ambient = os.environ["GOTOOLCHAIN"]
                version = ambient if ambient != "auto" else ("go1.26.7" if name == "." else "go1.26.0")
                installation = installations[version]
                queries.append((name, ambient, version))
                return json.dumps({"GOROOT": str(installation), "GOTOOLDIR": str(installation / "pkg/tool/linux_arm64"),
                                   "GOVERSION": version, "GOTOOLCHAIN": ambient, **selectors})

            with patch.object(M, "command", side_effect=query), patch.dict(os.environ, {"GOTOOLCHAIN": "auto"}):
                first = M.helper_go_fingerprints(source, {})
                self.assertIn((".", "auto", "go1.26.7"), queries)
                self.assertIn(("devices/mlx5", "auto", "go1.26.0"), queries)
                (installations["go1.26.0"] / "pkg/tool/linux_arm64/compile").write_text("different backend compiler")
                changed = M.helper_go_fingerprints(source, {})
                self.assertEqual(first["."], changed["."])
                self.assertNotEqual(first["devices/mlx5"], changed["devices/mlx5"])
                self.assertNotEqual(M.sha(M.encoded(first)), M.sha(M.encoded(changed)))
                with patch.dict(os.environ, {"GOTOOLCHAIN": "go1.26.7"}):
                    selected = M.helper_go_fingerprints(source, {})
                self.assertNotEqual(changed, selected)
                self.assertIn(("devices/mlx5", "go1.26.7", "go1.26.7"), queries)
            self.assertEqual(original_hashes, {str(path): M.R.VMCTL.file_digest(path) for path in original.rglob("go.*.txt")})
            self.assertNotIn(str(root), json.dumps(first))

    def test_helper_module_digest_mismatch_fails_before_toolchain_selection(self):
        with tempfile.TemporaryDirectory() as temporary:
            source = Path(temporary)
            reference = source / "src/dante/pkg/dsx/nico_vm/assets/reference"
            reference.mkdir(parents=True)
            (reference / "go.mod.txt").write_text("module changed\ngo 1.26.0\n")
            (reference / "manifest.json").write_text(json.dumps({"files": [
                {"path": "go.mod", "storage": "go.mod.txt", "sha256": "a" * 64}]}))
            with patch.object(M, "command", side_effect=AssertionError("unverified module selected a compiler")):
                with self.assertRaisesRegex(ValueError, "verified source inventory"):
                    M.helper_go_fingerprints(source, {})


class CloudSnapshotStoreTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        base = Path(temporary.name)
        self.source, self.root = base / "source", base / "run"
        self.state = self.root / "reports/vm-component-inputs.json"
        self.report_path = self.root / "reports/vm-images.json"
        (self.root / "bin").mkdir(parents=True)
        (self.root / "bin/vm").write_bytes(b"verified vmctl executable")
        M.R.write_json(self.root / "reports/source.json", {"publisher_commit": COMMIT, "bundle_tag": TAG})
        config = {"global": {"image_registry": {"repository": REPO, "artifact_publish": True}},
                  "tasks": {"build-nico-vm-images": {
                      "architecture": "amd64", "image_tag": REVISION, "image_builder": "native",
                      "native_builder_image": REPO + "/builder@" + digest(1), "working_directory": str(self.root / "build")},
                      "build-nico-vm-runtime": {"working_directory": str(self.root / "build")}},
                  "workflows": {"build-bundle": ["build-nico-vm-images", "build-nico-vm-runtime", "publish-nico-vm-images"]}}
        (self.root / "bundle.yaml").write_text(yaml.safe_dump(config))
        (self.root / "dante.yaml").write_text(yaml.safe_dump({
            "tasks": {"publish-dsx-images": {"sources": {"nico": inputs()["source"]}}}}))
        recipe = self.source / "src/dante/pkg/dsx/nico_vm/assets/reference/library/roots/ubuntu-26.04-amd64/build/Image.pkr.hcl"
        recipe.parent.mkdir(parents=True)
        cloud = inputs()["cloud"]["26.04"]
        recipe.write_text("".join('variable "' + name + '" { default = "' + cloud[name] + '" }\n'
                                  for name in ("ubuntu_image_url", "ubuntu_image_checksum")))
        profile = {"images": [{"key": key, "canonical_reference": REPO + "/" + key + ":v1",
                               "digest": digest(index), "platform": "linux/arm64" if key != "nico" else "linux/amd64"}
                              for index, key in enumerate(("nico", "nico-dpf-build-artifacts", "nico-dpf-ovs-cni"), 10)]}
        self.registry = FakeRegistry(None)
        self.patches = [
            patch.object(M, "command", side_effect=lambda *args, **kwargs: "" if "status" in args else COMMIT),
            patch.object(M.P, "published_profile", return_value=profile),
            patch.object(M, "toolchain", return_value={"go": "unchanged"}),
            patch.object(M, "Registry", return_value=self.registry),
            patch.dict(os.environ, {"DSX_ARM_IMAGES_REPORT": "verified-arm-images.json"}),
        ]
        for item in self.patches:
            item.start()
            self.addCleanup(item.stop)
        with patch.object(M, "checksum_body", return_value=b"a" * 64 + b" *image.img\n"):
            self.saved = M.input_identity(self.source, self.root, REPO, TAG)
        M.R.write_json(self.state, self.saved)
        self.report = report(architecture="amd64")
        arguments = [{"name": "vm_cache_remote_input_" + str(index),
                      "hash": "sha256:" + M.sha((entry["ubuntu_image_checksum"][5:] + "\nsha256:" + entry["manifest_sha256"]).encode())}
                     for index, entry in enumerate(self.saved["cloud"].values())]
        for entry in self.report["vm_image_cache"]:
            entry["build_input"]["manifest"]["arguments"] = copy.deepcopy(arguments)
        M.R.write_json(self.report_path, self.report)

    def store(self):
        # Saving completed outputs must not depend on a live release endpoint.
        with patch.object(M, "checksum_body", side_effect=AssertionError("store refetched mutable cloud inputs")):
            return M.run("store", self.source, self.root, REPO, TAG, "auth")

    def test_store_uses_proven_snapshot_when_release_advances_but_restore_checks_current_release(self):
        with patch.object(M, "checksum_body", return_value=b"b" * 64 + b" *image.img\n"):
            current = M.input_identity(self.source, self.root, REPO, TAG)
        self.assertNotEqual(self.saved["cloud"], current["cloud"])
        self.assertEqual(0, self.store())
        reference, value = self.registry.saved[0]
        self.assertEqual(self.saved, value["inputs"])
        self.assertEqual(REPO + "/dsx-vm-component:inputs-" + M.sha(M.encoded(self.saved)), reference)
        with patch.object(M, "checksum_body", return_value=b"b" * 64 + b" *image.img\n") as fetch:
            self.assertEqual(3, M.run("restore", self.source, self.root, REPO, TAG, "auth"))
            fetch.assert_called_once()
        self.assertEqual(current, json.loads(self.state.read_text()))

    def test_store_rejects_disks_that_do_not_prove_the_saved_cloud_snapshot(self):
        for entry in self.report["vm_image_cache"]:
            entry["build_input"]["manifest"]["arguments"][0]["hash"] = digest(999)
        M.R.write_json(self.report_path, self.report)
        with self.assertRaisesRegex(ValueError, "cloud checksum inputs"):
            self.store()
        self.assertEqual([], self.registry.saved)

    def test_store_rechecks_noncloud_inputs(self):
        (self.root / "bin/vm").write_bytes(b"changed vmctl executable")
        with self.assertRaisesRegex(ValueError, "changed while"):
            self.store()
        self.assertEqual([], self.registry.saved)

    def test_store_rejects_missing_malformed_or_recipe_mismatched_saved_inputs(self):
        missing = object()
        cases = [missing, None, [], {}, {"cloud": {}}, dict(self.saved, cloud=[])]
        for value in (None, [], {}, dict(self.saved["cloud"]["26.04"], manifest_sha256="invalid"),
                      dict(self.saved["cloud"]["26.04"], image_sha256=None),
                      dict(self.saved["cloud"]["26.04"], ubuntu_image_url="https://example.invalid/wrong.img"),
                      dict(self.saved["cloud"]["26.04"], unexpected="data")):
            cases.append(dict(self.saved, cloud={"26.04": value}))
        cases.append(dict(self.saved, cloud={"24.04": self.saved["cloud"]["26.04"]}))
        for index, value in enumerate(cases):
            with self.subTest(case=index):
                if value is missing:
                    self.state.unlink(missing_ok=True)
                else:
                    M.R.write_json(self.state, value)
                with self.assertRaisesRegex(ValueError, "Saved VM"):
                    self.store()
        self.state.write_text("{")
        with self.assertRaisesRegex(ValueError, "Saved VM"):
            self.store()
        self.assertEqual([], self.registry.saved)


class ComponentCacheTests(unittest.TestCase):
    def test_amd_component_retains_mixed_guest_architectures_and_cannot_restore_on_arm(self):
        native_inputs = dict(inputs(), host_architecture="amd64")
        data = M.cache_value(native_inputs, report(architecture="amd64"))
        projected = M.project(data["component"], "next.2")
        self.assertEqual(projected["host_architecture"], "amd64")
        self.assertEqual({entry["name"]: entry["architecture"] for entry in projected["vm_images"]},
                         {name: M.R.image_architecture(name, "amd64") for name in M.R.vm_image_names("amd64")})
        self.assertEqual(data["component"], M.canonical_report(projected))
        # Even an inconsistent cache envelope with the expected lookup key may
        # not smuggle the other host's component into its publication profile.
        wrong = M.cache_value(inputs(), report(architecture="amd64"))
        registry = FakeRegistry(wrong)
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            with patch.object(M, "input_identity", return_value=inputs()), patch.object(M, "Registry", return_value=registry):
                with self.assertRaisesRegex(ValueError, "different publisher inputs"):
                    M.run("restore", root, root, REPO, "next.2", "auth")
        self.assertEqual(registry.aliases, [])

    def test_canonical_report_and_complete_payload_are_tag_independent(self):
        first, second = report(), report("Release_" + "z" * 120)
        self.assertEqual(M.canonical_report(first), M.canonical_report(second))
        self.assertEqual(M.cache_value(inputs(), first), M.cache_value(inputs(), second))
        self.assertEqual(M.canonical_report(first), M.canonical_report(M.project(M.canonical_report(first), second["bundle_tag"])))
        self.assertNotIn(TAG, json.dumps(M.canonical_report(first)))

    def test_restore_retags_complete_component_without_build_or_layer_download(self):
        data = M.cache_value(inputs(), report())
        registry = FakeRegistry(data)
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            with patch.object(M, "input_identity", return_value=inputs()), patch.object(M, "Registry", return_value=registry), patch.object(M.subprocess, "run", side_effect=AssertionError("no build/download")):
                self.assertEqual(0, M.run("restore", root, root, REPO, "next.2", "auth"))
            result = json.loads((root / "reports/vm-images.json").read_text())
            self.assertEqual("next.2", result["bundle_tag"])
            self.assertEqual(16, len(registry.verified))
            self.assertEqual(19, len(registry.aliases))
            self.assertTrue(all("@sha256:" in entry["canonical_reference"] for entry in registry.aliases))
            M.validate_report(result)

    def test_absent_component_or_artifact_is_only_nonfatal_miss(self):
        for missing_component in (True, False):
            registry = FakeRegistry(None if missing_component else M.cache_value(inputs(), report()))
            registry.missing = "dpu-os"
            with tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary)
                with patch.object(M, "input_identity", return_value=inputs()), patch.object(M, "Registry", return_value=registry):
                    self.assertEqual(3, M.run("restore", root, root, REPO, "next", "auth"))
                self.assertEqual([], registry.aliases)
                self.assertFalse((root / "reports/vm-images.json").exists())

    def test_auth_network_and_malformed_cache_fail_without_complete_report(self):
        for mode in ("auth", "network", "empty", "incomplete", "source", "digest", "canonical", "cloud", "extra"):
            registry = FakeRegistry(M.cache_value(inputs(), report()))
            if mode in ("auth", "network"):
                registry.error = RuntimeError(mode)
            elif mode == "empty":
                registry.value = {}
            elif mode == "incomplete":
                registry.value["component"]["vm_images"].pop()
            elif mode == "source":
                registry.value["inputs"]["publisher_commit"] = "a" * 40
            elif mode == "digest":
                registry.value["component"]["vm_images"][0]["digest"] = "invalid"
            elif mode == "canonical":
                registry.value["component"]["vm_image_cache"][0]["canonical_reference"] = "evil.invalid/cache:wrong"
            elif mode == "cloud":
                registry.value["component"]["vm_image_cache"][0]["build_input"]["manifest"]["arguments"] = []
                for cache in registry.value["component"]["vm_image_cache"]:
                    cache["build_input"]["manifest"]["arguments"] = []
            else:
                registry.value["component"]["unreviewed"] = "data"
            with self.subTest(mode=mode), tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary)
                with patch.object(M, "input_identity", return_value=inputs()), patch.object(M, "Registry", return_value=registry):
                    with self.assertRaises((ValueError, RuntimeError, KeyError)):
                        M.run("restore", root, root, REPO, "next", "auth")
                self.assertEqual([], registry.aliases)
                self.assertFalse((root / "reports/vm-images.json").exists())

    def test_store_requires_same_inputs_and_actual_cloud_build_provenance(self):
        registry = FakeRegistry(None)
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            M.R.write_json(root / "reports/vm-component-inputs.json", inputs())
            M.R.write_json(root / "reports/vm-images.json", report())
            with patch.object(M, "input_identity", return_value=inputs()), patch.object(M, "Registry", return_value=registry):
                self.assertEqual(0, M.run("store", root, root, REPO, TAG, "auth"))
                changed = inputs()
                changed["cloud"]["24.04"]["manifest_sha256"] = "f" * 64
                M.R.write_json(root / "reports/vm-component-inputs.json", changed)
                with self.assertRaisesRegex(ValueError, "changed while"):
                    M.run("store", root, root, REPO, TAG, "auth")
        bad = report()
        for entry in bad["vm_image_cache"]:
            entry["build_input"]["manifest"].pop("arguments")
        with self.assertRaisesRegex(ValueError, "cloud checksum"):
            M.cache_value(inputs(), bad)
        self.assertEqual(1, len(registry.saved))

    def test_registry_store_never_overwrites_different_completed_content(self):
        registry = M.Registry("auth")
        value = M.cache_value(inputs(), report())
        with patch.object(registry, "read", return_value=value), patch.object(M.R.VMCTL.RETRY, "run") as run:
            registry.store(REPO + "/component:inputs-test", value)
            run.assert_not_called()
            changed = copy.deepcopy(value)
            changed["component"]["vm_images"][0]["vm_hash"] = digest(999)
            with self.assertRaisesRegex(ValueError, "different verified content"):
                registry.store(REPO + "/component:inputs-test", changed)
            run.assert_not_called()

    def test_small_config_checks_actual_vm_provenance_and_payload_layer_digest(self):
        registry = M.Registry("auth")
        entry = M.canonical_report(report())["vm_images"][0]
        config = {"architecture": "arm64", "os": "linux", "config": {"Labels": {
            "io.vm.image.schema": "vm.image/registry/v3", "io.vm.image.hash": entry["vm_hash"],
            "io.vm.image.build-input": json.dumps(entry["build_input"])}}}
        with patch.object(registry, "resolve", return_value=entry["digest"]), patch.object(registry, "manifest", return_value={"config": {}}), patch.object(registry, "blob_json", return_value=config):
            self.assertTrue(registry.verify_entry(entry))
            config["architecture"] = "amd64"
            with self.assertRaisesRegex(ValueError, "provenance"):
                registry.verify_entry(entry)
        with patch.object(registry, "resolve", return_value=digest(999)):
            with self.assertRaisesRegex(ValueError, "digest changed"):
                registry.verify_entry(entry)
        payload = next(entry for entry in M.canonical_report(report())["vm_runtime"] if entry["kind"] == "directory")
        with patch.object(registry, "resolve", return_value=payload["digest"]), patch.object(registry, "manifest", return_value={"layers": [{"mediaType": M.R.MEDIA_TYPE, "digest": "sha256:" + payload["input_key"]}]}), patch.object(registry, "blob_json", side_effect=AssertionError("never fetch payload bytes")):
            self.assertTrue(registry.verify_entry(payload))
            payload["input_key"] = "0" * 64
            with self.assertRaisesRegex(ValueError, "canonical content"):
                registry.verify_entry(payload)

    def test_vm_disk_machine_aliases_match_normalized_reports_but_not_other_architectures(self):
        registry = M.Registry("auth")
        aliases = {"arm64": "aarch64", "amd64": "x86_64"}
        for host_architecture in aliases:
            canonical = M.canonical_report(report(architecture=host_architecture))
            for entry in canonical["vm_images"] + canonical["vm_image_cache"]:
                architecture = entry["architecture"]
                with self.subTest(host=host_architecture, image=entry["name"], reference=entry["reference"]):
                    config = {"architecture": aliases[architecture], "os": "linux", "config": {"Labels": {
                        "io.vm.image.schema": "vm.image/registry/v3", "io.vm.image.hash": entry["vm_hash"],
                        "io.vm.image.build-input": json.dumps(entry["build_input"])}}}
                    with patch.object(registry, "resolve", return_value=entry["digest"]), \
                            patch.object(registry, "manifest", return_value={"config": {}}), \
                            patch.object(registry, "blob_json", return_value=config):
                        self.assertTrue(registry.verify_entry(entry))
                        config["architecture"] = architecture
                        self.assertTrue(registry.verify_entry(entry))
                        other = "amd64" if architecture == "arm64" else "arm64"
                        for invalid in (other, aliases[other], "arm", "AMD64", None):
                            config["architecture"] = invalid
                            with self.assertRaisesRegex(ValueError, "provenance"):
                                registry.verify_entry(entry)
                        config["architecture"] = aliases[architecture]
                        labels = config["config"]["Labels"]
                        for key, invalid in (("io.vm.image.hash", digest(999)),
                                             ("io.vm.image.build-input", json.dumps({"hash": digest(999)})),
                                             ("io.vm.image.schema", "vm.image/registry/v2")):
                            original = labels[key]
                            labels[key] = invalid
                            with self.assertRaisesRegex(ValueError, "provenance"):
                                registry.verify_entry(entry)
                            labels[key] = original

    def test_runtime_containers_still_require_exact_oci_architecture(self):
        registry = M.Registry("auth")
        for architecture, alias in (("arm64", "aarch64"), ("amd64", "x86_64")):
            entry = next(item for item in M.canonical_report(report(architecture=architecture))["vm_runtime"]
                         if item["kind"] == "container" and item["platform"] == "linux/" + architecture)
            for actual in (architecture, alias):
                with self.subTest(expected=architecture, actual=actual), \
                        patch.object(registry, "resolve", return_value=entry["digest"]), \
                        patch.object(registry, "manifest", return_value={}), \
                        patch.object(registry, "blob_json", side_effect=AssertionError("not a VM disk")), \
                        patch.object(M.R.VMCTL.RETRY, "run", return_value=subprocess.CompletedProcess(
                            [], 0, stdout=json.dumps({"os": "linux", "architecture": actual}).encode())):
                    if actual == architecture:
                        self.assertTrue(registry.verify_entry(entry))
                    else:
                        with self.assertRaisesRegex(ValueError, "declared platform"):
                            registry.verify_entry(entry)

    def test_json_blob_digest_size_limits_and_media_type(self):
        registry = M.Registry("auth")
        raw = b'{"schema": 1}'
        descriptor = {"digest": "sha256:" + M.sha(raw), "size": len(raw)}
        with patch.object(M.R.VMCTL.RETRY, "run", return_value=subprocess.CompletedProcess([], 0, stdout=raw)):
            self.assertEqual({"schema": 1}, registry.blob_json(REPO + "/cache@" + digest(1), descriptor))
            with self.assertRaises(ValueError):
                registry.blob_json(REPO + "/cache@" + digest(1), dict(descriptor, digest=digest(99)))
        with patch.object(M.R.VMCTL.RETRY, "run", side_effect=AssertionError("no oversized download")):
            with self.assertRaises(ValueError):
                registry.blob_json(REPO + "/cache@" + digest(1), dict(descriptor, size=M.MAX_JSON + 1))
        with patch.object(registry, "resolve", return_value=digest(1)), patch.object(registry, "manifest", return_value={"layers": [{"mediaType": "wrong"}]}):
            with self.assertRaisesRegex(ValueError, "unsupported artifact"):
                registry.read(REPO + "/cache:test")

    def test_existing_null_or_empty_json_is_never_a_confirmed_cache_miss(self):
        registry = M.Registry("auth")
        for value in (None, {}, [], False):
            with self.subTest(value=value), patch.object(registry, "resolve", return_value=digest(1)), patch.object(registry, "manifest", return_value={"layers": [{"mediaType": M.MEDIA}]}), patch.object(registry, "blob_json", return_value=value):
                with self.assertRaisesRegex(ValueError, "nonempty object"):
                    registry.read(REPO + "/cache:test")

    def test_lookup_inputs_ignore_run_paths_tags_and_cache_status(self):
        with tempfile.TemporaryDirectory() as temporary:
            base = Path(temporary).resolve()
            identities = []
            for index, tag in enumerate((TAG, "other.2")):
                root = base / str(index)
                (root / "reports").mkdir(parents=True)
                (root / "bin").mkdir()
                (root / "bin/vm").write_bytes(b"exact compiled vmctl")
                M.R.write_json(root / "reports/source.json", {"publisher_commit": COMMIT, "bundle_tag": tag})
                config = {"global": {"image_registry": {"repository": REPO, "artifact_publish": True, "images": {"nico": {"tag": tag}}}},
                          "tasks": {"build-nico-vm-images": {"image_tag": REVISION, "image_builder": "native", "native_builder_image": REPO + "/builder@" + digest(1), "working_directory": str(root / "build")}, "build-nico-vm-runtime": {"working_directory": str(root / "build")}},
                          "workflows": {"build-bundle": ["build-nico-vm-images", "build-nico-vm-runtime", "publish-nico-vm-images"]}}
                (root / "bundle.yaml").write_text(yaml.safe_dump(config))
                (root / "dante.yaml").write_text(yaml.safe_dump({"tasks": {"publish-dsx-images": {"sources": {"nico": inputs()["source"]}}}}))
                profile = {"images": [{"key": "nico", "canonical_reference": REPO + "/nico:v1", "digest": digest(5), "status": str(index), "reference": REPO + "/nico:" + tag}]}
                def git(*args, **kwargs):
                    return "" if "status" in args else COMMIT
                with patch.object(M, "command", side_effect=git), patch.object(M.P, "published_profile", return_value=profile), patch.object(M, "toolchain", return_value={"go": "identity"}), patch.object(M, "cloud_inputs", return_value=inputs()["cloud"]):
                    identities.append(M.input_identity(base, root, REPO, tag))
                    profile["images"][0]["digest"] = digest(6)
                    changed = M.input_identity(base, root, REPO, tag)
                    self.assertNotEqual(M.sha(M.encoded(identities[-1])), M.sha(M.encoded(changed)))
            self.assertEqual(identities[0], identities[1])

    def test_cloud_checksum_manifest_content_changes_lookup(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            for version in ("24.04", "26.04"):
                recipe = root / f"src/dante/pkg/dsx/nico_vm/assets/reference/library/roots/ubuntu-{version}-arm64/build/Image.pkr.hcl"
                recipe.parent.mkdir(parents=True)
                recipe.write_text('variable "ubuntu_image_url" { default = "https://cloud-images.ubuntu.com/image.img" }\nvariable "ubuntu_image_checksum" { default = "file:https://cloud-images.ubuntu.com/SHA256SUMS" }')
            with patch.object(M, "checksum_body", return_value=b"a" * 64 + b" *image.img\n"):
                first = M.cloud_inputs(root)
            with patch.object(M, "checksum_body", return_value=b"b" * 64 + b" *image.img\n"):
                self.assertNotEqual(first, M.cloud_inputs(root))
            with patch.object(M, "checksum_body", return_value=b"broken"):
                with self.assertRaisesRegex(ValueError, "exactly one"):
                    M.cloud_inputs(root)


if __name__ == "__main__":
    unittest.main()
