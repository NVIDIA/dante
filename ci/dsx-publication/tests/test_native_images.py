# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Guard native cross-job handoff, immutable tags, and strict registry misses."""

import copy
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest import mock

import yaml


SCRIPTS = Path(__file__).resolve().parents[1]


def load(name, filename):
    spec = importlib.util.spec_from_file_location(name, SCRIPTS / filename)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


native = load("native_images", "native-images.py")
cache = native.CACHE
REPO = "nvcr.io/example/team"
REVISION = "a" * 40
SOURCE = {"Repository": "https://github.com/NVIDIA/infra-controller.git", "Revision": REVISION}
DIGEST = "sha256:" + "b" * 64


def inventory_result(revision=REVISION):
    images = []
    for key, name, suffix, platform in (
            ("nico", "nico", "", ""),
            ("nico-buildcontainer-amd64", "nico-buildcontainer", "-amd64", "linux/amd64"),
            ("nico-runtime-container-amd64", "nico-runtime-container", "-amd64", "linux/amd64")):
        images.append({"key": key, "group": "nico", "reference": f"{REPO}/{name}:{revision}{suffix}",
                       "platform": platform, "source": dict(SOURCE, Revision=revision)})
    return {"planned": True, "images": images}


def metadata():
    return {"version": 1, "complete": True, "workflow": "images-publish-all", "repository": REPO,
            "publisher_commit": "c" * 40, "images": [{
                "local_tag": f"{cache.STAGING}/nico:{REVISION}-amd64",
                "source": f"{REPO}/nico@{DIGEST}", "platform": "linux/amd64",
                "key": "nico", "source_revision": REVISION}]}


class NativeSelectionTests(unittest.TestCase):
    def test_uses_real_json_source_fields_and_inventory_overrides(self):
        result = inventory_result()
        result["images"][0]["reference"] = f"{REPO}/custom-nico:release"
        profile = native.select_profile(result, {"nico_tag": "upstream"})
        core = profile["images"][-1]
        self.assertEqual(core["destination"], f"{REPO}/custom-nico:release-amd64")
        self.assertEqual(core["local_tag"], f"{cache.STAGING}/nico:upstream-amd64")
        self.assertEqual(profile["revision"], REVISION)
        self.assertEqual(profile["repository"], SOURCE["Repository"])

    def test_scope_and_incomplete_inventory(self):
        self.assertIsNone(native.select_profile({"planned": True, "images": []}, {}))
        self.assertIsNone(native.select_profile(inventory_result(), {"nico_target": "images"}))
        with self.assertRaisesRegex(ValueError, "matching inventory"):
            native.select_profile({"planned": True, "images": inventory_result()["images"][:1]}, {})
        with self.assertRaisesRegex(RuntimeError, "incomplete"):
            native.select_profile({"planned": True, "failures": {"nico": "failed"}}, {})

    def test_bundle_destination_preserves_upstream_local_build_tags(self):
        result = inventory_result()
        for image in result["images"]:
            image["reference"] += "-release-test"
        profile = native.select_profile(result, {})
        for image in profile["images"]:
            self.assertEqual(image["local_tag"].rsplit(":", 1)[1], REVISION + "-amd64")
            self.assertIn("-release-test", image["destination"])
        self.assertEqual(profile["images"][-1]["final"], f"{REPO}/nico:{REVISION}-release-test")

    def test_inventory_runs_only_selected_profiles_without_building(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            config = {"tasks": {"publish-dsx-images": {"nico_target": "images-all"}},
                      "workflows": {"images-publish-ci-nico": [
                          {"name": "publish-dsx-images", "config": {"sources": {"nico": {"revision": "d" * 40}}}}],
                          "images-publish-all": ["publish-dsx-images"]}}
            (root / "dante.yaml").write_text(yaml.safe_dump(config))
            def publish(args, **kwargs):
                workspace = yaml.safe_load((root / "native-inventory.yaml").read_text())
                selected = workspace["workflows"]["images-publish-ci-nico"]
                self.assertTrue(selected[0]["config"]["inventory_only"])
                self.assertEqual(args[args.index("--workflow") + 1], "images-publish-ci-nico")
                output = root / "reports/native-inventory.json"
                output.parent.mkdir()
                output.write_text(json.dumps(inventory_result("d" * 40)))
                return subprocess.CompletedProcess(args, 0)
            with mock.patch.object(native.subprocess, "run", side_effect=publish) as run:
                profiles = native.inventory(root, "images-publish-ci-nico")
            self.assertEqual(len(profiles), 1)
            self.assertEqual(profiles[0]["revision"], "d" * 40)
            run.assert_called_once()

    def test_final_manifest_hit_avoids_auxiliary_lookup(self):
        registry = mock.Mock()
        registry.pin.return_value = f"{REPO}/nico@{DIGEST}"
        image = native.select_profile(inventory_result(), {})["images"][-1]
        self.assertEqual(native.resolve_existing(registry, image), registry.pin.return_value)
        registry.pin.assert_called_once_with(image["final"], multi=True)

    def test_auxiliary_core_destination_is_never_the_final_tag(self):
        profile = native.select_profile(inventory_result(), {})
        for image in profile["images"]:
            if image["key"] == "nico":
                self.assertNotEqual(image["destination"], image["final"])
                self.assertTrue(image["destination"].endswith("-amd64"))
        profile["images"][0]["destination"] = "nvcr.io/other/team/nico:tag"
        with self.assertRaisesRegex(ValueError, "selected repository"):
            native.validate_destinations([profile], REPO)


class WrapperTests(unittest.TestCase):
    def test_bundle_handoff_cannot_be_reused_for_a_different_selection(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "native.json"
            data = dict(metadata(), bundle_tag="release-test")
            path.write_text(json.dumps(data))
            cache.load_metadata(path, bundle_tag="release-test")
            for expected in ("", "other-release"):
                with self.assertRaisesRegex(ValueError, "wrong bundle_tag"):
                    cache.load_metadata(path, bundle_tag=expected)
            with mock.patch.dict(os.environ, {"DSX_BUNDLE_TAG": "other-release"}):
                with self.assertRaisesRegex(ValueError, "wrong bundle_tag"):
                    cache.main(["--validate", str(path), "c" * 40, "images-publish-all", REPO])
            path.write_text(json.dumps(metadata()))
            cache.load_metadata(path, bundle_tag="")

    def test_exact_amd64_push_only(self):
        tag = metadata()["images"][0]["local_tag"]
        good = ["buildx", "build", "--platform", "linux/amd64", "--push", "--tag", tag, "."]
        self.assertEqual(cache.build_selection(good), tag)
        self.assertEqual(cache.build_selection(["buildx", "build", "--push", "--platform=linux/amd64", "--tag=" + tag, "."]), tag)
        for args in (good + ["--tag", "another:tag"], good + ["--load"], good + ["--target=other"],
                     good + ["--platform", "linux/amd64"], ["manifest", "inspect", tag],
                     [arg.replace("linux/amd64", "linux/arm64") for arg in good],
                     [arg.replace("linux/amd64", "linux/amd64,linux/arm64") for arg in good]):
            self.assertIsNone(cache.build_selection(args), args)

    def test_metadata_rejects_incomplete_wrong_source_and_conflicts(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "native.json"
            data = metadata()
            path.write_text(json.dumps(data))
            _, mappings = cache.load_metadata(path, "c" * 40, "images-publish-all", REPO)
            self.assertEqual(len(mappings), 1)
            for change in ({"complete": False}, {"publisher_commit": "d" * 40},
                           {"workflow": "images-publish"}, {"repository": "nvcr.io/other/team"}):
                path.write_text(json.dumps(dict(data, **change)))
                with self.assertRaises(ValueError):
                    cache.load_metadata(path, "c" * 40, "images-publish-all", REPO)
            for field, value in (("local_tag", "evil.example/ns/nico:tag-amd64"),
                                 ("source", f"nvcr.io/other/team/nico@{DIGEST}"),
                                 ("platform", "linux/arm64")):
                invalid = copy.deepcopy(data)
                invalid["images"][0][field] = value
                path.write_text(json.dumps(invalid))
                with self.assertRaises(ValueError):
                    cache.load_metadata(path)
            invalid = copy.deepcopy(data)
            invalid["images"].append(dict(invalid["images"][0], source=f"{REPO}/nico@sha256:" + "e" * 64))
            path.write_text(json.dumps(invalid))
            with self.assertRaisesRegex(ValueError, "different sources"):
                cache.load_metadata(path)

    def test_forwarding_preserves_arguments_and_native_restore_failure_is_fatal(self):
        args = ["buildx", "build", "--platform", "linux/arm64", "--push", "-t", "image:tag", "."]
        with mock.patch.dict(os.environ, {"DSX_REAL_DOCKER": "/usr/bin/docker"}), mock.patch.object(cache.os, "execv") as execute:
            cache.main(args)
            execute.assert_called_once_with("/usr/bin/docker", ["/usr/bin/docker", *args])
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "native.json"
            path.write_text(json.dumps(metadata()))
            env = {"DSX_REAL_DOCKER": "/usr/bin/docker", "DSX_NATIVE_IMAGES": str(path),
                   "DSX_NATIVE_AUTHFILE": "/scope/auth.json"}
            args = ["buildx", "build", "--platform", "linux/amd64", "--push", "-t", metadata()["images"][0]["local_tag"], "."]
            with mock.patch.dict(os.environ, env), mock.patch.object(cache, "Registry") as registry, mock.patch.object(cache.os, "execv") as execute:
                registry.return_value.restore.side_effect = RuntimeError("registry denied")
                with self.assertRaisesRegex(RuntimeError, "registry denied"):
                    cache.main(args)
                execute.assert_not_called()


class RegistryTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        auth = Path(self.temporary.name) / "config.json"
        auth.write_text("{}")
        self.registry = cache.Registry(auth)

    def test_only_confirmed_missing_allows_build(self):
        self.assertTrue(cache.confirmed_missing("manifest unknown"))
        self.assertTrue(cache.confirmed_missing("HTTP/1.1 404: manifest unknown"))
        for message in ("unauthorized: manifest unknown", "HTTP/1.1 403: manifest unknown",
                        "status code: 503; manifest unknown", "connection reset: manifest unknown", "404 Not Found"):
            self.assertFalse(cache.confirmed_missing(message), message)
        with mock.patch.object(cache.subprocess, "run", return_value=subprocess.CompletedProcess([], 1, b"", b"unauthorized: manifest unknown")):
            with self.assertRaisesRegex(RuntimeError, "Cannot inspect"):
                self.registry.pin(f"{REPO}/nico:tag")

    def test_multiarch_pin_and_wrong_platform_rejection(self):
        leaf = b'{"schemaVersion":2,"config":{}}'
        digest = "sha256:" + hashlib.sha256(leaf).hexdigest()
        manifest = {"manifests": [{"digest": digest, "platform": {"os": "linux", "architecture": "amd64"}},
                                  {"digest": "sha256:" + "d" * 64, "platform": {"os": "linux", "architecture": "arm64"}}]}
        with mock.patch.object(self.registry, "_inspect", side_effect=[json.dumps(manifest).encode(), b'{"os":"linux","architecture":"amd64"}']):
            self.assertEqual(self.registry.pin(f"{REPO}/nico:tag", multi=True), f"{REPO}/nico@{digest}")
        with mock.patch.object(self.registry, "_inspect", return_value=leaf):
            with self.assertRaisesRegex(RuntimeError, "multi-platform"):
                self.registry.pin(f"{REPO}/nico:tag", multi=True)
        with mock.patch.object(self.registry, "_inspect", side_effect=[leaf, b'{"os":"linux","architecture":"arm64"}']):
            with self.assertRaisesRegex(RuntimeError, "not linux/amd64"):
                self.registry.pin(f"{REPO}/nico:tag")

    def test_missing_only_publication_and_digest_verification(self):
        source, destination = f"{cache.STAGING}/nico:tag-amd64", f"{REPO}/nico:tag-amd64"
        pinned = f"{REPO}/nico@{DIGEST}"
        with mock.patch.object(self.registry, "pin", return_value=pinned), mock.patch.object(cache.subprocess, "run") as run:
            self.assertEqual(self.registry.publish_missing(source, destination), pinned)
            run.assert_not_called()
        with mock.patch.object(self.registry, "pin", side_effect=[None, f"{cache.STAGING}/nico@{DIGEST}", pinned]), mock.patch.object(cache.subprocess, "run") as run:
            self.assertEqual(self.registry.publish_missing(source, destination), pinned)
            args = run.call_args.args[0]
            self.assertIn("--preserve-digests", args)
            self.assertEqual(args[-1], "docker://" + destination)
        with mock.patch.object(self.registry, "pin", side_effect=[None, f"{cache.STAGING}/nico@{DIGEST}", f"{REPO}/nico@sha256:" + "f" * 64]), mock.patch.object(cache.subprocess, "run"):
            with self.assertRaisesRegex(RuntimeError, "digest verification"):
                self.registry.publish_missing(source, destination)


if __name__ == "__main__":
    unittest.main()
