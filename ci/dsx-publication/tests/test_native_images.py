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
            ("nico-runtime-container-amd64", "nico-runtime-container", "-amd64", "linux/amd64"),
            ("machine-validation-runner", "machine-validation-runner", "", "linux/amd64"),
            ("machine-validation", "machine-validation", "", ""),
            ("boot-artifacts-x86_64", "boot-artifacts-x86_64", "", "")):
        images.append({"key": key, "group": "nico", "reference": f"{REPO}/{name}:{revision}{suffix}",
                       "platform": platform, "source": dict(SOURCE, Revision=revision)})
    return {"planned": True, "images": images}


def metadata():
    return {"version": 1, "complete": True, "workflow": "images-publish-all", "repository": REPO,
            "publisher_commit": "c" * 40, "images": [{
                "local_tag": f"{cache.STAGING}/nico:{REVISION}-amd64",
                "source": f"{REPO}/nico@{DIGEST}", "platform": "linux/amd64",
                "key": "nico", "source_revision": REVISION}]}


BOOT_RECIPE = ('ARG CONTAINER_RUNTIME_X86_64\nFROM $CONTAINER_RUNTIME_X86_64\nWORKDIR /\n'
               'COPY pxe/static/blobs/internal/ /\n'
               'CMD exec /bin/sh -c "trap : TERM INT; sleep 9999999999d & wait"\n')


def boot_metadata():
    data = metadata()
    for arch in ("amd64", "arm64"):
        data["images"].append({"local_tag": f"{cache.STAGING}/boot-artifacts-x86_64:{REVISION}-{arch}",
                               "source": f"{REPO}/boot-artifacts-x86_64@sha256:" + ("d" if arch == "amd64" else "e") * 64,
                               "platform": "linux/" + arch, "key": "boot-artifacts-x86_64", "source_revision": REVISION})
    return data


def pxe_args(root="/checkout"):
    return ["run", "--rm", "--privileged", "--volume", root + ":/code", "--volume",
            root + "/target/dante-pxe/cargo:/cargo", "--volume", root + "/target/dante-pxe/sccache:/sccache",
            "--workdir", "/code", "--env", "CARGO_HOME=/cargo", "--env", "SCCACHE_DIR=/sccache",
            "--env", "SA_ENABLEMENT=1", "--env", "PKG_VERSION=1.0.0", "--env", "VERSION=",
            "--env", "HOST_UID=1000", "--env", "HOST_GID=1000",
            f"{cache.STAGING}/nico-pxe-builder:{REVISION}", "sh", "-c", cache.PXE_COMMAND]


class NativeSelectionTests(unittest.TestCase):
    def test_native_scope_covers_runner_config_and_both_boot_packaging_platforms(self):
        images = native.select_profile(inventory_result(), {})["images"]
        self.assertEqual(len(images), 7)
        boots = [image for image in images if image["key"] == "boot-artifacts-x86_64"]
        self.assertEqual([image["architecture"] for image in boots], ["amd64", "arm64"])
        for image in boots:
            self.assertEqual(image["final"], f"{REPO}/boot-artifacts-x86_64:{REVISION}")
            self.assertEqual(image["destination"], image["final"] + "-" + image["architecture"])

    def test_uses_real_json_source_fields_and_inventory_overrides(self):
        result = inventory_result()
        result["images"][0]["reference"] = f"{REPO}/custom-nico:release"
        profile = native.select_profile(result, {"nico_tag": "upstream"})
        core = next(image for image in profile["images"] if image["key"] == "nico")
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
            suffix = "" if image["key"] == "machine-validation-runner" else "-" + image["architecture"]
            self.assertEqual(image["local_tag"].rsplit(":", 1)[1], REVISION + suffix)
            self.assertIn("-release-test", image["destination"])
        self.assertEqual(profile["images"][2]["final"], f"{REPO}/nico:{REVISION}-release-test")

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
        image = native.select_profile(inventory_result(), {})["images"][2]
        self.assertEqual(native.resolve_existing(registry, image), registry.pin.return_value)
        registry.pin.assert_called_once_with(image["final"], multi=True, architecture="amd64")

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
    def test_shared_cargo_mounts_preserve_exact_pxe_selection(self):
        env = {"DANTE_NICO_PXE_SOURCE": "/checkout", "DANTE_NICO_PXE_BUILDER": pxe_args()[-4],
               "DANTE_CARGO_CACHE_ROOT": "/persistent/cargo"}
        args = pxe_args()
        args[-4:-4] = ["--volume", "/persistent/cargo/registry:/cargo/registry",
                       "--volume", "/persistent/cargo/git:/cargo/git"]
        with mock.patch.dict(os.environ, env):
            self.assertEqual(cache.pxe_selection(args), f"{cache.STAGING}/boot-artifacts-x86_64:{REVISION}")
            changed = list(args)
            changed[-5] = "/unexpected:/cargo/git"
            self.assertIsNone(cache.pxe_selection(changed))
            self.assertIsNone(cache.pxe_selection(args[:-1] + ["another command"]))
        with mock.patch.dict(os.environ, {**env, "DANTE_CARGO_CACHE_ROOT": ""}):
            self.assertIsNone(cache.pxe_selection(args))

    def test_verified_boot_pair_skips_exact_pxe_and_later_packaging(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "native.json"
            path.write_text(json.dumps(boot_metadata()))
            env = {"DSX_REAL_DOCKER": "/usr/bin/docker", "DSX_NATIVE_IMAGES": str(path),
                   "DSX_NATIVE_AUTHFILE": "/scope/auth.json", "DANTE_NICO_PXE_SOURCE": "/checkout",
                   "DANTE_NICO_PXE_BUILDER": pxe_args()[-4], "DSX_BUNDLE_TAG": ""}
            with mock.patch.dict(os.environ, env), mock.patch.object(cache, "Registry") as registry, \
                    mock.patch.object(cache.subprocess, "check_output", return_value=REVISION + "\n"), \
                    mock.patch.object(cache.os, "execv") as execute:
                self.assertEqual(cache.main(pxe_args()), 0)
                self.assertEqual(registry.return_value.restore.call_count, 2)
                for image in boot_metadata()["images"][1:]:
                    arch = image["platform"].split("/")[1]
                    registry.return_value.restore.assert_any_call(image["source"], image["local_tag"], architecture=arch)
                    self.assertEqual(cache.main(["buildx", "build", "--platform", "linux/" + arch,
                                                "--push", "-t", image["local_tag"], "."]), 0)
                execute.assert_not_called()

    def test_old_metadata_and_other_cargo_tasks_do_not_skip_native_build(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "native.json"
            path.write_text(json.dumps(metadata()))
            env = {"DSX_REAL_DOCKER": "/usr/bin/docker", "DSX_NATIVE_IMAGES": str(path),
                   "DANTE_NICO_PXE_SOURCE": "/checkout", "DANTE_NICO_PXE_BUILDER": pxe_args()[-4]}
            with mock.patch.dict(os.environ, env), mock.patch.object(cache.os, "execv") as execute, \
                    mock.patch.object(cache, "Registry") as registry:
                cache.main(pxe_args())
                execute.assert_called_once_with("/usr/bin/docker", ["/usr/bin/docker", *pxe_args()])
                registry.assert_not_called()
                for change in ((-1, cache.PXE_COMMAND.replace("x86-host", "bfb")),
                               (4, "/different:/code"), (-4, "another:builder")):
                    args = pxe_args()
                    args[change[0]] = change[1]
                    self.assertIsNone(cache.pxe_selection(args))

    def test_partial_boot_cache_wrong_source_and_registry_failure_fail_closed(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "native.json"
            env = {"DSX_REAL_DOCKER": "/usr/bin/docker", "DSX_NATIVE_IMAGES": str(path),
                   "DSX_NATIVE_AUTHFILE": "/scope/auth.json", "DANTE_NICO_PXE_SOURCE": "/checkout",
                   "DANTE_NICO_PXE_BUILDER": pxe_args()[-4], "DSX_BUNDLE_TAG": ""}
            with mock.patch.dict(os.environ, env), mock.patch.object(cache.os, "execv") as execute, \
                    mock.patch.object(cache.subprocess, "check_output", return_value="f" * 40), \
                    mock.patch.object(cache, "Registry") as registry:
                data = boot_metadata()
                data["images"].pop()
                path.write_text(json.dumps(data))
                with self.assertRaisesRegex(ValueError, "both packaging"):
                    cache.main(pxe_args())
                path.write_text(json.dumps(boot_metadata()))
                with self.assertRaisesRegex(ValueError, "source checkout"):
                    cache.main(pxe_args())
                registry.assert_not_called()
                with mock.patch.object(cache.subprocess, "check_output", return_value=REVISION):
                    registry.return_value.restore.side_effect = RuntimeError("digest mismatch")
                    with self.assertRaisesRegex(RuntimeError, "digest mismatch"):
                        cache.main(pxe_args())
                execute.assert_not_called()

    def test_machine_validation_runner_load_uses_verified_native_image(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "native.json"
            profile = native.select_profile(inventory_result(), {})
            runner = next(image for image in profile["images"] if image["key"] == "machine-validation-runner")
            item = native.mapping(runner, f"{REPO}/machine-validation-runner@{DIGEST}", REVISION)
            path.write_text(json.dumps(dict(metadata(), images=[item])))
            env = {"DSX_REAL_DOCKER": "/usr/bin/docker", "DSX_NATIVE_IMAGES": str(path), "DSX_NATIVE_AUTHFILE": "/auth.json"}
            with mock.patch.dict(os.environ, env), mock.patch.object(cache, "Registry") as registry, \
                    mock.patch.object(cache.os, "execv") as execute:
                cache.main(["buildx", "build", "--platform=linux/amd64", "--load", "-t", runner["local_tag"], "."])
                registry.return_value.restore.assert_called_once_with(item["source"], item["local_tag"], load=True)
                execute.assert_not_called()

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
                        "status code: 503; manifest unknown", "503 Service Unavailable; manifest unknown",
                        "unexpected EOF; manifest unknown", "context canceled; manifest unknown",
                        "connection reset: manifest unknown", "404 Not Found"):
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
        with mock.patch.object(self.registry, "pin", return_value=pinned), mock.patch.object(cache.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)) as run:
            self.assertEqual(self.registry.publish_missing(source, destination), pinned)
            run.assert_not_called()
        with mock.patch.object(self.registry, "pin", side_effect=[None, f"{cache.STAGING}/nico@{DIGEST}", pinned]), mock.patch.object(cache.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)) as run:
            self.assertEqual(self.registry.publish_missing(source, destination), pinned)
            args = run.call_args.args[0]
            self.assertIn("--preserve-digests", args)
            self.assertEqual(args[-1], "docker://" + destination)
        with mock.patch.object(self.registry, "pin", side_effect=[None, f"{cache.STAGING}/nico@{DIGEST}", f"{REPO}/nico@sha256:" + "f" * 64]), mock.patch.object(cache.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)):
            with self.assertRaisesRegex(RuntimeError, "digest verification"):
                self.registry.publish_missing(source, destination)

    def test_arm_boot_leaf_is_checked_as_arm64(self):
        raw = b'{"schemaVersion":2,"config":{}}'
        with mock.patch.object(self.registry, "_inspect", side_effect=[raw, b'{"os":"linux","architecture":"arm64"}']):
            self.assertIn("@sha256:", self.registry.pin(f"{REPO}/boot-artifacts-x86_64:tag-arm64", architecture="arm64"))
        with mock.patch.object(self.registry, "_inspect", side_effect=[raw, b'{"os":"linux","architecture":"amd64"}']):
            with self.assertRaisesRegex(RuntimeError, "not linux/arm64"):
                self.registry.pin(f"{REPO}/boot-artifacts-x86_64:tag-arm64", architecture="arm64")


class NativeBuildTests(unittest.TestCase):
    def test_complete_canonical_cache_does_not_clone_or_start_builds(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            with mock.patch.object(native.platform, "system", return_value="Linux"), \
                    mock.patch.object(native.platform, "machine", return_value="x86_64"), \
                    mock.patch.object(native, "inventory", return_value=[native.select_profile(inventory_result(), {})]), \
                    mock.patch.object(native.subprocess, "check_output", return_value="c" * 40), \
                    mock.patch.object(native.CACHE, "Registry") as registry, \
                    mock.patch.object(native, "build_profile") as build, mock.patch.object(native, "start_registry") as start, \
                    mock.patch.dict(os.environ, {"DOCKER_CONFIG": str(root)}):
                registry.return_value.pin.side_effect = lambda reference, **kwargs: reference.rsplit(":", 1)[0] + "@" + DIGEST
                native.main(root, root, REPO, "images-publish-all")
                build.assert_not_called()
                start.assert_not_called()
                report = json.loads((root / "reports/native-images.json").read_text())
                self.assertTrue(report["complete"])
                self.assertEqual(len(report["images"]), 7)

    def test_missing_boot_builds_native_pxe_with_public_auth_and_exact_recipe(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            assets = root / "source/src/dante/pkg/dsx/nico_lab/assets/pxe"
            assets.mkdir(parents=True)
            (assets / "public-nvcr-auth.sh").write_text("# helper\n")
            (assets / "cargo-wrapper.sh").write_text("# " + cache.PXE_COMMAND + "\n")
            profile = native.select_profile(inventory_result(), {})
            known = [native.mapping(image, f"{REPO}/native@{DIGEST}", REVISION) for image in profile["images"]
                     if image["key"] != "boot-artifacts-x86_64"]
            registry = mock.Mock(authfile="/scoped-original/config.json")
            def run(args, **kwargs):
                if args[:2] == ["git", "clone"]:
                    checkout = Path(args[-1])
                    (checkout / "dev/docker").mkdir(parents=True)
                    (checkout / "dev/docker/Dockerfile.release-artifacts-x86_64").write_text(BOOT_RECIPE)
                    (checkout / "dev/docker/Dockerfile.pxe-build-container").write_text(
                        "FROM ubuntu:24.04\nRUN set -eux; \\\n"
                        "\tln -sf /usr/bin/ld.lld /usr/x86_64-linux-gnu/bin/ld.lld; \\\n"
                        "\trm -rf /var/lib/apt/lists/*\n")
                return subprocess.CompletedProcess(args, 0)
            with mock.patch.object(native.subprocess, "run", side_effect=run) as execute:
                native.build_profile(root / "source", root, profile, known, metadata(), registry, "/usr/bin/docker")
            public_calls = [call for call in execute.call_args_list if call.args[0][0] == "bash"]
            self.assertEqual(len(public_calls), 2)
            image_build, make = public_calls
            self.assertIn("linux/amd64", image_build.args[0])
            self.assertIn("--load", image_build.args[0])
            generated = Path(image_build.args[0][image_build.args[0].index("--file") + 1])
            self.assertEqual(generated.parent.name, "dante-pxe")
            self.assertIn("mkdir -p /usr/x86_64-linux-gnu/bin", generated.read_text())
            self.assertNotIn("mkdir -p", (generated.parents[2] / "dev/docker/Dockerfile.pxe-build-container").read_text())
            self.assertIn("images-boot-artifacts", make.args[0])
            self.assertIn("BOOT_ARTIFACTS_ARCHES=amd64 arm64", make.args[0])
            self.assertNotIn("images-core", make.args[0])
            self.assertNotIn("images-machine-validation", make.args[0])
            for call in public_calls:
                self.assertIn("dante_nico_with_public_nvcr_auth", call.args[0][2])
                self.assertEqual(call.kwargs["env"]["DSX_REAL_DOCKER"], "/usr/bin/docker")
                self.assertEqual(call.kwargs["env"]["DSX_NATIVE_AUTHFILE"], registry.authfile)
            self.assertTrue(make.kwargs["env"]["DANTE_NICO_PXE_BUILDER"].endswith("-amd64"))
            checkout = Path(make.kwargs["cwd"])
            recipe = checkout / "dev/docker/Dockerfile.release-artifacts-x86_64"
            recipe.write_text(BOOT_RECIPE + "RUN uname -m\n")
            with self.assertRaisesRegex(ValueError, "recipe changed"):
                native.validate_boot_recipe(checkout)


if __name__ == "__main__":
    unittest.main()
