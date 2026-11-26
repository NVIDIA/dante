# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Regression tests for the Helm CLI boundary, without registry or cluster I/O."""

import importlib.util
import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import yaml


spec = importlib.util.spec_from_file_location("chart_cache", Path(__file__).with_name("chart-cache.py"))
cache = importlib.util.module_from_spec(spec)
spec.loader.exec_module(cache)


class ChartCLI(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.env = patch.dict(os.environ, {"DANTE_CHART_WORK": str(self.root),
                                          "DANTE_CHART_CONFIG": json.dumps({"repository": "nvcr.io/org/team"})})
        self.env.start()
        self.addCleanup(self.env.stop)

    def test_leading_global_options_preserve_tenant_and_chart_flags(self):
        original = ["--kubeconfig", "/tenant/config", "--namespace=tenant", "--debug", "upgrade", "--install",
                    "release", "upstream/chart", "--version", "1.2.3", "--set-literal", "note=upgrade",
                    "--values", "site.yaml", "--kube-tls-server-name", "tenant.example"]
        with patch.object(cache, "pull_reference", return_value=self.root / "chart-1.2.3.tgz") as pull, \
                patch.object(cache, "helm") as helm:
            actual = cache.cached_command(original)
        expected = list(original)
        expected[7] = str(self.root / "chart-1.2.3.tgz")
        self.assertEqual(actual, expected)
        pull.assert_called_once_with("oci://nvcr.io/org/team/chart", "1.2.3", self.root / "downloads")
        helm.assert_not_called()

    def test_helmfile_fetch_alias_reads_published_oci_chart_or_preserves_real_miss(self):
        source = "oci://ghcr.io/nvidia/charts/kamaji"
        destination = self.root / "helmfile download"
        command = ["fetch", source, "--version", "1.2.0", "--destination", str(destination)]
        archive = self.root / "kamaji-1.2.0.tgz"
        archive.write_bytes(b"verified cached chart supplied by pull_reference")
        with patch.object(cache, "pull_reference", return_value=archive) as pull, patch.object(cache, "helm") as helm:
            self.assertIsNone(cache.cached_command(command))
            self.assertEqual((destination / archive.name).read_bytes(), archive.read_bytes())
            pull.assert_called_once_with("oci://nvcr.io/org/team/kamaji", "1.2.0", self.root / "downloads")
            helm.assert_not_called()
        with patch.object(cache, "pull_reference", return_value=None):
            self.assertEqual(cache.cached_command(command), command)
        with patch.object(cache, "pull_reference", side_effect=cache.ChartError("registry access denied")), patch.object(cache, "helm") as helm:
            with self.assertRaisesRegex(cache.ChartError, "registry access denied"):
                cache.cached_command(command)
            helm.assert_not_called()

    def test_only_true_miss_refreshes_original_repository(self):
        original = ["--kubeconfig", "/tenant/config", "upgrade", "release", "upstream/chart", "--version=1.2.3",
                    "--repository-config", "/private/repos.yaml", "--repository-cache=/private/indexes"]
        with patch.object(cache, "pull_reference", return_value=None), patch.object(cache, "helm") as helm:
            self.assertEqual(cache.cached_command(original), original)
        helm.assert_called_once_with(["repo", "update", "upstream", "--repository-config", "/private/repos.yaml",
                                      "--repository-cache", "/private/indexes"])
        with patch.object(cache, "pull_reference", side_effect=cache.ChartError("authentication rejected")), \
                patch.object(cache, "helm") as helm:
            with self.assertRaisesRegex(cache.ChartError, "authentication rejected"):
                cache.cached_command(original)
        helm.assert_not_called()

    def test_explicit_override_and_disabled_chart_use_original_source(self):
        original = ["--kubeconfig=tenant", "upgrade", "release", "custom/chart", "--version", "1.2.3"]
        for cfg in ({"repository": "nvcr.io/org/team", "skip_references": ["custom/chart"]},
                    {"repository": "nvcr.io/org/team", "charts": {"chart": {"enabled": False}}}):
            with self.subTest(config=cfg), patch.object(cache, "config", return_value=cfg), \
                    patch.object(cache, "pull_reference") as pull, patch.object(cache, "helm") as helm:
                self.assertEqual(cache.cached_command(original), original)
                pull.assert_not_called()
                helm.assert_called_once_with(["repo", "update", "custom"])

    def test_public_vendor_miss_fetches_before_single_cluster_operation(self):
        source = "oci://nvcr.io/nvidia/doca/dpf-operator"
        original = ["--kubeconfig", "/tenant/config", "upgrade", "--install", "operator", source, "--version", "1.0.0"]
        archive = self.root / "dpf-operator-1.0.0.tgz"
        with patch.object(cache, "pull_reference", return_value=None), patch.object(cache, "fetch", return_value=archive) as fetch, \
                patch.object(cache, "helm") as helm:
            expected = list(original)
            expected[5] = str(archive)
            self.assertEqual(cache.cached_command(original), expected)
            fetch.assert_called_once_with(source, "1.0.0", self.root / "downloads" / "upstream")
            helm.assert_not_called()
        with patch.object(cache, "pull_reference", side_effect=cache.ChartError("destination forbidden")), \
                patch.object(cache, "fetch") as fetch:
            with self.assertRaisesRegex(cache.ChartError, "destination forbidden"):
                cache.cached_command(original)
            fetch.assert_not_called()

    def test_repo_add_interspersed_flags_defers_network_and_keeps_credentials_private(self):
        config = self.root / "custom" / "repos.yaml"
        indexes = self.root / "custom" / "indexes"
        args = ["--repository-config", str(config), "repo", "--debug", "add", "--force-update", "upstream",
                "--username", "$oauthtoken", "https://charts.example/", "--password-stdin",
                "--repository-cache=" + str(indexes), "--pass-credentials=false"]
        with patch.object(cache, "helm_environment", return_value={"HELM_REPOSITORY_CONFIG": "unused",
                                                                  "HELM_REPOSITORY_CACHE": "unused"}), \
                patch.object(cache, "helm") as helm, patch("sys.stdin", io.StringIO("synthetic-test-key\n")):
            self.assertIsNone(cache.cached_command(args))
            self.assertIsNone(cache.cached_command(["--repository-config", str(config), "repo", "update", "upstream"]))
            helm.assert_not_called()
        data = yaml.safe_load(config.read_text())
        self.assertEqual(data["repositories"][0]["name"], "upstream")
        self.assertEqual(data["repositories"][0]["url"], "https://charts.example/")
        self.assertEqual(data["repositories"][0]["password"], "synthetic-test-key")
        self.assertFalse(data["repositories"][0]["pass_credentials_all"])
        self.assertEqual(config.stat().st_mode & 0o777, 0o600)
        self.assertTrue((indexes / "upstream-index.yaml").exists())

    def test_repo_add_requires_force_to_replace_a_different_source(self):
        config, indexes = self.root / "repos.yaml", self.root / "indexes"
        with patch.object(cache, "repository_file", return_value=(config, indexes)):
            self.assertIsNone(cache.cached_command(["repo", "add", "upstream", "https://first.example/"]))
            self.assertIsNone(cache.cached_command(["repo", "add", "upstream", "https://first.example/"]))
            with self.assertRaisesRegex(cache.ChartError, "already exists"):
                cache.cached_command(["repo", "add", "upstream", "https://second.example/"])
            self.assertEqual(yaml.safe_load(config.read_text())["repositories"][0]["url"], "https://first.example/")
            self.assertIsNone(cache.cached_command(["repo", "add", "--force-update", "upstream", "https://second.example/"]))
            self.assertEqual(yaml.safe_load(config.read_text())["repositories"][0]["url"], "https://second.example/")

    def test_dependency_path_ignores_global_option_values(self):
        with patch.object(cache, "dependencies") as dependencies:
            self.assertIsNone(cache.cached_command(["--kubeconfig", "/tenant", "dependency", "build", "--keyring", "/keys", "/source/chart"]))
            dependencies.assert_called_once_with(Path("/source/chart"))
        with patch.object(cache, "dependencies") as dependencies:
            self.assertIsNone(cache.cached_command(["--namespace=tenant", "dependency", "update"]))
            dependencies.assert_called_once_with(Path("."))

    def test_show_and_template_accept_leading_global_flags(self):
        for command, chart_index in ((["--kubeconfig=tenant", "show", "chart", "upstream/chart", "--version", "1.2.3"], 3),
                                     (["--kubeconfig", "tenant", "template", "upstream/chart", "--version", "1.2.3"], 3)):
            with self.subTest(command=command), patch.object(cache, "pull_reference", return_value=self.root / "chart.tgz"):
                expected = list(command)
                expected[chart_index] = str(self.root / "chart.tgz")
                self.assertEqual(cache.cached_command(command), expected)

    def test_disabled_registry_and_help_make_no_probe(self):
        original = ["--kubeconfig", "/tenant/config", "upgrade", "release", "upstream/chart", "--help"]
        with patch.object(cache, "pull_reference") as pull, patch.object(cache, "helm") as helm:
            self.assertEqual(cache.cached_command(original), original)
            with patch.object(cache, "config", return_value={"repository": "nvcr.io/org/team", "enabled": False}):
                self.assertEqual(cache.cached_command(["repo", "add", "upstream", "https://charts.example/"]),
                                 ["repo", "add", "upstream", "https://charts.example/"])
            pull.assert_not_called()
            helm.assert_not_called()


if __name__ == "__main__":
    unittest.main()
