#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify vmctl publication coverage, immutable aliases and credential cleanup."""
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import threading
import unittest
from unittest import mock

ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("vmctl_artifacts", ROOT / "vmctl-artifacts.py")
publisher = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(publisher)
REPOSITORY = "nvcr.io/org/team"
MANIFEST = b'{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json"}'
DIGEST = "sha256:" + hashlib.sha256(MANIFEST).hexdigest()


def fixture(root, architecture="arm64", key_prefix="sha256:", modern=False):
    (root / "reports").mkdir(parents=True)
    (root / "state/dante-helper-cache").mkdir(parents=True)
    executables = []
    for name, arch, content in (("vm", architecture, b"vm binary"), ("vm-library", architecture, b"vm library binary"),
                                ("linux-arm64/helper", "arm64", b"arm helper"),
                                ("linux-amd64/helper", "amd64", b"amd helper")):
        path = root / "bin" / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(content)
        digest = hashlib.sha256(content).hexdigest()
        executables.append({"path": "bin/" + name, "architecture": arch, "sha256": digest})
        if name not in ("vm", "vm-library"):
            entry = root / "state/dante-helper-cache" / (key_prefix + digest)
            entry.mkdir()
            (entry / "binary").write_bytes(content)
            (entry / "content.sha256").write_text(digest + "\n")
    devices = [("mlx5", "a", "devices/mlx5/cmd/mlx5-device"),
               ("power_reset_controller", "b", "devices/power_reset_controller")]
    if modern:
        devices += [("mlx5-direct", "e", "devices/mlx5/cmd/mlx5-direct"),
                    ("mlx5-uefi", "f", "devices/mlx5/cmd/mlx5-device-uefi")]
        directory = root / "firmware/mlx5-arm64-option-rom"
        directory.mkdir(parents=True)
        (directory / "15b3a2dc.efirom").write_bytes(b"rom fixture")
        (directory / "COPYING.ipxe").write_text("license fixture")
        provenance = {"rom_sha256": hashlib.sha256(b"rom fixture").hexdigest(), "target": "bin-arm64-efi/15b3a2dc.efirom"}
        (directory / "SOURCE.json").write_text(json.dumps(provenance))
        (root / "reports/firmware.json").write_text(json.dumps([{
            "name": directory.name, "input_key": "sha256:" + "e" * 64, "platform": "uefi/arm64",
            "sha256": provenance["rom_sha256"], "provenance": provenance}]))
    for _, _, package in devices:
        source = root / "source" / package
        source.mkdir(parents=True)
        (source / "main.go").write_text("package main\n")
    report = {"registry": REPOSITORY, "publication_enabled": True, "host_architecture": architecture, "executables": executables,
              "devices": [{"digest": DIGEST, "metadata": {"name": name,
                          "platform": {"architecture": architecture}, "build_input_hash": "sha256:" + key * 64}}
                          for name, key, _ in devices]}
    (root / "reports/build.json").write_text(json.dumps(report))
    (root / "reports/cli-key").write_text("c" * 64 + "\n")
    (root / "reports/native-qemu.json").write_text(json.dumps({"kind": "native-qemu", "input_key": "sha256:" + "d" * 64,
        "platform": "linux/" + architecture, "verified": True, "install_prefix": "/usr/local/lib/vm/qemu/" + "d" * 64}))
    if architecture == "amd64":
        names = ("legacy-blank-host", "legacy-dpu-target", "dpf-dpu-target", "dpf-host-amd64", "dpf-host-arm64")
        (root / "reports/blank-disks.json").write_text(json.dumps([
            {"name": name, "input_key": "sha256:" + str(index) * 64, "platform": "linux/" + ("amd64" if name == "dpf-host-amd64" else "arm64")}
            for index, name in enumerate(names, 1)]))
    return report


class PublicCommandTests(unittest.TestCase):
    def test_device_upload_uses_verified_digest(self):
        registry = mock.Mock()
        registry.resolve.side_effect = [None, DIGEST]
        root = Path("/work")
        ref = REPOSITORY + "/vmctl-devices:inputs-" + DIGEST[7:]
        with mock.patch.object(publisher.subprocess, "run") as run:
            publisher.upload_entry(root, {"kind": "devices", "canonical_reference": ref,
                                           "expected_digest": DIGEST}, registry, "amd64")
        run.assert_called_once_with([root / "bin/vm", "--state-dir", root / "state",
                                     "devices", "push", DIGEST, ref], cwd=root / "state", check=True)

    def test_existing_image_must_match_local_identity(self):
        registry = mock.Mock()
        registry.resolve.return_value = DIGEST
        ref = REPOSITORY + "/vmctl-images:inputs-" + "b"*64
        entry = {"kind": "images", "canonical_reference": ref, "image_hash": "c"*64, "input_key": "b"*64}
        with mock.patch.object(publisher.subprocess, "run") as run:
            run.return_value.stdout = json.dumps({"vm_hash": "d"*64})
            with self.assertRaisesRegex(ValueError, "Remote blank disk"):
                publisher.upload_entry(Path("/work"), entry, registry, "arm64")
            self.assertEqual(run.call_args.args[0][-4:], ["image", "inspect", "--remote", ref])


class InventoryTests(unittest.TestCase):
    def test_current_source_includes_direct_uefi_and_standalone_firmware(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            fixture(root, modern=True)
            entries = publisher.inventory(root, REPOSITORY, "release")
            self.assertEqual({entry["name"] for entry in entries if entry["kind"] == "devices"},
                             {"mlx5", "power_reset_controller", "mlx5-direct", "mlx5-uefi"})
            firmware = [entry for entry in entries if entry["kind"] == "firmware"]
            self.assertEqual(len(firmware), 1)
            self.assertEqual(firmware[0]["platform"], "uefi/arm64")
            self.assertIn("/vmctl-firmware:inputs-", firmware[0]["reference"])
            self.assertEqual(firmware[0]["sha256"], firmware[0]["provenance"]["rom_sha256"])
            (root / "reports/firmware.json").write_text("[]")
            with self.assertRaisesRegex(ValueError, "option-ROM catalog"):
                publisher.inventory(root, REPOSITORY, "release")

    def test_validates_ngc_namespace_and_bundle_suffix(self):
        for tag in ("release-42", "gg-test-1.0.0", "1.0.0", "CAPS", "Release_1", "_test", "x" * 128):
            publisher.validate(REPOSITORY, tag)
        for repository, tag in (("docker.io/org/team", "test"), (REPOSITORY + "/nested", "test"),
                                (REPOSITORY, "x" * 129), (REPOSITORY, "$(touch bad)"), (REPOSITORY, "a/b")):
            with self.subTest(repository=repository, tag=tag), self.assertRaises(ValueError):
                publisher.validate(repository, tag)

    def test_covers_devices_both_helper_architectures_and_cli(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            fixture(root)
            entries = publisher.inventory(root, REPOSITORY, "test")
        self.assertEqual([entry["kind"] for entry in entries], ["devices", "devices", "helpers", "helpers", "cli", "native-qemu"])
        self.assertTrue(all(entry["reference"] == entry["canonical_reference"] + "-test" for entry in entries))
        self.assertEqual({e["executables"][0]["architecture"] for e in entries if e["kind"] == "helpers"}, {"arm64", "amd64"})
        self.assertTrue(all(len(entry["input_key"]) == 71 for entry in entries))

    def test_dotted_and_long_bundle_tags_preserve_native_cache_keys(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            fixture(root)
            dotted = publisher.inventory(root, REPOSITORY, "gg-test-1.0.0")
            long = publisher.inventory(root, REPOSITORY, "Release_" + "a" * 120)
            other = publisher.inventory(root, REPOSITORY, "Release_" + "a" * 119 + "b")
        for first, second, third in zip(dotted, long, other):
            self.assertEqual(first["canonical_reference"], second["canonical_reference"])
            self.assertEqual(first["input_key"], second["input_key"])
            self.assertEqual(first["reference"], first["canonical_reference"] + "-gg-test-1.0.0")
            self.assertLessEqual(len(second["reference"].rsplit(":", 1)[1]), 128)
            self.assertNotEqual(second["reference"], third["reference"])
        self.assertEqual(len({entry["reference"] for entry in long}), len(long))

    def test_accepts_prefixed_and_bare_helper_cache_input_keys(self):
        inventories = []
        for prefix in ("sha256:", ""):
            with self.subTest(prefix=prefix), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                fixture(root, key_prefix=prefix)
                helpers = [entry for entry in publisher.inventory(root, REPOSITORY, "test") if entry["kind"] == "helpers"]
                self.assertEqual(len(helpers), 2)
                inventories.append({entry["canonical_reference"] for entry in helpers})
        self.assertEqual(inventories[0], inventories[1])

    def test_rejects_malformed_helper_cache_keys(self):
        for key in ("sha512:" + "a" * 64, "sha256:" + "a" * 63, "sha256:" + "A" * 64, ".build.stage"):
            with self.subTest(key=key), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                fixture(root)
                (root / "state/dante-helper-cache" / key).mkdir()
                with self.assertRaisesRegex(ValueError, "SHA-256 input key"):
                    publisher.inventory(root, REPOSITORY, "test")

    def test_rejects_helper_cache_symlinks_and_regular_files(self):
        for kind in ("symlink", "file"):
            with self.subTest(kind=kind), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                fixture(root)
                cache = root / "state/dante-helper-cache"
                extra = cache / ("sha256:" + "f" * 64)
                if kind == "symlink":
                    extra.symlink_to(next(cache.iterdir()), target_is_directory=True)
                else:
                    extra.write_bytes(b"not a directory")
                with self.assertRaisesRegex(ValueError, "Unexpected helper cache entry"):
                    publisher.inventory(root, REPOSITORY, "test")

    def test_rejects_duplicate_normalized_helper_keys(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            fixture(root)
            entry = next((root / "state/dante-helper-cache").iterdir())
            shutil.copytree(entry, entry.with_name(entry.name.removeprefix("sha256:")))
            with self.assertRaisesRegex(ValueError, "Duplicate vmctl artifact reference"):
                publisher.inventory(root, REPOSITORY, "test")

    def test_native_amd64_report_contains_amd64_devices_cli_and_qemu(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            fixture(root, "amd64")
            entries = publisher.inventory(root, REPOSITORY, "test")
        self.assertEqual({entry["platform"] for entry in entries if entry["kind"] in ("devices", "cli", "native-qemu")}, {"linux/amd64"})
        self.assertEqual(len([entry for entry in entries if entry["kind"] == "images"]), 5)

    def test_rejects_unverified_or_wrong_architecture_runtime(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            fixture(root)
            (root / "reports/native-qemu.json").write_text(json.dumps({"verified": False, "platform": "linux/arm64"}))
            with self.assertRaises(ValueError):
                publisher.inventory(root, REPOSITORY, "test")

    def test_rejects_missing_or_modified_helper(self):
        for modification in ("missing", "modified"):
            with self.subTest(modification=modification), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                fixture(root)
                helper = next((root / "state/dante-helper-cache").iterdir())
                if modification == "missing":
                    for path in helper.iterdir():
                        path.unlink()
                    helper.rmdir()
                else:
                    (helper / "binary").write_bytes(b"tampered")
                with self.assertRaises(ValueError):
                    publisher.inventory(root, REPOSITORY, "test")

    def test_rejects_an_incomplete_native_catalog(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            report = fixture(root)
            report["devices"].pop()
            (root / "reports/build.json").write_text(json.dumps(report))
            with self.assertRaises(ValueError):
                publisher.inventory(root, REPOSITORY, "test")

    def test_rejects_executable_path_escape(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            report = fixture(root)
            report["executables"][0]["path"] = "../../outside"
            (root / "reports/build.json").write_text(json.dumps(report))
            with self.assertRaises(ValueError):
                publisher.inventory(root, REPOSITORY, "test")


class RegistryTests(unittest.TestCase):
    def setUp(self):
        retry_sleep = mock.patch.object(publisher.RETRY.time, "sleep")
        retry_sleep.start()
        self.addCleanup(retry_sleep.stop)
        self.registry = publisher.Registry("/private/config.json")
        self.entry = {"canonical_reference": REPOSITORY + "/vmctl-devices:inputs-" + "a" * 64,
                      "reference": REPOSITORY + "/vmctl-devices:inputs-" + "a" * 64 + "-test",
                      "expected_digest": DIGEST}

    def test_hashes_custom_artifact_manifest_without_image_platform_selection(self):
        with mock.patch.object(publisher.subprocess, "run", return_value=subprocess.CompletedProcess([], 0, MANIFEST, b"")) as run:
            self.assertEqual(self.registry.resolve(self.entry["canonical_reference"]), DIGEST)
        self.assertEqual(run.call_args.args[0][:3], ["oras", "manifest", "fetch"])

    def test_does_not_treat_authentication_or_network_failures_as_absence(self):
        for message in (b"401 Unauthorized", b"connection timeout", b"403 Forbidden: manifest unknown"):
            with self.subTest(message=message), mock.patch.object(publisher.subprocess, "run", return_value=subprocess.CompletedProcess([], 1, b"", message)):
                with self.assertRaises(RuntimeError):
                    self.registry.resolve(self.entry["reference"])

    def test_only_confirmed_missing_manifest_allows_copy(self):
        with mock.patch.object(publisher.subprocess, "run", return_value=subprocess.CompletedProcess([], 1, b"", b"MANIFEST_UNKNOWN: manifest unknown")):
            self.assertIsNone(self.registry.resolve(self.entry["reference"]))

    def test_recognizes_oras_manifest_404_but_not_other_not_found_errors(self):
        reference = self.entry["reference"]
        missing = f'failed to fetch the content of "{reference}": {reference}: not found'
        for prefix in ("", "Error: ", "Error response from registry: "):
            message = (prefix + missing + "\n").encode()
            with self.subTest(prefix=prefix), mock.patch.object(publisher.subprocess, "run", return_value=subprocess.CompletedProcess([], 1, b"", message)):
                self.assertIsNone(self.registry.resolve(reference))

    def test_registry_error_prefix_does_not_hide_other_lookup_failures(self):
        reference = self.entry["reference"]
        other = reference + "-other"
        failures = (
            f'failed to fetch the content of "{other}": {reference}: not found',
            f'failed to fetch the content of "{reference}": {other}: not found',
            f'failed to fetch the content of "{reference}": {reference}: access denied',
            f'failed to fetch the content of "{reference}": {reference}: connection timeout',
            f'failed to fetch the content of "{reference}": {reference}: not found\n401 Unauthorized',
            'credential helper: not found',
            'open /private/config.json: no such file or directory',
            f'failed to fetch the content of "{reference}": /private/config.json: not found',
        )
        for prefix in ("", "Error: ", "Error response from registry: "):
            for failure in failures:
                message = (prefix + failure).encode()
                with self.subTest(message=message), mock.patch.object(publisher.subprocess, "run", return_value=subprocess.CompletedProcess([], 1, b"", message)):
                    with self.assertRaises(RuntimeError):
                        self.registry.resolve(reference)

    def test_tags_pinned_digest_without_copying_blobs_and_verifies_alias(self):
        with mock.patch.object(self.registry, "resolve", side_effect=[DIGEST, None, DIGEST]), mock.patch.object(publisher.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)) as run:
            entry = self.registry.alias(self.entry)
        command = run.call_args.args[0]
        self.assertEqual(command[:2], ["oras", "tag"])
        self.assertEqual(command[-2:], [REPOSITORY + "/vmctl-devices@" + DIGEST, self.entry["reference"].rsplit(":", 1)[1]])
        self.assertEqual(entry["digest"], DIGEST)

    def test_cross_repository_alias_still_copies_and_checks_complete_digest(self):
        requested = {**self.entry, "reference": REPOSITORY + "/another-repository:release"}
        with mock.patch.object(self.registry, "resolve", side_effect=[DIGEST, None, DIGEST]), mock.patch.object(publisher.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)) as run:
            entry = self.registry.alias(requested)
        self.assertEqual(run.call_args.args[0][:2], ["oras", "cp"])
        self.assertEqual(run.call_args.args[0][-2:], [REPOSITORY + "/vmctl-devices@" + DIGEST, requested["reference"]])
        self.assertEqual(entry["digest"], DIGEST)

    def test_component_cache_can_tag_verified_pinned_source_directly(self):
        source = REPOSITORY + "/vmctl-devices@" + DIGEST
        requested = {**self.entry, "canonical_reference": source}
        with mock.patch.object(self.registry, "resolve", side_effect=[DIGEST, None, DIGEST]) as resolve, mock.patch.object(publisher.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)) as run:
            entry = self.registry.alias(requested)
        self.assertEqual(resolve.call_args_list[0].args, (source,))
        self.assertEqual(run.call_args.args[0][-2:], [source, requested["reference"].rsplit(":", 1)[1]])
        self.assertEqual(entry["source"], source)

    def test_pinned_source_must_return_its_exact_manifest_digest(self):
        requested = {"canonical_reference": REPOSITORY + "/vmctl-devices@" + DIGEST, "reference": self.entry["reference"]}
        with mock.patch.object(self.registry, "resolve", return_value="sha256:" + "b" * 64), mock.patch.object(publisher.subprocess, "run") as run:
            with self.assertRaisesRegex(ValueError, "Pinned artifact manifest digest mismatch"):
                self.registry.alias(requested)
        run.assert_not_called()

    def test_tags_full_multi_platform_index_without_selecting_a_leaf(self):
        index = json.dumps({"schemaVersion": 2, "mediaType": "application/vnd.oci.image.index.v1+json", "manifests": [
            {"digest": "sha256:" + "b" * 64, "platform": {"os": "linux", "architecture": "amd64"}},
            {"digest": "sha256:" + "c" * 64, "platform": {"os": "linux", "architecture": "arm64"}}]}).encode()
        digest = "sha256:" + hashlib.sha256(index).hexdigest()
        requested = {**self.entry, "expected_digest": digest}
        missing = f'failed to fetch the content of "{requested["reference"]}": {requested["reference"]}: not found'.encode()
        results = [subprocess.CompletedProcess([], 0, index, b""), subprocess.CompletedProcess([], 1, b"", missing),
                   subprocess.CompletedProcess([], 0, b"", b""), subprocess.CompletedProcess([], 0, index, b"")]
        with mock.patch.object(publisher.subprocess, "run", side_effect=results) as run:
            entry = self.registry.alias(requested)
        command = run.call_args_list[2].args[0]
        self.assertEqual(command[:2], ["oras", "tag"])
        self.assertEqual(command[-2], REPOSITORY + "/vmctl-devices@" + digest)
        self.assertEqual(entry["digest"], digest)

    def test_existing_exact_alias_never_tags_or_copies(self):
        with mock.patch.object(self.registry, "resolve", return_value=DIGEST), mock.patch.object(publisher.subprocess, "run") as run:
            self.assertEqual(self.registry.alias(self.entry)["digest"], DIGEST)
        run.assert_not_called()

    def test_tagged_manifest_must_match_expected_digest(self):
        with mock.patch.object(self.registry, "resolve", side_effect=[DIGEST, None, "sha256:" + "b" * 64]), mock.patch.object(publisher.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)):
            with self.assertRaisesRegex(ValueError, "digest verification"):
                self.registry.alias(self.entry)

    def test_refuses_existing_alias_with_different_bytes(self):
        with mock.patch.object(self.registry, "resolve", side_effect=[DIGEST, "sha256:" + "b" * 64]), mock.patch.object(publisher.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)) as run:
            with self.assertRaises(ValueError):
                self.registry.alias(self.entry)
        run.assert_not_called()

    def test_rejects_device_digest_mismatch(self):
        with mock.patch.object(self.registry, "resolve", return_value="sha256:" + "b" * 64), mock.patch.object(publisher.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)) as run:
            with self.assertRaises(ValueError):
                self.registry.alias(self.entry)
        run.assert_not_called()


class ParallelPublicationTests(unittest.TestCase):
    def test_aliases_run_in_four_workers_and_retain_catalog_order(self):
        entries = [{"reference": REPOSITORY + f"/vmctl-helpers:input-{index}-tag"} for index in range(8)]
        barrier, lock = threading.Barrier(4, timeout=5), threading.Lock()
        active = peak = 0

        def alias(entry):
            nonlocal active, peak
            with lock:
                active += 1
                peak = max(peak, active)
            barrier.wait()
            with lock:
                active -= 1
            return dict(entry, digest=DIGEST)

        registry = mock.Mock(alias=mock.Mock(side_effect=alias))
        actual = publisher.alias_all(registry, entries)
        self.assertEqual(actual, [dict(entry, digest=DIGEST) for entry in entries])
        self.assertEqual(registry.alias.call_count, len(entries))
        self.assertEqual(peak, 4)
        registry.alias.reset_mock()
        with self.assertRaisesRegex(ValueError, "Duplicate"):
            publisher.alias_all(registry, entries + entries[:1])
        registry.alias.assert_not_called()

    def test_alias_failure_leaves_incomplete_report(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "reports").mkdir()
            (root / "reports/build.json").write_text('{"host_architecture":"arm64"}')
            output = root / "reports/vmctl-arm64.json"
            output.write_text('{"complete":true,"artifacts":["stale"]}')
            registry = mock.Mock()
            registry.alias.side_effect = RuntimeError("registry access denied")
            args = ["vmctl-artifacts.py", "publish", str(root), REPOSITORY, "test", "a" * 40,
                    "auth.json", str(output)]
            entry = {"reference": REPOSITORY + "/vmctl-helpers:input-tag"}
            with mock.patch.object(sys, "argv", args), mock.patch.object(publisher, "inventory", return_value=[entry]), \
                    mock.patch.object(publisher, "Registry", return_value=registry), \
                    self.assertRaisesRegex(RuntimeError, "access denied"):
                publisher.main()
            report = json.loads(output.read_text())
            self.assertFalse(report["complete"])
            self.assertEqual(report["artifacts"], [])


class RunnerTests(unittest.TestCase):
    def test_failure_removes_credentials_and_private_build_state(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            binaries = root / "bin"
            binaries.mkdir()
            for name in ("oras", "go"):
                path = binaries / name
                path.write_text("#!/bin/sh\nexit 0\n")
                path.chmod(0o755)
            docker = binaries / "docker"
            docker.write_text('#!/bin/sh\ncat > "$DOCKER_CONFIG/config.json"\n')
            docker.chmod(0o755)
            git = binaries / "git"
            git.write_text("#!/bin/sh\nprintf '%s\\n' " + "a" * 40 + "\n")
            git.chmod(0o755)
            source = root / "source/ci/vmctl-artifacts"
            source.mkdir(parents=True)
            (source / "prepare-sources.py").write_text("# source preparer marker\n")
            scripts = root / "scripts"
            scripts.mkdir()
            for name in ("run-vmctl-publication.sh", "vmctl-artifacts.py", "docker-native-cache.py", "bundle-tags.py", "registry-retry.py"):
                (scripts / name).write_bytes((ROOT / name).read_bytes())
            (scripts / "build-vmctl.sh").write_text('''#!/bin/bash
[[ -z ${DSX_NVCR_KEY:-} && -z ${NGC_PERSONAL_API_KEY:-} ]] || exit 10
mkdir -p "$2/reports" "$2/state"
printf '{}' > "$2/reports/build.json"
printf secret > "$2/state/private"
exit 7
''')
            environment = {**os.environ, "PATH": str(binaries) + os.pathsep + os.environ["PATH"],
                           "RUNNER_TEMP": str(root), "GITHUB_RUN_ID": "123", "GITHUB_RUN_ATTEMPT": "2",
                           "DSX_REPOSITORY": REPOSITORY, "DSX_BUNDLE_TAG": "test", "DSX_NVCR_KEY": "private-test-key", "DSX_VMCTL_ARCH": "arm64",
                           "NGC_PERSONAL_API_KEY": "should-not-reach-build"}
            result = subprocess.run(["bash", str(scripts / "run-vmctl-publication.sh"), str(root / "source")],
                                    capture_output=True, text=True, env=environment)
            self.assertEqual(result.returncode, 7, result.stderr)
            run = root / "dante-vmctl-publication-123-2"
            self.assertFalse((run / "auth").exists())
            self.assertFalse((run / "build").exists())
            self.assertTrue((run / "reports/build.json").is_file())
            self.assertNotIn("private-test-key", result.stdout + result.stderr)


if __name__ == "__main__":
    unittest.main()
