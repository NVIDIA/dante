# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Credential-store selection checks without registry or Kubernetes I/O."""

import base64
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import patch


HELPER = Path(__file__).with_name("chart-cache.py").resolve()
spec = importlib.util.spec_from_file_location("chart_cache_auth", HELPER)
cache = importlib.util.module_from_spec(spec)
spec.loader.exec_module(cache)


class ChartAuthentication(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.work = self.root / "work"
        self.work.mkdir()
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.marker = self.root / "external-helper-called"
        self.key = "test-dante-explicit-ngc-key"
        self.original = {
            "auths": {"nvcr.io": {"auth": base64.b64encode(b"old:old-key").decode()},
                      "other.example": {"auth": base64.b64encode(b"other:other-key").decode()}},
            "credsStore": "dante-global",
            "credHelpers": {"nvcr.io": "dante-old", "other.example": "dante-other"},
        }
        self.registry = self.root / "original-registry.json"
        self.registry.write_text(json.dumps(self.original))
        self.docker = self.root / "original-docker"
        self.docker.mkdir()
        (self.docker / "config.json").write_text(json.dumps(self.original))
        # Catch configured stores and native-store auto-detection on Linux/macOS.
        for name in ("dante-global", "dante-old", "dante-other", "pass", "secretservice", "osxkeychain", "desktop"):
            helper = self.bin / ("docker-credential-" + name)
            helper.write_text("#!/bin/sh\nprintf 'external credential helper invoked' > \"$AUTH_TEST_MARKER\"\nexit 73\n")
            helper.chmod(0o700)
        environment = patch.dict(os.environ, {
            "DANTE_CHART_WORK": str(self.work), "DANTE_CHART_HELPER": str(HELPER),
            "DANTE_CHART_NGC_KEY": self.key, "HELM_REGISTRY_CONFIG": str(self.registry),
            "DOCKER_CONFIG": str(self.docker), "AUTH_TEST_MARKER": str(self.marker),
            "PATH": str(self.work / "bin") + os.pathsep + str(self.bin) + os.pathsep + os.environ["PATH"],
        })
        environment.start()
        self.addCleanup(environment.stop)

    def assert_original_credentials_unchanged(self):
        self.assertEqual(json.loads(self.registry.read_text()), self.original)
        self.assertEqual(json.loads((self.docker / "config.json").read_text()), self.original)

    def test_explicit_key_uses_private_read_only_helper_and_preserves_other_stores(self):
        cache.login()
        target = self.work / "registry.json"
        data = json.loads(target.read_text())
        self.assertEqual(data["credsStore"], "dante-global")
        self.assertEqual(data["credHelpers"], {"nvcr.io": "dante-chart", "other.example": "dante-other"})
        self.assertEqual(data["auths"]["other.example"], self.original["auths"]["other.example"])
        self.assertEqual(target.stat().st_mode & 0o777, 0o600)
        helper = self.work / "bin" / "docker-credential-dante-chart"
        self.assertEqual(helper.stat().st_mode & 0o777, 0o700)
        self.assertNotIn(self.key, helper.read_text())
        env = cache.child_environment()
        self.assertNotIn("DANTE_CHART_NGC_KEY", env)
        good = subprocess.run([str(helper), "get"], input=b"nvcr.io\n", capture_output=True, env=env, check=True)
        self.assertEqual(json.loads(good.stdout), {"Username": "$oauthtoken", "Secret": self.key})
        self.assertEqual(good.stderr, b"")
        for operation, server in (("get", "other.example"), ("erase", "nvcr.io"), ("store", "nvcr.io"), ("list", "")):
            result = subprocess.run([str(helper), operation], input=server.encode(), capture_output=True, env=env)
            self.assertNotEqual(result.returncode, 0)
            self.assertNotIn(self.key.encode(), result.stdout + result.stderr)
        self.assertFalse(self.marker.exists())
        self.assert_original_credentials_unchanged()

    def test_real_helm_selects_nvcr_helper_before_global_store(self):
        helm = shutil.which("helm")
        if not helm:
            self.skipTest("Helm is required for the credential-store selection check")
        cache.login()
        env = cache.child_environment()
        env["HELM_REGISTRY_CONFIG"] = str(self.work / "registry.json")
        # Logout is an offline store operation. Our read-only helper rejects it,
        # proving Helm selected that helper rather than the inherited global one.
        result = subprocess.run([helm, "registry", "logout", "nvcr.io"], capture_output=True, env=env, timeout=30)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(b"read operations only", result.stdout + result.stderr)
        self.assertFalse(self.marker.exists())
        self.assertNotIn(self.key.encode(), result.stdout + result.stderr)
        self.assert_original_credentials_unchanged()

    def test_public_retry_suppresses_helm_docker_and_native_stores(self):
        helm = shutil.which("helm")
        calls = []
        temporary_paths = []

        def invoke(args, check=False, environment=None):
            calls.append(args)
            if len(calls) == 1:
                return subprocess.CompletedProcess(args, 1, b"", b"403 Forbidden")
            self.assertIsNotNone(environment)
            registry = Path(environment["HELM_REGISTRY_CONFIG"])
            docker = Path(environment["DOCKER_CONFIG"])
            temporary_paths.append(registry.parent)
            expected = {"auths": {"nvcr.io": {}}}
            self.assertEqual(json.loads(registry.read_text()), expected)
            self.assertEqual(json.loads((docker / "config.json").read_text()), expected)
            self.assertEqual(registry.stat().st_mode & 0o777, 0o600)
            self.assertEqual((docker / "config.json").stat().st_mode & 0o777, 0o600)
            self.assertNotIn("DANTE_CHART_NGC_KEY", environment)
            self.assertNotEqual(docker, self.docker)
            if helm:
                # Empty auth entries prevent native-store auto-detection. A
                # successful offline logout must never invoke any trap helper.
                result = subprocess.run([helm, "registry", "logout", "nvcr.io"], capture_output=True,
                                        env=environment, timeout=30)
                self.assertEqual(result.returncode, 0, result.stderr.decode())
                self.assertFalse(self.marker.exists())
            return subprocess.CompletedProcess(args, 0, b"chart", b"")

        source = "oci://nvcr.io/nvidia/doca/dpf-operator"
        with patch.object(cache, "helm", side_effect=invoke):
            result = cache.upstream_helm(["pull", source], source)
        self.assertEqual(result.stdout, b"chart")
        self.assertEqual(len(calls), 2)
        self.assertTrue(temporary_paths)
        self.assertTrue(all(not path.exists() for path in temporary_paths))
        self.assert_original_credentials_unchanged()

    def test_anonymous_retry_is_limited_to_public_doca_reads_and_cleans_failed_retry(self):
        denied = subprocess.CompletedProcess([], 1, b"", b"403 Forbidden")
        for operation, source in (("push", "oci://nvcr.io/nvidia/doca/dpf-operator"),
                                  ("pull", "oci://nvcr.io/org/team/chart")):
            with self.subTest(operation=operation, source=source), patch.object(cache, "helm", return_value=denied) as helm:
                with self.assertRaises(cache.ChartError):
                    cache.upstream_helm([operation, source], source)
                self.assertEqual(helm.call_count, 1)
        paths = []

        def fail(args, **kwargs):
            if kwargs.get("environment"):
                paths.append(Path(kwargs["environment"]["HELM_REGISTRY_CONFIG"]).parent)
            return denied

        source = "oci://nvcr.io/nvidia/doca/dpf-operator"
        with patch.object(cache, "helm", side_effect=fail), self.assertRaises(cache.ChartError):
            cache.upstream_helm(["pull", source], source)
        self.assertEqual(len(paths), 1)
        self.assertFalse(paths[0].exists())
        self.assert_original_credentials_unchanged()
