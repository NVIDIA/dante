# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify native builder cache identity, missing-only builds and pinned handoff."""

import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest import mock


spec = importlib.util.spec_from_file_location("native_builder", Path(__file__).resolve().parents[1] / "prepare-native-builder.py")
builder = importlib.util.module_from_spec(spec)
spec.loader.exec_module(builder)
REPOSITORY = "nvcr.io/example/team"
BASE = "ubuntu:24.04@sha256:" + "a" * 64
MANIFEST = b'{"schemaVersion":2,"config":{},"layers":[]}'
DIGEST = "sha256:" + hashlib.sha256(MANIFEST).hexdigest()
PINNED = REPOSITORY + "/nico-vm-native-builder@" + DIGEST


class NativeBuilderTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="dante-builder-cache-test-")
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.source, self.output = self.root / "source", self.root / "reports/native-builder.json"
        self.dockerfile = self.source / builder.DOCKERFILE
        self.dockerfile.parent.mkdir(parents=True)
        self.dockerfile.write_text("FROM " + BASE + "\nRUN echo native\n")
        self.authfile = self.root / "config.json"
        self.authfile.write_text("{}")
        self.registry = mock.Mock()
        self.identity = builder.build_inputs(self.source)[1]["digest"]
        self.config = {"os": "linux", "architecture": "arm64",
                       "config": {"Labels": {builder.INPUT_LABEL: self.identity}}}
        self.registry._inspect.return_value = json.dumps(self.config).encode()
        patch = mock.patch.object(builder.CACHE, "Registry", return_value=self.registry)
        patch.start()
        self.addCleanup(patch.stop)

    def prepare(self):
        return builder.prepare(self.source, REPOSITORY, self.output, self.authfile)

    def test_verified_hit_has_immutable_reference_and_never_builds_or_pushes(self):
        self.registry.pin.return_value = PINNED
        with mock.patch.object(builder.subprocess, "run") as run, mock.patch.object(builder.CACHE.RETRY, "run") as transfer:
            result = self.prepare()
        run.assert_not_called()
        transfer.assert_not_called()
        self.assertTrue(result["complete"])
        self.assertEqual(result["pinned_image"], PINNED)
        self.assertEqual(result["status"], "reused")
        self.assertEqual(result["build_inputs"]["base_image"], BASE)
        self.registry.pin.assert_called_once_with(REPOSITORY + "/nico-vm-native-builder:inputs-" + self.identity,
                                                 architecture="arm64")

    def test_native_architecture_is_part_of_identity_and_registry_validation(self):
        amd_identity = builder.build_inputs(self.source, "amd64")[1]["digest"]
        self.assertNotEqual(amd_identity, self.identity)
        self.registry.pin.return_value = PINNED
        self.registry._inspect.return_value = json.dumps({"os": "linux", "architecture": "amd64",
            "config": {"Labels": {builder.INPUT_LABEL: amd_identity}}}).encode()
        with mock.patch.object(builder.subprocess, "run") as run:
            result = builder.prepare(self.source, REPOSITORY, self.output, self.authfile, "amd64")
        self.assertEqual(result["platform"], "linux/amd64")
        run.assert_not_called()
        self.registry._inspect.return_value = json.dumps(self.config).encode()
        with self.assertRaisesRegex(ValueError, "wrong native architecture"):
            builder.prepare(self.source, REPOSITORY, self.output, self.authfile, "amd64")

    def test_registry_errors_and_wrong_identity_never_trigger_builds(self):
        with mock.patch.object(builder.subprocess, "run") as run, mock.patch.object(builder.CACHE.RETRY, "run") as transfer:
            for message in ("access denied", "503 Service Unavailable", "digest mismatch"):
                self.registry.pin.side_effect = RuntimeError(message)
                with self.subTest(error=message), self.assertRaisesRegex(RuntimeError, message):
                    self.prepare()
                self.assertFalse(json.loads(self.output.read_text())["complete"])
            self.registry.pin.side_effect = None
            self.registry.pin.return_value = PINNED
            for config in ({"os": "linux", "architecture": "amd64"},
                           {"os": "linux", "architecture": "arm64", "config": {"Labels": {}}}):
                self.registry._inspect.return_value = json.dumps(config).encode()
                with self.assertRaises(ValueError): self.prepare()
        run.assert_not_called()
        transfer.assert_not_called()

    def command(self, args, **kwargs):
        if args[1:3] == ["buildx", "build"]:
            context = Path(args[-1])
            self.assertEqual({path.name for path in context.iterdir()}, {"Dockerfile"})
            self.assertEqual((context / "Dockerfile").read_bytes(), self.dockerfile.read_bytes())
            self.assertIn("linux/arm64", args)
            self.assertIn(builder.INPUT_LABEL + "=" + self.identity, args)
            return subprocess.CompletedProcess(args, 0)
        if args[:3] == ["skopeo", "inspect", "--raw"]:
            return subprocess.CompletedProcess(args, 0, stdout=MANIFEST)
        if args[:3] == ["skopeo", "inspect", "--config"]:
            return subprocess.CompletedProcess(args, 0, stdout=json.dumps(self.config).encode())
        self.fail("Unexpected command: " + repr(args))

    def test_only_confirmed_missing_builds_once_and_verifies_published_digest(self):
        self.registry.pin.side_effect = [None, None, PINNED]
        with mock.patch.object(builder.platform, "system", return_value="Linux"), \
                mock.patch.object(builder.platform, "machine", return_value="aarch64"), \
                mock.patch.object(builder.subprocess, "run", side_effect=self.command) as run, \
                mock.patch.object(builder.CACHE.RETRY, "run") as transfer:
            result = self.prepare()
        self.assertEqual(sum(call.args[0][1:3] == ["buildx", "build"] for call in run.call_args_list), 1)
        transfer.assert_called_once()
        self.assertIn("--preserve-digests", transfer.call_args.args[0])
        self.assertEqual(result["status"], "published")
        self.assertEqual(result["digest"], DIGEST)

    def test_parallel_valid_publication_is_retained_without_overwrite(self):
        self.registry.pin.side_effect = [None, PINNED]
        with mock.patch.object(builder.platform, "system", return_value="Linux"), \
                mock.patch.object(builder.platform, "machine", return_value="arm64"), \
                mock.patch.object(builder.subprocess, "run", side_effect=self.command), \
                mock.patch.object(builder.CACHE.RETRY, "run") as transfer:
            result = self.prepare()
        transfer.assert_not_called()
        self.assertEqual(result["status"], "reused")

    def test_build_failure_is_not_retried_or_published(self):
        self.registry.pin.return_value = None
        with mock.patch.object(builder.platform, "system", return_value="Linux"), \
                mock.patch.object(builder.platform, "machine", return_value="aarch64"), \
                mock.patch.object(builder.subprocess, "run", side_effect=subprocess.CalledProcessError(7, ["docker"])) as run, \
                mock.patch.object(builder.CACHE.RETRY, "run") as transfer:
            with self.assertRaises(subprocess.CalledProcessError): self.prepare()
        run.assert_called_once()
        transfer.assert_not_called()
        self.assertFalse(json.loads(self.output.read_text())["complete"])

    def test_published_digest_mismatch_leaves_incomplete_report(self):
        self.registry.pin.side_effect = [None, None, REPOSITORY + "/nico-vm-native-builder@sha256:" + "c" * 64]
        with mock.patch.object(builder.platform, "system", return_value="Linux"), \
                mock.patch.object(builder.platform, "machine", return_value="aarch64"), \
                mock.patch.object(builder.subprocess, "run", side_effect=self.command), \
                mock.patch.object(builder.CACHE.RETRY, "run"):
            with self.assertRaisesRegex(ValueError, "digest verification"):
                self.prepare()
        self.assertFalse(json.loads(self.output.read_text())["complete"])

    def test_dockerfile_and_base_are_inputs_and_untracked_context_is_rejected(self):
        original = self.dockerfile.read_text()
        for content in (original + "RUN echo changed\n", original.replace("a" * 64, "b" * 64)):
            self.dockerfile.write_text(content)
            self.assertNotEqual(builder.build_inputs(self.source)[1]["digest"], self.identity)
        for content in ("FROM ubuntu:latest\n", original + "COPY . /source\n", "ARG BASE\nFROM ${BASE}\n"):
            self.dockerfile.write_text(content)
            with self.assertRaises(ValueError): builder.build_inputs(self.source)


if __name__ == "__main__":
    unittest.main()
