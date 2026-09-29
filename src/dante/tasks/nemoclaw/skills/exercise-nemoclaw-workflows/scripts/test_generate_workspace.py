#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Regression coverage for provider-specific benchmark request controls."""

import unittest

from generate_workspace import (
    AGENT_CONFIGS,
    PROFILES,
    provider_config_for_profile,
    render_aiperf_direct_target,
    render_aiperf_target,
    render_dante_yaml,
    render_all_yaml,
)


class OllamaRequestControlsTest(unittest.TestCase):
    def test_default_model_preserves_literal_none_on_direct_target_only(self):
        config = provider_config_for_profile("ollama", PROFILES["spark2"])
        self.assertEqual(config["direct_extra_args"], ["--use-legacy-max-tokens"])
        self.assertEqual(config["direct_request_body_overrides"], {"reasoning_effort": "none"})
        direct = render_aiperf_direct_target(config)
        self.assertIn('reasoning_effort: "none"', direct)
        self.assertNotIn("--extra-inputs", direct)
        for agent in AGENT_CONFIGS.values():
            self.assertNotIn("reasoning_effort", render_aiperf_target(config, agent))

    def test_other_ollama_models_keep_cap_without_reasoning_override(self):
        profile = dict(PROFILES["spark2"], ollama_model="other-model")
        config = provider_config_for_profile("ollama", profile)
        self.assertEqual(config["direct_extra_args"], ["--use-legacy-max-tokens"])
        self.assertNotIn("reasoning_effort", render_aiperf_direct_target(config))


class ManagedCLIAdminPolicyTest(unittest.TestCase):
    def test_generated_workspaces_declare_unattended_cli_authorization(self):
        import yaml
        for profile in ("spark1", "spark2", "csp"):
            for provider in ("ollama", "vllm", "nim"):
                for perf in ("demo", "spark-balanced"):
                    config = yaml.safe_load(render_dante_yaml(PROFILES[profile], provider, "nemoclaw", perf))
                    self.assertEqual(config["tasks"]["deploy-nemoclaw"]["openclaw_cli_admin_policy"], "managed-local-cli")
            config = yaml.safe_load(render_all_yaml(PROFILES[profile], "nemoclaw", "demo"))
            self.assertEqual(config["tasks"]["deploy-nemoclaw"]["openclaw_cli_admin_policy"], "managed-local-cli")


class CacheLifecycleTest(unittest.TestCase):
    def test_generated_destroy_and_purge(self):
        import yaml
        for profile in ("spark1", "spark2"):
            for agent in ("nemoclaw", "nemohermes"):
                for render in (
                    lambda: render_dante_yaml(PROFILES[profile], "ollama", agent, "spark-balanced"),
                    lambda: render_all_yaml(PROFILES[profile], agent, "spark-balanced"),
                ):
                    config = yaml.safe_load(render())
                    task = config["tasks"]["destroy-nemoclaw"]
                    self.assertFalse(task["remove_install_dir"])
                    self.assertFalse(task["remove_docker_images"])
                    self.assertFalse(task["purge_cache"])
                    self.assertTrue(task["remove_related_docker_artifacts"])
                    for name, steps in config["workflows"].items():
                        if not name.startswith(("destroy-", "purge-")):
                            continue
                        steps = [s.strip() for s in steps.split(",")] if isinstance(steps, str) else steps
                        names = [s if isinstance(s, str) else s["name"] for s in steps]
                        self.assertEqual(names[0], "archive-nemoclaw-run", name)
                        if name.startswith("purge-"):
                            invocation = next(s for s in steps if s["name"] == f"destroy-{agent}")
                            self.assertTrue(invocation["config"]["purge_cache"])

    def test_default_destroy_is_distinct_from_purge(self):
        import yaml
        config = yaml.safe_load(render_all_yaml(PROFILES["spark2"], "nemoclaw", "demo", deploy_name="deploy", destroy_name="destroy"))
        destroy = config["workflows"]["destroy"]
        purge = config["workflows"]["purge"]
        self.assertFalse(any(step.get("config", {}).get("purge_cache") for step in destroy))
        self.assertTrue(any(step.get("config", {}).get("purge_cache") for step in purge))
        self.assertEqual(config["tasks"]["aiperf"]["request_count"], 1)
        self.assertFalse(config["tasks"]["aiperf"]["pull_container_image"])
        self.assertFalse(config["tasks"]["aiperf"]["streaming"])

    def test_cloud_destroy_still_deprovisions(self):
        import yaml
        config = yaml.safe_load(render_all_yaml(PROFILES["csp"], "nemoclaw", "spark-balanced"))
        names = [s["name"] for s in config["workflows"]["destroy-nemoclaw-all"]]
        self.assertEqual(names, ["provision-nemoclaw-vm", "archive-nemoclaw-run", "deprovision-nemoclaw-vm"])


if __name__ == "__main__":
    unittest.main()
